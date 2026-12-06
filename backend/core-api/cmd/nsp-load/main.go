// Command nsp-load puts a running deployment under load and measures the
// near-real-time budgets (docs/architecture-worldwide.md, section 5):
//
//	SOS to responders' screens        3 s  (POST /api/v1/sos → the live feed)
//	new report on the dashboard       2 s  (POST /api/v1/alerts → the live feed)
//	public warning to phones         30 s  (POST /api/v1/warnings → the phones' live-link subject)
//
// While SOS presses and sample reports are timed, a surge of background
// reports and dashboard reads runs from many accounts at once. It creates
// its accounts in the database (DATABASE_URL) and signs their sessions with
// JWT_SECRET, so run it against a test deployment only. It exits 1 when a
// budget is missed or an SOS is refused.
//
//	nsp-load -api http://localhost:8080 -nats nats://… -tenant ng -users 60 -report-rps 40 -duration 30s
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math/rand"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"

	"national_security_platform/backend/core-api/internal/security"
)

type sample struct {
	name   string
	budget time.Duration
	mu     sync.Mutex
	got    []time.Duration
	failed int
}

func (s *sample) add(d time.Duration) { s.mu.Lock(); s.got = append(s.got, d); s.mu.Unlock() }
func (s *sample) fail()               { s.mu.Lock(); s.failed++; s.mu.Unlock() }

func (s *sample) pct(q float64) time.Duration {
	if len(s.got) == 0 {
		return 0
	}
	c := append([]time.Duration(nil), s.got...)
	sort.Slice(c, func(i, j int) bool { return c[i] < c[j] })
	return c[int(float64(len(c)-1)*q)]
}

type result struct {
	Name    string  `json:"name"`
	Count   int     `json:"count"`
	Failed  int     `json:"failed"`
	P50     float64 `json:"p50_s"`
	P95     float64 `json:"p95_s"`
	Max     float64 `json:"max_s"`
	Budget  float64 `json:"budget_s"`
	WithinB bool    `json:"within_budget"`
}

