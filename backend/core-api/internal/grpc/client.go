package grpc

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"

	pb "national_security_platform/backend/core-api/pkg"
)

type IntelligenceClient struct {
	client pb.IntelligenceServiceClient
	conn   *grpc.ClientConn
	url    string
	mtls   bool

	mu    sync.Mutex
	stats CallStats
}

// CallStats records this process's calls to the intelligence service.
type CallStats struct {
	Target        string     `json:"target"`
	MutualTLS     bool       `json:"mutual_tls"`
	Calls         int64      `json:"calls"`
	Failures      int64      `json:"failures"`
	LastCallAt    *time.Time `json:"last_call_at"`
	LastSuccessAt *time.Time `json:"last_success_at"`
	LastError     string     `json:"last_error,omitempty"`
	LastErrorAt   *time.Time `json:"last_error_at,omitempty"`
	AvgLatencyMs  float64    `json:"avg_latency_ms"`
	latencyTotal  float64
}

// Stats returns a copy of the call statistics.
func (c *IntelligenceClient) Stats() CallStats {
	if c == nil {
		return CallStats{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.stats
	s.Target, s.MutualTLS = c.url, c.mtls
	return s
}

func (c *IntelligenceClient) record(start time.Time, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	c.stats.Calls++
	c.stats.LastCallAt = &now
	if err != nil {
		c.stats.Failures++
		c.stats.LastError = err.Error()
		c.stats.LastErrorAt = &now
		return
	}
	c.stats.LastSuccessAt = &now
	c.stats.latencyTotal += float64(time.Since(start).Microseconds()) / 1000
	if ok := c.stats.Calls - c.stats.Failures; ok > 0 {
		c.stats.AvgLatencyMs = c.stats.latencyTotal / float64(ok)
	}
}

func NewIntelligenceClient(url string) (*IntelligenceClient, error) {
	var opts []grpc.DialOption
	mtls := false
	production := strings.EqualFold(strings.TrimSpace(os.Getenv("ENV")), "production") || strings.EqualFold(strings.TrimSpace(os.Getenv("NODE_ENV")), "production")

	caCertFile := os.Getenv("GRPC_CA_CERT")
	clientCertFile := os.Getenv("GRPC_CLIENT_CERT")
	clientKeyFile := os.Getenv("GRPC_CLIENT_KEY")

	if caCertFile != "" && clientCertFile != "" && clientKeyFile != "" {
		// Load client certificate
		cert, err := tls.LoadX509KeyPair(clientCertFile, clientKeyFile)
		if err != nil {
			return nil, fmt.Errorf("failed to load client certificate: %v", err)
		}

		// Load CA certificate
		caCert, err := os.ReadFile(caCertFile)
		if err != nil {
			return nil, fmt.Errorf("failed to read CA certificate: %v", err)
		}

		certPool := x509.NewCertPool()
		if !certPool.AppendCertsFromPEM(caCert) {
			return nil, fmt.Errorf("failed to append CA certificate")
		}

		// Create TLS credentials
		creds := credentials.NewTLS(&tls.Config{
			Certificates: []tls.Certificate{cert},
			RootCAs:      certPool,
			MinVersion:   tls.VersionTLS13,
		})
		opts = append(opts, grpc.WithTransportCredentials(creds))
		mtls = true
		log.Printf("📡 gRPC client using mTLS for %s", url)
	} else {
		if production {
			return nil, fmt.Errorf("mTLS is required in production: set GRPC_CA_CERT, GRPC_CLIENT_CERT and GRPC_CLIENT_KEY")
		}
		opts = append(opts, grpc.WithTransportCredentials(insecure.NewCredentials()))
		log.Printf("⚠️ gRPC client using insecure credentials for %s (development only)", url)
	}

	var conn *grpc.ClientConn
	var err error
	if production {
		// In production, do not report a usable intelligence client until the
		// authenticated TLS connection has actually been established.
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		opts = append(opts, grpc.WithBlock())
		conn, err = grpc.DialContext(ctx, url, opts...)
	} else {
		conn, err = grpc.Dial(url, opts...)
	}
	if err != nil {
		return nil, fmt.Errorf("failed to establish intelligence service connection: %w", err)
	}

	client := pb.NewIntelligenceServiceClient(conn)
	return &IntelligenceClient{
		client: client,
		conn:   conn,
		url:    url,
		mtls:   mtls,
	}, nil
}

func (c *IntelligenceClient) AnalyzeAlert(ctx context.Context, alertID, text, lang string) (*pb.AnalyzeResponse, error) {
	req := &pb.AnalyzeRequest{
		AlertId:      alertID,
		ContentText:  text,
		LanguageCode: lang,
	}

	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	start := time.Now()
	resp, err := c.client.AnalyzeAlert(ctx, req)
	c.record(start, err)
	if err != nil {
		log.Printf("Error calling AnalyzeAlert: %v", err)
		return nil, err
	}

	return resp, nil
}

func (c *IntelligenceClient) Close() error {
	return c.conn.Close()
}
