package sensors

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// Prometheus metrics, served on /metrics with the rest of core-api's.
var (
	messagesTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "nsp_sensor_messages_total",
		Help: "Sensor messages handled, by channel and result (accepted, rejected_<reason>, retry).",
	}, []string{"channel", "result"})
	incidentsTotal = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "nsp_sensor_incidents_total",
		Help: "Incidents opened by sensor rules, by incident type.",
	}, []string{"type"})
	processingSeconds = promauto.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "nsp_sensor_processing_seconds",
		Help:    "Time to verify, store and judge one sensor message.",
		Buckets: []float64{.005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5},
	}, []string{"channel"})
	eventDelaySeconds = promauto.NewHistogram(prometheus.HistogramOpts{
		Name:    "nsp_sensor_event_delay_seconds",
		Help:    "From detection (event timestamp) to handled by the platform.",
		Buckets: []float64{.1, .25, .5, 1, 2, 5, 10, 30, 60, 300, 3600, 86400},
	})
)
