package brokerauth

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var (
	loginsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "nsp_broker_logins_total",
		Help: "Broker logins decided by the auth callout, by client kind and result.",
	}, []string{"kind", "result"})
	kicksTotal = promauto.NewCounter(prometheus.CounterOpts{
		Name: "nsp_broker_kicks_total",
		Help: "Broker connections dropped because access was withdrawn.",
	})
)