func main() {
	api := flag.String("api", "http://localhost:8080", "core-api address")
	natsURL := flag.String("nats", os.Getenv("NATS_URL"), "NATS, to time warnings on the phones' subject (optional)")
	tenant := flag.String("tenant", "ng", "the deployment's tenant code")
	users := flag.Int("users", 60, "accounts sending background reports and reads")
	reportRPS := flag.Float64("report-rps", 40, "background reports a second")
	readRPS := flag.Float64("read-rps", 30, "background dashboard reads a second")
	sosCount := flag.Int("sos", 30, "SOS presses to time, spread over the run")
	samples := flag.Int("reports", 30, "reports to time, spread over the run")
	duration := flag.Duration("duration", 30*time.Second, "how long the surge lasts")
	lat0 := flag.Float64("lat", 6.5244, "centre of the reports (Lagos by default)")
	lon0 := flag.Float64("lon", 3.3792, "")
	out := flag.String("json", "", "also write the results here as JSON")
	flag.Parse()

	ctx, cancel := context.WithTimeout(context.Background(), *duration+2*time.Minute)
	defer cancel()
	pool, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		log.Fatalf("database: %v", err)
	}
	defer pool.Close()

	// Accounts: a watcher (the dashboard), the surge's senders, and one
	// account per SOS (an SOS comes from many different people).
	mk := func(role, clearance string) (uuid.UUID, string) {
		id := uuid.New()
		if _, err := pool.Exec(ctx, `INSERT INTO users (id, phone_number, full_name, role, clearance_level, status) VALUES ($1, $2, 'Load test', $3, $4, 'ACTIVE')`,
			id, fmt.Sprintf("+999%d", rand.Int63n(1e11)), role, clearance); err != nil {
			log.Fatalf("creating a load-test account: %v", err)
		}
		tok, err := security.GenerateToken(id, role, clearance)
		if err != nil {
			log.Fatal(err)
		}
		return id, tok
	}
	_, watcher := mk("SYSTEM_ADMIN", "TOP_SECRET")
	type account struct {
		id    uuid.UUID
		token string
	}
	senders := make([]account, *users)
	for i := range senders {
		senders[i].id, senders[i].token = mk("CITIZEN", "UNCLASSIFIED")
	}
	// Operators reading the dashboard during the surge.
	readers := make([]string, 6)
	for i := range readers {
		_, readers[i] = mk("TACTICAL_COMMAND", "SECRET")
	}
	sosTokens := make([]string, *sosCount)
	for i := range sosTokens {
		_, sosTokens[i] = mk("CITIZEN", "UNCLASSIFIED")
	}
	defer func() {
		// The load-test accounts are closed, not left able to sign in.
		_, _ = pool.Exec(context.Background(), `UPDATE users SET status = 'REMOVED' WHERE full_name = 'Load test'`)
	}()

	client := &http.Client{Timeout: 20 * time.Second}
	do := func(method, path, token string, body any) (int, []byte, error) {
		var r io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			r = bytes.NewReader(b)
		}
		req, _ := http.NewRequestWithContext(ctx, method, *api+path, r)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return resp.StatusCode, b, nil
	}

	// The dashboard's live feed: when each incident arrives.
	var feedMu sync.Mutex
	seen := map[string]time.Time{}
	waiting := map[string]chan time.Time{}
	feedReady := make(chan struct{})
	go func() {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, *api+"/api/v1/events/stream", nil)
		req.Header.Set("Authorization", "Bearer "+watcher)
		resp, err := (&http.Client{}).Do(req)
		if err != nil {
			log.Fatalf("live feed: %v", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			log.Fatalf("live feed: HTTP %d", resp.StatusCode)
		}
		close(feedReady)
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			line := sc.Text()
			if !strings.HasPrefix(line, "data: ") {
				continue
			}
			var ev struct {
				ID string `json:"id"`
			}
			if json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &ev) != nil || ev.ID == "" {
				continue
			}
			now := time.Now()
			feedMu.Lock()
			if _, ok := seen[ev.ID]; !ok {
				seen[ev.ID] = now
				if ch, ok := waiting[ev.ID]; ok {
					ch <- now
				}
			}
			feedMu.Unlock()
		}
	}()
	select {
	case <-feedReady:
	case <-time.After(15 * time.Second):
		log.Fatal("the live feed did not open")
	}

	// waitFeed returns when an incident reached the feed, or false.
	waitFeed := func(id string, timeout time.Duration) (time.Time, bool) {
		feedMu.Lock()
		if t, ok := seen[id]; ok {
			feedMu.Unlock()
			return t, true
		}
		ch := make(chan time.Time, 1)
		waiting[id] = ch
		feedMu.Unlock()
		select {
		case t := <-ch:
			return t, true
		case <-time.After(timeout):
			return time.Time{}, false
		}
	}
	pos := func() (float64, float64) { return *lat0 + rand.Float64()*0.2 - 0.1, *lon0 + rand.Float64()*0.2 - 0.1 }

	// The API's database pools, read from its /metrics before, during and
	// after the surge: whether requests queued for a connection.
	poolsBefore := poolStats(*api)
	peakInUse := map[string]float64{}
	var peakMu sync.Mutex

	// The surge: background reports and reads from many accounts.
	surgeCtx, stopSurge := context.WithTimeout(ctx, *duration)
	defer stopSurge()
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-surgeCtx.Done():
				return
			case <-t.C:
				for pool, m := range poolStats(*api) {
					peakMu.Lock()
					peakInUse[pool] = max(peakInUse[pool], m["nsp_db_pool_in_use_conns"])
					peakMu.Unlock()
				}
			}
		}
	}()
	var bgSent, bgRefused, bgFailed, reads atomic.Int64
	// Answer times of the surge itself (no budget: they show where time goes).
	bgAnswer := &sample{name: "background report answered (HTTP)"}
	readAnswer := &sample{name: "dashboard list answered (HTTP)"}
	var wg sync.WaitGroup
	tick := func(rps float64, fn func(i int)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if rps <= 0 {
				return
			}
			t := time.NewTicker(time.Duration(float64(time.Second) / rps))
			defer t.Stop()
			for i := 0; ; i++ {
				select {
				case <-surgeCtx.Done():
					return
				case <-t.C:
					go fn(i)
				}
			}
		}()
	}
	var firstFailure sync.Once
	tick(*reportRPS, func(i int) {
		lat, lon := pos()
		who := senders[i%len(senders)]
		began := time.Now()
		code, body, err := do("POST", "/api/v1/alerts", who.token, map[string]any{
			"user_id": who.id, "alert_type": "THEFT", "latitude": lat, "longitude": lon, "content": "Load test background report"})
		switch {
		case err == nil && code == http.StatusCreated:
			bgSent.Add(1)
			bgAnswer.add(time.Since(began))
		case code == http.StatusTooManyRequests:
			bgRefused.Add(1)
		default:
			bgFailed.Add(1)
			firstFailure.Do(func() { log.Printf("a background report failed: %d %v %s", code, err, body) })
		}
	})
	var readFailed atomic.Int64
	tick(*readRPS, func(i int) {
		began := time.Now()
		if code, _, err := do("GET", "/api/v1/alerts", readers[i%len(readers)], nil); err == nil && code == 200 {
			reads.Add(1)
			readAnswer.add(time.Since(began))
		} else if code != http.StatusTooManyRequests {
			readFailed.Add(1)
		}
	})

	sos := &sample{name: "SOS → responders' live feed", budget: 3 * time.Second}
	sosStored := &sample{name: "SOS stored (answer to the phone)", budget: 3 * time.Second}
	reports := &sample{name: "report → dashboard live feed", budget: 2 * time.Second}
	warning := &sample{name: "public warning → phones' live link", budget: 30 * time.Second}

	// Timed SOS presses and reports, spread over the surge.
	var timed sync.WaitGroup
	every := *duration / time.Duration(max(*sosCount, 1)+1)
	for i := 0; i < *sosCount; i++ {
		timed.Add(1)
		go func(i int) {
			defer timed.Done()
			time.Sleep(every * time.Duration(i+1))
			lat, lon := pos()
			start := time.Now()
			code, body, err := do("POST", "/api/v1/sos", sosTokens[i], map[string]any{"latitude": lat, "longitude": lon})
			if err != nil || code != http.StatusCreated {
				log.Printf("SOS %d refused: %d %v %s", i, code, err, body)
				sos.fail()
				return
			}
			sosStored.add(time.Since(start))
			var r struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(body, &r)
			if at, ok := waitFeed(r.ID, 30*time.Second); ok {
				sos.add(at.Sub(start))
			} else {
				sos.fail()
			}
		}(i)
	}
	every = *duration / time.Duration(max(*samples, 1)+1)
	for i := 0; i < *samples; i++ {
		timed.Add(1)
		go func(i int) {
			defer timed.Done()
			time.Sleep(every*time.Duration(i+1) + every/2)
			lat, lon := pos()
			start := time.Now()
			// A sample report comes from its own account, as a real one would,
			// so it is not held up by the surge senders' rate limits.
			id, tok := mk("CITIZEN", "UNCLASSIFIED")
			code, body, err := do("POST", "/api/v1/alerts", tok, map[string]any{
				"user_id": id, "alert_type": "ASSAULT", "latitude": lat, "longitude": lon, "content": "Load test timed report"})
			if err != nil || code != http.StatusCreated {
				reports.fail()
				return
			}
			var r struct {
				TrackingID string `json:"tracking_id"`
			}
			_ = json.Unmarshal(body, &r)
			if at, ok := waitFeed(r.TrackingID, 30*time.Second); ok {
				reports.add(at.Sub(start))
			} else {
				reports.fail()
			}
		}(i)
	}

	// A public warning in the middle of the surge, timed to the subject
	// phones listen on.
	if *natsURL != "" {
		timed.Add(1)
		go func() {
			defer timed.Done()
			time.Sleep(*duration / 2)
			nc, err := nats.Connect(*natsURL)
			if err != nil {
				log.Printf("NATS: %v (warning not timed)", err)
				return
			}
			defer nc.Close()
			got := make(chan time.Time, 4)
			sub, err := nc.Subscribe(fmt.Sprintf("nsp.v1.%s.warnings", *tenant), func(m *nats.Msg) { got <- time.Now() })
			if err != nil {
				log.Printf("NATS: %v", err)
				return
			}
			defer sub.Unsubscribe()
			_ = nc.Flush()
			start := time.Now()
			code, body, err := do("POST", "/api/v1/warnings", watcher, map[string]any{
				"event": "Load test", "severity": "Minor", "headline": "Load test warning", "expires_in_hours": 1,
				"circle": map[string]any{"lat": *lat0, "lon": *lon0, "radius_km": 2}})
			if err != nil || code != http.StatusCreated {
				log.Printf("warning not issued: %d %v %s", code, err, body)
				warning.fail()
				return
			}
			select {
			case at := <-got:
				warning.add(at.Sub(start))
			case <-time.After(60 * time.Second):
				warning.fail()
			}
			var w struct {
				ID string `json:"id"`
			}
			if json.Unmarshal(body, &w) == nil && w.ID != "" {
				_, _, _ = do("POST", "/api/v1/warnings/"+w.ID+"/cancel", watcher, nil)
			}
		}()
	}

	timed.Wait()
	stopSurge()
	wg.Wait()

	fmt.Printf("\nSurge: %d background reports accepted, %d slowed by rate limits, %d failed; %d dashboard reads, %d failed\n\n",
		bgSent.Load(), bgRefused.Load(), bgFailed.Load(), reads.Load(), readFailed.Load())
	pools := poolReport(poolsBefore, poolStats(*api), peakInUse)
	if len(pools) > 0 {
		fmt.Printf("%-24s %5s %12s %13s %8s %11s %10s\n", "Database connections", "max", "peak in use", "acquisitions", "waited", "total wait", "mean wait")
		for _, p := range pools {
			fmt.Printf("%-24s %5.0f %12.0f %13.0f %7.1f%% %10.1fs %8.0fms\n", p.Pool, p.Max, p.PeakInUse, p.Acquisitions, p.WaitedPct, p.WaitSeconds, p.MeanWaitMs)
		}
		fmt.Println()
	}
	fmt.Printf("%-38s %6s %6s %8s %8s %8s %8s\n", "", "count", "failed", "p50", "p95", "max", "budget")
	var results []result
	ok := true
	for _, s := range []*sample{sos, sosStored, reports, warning, bgAnswer, readAnswer} {
		if len(s.got) == 0 && s.failed == 0 {
			continue
		}
		r := result{Name: s.name, Count: len(s.got), Failed: s.failed, P50: s.pct(.5).Seconds(), P95: s.pct(.95).Seconds(),
			Max: s.pct(1).Seconds(), Budget: s.budget.Seconds()}
		if s.budget == 0 {
			r.WithinB = true
			results = append(results, r)
			fmt.Printf("%-38s %6d %6d %7.2fs %7.2fs %7.2fs %8s\n", s.name, r.Count, r.Failed, r.P50, r.P95, r.Max, "-")
			continue
		}
		r.WithinB = s.failed == 0 && s.pct(.95) <= s.budget
		ok = ok && r.WithinB
		results = append(results, r)
		mark := "ok"
		if !r.WithinB {
			mark = "MISSED"
		}
		fmt.Printf("%-38s %6d %6d %7.2fs %7.2fs %7.2fs %7.0fs  %s\n", s.name, r.Count, r.Failed, r.P50, r.P95, r.Max, r.Budget, mark)
	}
	if *out != "" {
		b, _ := json.MarshalIndent(map[string]any{"results": results, "background_reports": bgSent.Load(), "rate_limited": bgRefused.Load(),
			"background_failed": bgFailed.Load(), "reads": reads.Load(), "reads_failed": readFailed.Load(), "db_pools": pools}, "", "  ")
		_ = os.WriteFile(*out, b, 0o644)
	}
	// The budgets only mean something if the surge really happened.
	if bgSent.Load() == 0 || reads.Load() == 0 || bgFailed.Load()*20 > bgSent.Load() || readFailed.Load()*20 > reads.Load() {
		fmt.Println("\nThe surge itself failed (no reports or reads, or more than 5% of them failed): the budgets were not tested.")
		ok = false
	}
	if !ok {
		os.Exit(1)
	}
}

