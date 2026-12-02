package netstatus

import (
	"math"
	"strings"
	"testing"
)

const sampleNetDev = `Inter-|   Receive                                                |  Transmit
 face |bytes    packets errs drop fifo frame compressed multicast|bytes    packets errs drop fifo colls carrier compressed
    lo:  123456     100    0    0    0     0          0         0   123456     100    0    0    0     0       0          0
  eth0: 9876543210 5000000    0    0    0     0          0         0 1234567890 4000000    0    0    0     0       0          0
 wlan0:    5000      20    0    0    0     0          0         0     3000      10    0    0    0     0       0          0
`

func TestParseNetDev(t *testing.T) {
	ifaces, err := ParseNetDev(strings.NewReader(sampleNetDev))
	if err != nil {
		t.Fatal(err)
	}
	if len(ifaces) != 3 {
		t.Fatalf("got %d interfaces", len(ifaces))
	}
	if ifaces[1].Name != "eth0" || ifaces[1].RxBytes != 9876543210 || ifaces[1].TxBytes != 1234567890 {
		t.Errorf("eth0 parsed as %+v", ifaces[1])
	}
	if _, err := ParseNetDev(strings.NewReader("garbage")); err == nil {
		t.Error("expected an error for unparseable input")
	}
}

func TestPickInterface(t *testing.T) {
	ifaces, _ := ParseNetDev(strings.NewReader(sampleNetDev))
	if got, ok := PickInterface(ifaces, ""); !ok || got.Name != "eth0" {
		t.Errorf("busiest non-loopback = %v", got.Name)
	}
	if got, ok := PickInterface(ifaces, "wlan0"); !ok || got.Name != "wlan0" {
		t.Errorf("explicit pick = %v", got.Name)
	}
	if _, ok := PickInterface(ifaces, "sat0"); ok {
		t.Error("missing interface reported as found")
	}
}

func TestMedianAndJitter(t *testing.T) {
	if Median([]float64{30, 10, 20}) != 20 || Median([]float64{10, 20, 30, 40}) != 25 {
		t.Error("median wrong")
	}
	if !math.IsNaN(Median(nil)) {
		t.Error("median of nothing should be NaN")
	}
	if Jitter([]float64{100, 110, 90}) != 15 || Jitter([]float64{5}) != 0 {
		t.Error("jitter wrong")
	}
}

func TestClassifyUplink(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	cases := []struct {
		s    *UplinkSample
		want string
	}{
		{&UplinkSample{LossPct: f(0), RTTms: f(40)}, "UP"},
		{&UplinkSample{LossPct: f(50), RTTms: f(40)}, "DEGRADED"},
		{&UplinkSample{LossPct: f(0), RTTms: f(900)}, "DEGRADED"}, // typical of congested GEO satellite
		{&UplinkSample{LossPct: f(100)}, "DOWN"},
		{&UplinkSample{}, "UNKNOWN"},
		{nil, "UNKNOWN"},
	}
	for i, c := range cases {
		if got := ClassifyUplink(c.s, true); got != c.want {
			t.Errorf("case %d: %s, want %s", i, got, c.want)
		}
	}
	if ClassifyUplink(&UplinkSample{LossPct: f(0)}, false) != "UNKNOWN" {
		t.Error("no targets should be UNKNOWN")
	}
}
