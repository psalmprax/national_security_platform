package push

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func dec(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatalf("decode %q: %v", s, err)
	}
	return b
}

// The worked example of RFC 8291 (section 5 and appendix A).
func TestEncryptMatchesRFC8291Example(t *testing.T) {
	as, err := ecdh.P256().NewPrivateKey(dec(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	sub := Subscription{
		Endpoint: "https://push.example.net/push/JzLQ3raZJfFBR0aqvOMsLrt54w4rJUsV",
		P256DH:   "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
		Auth:     "BTBZMqHH6r4Tts7J_aSIgg",
	}
	got, err := encrypt(sub, []byte("When I grow up, I want to be a watermelon"), as, dec(t, "DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27ml" +
		"mlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPT" +
		"pK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if g := base64.RawURLEncoding.EncodeToString(got); g != want {
		t.Fatalf("message body\n got %s\nwant %s", g, want)
	}
}

// decrypt is the phone's side (RFC 8291), written separately from Encrypt.
func decrypt(t *testing.T, ua *ecdh.PrivateKey, auth, body []byte) []byte {
	t.Helper()
	salt, idlen := body[:16], int(body[20])
	asPub := body[21 : 21+idlen]
	ct := body[21+idlen:]
	as, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		t.Fatal(err)
	}
	secret, _ := ua.ECDH(as)
	info := "WebPush: info\x00" + string(ua.PublicKey().Bytes()) + string(asPub)
	ikm, _ := hkdf.Key(sha256.New, secret, auth, info, 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if plain[len(plain)-1] != 2 {
		t.Fatalf("last record delimiter missing")
	}
	return plain[:len(plain)-1]
}

func TestHostList(t *testing.T) {
	h := ParseHosts("ntfy.gov.example, *.push.example.org http://push.internal:8080 up.example.net:8443")
	ok := []string{
		"https://ntfy.gov.example/upABC?up=1",
		"https://a.push.example.org/x",
		"http://push.internal:8080/x",
		"https://up.example.net:8443/x",
		"https://ntfy.gov.example:443/x",
	}
	for _, e := range ok {
		if err := h.Allows(e); err != nil {
			t.Errorf("%s refused: %v", e, err)
		}
	}
	refused := []string{
		"http://ntfy.gov.example/x",           // plain HTTP not listed for this host
		"https://push.example.org/x",          // *.domain is for names under it
		"https://evil.example/x",              //
		"https://ntfy.gov.example.evil/x",     //
		"http://push.internal/x",              // other port
		"https://up.example.net/x",            // other port
		"https://user@ntfy.gov.example/x",     // credentials
		"ftp://ntfy.gov.example/x",            //
		"https://169.254.169.254/latest/meta", //
		"not a url",
	}
	for _, e := range refused {
		if err := h.Allows(e); err == nil {
			t.Errorf("%s allowed", e)
		}
	}
	if !ParseHosts("").Empty() || ParseHosts("a.example").Empty() {
		t.Fatal("Empty")
	}
}

func phone(t *testing.T) (*ecdh.PrivateKey, []byte, Subscription) {
	ua, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := []byte("0123456789abcdef")
	return ua, auth, Subscription{
		P256DH: base64.RawURLEncoding.EncodeToString(ua.PublicKey().Bytes()),
		Auth:   base64.RawURLEncoding.EncodeToString(auth),
	}
}

func TestWebPushSendsEncryptedWithVAPID(t *testing.T) {
	ua, auth, sub := phone(t)
	priv, pub, err := NewVAPIDKey()
	if err != nil {
		t.Fatal(err)
	}
	key, err := ParseVAPIDKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	var got Notification
	var authz string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Content-Encoding") != "aes128gcm" || r.Header.Get("TTL") == "" {
			t.Errorf("headers %v", r.Header)
		}
		authz = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(decrypt(t, ua, auth, body), &got); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	w := NewWebPush(ParseHosts("http://127.0.0.1"))
	w.VAPID, w.VAPIDSubject = key, "mailto:ops@example.gov"
	if w.VAPIDPublicKey() != pub {
		t.Fatalf("public key %s, want %s", w.VAPIDPublicKey(), pub)
	}
	sub.Endpoint = srv.URL + "/up/abc"
	n := Notification{Title: "Flood warning", Body: "Move to higher ground", Data: map[string]string{"kind": "warning"}}
	if err := w.SendTo(context.Background(), sub, n); err != nil {
		t.Fatal(err)
	}
	if got.Title != n.Title || got.Body != n.Body || got.Data["kind"] != "warning" {
		t.Fatalf("phone got %+v", got)
	}

	// The VAPID token is signed by the deployment's key, for this server.
	if !strings.HasPrefix(authz, "vapid t=") || !strings.HasSuffix(authz, ", k="+pub) {
		t.Fatalf("Authorization %q", authz)
	}
	tok := strings.TrimSuffix(strings.TrimPrefix(authz, "vapid t="), ", k="+pub)
	claims := jwt.MapClaims{}
	if _, err := jwt.ParseWithClaims(tok, claims, func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
		jwt.WithValidMethods([]string{"ES256"})); err != nil {
		t.Fatalf("VAPID token: %v", err)
	}
	if claims["aud"] != srv.URL || claims["sub"] != "mailto:ops@example.gov" {
		t.Fatalf("claims %v", claims)
	}
}

func TestWebPushRefusals(t *testing.T) {
	_, _, sub := phone(t)
	gone := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusGone) }))
	defer gone.Close()
	hit := false
	elsewhere := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer elsewhere.Close()
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()

	w := NewWebPush(ParseHosts("http://127.0.0.1"))
	n := Notification{Title: "t", Body: "b"}

	sub.Endpoint = gone.URL + "/x"
	if err := w.SendTo(context.Background(), sub, n); !errors.Is(err, ErrUnregistered) {
		t.Fatalf("410: %v", err)
	}
	sub.Endpoint = redirect.URL + "/x"
	if err := w.SendTo(context.Background(), sub, n); err == nil || hit {
		t.Fatalf("redirect followed (err %v)", err)
	}
	sub.Endpoint = strings.Replace(gone.URL, "127.0.0.1", "localhost", 1) + "/x"
	if err := w.SendTo(context.Background(), sub, n); !errors.Is(err, ErrHostNotAllowed) {
		t.Fatalf("unlisted host: %v", err)
	}
	bad := sub
	bad.Endpoint, bad.Auth = gone.URL+"/x", "c2hvcnQ"
	if err := w.SendTo(context.Background(), bad, n); !errors.Is(err, ErrBadSubscription) {
		t.Fatalf("short auth: %v", err)
	}
	big := Notification{Body: strings.Repeat("x", 5000)}
	sub.Endpoint = gone.URL + "/x"
	if err := w.SendTo(context.Background(), sub, big); err == nil {
		t.Fatal("oversized payload sent")
	}
}

