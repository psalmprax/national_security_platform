package netstatus

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// UplinkSample is one measurement of the server's uplink.
type UplinkSample struct {
	At       time.Time `json:"at"`
	RxBps    *float64  `json:"rx_bps"`   // bits per second received on the interface
	TxBps    *float64  `json:"tx_bps"`   // bits per second sent
	RTTms    *float64  `json:"rtt_ms"`   // median TCP connect time to the probe targets
	LossPct  *float64  `json:"loss_pct"` // share of probe connections that failed
	JitterMs *float64  `json:"jitter_ms"`
}

// UplinkStatus is the current state of the uplink plus recent history.
type UplinkStatus struct {
	Status       string         `json:"status"` // UP, DEGRADED, DOWN, UNKNOWN
	LinkType     string         `json:"link_type"`
	Provider     string         `json:"provider"`
	Interface    string         `json:"interface"`
	Source       string         `json:"source"`
	Targets      []string       `json:"targets"`
	IntervalSec  int            `json:"interval_sec"`
	Current      *UplinkSample  `json:"current"`
	Samples      []UplinkSample `json:"samples"`
	Error        string         `json:"error,omitempty"`
	StartedAt    time.Time      `json:"started_at"`
	RxTotalBytes *uint64        `json:"rx_total_bytes,omitempty"`
	TxTotalBytes *uint64        `json:"tx_total_bytes,omitempty"`
}

// UplinkConfig is read from the environment (see README "Uplink telemetry").
type UplinkConfig struct {
	LinkType  string        // UPLINK_TYPE, declared by the operator: VSAT, Starlink, Fibre, 4G…
	Provider  string        // UPLINK_PROVIDER
	Interface string        // UPLINK_INTERFACE; empty = busiest non-loopback interface
	NetDev    string        // UPLINK_NET_DEV, default /proc/net/dev (mount the host's to see the host link)
	Targets   []string      // UPLINK_PROBE_TARGETS host:port list
	Interval  time.Duration // UPLINK_INTERVAL_SEC
}

// UplinkConfigFromEnv builds the collector configuration.
func UplinkConfigFromEnv() UplinkConfig {
	interval := 10 * time.Second
	if v, err := strconv.Atoi(os.Getenv("UPLINK_INTERVAL_SEC")); err == nil && v >= 2 {
		interval = time.Duration(v) * time.Second
	}
	var targets []string
	for _, t := range strings.Split(env("UPLINK_PROBE_TARGETS", "1.1.1.1:443,8.8.8.8:443"), ",") {
		if t = strings.TrimSpace(t); t != "" {
			targets = append(targets, t)
		}
	}
	return UplinkConfig{
		LinkType:  os.Getenv("UPLINK_TYPE"),
		Provider:  os.Getenv("UPLINK_PROVIDER"),
		Interface: os.Getenv("UPLINK_INTERFACE"),
		NetDev:    env("UPLINK_NET_DEV", "/proc/net/dev"),
		Targets:   targets,
		Interval:  interval,
	}
}

// IfaceCounters are cumulative byte counters for one interface.
type IfaceCounters struct {
	Name    string
	RxBytes uint64
	TxBytes uint64
}

