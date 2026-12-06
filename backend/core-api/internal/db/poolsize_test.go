package db

import "testing"

func TestPoolSize(t *testing.T) {
	url := "postgresql://root@localhost:26257/defaultdb?sslmode=disable"
	cases := []struct {
		url, setting string
		cpus, want   int
	}{
		{url, "", 2, 16},                              // at least 16
		{url, "", 8, 32},                              // 4 per CPU
		{url, "40", 2, 40},                            // NSP_DB_POOL_SIZE
		{url, "nonsense", 2, 16},                      //
		{url + "&pool_max_conns=7", "40", 2, 7},       // the URL wins
		{"host=localhost pool_max_conns=9", "", 2, 9}, // key/value form
	}
	for _, c := range cases {
		if got := PoolSize(c.url, c.setting, c.cpus); got != c.want {
			t.Errorf("PoolSize(%q, %q, %d) = %d, want %d", c.url, c.setting, c.cpus, got, c.want)
		}
	}
}
