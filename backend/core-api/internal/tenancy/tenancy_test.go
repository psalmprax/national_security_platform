package tenancy

import (
	"strings"
	"testing"
)

func TestTenantCodesAndNames(t *testing.T) {
	for _, ok := range []string{"gh", "tg", "ngo-medics", "ke2"} {
		if !ValidCode(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"g", "GH", "1gh", "gh_", "gh-", "a-very-long-tenant-code", "gh;drop"} {
		if ValidCode(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
	if DatabaseName("ngo-medics") != "nsp_ngo_medics" {
		t.Fatal(DatabaseName("ngo-medics"))
	}
}

func TestTenantURLs(t *testing.T) {
	u, err := TenantURL("postgresql://root@crdb:26257/defaultdb?sslmode=verify-full&sslrootcert=/c/ca.crt&sslcert=/c/root.crt&sslkey=/c/root.key",
		"nsp_gh", "nsp_gh", "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u, "postgresql://nsp_gh:s3cret@crdb:26257/nsp_gh?") || strings.Contains(u, "sslcert") || strings.Contains(u, "sslkey") ||
		!strings.Contains(u, "sslrootcert=%2Fc%2Fca.crt") || !strings.Contains(u, "sslmode=verify-full") {
		t.Fatalf("tenant URL %s", u)
	}
	u, _ = TenantURL("postgresql://root@localhost:26257/defaultdb?sslmode=disable", "nsp_tg", "nsp_tg", "")
	if u != "postgresql://nsp_tg@localhost:26257/nsp_tg?sslmode=disable" {
		t.Fatalf("insecure tenant URL %s", u)
	}
}

func TestOverlay(t *testing.T) {
	files, err := Overlay{Tenant: Tenant{Code: "gh", Country: "gh", Name: "Ghana"}, Domain: "nsp.example.org",
		DBHost: "cockroachdb-public.nsp-platform.svc.cluster.local:26257"}.Files()
	if err != nil {
		t.Fatal(err)
	}
	k := string(files["kustomization.yaml"])
	for _, want := range []string{"namespace: nsp-gh", "- ../../../k8s", "name: cockroachdb", "secret.env"} {
		if !strings.Contains(k, want) {
			t.Errorf("kustomization lacks %q:\n%s", want, k)
		}
	}
	if c := string(files["config.yaml"]); !strings.Contains(c, `NSP_COUNTRY: "GH"`) || !strings.Contains(c, `MQTT_PUBLIC_HOST: "mqtt.gh.nsp.example.org"`) {
		t.Fatalf("config:\n%s", c)
	}
	if i := string(files["ingress.yaml"]); !strings.Contains(i, "host: gh.nsp.example.org") {
		t.Fatalf("ingress:\n%s", i)
	}
	if s := string(files["secret.example.env"]); !strings.Contains(s, "@cockroachdb-public.nsp-platform.svc.cluster.local:26257/nsp_gh") {
		t.Fatalf("secret example:\n%s", s)
	}
	if _, err := (Overlay{Tenant: Tenant{Code: "gh"}}).Files(); err == nil {
		t.Fatal("an overlay without a host or domain was made")
	}
}
