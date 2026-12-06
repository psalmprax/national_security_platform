package tenancy

import (
	"bytes"
	"fmt"
	"path"
	"strings"
	"text/template"
)

// Overlay is a tenant's Kubernetes overlay (kustomize): the application
// manifests in infra/k8s, in the tenant's own namespace, with the tenant's
// settings, host names and database. The shared database cluster is left
// out: it runs once, in infra/shared/platform. Overlays live in
// infra/shared/tenants/<code>, outside infra/k8s (kustomize refuses an
// overlay inside its own base).
type Overlay struct {
	Tenant Tenant
	// BaseDir is infra/k8s relative to the overlay's directory
	// (infra/shared/tenants/<code>: ../../../k8s).
	BaseDir string
	// DBHost is the shared database cluster's service, e.g.
	// cockroachdb-public.nsp-platform.svc.cluster.local:26257.
	DBHost string
	// Domain names the tenant's hosts when Tenant.Host is empty:
	// <code>.<domain> and mqtt.<code>.<domain>.
	Domain string
}

// Files returns the overlay's files by name.
func (o Overlay) Files() (map[string][]byte, error) {
	t := o.Tenant
	if !ValidCode(t.Code) {
		return nil, fmt.Errorf("bad tenant code %q", t.Code)
	}
	host := t.Host
	if host == "" {
		if o.Domain == "" {
			return nil, fmt.Errorf("give the tenant's host or a domain")
		}
		host = t.Code + "." + o.Domain
	}
	base := o.BaseDir
	if base == "" {
		base = "../../../k8s"
	}
	data := map[string]any{
		"Code": t.Code, "Country": strings.ToUpper(t.Country), "Name": t.Name, "Namespace": "nsp-" + t.Code,
		"Host": host, "MQTTHost": "mqtt." + host, "Base": path.Clean(base), "Database": DatabaseName(t.Code),
		"DBHost": o.DBHost,
	}
	out := map[string][]byte{}
	for name, tmpl := range overlayTemplates {
		var b bytes.Buffer
		if err := template.Must(template.New(name).Parse(tmpl)).Execute(&b, data); err != nil {
			return nil, err
		}
		out[name] = b.Bytes()
	}
	return out, nil
}

var overlayTemplates = map[string]string{
	"kustomization.yaml": `# Tenant {{.Code}} ({{.Name}}, {{.Country}}) on the shared installation.
# Made by: nsp-admin tenant render -code {{.Code}}
# Apply:   kubectl apply -k .   (after creating the secret, see secret.example.env)
apiVersion: kustomize.config.k8s.io/v1beta1
kind: Kustomization
namespace: {{.Namespace}}
resources:
  - {{.Base}}
  - namespace.yaml
  - network-policy.yaml
patches:
  # Shared parts run once, in infra/shared/platform. (Targets name the base's
  # objects exactly: a patch's target, not its body, decides what it removes.)
  - target: {kind: Namespace, name: national-security}
    patch: |-
      $patch: delete
      apiVersion: v1
      kind: Namespace
      metadata:
        name: national-security
  - target: {kind: StatefulSet, name: cockroachdb}
    patch: |-
      $patch: delete
      apiVersion: apps/v1
      kind: StatefulSet
      metadata:
        name: cockroachdb
  - target: {kind: Service, name: cockroachdb}
    patch: |-
      $patch: delete
      apiVersion: v1
      kind: Service
      metadata:
        name: cockroachdb
  # The tenant's secrets come from secret.env (below), not the placeholder.
  # Patches run before the namespace is set, so the base's placeholder is
  # still in national-security and the generated secret in none.
  - target: {kind: Secret, name: core-api-secrets, namespace: national-security}
    patch: |-
      $patch: delete
      apiVersion: v1
      kind: Secret
      metadata:
        name: core-api-secrets
  - path: config.yaml
    target: {kind: ConfigMap, name: core-api-config}
  - path: ingress.yaml
    target: {kind: Ingress, name: nsp-ingress}
  - path: certificate.yaml
    target: {kind: Certificate, name: nats-mqtt}
secretGenerator:
  - name: core-api-secrets
    envs:
      - secret.env
`,
	"namespace.yaml": `apiVersion: v1
kind: Namespace
metadata:
  name: {{.Namespace}}
  labels:
    nsp.tenant: {{.Code}}
`,
	"network-policy.yaml": `# Nothing in another tenant's namespace can reach this one: only its own
# pods, the ingress controller and, on the MQTT port, devices and phones.
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: tenant-isolation
spec:
  podSelector: {}
  policyTypes: [Ingress]
  ingress:
  - from:
    - podSelector: {}
    - namespaceSelector:
        matchLabels:
          kubernetes.io/metadata.name: ingress-nginx
  - ports:
    - port: 8883
`,
	"config.yaml": `apiVersion: v1
kind: ConfigMap
metadata:
  name: core-api-config
data:
  NSP_TENANT: "{{.Code}}"
  NSP_COUNTRY: "{{.Country}}"
  NSP_PUBLIC_URL: "https://{{.Host}}"
  MQTT_PUBLIC_HOST: "{{.MQTTHost}}"
`,
	"ingress.yaml": `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: nsp-ingress
spec:
  tls:
  - hosts:
    - {{.Host}}
    secretName: nsp-tls
  rules:
  - host: {{.Host}}
    http:
      paths:
      - path: /api
        pathType: Prefix
        backend:
          service:
            name: core-api
            port:
              number: 80
      - path: /
        pathType: Prefix
        backend:
          service:
            name: web-dashboard
            port:
              number: 80
`,
	"certificate.yaml": `apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: nats-mqtt
spec:
  dnsNames:
  - {{.MQTTHost}}
`,
	"secret.example.env": `# Copy to secret.env (never commit it) and fill in. DATABASE_URL is what
# "nsp-admin tenant create -code {{.Code}}" printed.
DATABASE_URL=postgresql://{{.Database}}:<password>@{{.DBHost}}/{{.Database}}?sslmode=verify-full&sslrootcert=/etc/ssl/certs/ca.crt
JWT_SECRET=<openssl rand -hex 32>
MASTER_ENCRYPTION_KEY=<openssl rand -base64 32>
NATS_TOKEN=<openssl rand -hex 24>
NATS_AUTH_PASSWORD=<openssl rand -hex 24>
NATS_AUTH_URL=nats://auth:<NATS_AUTH_PASSWORD>@nats:4222
NATS_URL=nats://core:<NATS_TOKEN>@nats:4222
NATS_SYS_PASSWORD=<openssl rand -hex 24>
NATS_SYS_URL=nats://sys:<NATS_SYS_PASSWORD>@nats:4222
NATS_CALLOUT_ISSUER=<from go run ./cmd/nats-callout-key>
NATS_CALLOUT_SEED=<from go run ./cmd/nats-callout-key>
NSP_INBOUND_TOKEN=
NSP_ID_VERIFY_TOKEN=
NSP_EXCHANGE_KEY=<nsp-admin exchange-key>
`,
}
