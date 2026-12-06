package db

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus"
)

// poolCollector reports both connection pools to Prometheus: how full they
// are and how often, and for how long, requests waited for a connection.
type poolCollector struct{}

var (
	poolMaxDesc = prometheus.NewDesc("nsp_db_pool_max_conns",
		"Connections the pool may open.", []string{"pool"}, nil)
	poolInUseDesc = prometheus.NewDesc("nsp_db_pool_in_use_conns",
		"Connections in use now.", []string{"pool"}, nil)
	poolAcquiresDesc = prometheus.NewDesc("nsp_db_pool_acquires_total",
		"Connections handed out.", []string{"pool"}, nil)
	poolWaitedDesc = prometheus.NewDesc("nsp_db_pool_waited_acquires_total",
		"Connections handed out only after waiting for one to be free.", []string{"pool"}, nil)
	poolWaitDesc = prometheus.NewDesc("nsp_db_pool_acquire_wait_seconds_total",
		"Time spent waiting for a free connection.", []string{"pool"}, nil)
)

func (poolCollector) Describe(ch chan<- *prometheus.Desc) {
	for _, d := range []*prometheus.Desc{poolMaxDesc, poolInUseDesc, poolAcquiresDesc, poolWaitedDesc, poolWaitDesc} {
		ch <- d
	}
}

func (poolCollector) Collect(ch chan<- prometheus.Metric) {
	for name, p := range map[string]*pgxpool.Pool{"main": Pool, "fast": FastPool} {
		if p == nil {
			continue
		}
		s := p.Stat()
		ch <- prometheus.MustNewConstMetric(poolMaxDesc, prometheus.GaugeValue, float64(s.MaxConns()), name)
		ch <- prometheus.MustNewConstMetric(poolInUseDesc, prometheus.GaugeValue, float64(s.AcquiredConns()), name)
		ch <- prometheus.MustNewConstMetric(poolAcquiresDesc, prometheus.CounterValue, float64(s.AcquireCount()), name)
		ch <- prometheus.MustNewConstMetric(poolWaitedDesc, prometheus.CounterValue, float64(s.EmptyAcquireCount()), name)
		ch <- prometheus.MustNewConstMetric(poolWaitDesc, prometheus.CounterValue, s.EmptyAcquireWaitTime().Seconds(), name)
	}
}

// RegisterPoolMetrics adds the pools to /metrics (once, after InitDB).
func RegisterPoolMetrics() {
	_ = prometheus.Register(poolCollector{})
}
