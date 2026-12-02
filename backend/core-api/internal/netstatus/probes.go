// Package netstatus measures the platform's real network state: reachability
// and latency of every backend dependency, and the throughput/latency of the
// server's uplink. Nothing here is simulated; every value is a measurement
// taken by this process.
package netstatus

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/mq"
)

// Node is one backend dependency and the result of its latest check.
type Node struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Kind      string    `json:"kind"`
	Target    string    `json:"target"`
	Status    string    `json:"status"` // ONLINE, DEGRADED, OFFLINE, DISABLED
	LatencyMs *float64  `json:"latency_ms"`
	Detail    string    `json:"detail,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
}

const probeTimeout = 2 * time.Second

var httpClient = &http.Client{Timeout: probeTimeout}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func ms(d time.Duration) *float64 {
	v := float64(d.Microseconds()) / 1000
	return &v
}

func probeHTTP(ctx context.Context, id, name, kind, url string) Node {
	n := Node{ID: id, Name: name, Kind: kind, Target: url, CheckedAt: time.Now()}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		n.Status, n.Detail = "OFFLINE", err.Error()
		return n
	}
	start := time.Now()
	res, err := httpClient.Do(req)
	if err != nil {
		n.Status, n.Detail = "OFFLINE", shortErr(err)
		return n
	}
	defer res.Body.Close()
	n.LatencyMs = ms(time.Since(start))
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		n.Status = "ONLINE"
	case res.StatusCode >= 500:
		n.Status, n.Detail = "DEGRADED", fmt.Sprintf("HTTP %d", res.StatusCode)
	default:
		n.Status, n.Detail = "DEGRADED", fmt.Sprintf("HTTP %d", res.StatusCode)
	}
	return n
}

func shortErr(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i >= 0 && i < len(s)-2 {
		s = s[i+2:]
	}
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}

func probeDatabase(ctx context.Context) Node {
	n := Node{ID: "database", Name: "Database (CockroachDB)", Kind: "database", Target: "pgx pool", CheckedAt: time.Now()}
	if db.Pool == nil {
		n.Status, n.Detail = "OFFLINE", "not initialised"
		return n
	}
	start := time.Now()
	if err := db.Pool.Ping(ctx); err != nil {
		n.Status, n.Detail = "OFFLINE", shortErr(err)
		return n
	}
	n.LatencyMs = ms(time.Since(start))
	n.Status = "ONLINE"
	st := db.Pool.Stat()
	n.Detail = fmt.Sprintf("%d/%d connections in use", st.AcquiredConns(), st.MaxConns())
	return n
}

func probeRedis(ctx context.Context) Node {
	n := Node{ID: "cache", Name: "Cache (Redis)", Kind: "cache", Target: env("REDIS_URL", "redis:6379"), CheckedAt: time.Now()}
	if db.RedisClient == nil {
		n.Status, n.Detail = "DISABLED", "not configured"
		return n
	}
	start := time.Now()
	if err := db.RedisClient.Ping(ctx).Err(); err != nil {
		n.Status, n.Detail = "OFFLINE", shortErr(err)
		return n
	}
	n.LatencyMs = ms(time.Since(start))
	n.Status = "ONLINE"
	return n
}

func probeNATS() Node {
	n := Node{ID: "messaging", Name: "Message bus (NATS)", Kind: "messaging", Target: env("NATS_URL", "nats://nats:4222"), CheckedAt: time.Now()}
	if mq.NC == nil {
		n.Status, n.Detail = "OFFLINE", "not connected"
		return n
	}
	if !mq.NC.IsConnected() {
		n.Status, n.Detail = "OFFLINE", strings.ToLower(mq.NC.Status().String())
		return n
	}
	rtt, err := mq.NC.RTT()
	if err != nil {
		n.Status, n.Detail = "DEGRADED", shortErr(err)
		return n
	}
	n.LatencyMs = ms(rtt)
	n.Status = "ONLINE"
	return n
}

func storageHealthURL() string {
	endpoint := env("MINIO_ENDPOINT", "minio:9000")
	scheme := "http"
	if os.Getenv("MINIO_USE_SSL") == "true" {
		scheme = "https"
	}
	return fmt.Sprintf("%s://%s/minio/health/live", scheme, endpoint)
}

// IntelligenceHTTPURL is the intelligence service's HTTP base URL.
func IntelligenceHTTPURL() string {
	return strings.TrimRight(env("INTELLIGENCE_HTTP_URL", "http://intelligence-service:8000"), "/")
}

// ProbeAll checks every dependency concurrently.
func ProbeAll(ctx context.Context) []Node {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout+500*time.Millisecond)
	defer cancel()

	checks := []func() Node{
		func() Node { return probeDatabase(ctx) },
		func() Node { return probeRedis(ctx) },
		probeNATS,
		func() Node {
			return probeHTTP(ctx, "storage", "Evidence storage (MinIO)", "storage", storageHealthURL())
		},
		func() Node {
			return probeHTTP(ctx, "intelligence", "Intelligence service", "service", IntelligenceHTTPURL()+"/health")
		},
		func() Node {
			return probeHTTP(ctx, "sentinel", "Security sentinel", "service",
				strings.TrimRight(env("SENTINEL_URL", "http://security-sentinel:8001"), "/")+"/health")
		},
	}
	out := make([]Node, len(checks))
	var wg sync.WaitGroup
	for i, c := range checks {
		wg.Add(1)
		go func(i int, c func() Node) {
			defer wg.Done()
			out[i] = c()
		}(i, c)
	}
	wg.Wait()
	return out
}

// Cached probing so dashboards polling every few seconds do not hammer dependencies.
var (
	cacheMu   sync.Mutex
	cached    []Node
	cachedAt  time.Time
	cacheLife = 10 * time.Second
)

// Nodes returns the latest probe results, re-probing at most every 10 seconds.
func Nodes(ctx context.Context) []Node {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	if cached != nil && time.Since(cachedAt) < cacheLife {
		return cached
	}
	cached = ProbeAll(ctx)
	cachedAt = time.Now()
	return cached
}