// poolStats reads the API's database pool metrics (nsp_db_pool_*), by pool.
func poolStats(api string) map[string]map[string]float64 {
	out := map[string]map[string]float64{}
	resp, err := http.Get(strings.TrimSuffix(api, "/") + "/metrics")
	if err != nil {
		return out
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "nsp_db_pool_") {
			continue
		}
		// nsp_db_pool_x{pool="main"} 12
		name, rest, ok := strings.Cut(line, "{pool=\"")
		if !ok {
			continue
		}
		pool, value, ok := strings.Cut(rest, "\"} ")
		if !ok {
			continue
		}
		var v float64
		if _, err := fmt.Sscan(value, &v); err != nil {
			continue
		}
		if out[pool] == nil {
			out[pool] = map[string]float64{}
		}
		out[pool][name] = v
	}
	return out
}

type poolResult struct {
	Pool         string  `json:"pool"`
	Max          float64 `json:"max_conns"`
	PeakInUse    float64 `json:"peak_in_use"`
	Acquisitions float64 `json:"acquisitions"`
	WaitedPct    float64 `json:"waited_pct"`
	WaitSeconds  float64 `json:"wait_seconds"`
	MeanWaitMs   float64 `json:"mean_wait_ms"`
}

// poolReport is what happened to each pool during the surge.
func poolReport(before, after map[string]map[string]float64, peak map[string]float64) []poolResult {
	var out []poolResult
	for _, pool := range []string{"main", "fast"} {
		a, ok := after[pool]
		if !ok {
			continue
		}
		b := before[pool]
		acq := a["nsp_db_pool_acquires_total"] - b["nsp_db_pool_acquires_total"]
		waited := a["nsp_db_pool_waited_acquires_total"] - b["nsp_db_pool_waited_acquires_total"]
		wait := a["nsp_db_pool_acquire_wait_seconds_total"] - b["nsp_db_pool_acquire_wait_seconds_total"]
		r := poolResult{Pool: pool, Max: a["nsp_db_pool_max_conns"], PeakInUse: peak[pool], Acquisitions: acq, WaitSeconds: wait}
		if acq > 0 {
			r.WaitedPct = 100 * waited / acq
		}
		if waited > 0 {
			r.MeanWaitMs = 1000 * wait / waited
		}
		out = append(out, r)
	}
	return out
}
