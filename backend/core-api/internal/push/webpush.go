package push

// Web Push (RFC 8030) with message encryption (RFC 8291, aes128gcm per
// RFC 8188) and optional VAPID (RFC 8292). This is what UnifiedPush
// distributors speak: a phone's push endpoint is a URL on a push server the
// deployment chooses (ntfy, NextPush, a self-hosted one inside the network),
// so notifications reach phones without Firebase, Google or the internet.
//
// The deployment only sends to push servers it lists (NSP_UNIFIEDPUSH_HOSTS):
// an endpoint is supplied by the phone, and the server must not be made to
// post to arbitrary addresses.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Subscription is one phone's Web Push registration: where to send, and the
// keys to encrypt for it (from the phone, base64url).
type Subscription struct {
	Endpoint string
	P256DH   string // the phone's P-256 public key, uncompressed (65 bytes)
	Auth     string // the phone's 16-byte authentication secret
}

var (
	// ErrHostNotAllowed means the endpoint is not on a push server this
	// deployment sends to (NSP_UNIFIEDPUSH_HOSTS).
	ErrHostNotAllowed = errors.New("push server not allowed")
	// ErrBadSubscription means the endpoint or keys are malformed.
	ErrBadSubscription = errors.New("invalid push subscription")
)

// maxPayload is what every push service accepts (RFC 8291 section 4:
// 4096 octets of encrypted record).
const maxPayload = 4096 - 16 - 4 - 1 - 65 - 16 - 1

// b64 decodes base64url with or without padding.
func b64(s string) ([]byte, error) {
	s = strings.TrimRight(strings.TrimSpace(s), "=")
	return base64.RawURLEncoding.DecodeString(s)
}

// Keys checks and decodes a subscription's keys.
func (s Subscription) keys() (*ecdh.PublicKey, []byte, error) {
	pub, err := b64(s.P256DH)
	if err != nil || len(pub) != 65 || pub[0] != 4 {
		return nil, nil, fmt.Errorf("%w: p256dh must be an uncompressed P-256 key", ErrBadSubscription)
	}
	ua, err := ecdh.P256().NewPublicKey(pub)
	if err != nil {
		return nil, nil, fmt.Errorf("%w: p256dh is not on the curve", ErrBadSubscription)
	}
	auth, err := b64(s.Auth)
	if err != nil || len(auth) != 16 {
		return nil, nil, fmt.Errorf("%w: auth must be 16 bytes", ErrBadSubscription)
	}
	return ua, auth, nil
}

// Encrypt encrypts payload for one subscription (RFC 8291): the body of the
// POST to the endpoint, with Content-Encoding: aes128gcm.
func Encrypt(s Subscription, payload []byte) ([]byte, error) {
	as, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return encrypt(s, payload, as, salt)
}

func encrypt(s Subscription, payload []byte, as *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	if len(payload) > maxPayload {
		return nil, fmt.Errorf("push payload of %d bytes is over the %d allowed", len(payload), maxPayload)
	}
	ua, auth, err := s.keys()
	if err != nil {
		return nil, err
	}
	secret, err := as.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPub := as.PublicKey().Bytes()
	uaPub := ua.Bytes()

	// IKM = HKDF(auth_secret, ecdh_secret, "WebPush: info" 0x00 ua_public as_public, 32)
	keyInfo := append(append([]byte("WebPush: info\x00"), uaPub...), asPub...)
	ikm, err := hkdf.Key(sha256.New, secret, auth, string(keyInfo), 32)
	if err != nil {
		return nil, err
	}
	// CEK and NONCE from the salt (RFC 8188 section 2.2 and 2.3).
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	// One record: the payload, then the last-record delimiter 0x02.
	plain := append(append([]byte{}, payload...), 0x02)

	// Header: salt, record size, key id length, key id (the sender's key).
	var out bytes.Buffer
	out.Write(salt)
	_ = binary.Write(&out, binary.BigEndian, uint32(4096))
	out.WriteByte(byte(len(asPub)))
	out.Write(asPub)
	out.Write(gcm.Seal(nil, nonce, plain, nil))
	return out.Bytes(), nil
}

// HostList is the push servers a deployment sends to: host names, "*.domain"
// for any name under domain, and "http://host" to allow plain HTTP for a push
// server on an internal network (HTTPS otherwise).
type HostList struct {
	https []string
	http  []string
}

// ParseHosts reads a comma- or space-separated list (NSP_UNIFIEDPUSH_HOSTS).
func ParseHosts(s string) HostList {
	var h HostList
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		f = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(f), "/"))
		switch {
		case strings.HasPrefix(f, "http://"):
			h.http = append(h.http, strings.TrimPrefix(f, "http://"))
		case f != "":
			h.https = append(h.https, strings.TrimPrefix(f, "https://"))
		}
	}
	return h
}

// Empty reports whether no push server is allowed.
func (h HostList) Empty() bool { return len(h.https) == 0 && len(h.http) == 0 }

// matchHost reports whether a pattern names this host: "name", "*.domain"
// (any name under domain), either with ":port" to match only that port.
func matchHost(patterns []string, host, port string) bool {
	for _, p := range patterns {
		h, want := p, ""
		if i := strings.LastIndex(p, ":"); i > 0 && !strings.Contains(p[i:], "]") {
			h, want = p[:i], p[i+1:]
		}
		if want != "" && want != port {
			continue
		}
		if h == host || (strings.HasPrefix(h, "*.") && strings.HasSuffix(host, h[1:])) {
			return true
		}
	}
	return false
}

