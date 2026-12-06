package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPoolStatsAndReport(t *testing.T) {
	body := `# HELP nsp_db_pool_max_conns Connections the pool may open.
# TYPE nsp_db_pool_max_conns gauge
nsp_db_pool_max_conns{pool="fast"} 4
nsp_db_pool_max_conns{pool="main"} 16
nsp_db_pool_acquires_total{pool="main"} 1100
nsp_db_pool_waited_acquires_total{pool="main"} 110
nsp_db_pool_acquire_wait_seconds_total{pool="main"} 5.5
nsp_db_pool_in_use_conns{pool="main"} 16
go_goroutines 42
`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/metrics" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	after := poolStats(srv.URL + "/")
	if after["main"]["nsp_db_pool_max_conns"] != 16 || after["fast"]["nsp_db_pool_max_conns"] != 4 {
		t.Fatalf("parsed %v", after)
	}
	before := map[string]map[string]float64{"main": {"nsp_db_pool_acquires_total": 100}}
	r := poolReport(before, after, map[string]float64{"main": 16})
	if len(r) != 2 || r[0].Pool != "main" || r[0].Acquisitions != 1000 || r[0].WaitedPct != 11 || r[0].MeanWaitMs != 50 || r[0].PeakInUse != 16 {
		t.Fatalf("report %+v", r)
	}
	if len(poolStats("http://127.0.0.1:1")) != 0 {
		t.Fatal("unreachable API should give no pools")
	}
}
