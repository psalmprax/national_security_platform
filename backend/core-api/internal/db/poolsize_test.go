package db

import "testing"

func TestPoolSize(t *testing.T) {
	url := "postgresql://root@localhost:26257/defaultdb?sslmode=disable"
	cases := []struct {
		url, setting string
		cpus, want   int
	}{
		{url, "", 2, 4},                                  // safe default
		{url, "", 8, 8},                                  // one per CPU
		{url, "40", 2, 40},                               // NSP_DB_POOL_SIZE
		{url, "nonsense", 2, 4},                          // invalid setting
		{url, "-3", 2, 4},                                // non-positive setting
		{url + "&pool_max_conns=7", "40", 2, 7},          // URL wins
		{"host=localhost pool_max_conns=9", "", 2, 9},    // key/value URL
		{url + "&pool_max_conns=9999", "", 2, maxDatabasePoolConns}, // URL cap
		{url, "2147483648", 2, maxDatabasePoolConns},     // int32 overflow input
		{url, "", 1024, maxDatabasePoolConns},            // CPU-derived cap
	}
	for _, c := range cases {
		if got := PoolSize(c.url, c.setting, c.cpus); int(got) != c.want {
			t.Errorf("PoolSize(%q, %q, %d) = %d, want %d", c.url, c.setting, c.cpus, got, c.want)
		}
	}
}

func TestBoundedPoolSize(t *testing.T) {
	cases := []struct {
		input int
		want  int32
	}{
		{0, 4},
		{-1, 4},
		{1, 1},
		{256, 256},
		{257, 256},
		{2147483648, 256},
	}
	for _, c := range cases {
		if got := boundedPoolSize(c.input); got != c.want {
			t.Errorf("boundedPoolSize(%d) = %d, want %d", c.input, got, c.want)
		}
	}
}