// Allows checks an endpoint URL against the list.
func (h HostList) Allows(endpoint string) error {
	u, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || u.Host == "" || u.User != nil || len(endpoint) > 1024 {
		return fmt.Errorf("%w: endpoint must be a URL", ErrBadSubscription)
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	var list []string
	switch u.Scheme {
	case "https":
		list = h.https
		if port == "" {
			port = "443"
		}
	case "http":
		list = h.http
		if port == "" {
			port = "80"
		}
	default:
		return fmt.Errorf("%w: endpoint must be https", ErrBadSubscription)
	}
	if matchHost(list, host, port) {
		return nil
	}
	return fmt.Errorf("%w: %s", ErrHostNotAllowed, u.Host)
}

// WebPush sends encrypted notifications to push servers on the list.
type WebPush struct {
	Hosts HostList
	// VAPID identifies this deployment to push servers that ask for it
	// (optional for most UnifiedPush servers; required by some).
	VAPID        *ecdsa.PrivateKey
	VAPIDSubject string // mailto: or https: contact
	HTTP         *http.Client
	Now          func() time.Time
}

// NewWebPush returns a sender for the listed hosts. The client never follows
// redirects (a push server cannot send it elsewhere).
func NewWebPush(hosts HostList) *WebPush {
	return &WebPush{Hosts: hosts, HTTP: &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
			TLSHandshakeTimeout:   5 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second,
			MaxIdleConnsPerHost:   16,
		},
	}}
}

// WebPushFromEnv reads NSP_UNIFIEDPUSH_HOSTS, NSP_VAPID_KEY (base64url P-256
// private key, from nsp-admin vapid-key) and NSP_VAPID_SUBJECT. It returns
// nil, nil when no push server is listed.
func WebPushFromEnv() (*WebPush, error) {
	hosts := ParseHosts(os.Getenv("NSP_UNIFIEDPUSH_HOSTS"))
	if hosts.Empty() {
		return nil, nil
	}
	w := NewWebPush(hosts)
	if k := strings.TrimSpace(os.Getenv("NSP_VAPID_KEY")); k != "" {
		key, err := ParseVAPIDKey(k)
		if err != nil {
			return nil, err
		}
		w.VAPID = key
		w.VAPIDSubject = os.Getenv("NSP_VAPID_SUBJECT")
		if w.VAPIDSubject == "" {
			w.VAPIDSubject = os.Getenv("NSP_PUBLIC_URL")
		}
		if !strings.HasPrefix(w.VAPIDSubject, "mailto:") && !strings.HasPrefix(w.VAPIDSubject, "https://") {
			return nil, errors.New("NSP_VAPID_SUBJECT must be a mailto: or https:// contact for push server operators")
		}
	}
	return w, nil
}

// ParseVAPIDKey reads a base64url 32-byte P-256 private key.
func ParseVAPIDKey(s string) (*ecdsa.PrivateKey, error) {
	d, err := b64(s)
	if err != nil || len(d) != 32 {
		return nil, errors.New("NSP_VAPID_KEY must be a base64url 32-byte P-256 private key (nsp-admin vapid-key)")
	}
	k, err := ecdh.P256().NewPrivateKey(d)
	if err != nil {
		return nil, fmt.Errorf("NSP_VAPID_KEY: %w", err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return nil, err
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("NSP_VAPID_KEY: not an ECDSA key")
	}
	return key, nil
}

// NewVAPIDKey makes a key pair: the private key for NSP_VAPID_KEY and the
// public key the app gives its push server.
func NewVAPIDKey() (private, public string, err error) {
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.RawURLEncoding.EncodeToString(k.Bytes()), base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()), nil
}

// VAPIDPublicKey is the public key apps pass to their push server, or "".
func (w *WebPush) VAPIDPublicKey() string {
	if w == nil || w.VAPID == nil {
		return ""
	}
	pub, err := w.VAPID.PublicKey.ECDH()
	if err != nil {
		return ""
	}
	return base64.RawURLEncoding.EncodeToString(pub.Bytes())
}

func (w *WebPush) vapidHeader(endpoint *url.URL) (string, error) {
	now := time.Now
	if w.Now != nil {
		now = w.Now
	}
	t, err := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"aud": endpoint.Scheme + "://" + endpoint.Host,
		"exp": now().Add(12 * time.Hour).Unix(),
		"sub": w.VAPIDSubject,
	}).SignedString(w.VAPID)
	if err != nil {
		return "", err
	}
	return "vapid t=" + t + ", k=" + w.VAPIDPublicKey(), nil
}

// Notification is what the app receives (decrypted on the phone).
type Notification struct {
	Title string            `json:"title"`
	Body  string            `json:"body"`
	Data  map[string]string `json:"data,omitempty"`
}

// SendTo delivers one notification to one subscription.
func (w *WebPush) SendTo(ctx context.Context, s Subscription, n Notification) error {
	if err := w.Hosts.Allows(s.Endpoint); err != nil {
		return err
	}
	payload, err := json.Marshal(n)
	if err != nil {
		return err
	}
	body, err := Encrypt(s, payload)
	if err != nil {
		return err
	}
	u, _ := url.Parse(s.Endpoint)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	// Keep for a day if the phone is unreachable; deliver at once.
	req.Header.Set("TTL", "86400")
	req.Header.Set("Urgency", "high")
	if w.VAPID != nil {
		h, err := w.vapidHeader(u)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", h)
	}
	resp, err := w.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<10))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return nil
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return ErrUnregistered
	default:
		return fmt.Errorf("push server %s answered %s: %s", u.Host, resp.Status, strings.TrimSpace(string(raw)))
	}
}