func TestRouterChoosesService(t *testing.T) {
	ua, auth, sub := phone(t)
	delivered := make(chan Notification, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var n Notification
		_ = json.Unmarshal(decrypt(t, ua, auth, body), &n)
		delivered <- n
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	endpoint := srv.URL + "/up/1"
	r := &Router{Web: NewWebPush(ParseHosts("http://127.0.0.1")), Keys: func(_ context.Context, e string) (string, string, error) {
		if e != endpoint {
			return "", "", ErrUnregistered
		}
		return sub.P256DH, sub.Auth, nil
	}}
	if err := r.Send(context.Background(), endpoint, "New message", "Open the app", map[string]string{"kind": "inbox"}); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-delivered:
		if n.Title != "New message" || n.Data["kind"] != "inbox" {
			t.Fatalf("%+v", n)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("not delivered")
	}
	// A Firebase token with no Firebase configured.
	if err := r.Send(context.Background(), "fcm-token-abc", "t", "b", nil); !errors.Is(err, ErrNoSender) {
		t.Fatalf("fcm without firebase: %v", err)
	}
	c := r.Config()
	if c.Firebase || !c.UnifiedPush || c.VAPIDKey != "" {
		t.Fatalf("config %+v", c)
	}
	var none *Router
	if none.Config() != (Config{}) {
		t.Fatal("nil router config")
	}
	if !IsEndpoint("https://x.example/1") || IsEndpoint("dGVzdA:APA91b") {
		t.Fatal("IsEndpoint")
	}
}

func TestWebPushFromEnv(t *testing.T) {
	t.Setenv("NSP_UNIFIEDPUSH_HOSTS", "")
	if w, err := WebPushFromEnv(); w != nil || err != nil {
		t.Fatalf("off: %v %v", w, err)
	}
	t.Setenv("NSP_UNIFIEDPUSH_HOSTS", "ntfy.gov.example")
	t.Setenv("NSP_VAPID_KEY", "not-a-key")
	if _, err := WebPushFromEnv(); err == nil {
		t.Fatal("bad VAPID key accepted")
	}
	priv, _, _ := NewVAPIDKey()
	t.Setenv("NSP_VAPID_KEY", priv)
	t.Setenv("NSP_VAPID_SUBJECT", "")
	t.Setenv("NSP_PUBLIC_URL", "")
	if _, err := WebPushFromEnv(); err == nil {
		t.Fatal("VAPID without a contact accepted")
	}
	t.Setenv("NSP_PUBLIC_URL", "https://nsp.gov.example")
	w, err := WebPushFromEnv()
	if err != nil || w.VAPID == nil || w.VAPIDSubject != "https://nsp.gov.example" {
		t.Fatalf("%v %+v", err, w)
	}
}