// ParseNetDev parses the Linux /proc/net/dev format.
func ParseNetDev(r io.Reader) ([]IfaceCounters, error) {
	var out []IfaceCounters
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := sc.Text()
		colon := strings.Index(line, ":")
		if colon < 0 {
			continue // header lines
		}
		name := strings.TrimSpace(line[:colon])
		f := strings.Fields(line[colon+1:])
		if len(f) < 9 {
			continue
		}
		rx, err1 := strconv.ParseUint(f[0], 10, 64)
		tx, err2 := strconv.ParseUint(f[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		out = append(out, IfaceCounters{Name: name, RxBytes: rx, TxBytes: tx})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, errors.New("no interfaces found")
	}
	return out, nil
}

// PickInterface returns the configured interface, or the busiest non-loopback one.
func PickInterface(ifaces []IfaceCounters, want string) (IfaceCounters, bool) {
	var best IfaceCounters
	found := false
	for _, i := range ifaces {
		if want != "" {
			if i.Name == want {
				return i, true
			}
			continue
		}
		if i.Name == "lo" {
			continue
		}
		if !found || i.RxBytes+i.TxBytes > best.RxBytes+best.TxBytes {
			best, found = i, true
		}
	}
	return best, found
}

// Median returns the median of xs (xs is not modified).
func Median(xs []float64) float64 {
	s := append([]float64(nil), xs...)
	sort.Float64s(s)
	n := len(s)
	if n == 0 {
		return math.NaN()
	}
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// Jitter is the mean absolute difference between consecutive RTTs (RFC 3550 style, unsmoothed).
func Jitter(rtts []float64) float64 {
	if len(rtts) < 2 {
		return 0
	}
	var sum float64
	for i := 1; i < len(rtts); i++ {
		sum += math.Abs(rtts[i] - rtts[i-1])
	}
	return sum / float64(len(rtts)-1)
}

// ClassifyUplink turns the latest measurements into a status.
func ClassifyUplink(s *UplinkSample, haveTargets bool) string {
	if s == nil || !haveTargets || s.LossPct == nil {
		return "UNKNOWN"
	}
	if *s.LossPct >= 100 {
		return "DOWN"
	}
	if *s.LossPct > 20 || (s.RTTms != nil && *s.RTTms > 800) {
		return "DEGRADED"
	}
	return "UP"
}

const historySize = 90

type collector struct {
	mu     sync.RWMutex
	cfg    UplinkConfig
	status UplinkStatus
	prev   *IfaceCounters
	prevAt time.Time
	rtts   []float64 // recent successful RTTs for jitter
}

var uplink *collector

// StartUplink begins sampling the uplink in the background until ctx ends.
func StartUplink(ctx context.Context, cfg UplinkConfig) {
	c := &collector{cfg: cfg}
	c.status = UplinkStatus{
		Status:      "UNKNOWN",
		LinkType:    cfg.LinkType,
		Provider:    cfg.Provider,
		Interface:   cfg.Interface,
		Source:      cfg.NetDev,
		Targets:     cfg.Targets,
		IntervalSec: int(cfg.Interval / time.Second),
		Samples:     []UplinkSample{},
		StartedAt:   time.Now(),
	}
	uplink = c
	go func() {
		c.sample()
		t := time.NewTicker(cfg.Interval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				c.sample()
			}
		}
	}()
}

// Uplink returns the current uplink status, or nil if the collector is not running.
func Uplink() *UplinkStatus {
	if uplink == nil {
		return nil
	}
	uplink.mu.RLock()
	defer uplink.mu.RUnlock()
	s := uplink.status
	s.Samples = append([]UplinkSample(nil), uplink.status.Samples...)
	return &s
}

func (c *collector) sample() {
	now := time.Now()
	s := UplinkSample{At: now}
	var errs []string

	// Throughput from interface byte counters.
	var iface IfaceCounters
	haveIface := false
	if f, err := os.Open(c.cfg.NetDev); err == nil {
		ifaces, perr := ParseNetDev(f)
		f.Close()
		if perr == nil {
			iface, haveIface = PickInterface(ifaces, c.cfg.Interface)
			if !haveIface {
				errs = append(errs, fmt.Sprintf("interface %q not found", c.cfg.Interface))
			}
		} else {
			errs = append(errs, perr.Error())
		}
	} else {
		errs = append(errs, "cannot read "+c.cfg.NetDev)
	}

	// Latency and loss from TCP connects to the probe targets.
	var ok []float64
	for _, t := range c.cfg.Targets {
		start := time.Now()
		conn, err := net.DialTimeout("tcp", t, 2*time.Second)
		if err != nil {
			continue
		}
		conn.Close()
		ok = append(ok, float64(time.Since(start).Microseconds())/1000)
	}
	if len(c.cfg.Targets) > 0 {
		loss := 100 * float64(len(c.cfg.Targets)-len(ok)) / float64(len(c.cfg.Targets))
		s.LossPct = &loss
		if len(ok) > 0 {
			m := Median(ok)
			s.RTTms = &m
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if haveIface {
		c.status.Interface = iface.Name
		rx, tx := iface.RxBytes, iface.TxBytes
		c.status.RxTotalBytes, c.status.TxTotalBytes = &rx, &tx
		if c.prev != nil && c.prev.Name == iface.Name && iface.RxBytes >= c.prev.RxBytes && iface.TxBytes >= c.prev.TxBytes {
			dt := now.Sub(c.prevAt).Seconds()
			if dt > 0 {
				rxb := float64(iface.RxBytes-c.prev.RxBytes) * 8 / dt
				txb := float64(iface.TxBytes-c.prev.TxBytes) * 8 / dt
				s.RxBps, s.TxBps = &rxb, &txb
			}
		}
		cp := iface
		c.prev, c.prevAt = &cp, now
	}
	if s.RTTms != nil {
		c.rtts = append(c.rtts, *s.RTTms)
		if len(c.rtts) > 10 {
			c.rtts = c.rtts[len(c.rtts)-10:]
		}
		j := Jitter(c.rtts)
		s.JitterMs = &j
	}

	c.status.Current = &s
	c.status.Samples = append(c.status.Samples, s)
	if len(c.status.Samples) > historySize {
		c.status.Samples = c.status.Samples[len(c.status.Samples)-historySize:]
	}
	c.status.Status = ClassifyUplink(&s, len(c.cfg.Targets) > 0)
	c.status.Error = strings.Join(errs, "; ")
}
