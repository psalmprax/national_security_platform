package grpc

import "testing"

func TestProductionRequiresMTLS(t *testing.T) {
  t.Setenv("ENV", "production")
  t.Setenv("NODE_ENV", "")
  t.Setenv("GRPC_CA_CERT", "")
  t.Setenv("GRPC_CLIENT_CERT", "")
  t.Setenv("GRPC_CLIENT_KEY", "")
  client, err := NewIntelligenceClient("127.0.0.1:50051")
  if err == nil {
    if client != nil { _ = client.Close() }
    t.Fatal("expected production client construction to reject missing mTLS credentials")
  }
}

func TestDevelopmentMayUseInsecureGRPC(t *testing.T) {
  t.Setenv("ENV", "development")
  t.Setenv("NODE_ENV", "")
  t.Setenv("GRPC_CA_CERT", "")
  t.Setenv("GRPC_CLIENT_CERT", "")
  t.Setenv("GRPC_CLIENT_KEY", "")
  client, err := NewIntelligenceClient("127.0.0.1:50051")
  if err != nil { t.Fatalf("development client should permit local insecure transport: %v", err) }
  _ = client.Close()
}
