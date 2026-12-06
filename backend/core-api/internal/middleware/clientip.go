package middleware

import (
	"context"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
)

// The client's address is taken from X-Forwarded-For or X-Real-IP only when
// the request arrives from a proxy this deployment runs (its gateway, the
// Kubernetes ingress). Anyone else could write any address into those
// headers, to slip past the rate limits or to blame someone else.
//
// NSP_TRUSTED_PROXIES lists the proxies: addresses or CIDR ranges, separated
// by commas. "private" stands for the private ranges (10/8, 172.16/12,
// 192.168/16, fc00::/7) and "none" trusts nobody. Without the setting only
// the machine itself (127.0.0.0/8, ::1) is trusted.

type clientKey struct{}

var (
	proxyOnce sync.Once
	proxyNets []*net.IPNet
)

var privateRanges = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"}

// ParseTrustedProxies reads a NSP_TRUSTED_PROXIES value.
func ParseTrustedProxies(v string) []*net.IPNet {
	v = strings.TrimSpace(v)
	if v == "" {
		v = "127.0.0.0/8,::1/128"
	}
	var out []*net.IPNet
	for _, part := range strings.Split(v, ",") {
		part = strings.TrimSpace(part)
		switch strings.ToLower(part) {
		case "", "none":
			continue
		case "private":
			for _, c := range privateRanges {
				_, n, _ := net.ParseCIDR(c)
				out = append(out, n)
			}
			continue
		}
		if !strings.Contains(part, "/") {
			ip := net.ParseIP(part)
			if ip == nil {
				continue
			}
			bits := 32
			if ip.To4() == nil {
				bits = 128
			}
			out = append(out, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		if _, n, err := net.ParseCIDR(part); err == nil {
			out = append(out, n)
		}
	}
	return out
}

func trustedProxies() []*net.IPNet {
	proxyOnce.Do(func() { proxyNets = ParseTrustedProxies(os.Getenv("NSP_TRUSTED_PROXIES")) })
	return proxyNets
}

func inNets(ip net.IP, nets []*net.IPNet) bool {
	for _, n := range nets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func hostOf(addr string) string {
	if h, _, err := net.SplitHostPort(addr); err == nil {
		return h
	}
	return strings.Trim(addr, "[]")
}

// ResolveClientIP works out the client's address from the connection's peer
// and, when that peer is a trusted proxy, the forwarding headers. The
// forwarded chain is read from the right: each trusted proxy appends the
// address it saw, so the first address from the right that is not a
// trusted proxy is the client. Addresses further left were written by the
// client itself and are ignored.
func ResolveClientIP(r *http.Request, trusted []*net.IPNet) string {
	peer := hostOf(r.RemoteAddr)
	pip := net.ParseIP(peer)
	if pip == nil || !inNets(pip, trusted) {
		return peer
	}
	var hops []string
	for _, h := range r.Header.Values("X-Forwarded-For") {
		for _, p := range strings.Split(h, ",") {
			if p = strings.TrimSpace(p); p != "" {
				hops = append(hops, p)
			}
		}
	}
	if len(hops) == 0 {
		if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Real-IP"))); ip != nil {
			return ip.String()
		}
		return peer
	}
	client := peer
	for i := len(hops) - 1; i >= 0; i-- {
		ip := net.ParseIP(hostOf(hops[i]))
		if ip == nil {
			break // garbage: stop at the last address a proxy vouched for
		}
		client = ip.String()
		if !inNets(ip, trusted) {
			break
		}
	}
	return client
}

// TrustedRealIP records the client's address for the rest of the request
// (ClientIP) and puts it in RemoteAddr for the request log. It replaces
// chi's RealIP, which believes the headers whoever sends them.
func TrustedRealIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := ResolveClientIP(r, trustedProxies())
		ctx := context.WithValue(r.Context(), clientKey{}, ip)
		r = r.WithContext(ctx)
		r.RemoteAddr = net.JoinHostPort(ip, "0")
		next.ServeHTTP(w, r)
	})
}

// ClientIP is the client's address as TrustedRealIP worked it out, or the
// connection's peer when the middleware did not run.
func ClientIP(r *http.Request) string {
	if ip, ok := r.Context().Value(clientKey{}).(string); ok && ip != "" {
		return ip
	}
	return hostOf(r.RemoteAddr)
}
