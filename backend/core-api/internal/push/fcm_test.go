package push

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

func testAccount(t *testing.T, tokenURL string) ([]byte, *rsa.PrivateKey) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	pemKey := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	b, _ := json.Marshal(map[string]string{
		"type": "service_account", "project_id": "nsp-test", "client_email": "push@nsp-test.iam.gserviceaccount.com",
		"private_key": string(pemKey), "token_uri": tokenURL,
	})
	return b, key
}

func TestSendAuthenticatesAndSendsAGenericNotification(t *testing.T) {
	var key *rsa.PrivateKey
	tokenCalls := 0
	var sent map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokenCalls++
			body, _ := io.ReadAll(r.Body)
			form, _ := url.ParseQuery(string(body))
			claims := jwt.MapClaims{}
			if _, err := jwt.ParseWithClaims(form.Get("assertion"), claims, func(*jwt.Token) (any, error) { return &key.PublicKey, nil }); err != nil {
				t.Errorf("assertion: %v", err)
			}
			if claims["iss"] != "push@nsp-test.iam.gserviceaccount.com" || !strings.Contains(claims["scope"].(string), "firebase.messaging") {
				t.Errorf("claims = %v", claims)
			}
			_, _ = w.Write([]byte(`{"access_token":"ya29.test","expires_in":3600}`))
		case "/send":
			if r.Header.Get("Authorization") != "Bearer ya29.test" {
				t.Errorf("auth header %q", r.Header.Get("Authorization"))
			}
			_ = json.NewDecoder(r.Body).Decode(&sent)
			if strings.Contains(r.URL.RawQuery, "gone") {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":{"status":"NOT_FOUND","details":[{"errorCode":"UNREGISTERED"}]}}`))
				return
			}
			_, _ = w.Write([]byte(`{"name":"projects/nsp-test/messages/1"}`))
		}
	}))
	defer srv.Close()

	acct, k := testAccount(t, srv.URL+"/token")
	key = k
	s, err := FromServiceAccount(acct)
	if err != nil {
		t.Fatal(err)
	}
	s.SendURL = srv.URL + "/send"
	if err := s.Send(context.Background(), "device-1", "New message", "Open the app to read it.", map[string]string{"kind": "inbox"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Send(context.Background(), "device-2", "New message", "Open the app to read it.", nil); err != nil {
		t.Fatal(err)
	}
	if tokenCalls != 1 {
		t.Fatalf("token fetched %d times, want once and reused", tokenCalls)
	}
	m := sent["message"].(map[string]any)
	if m["token"] != "device-2" || m["notification"].(map[string]any)["title"] != "New message" || m["android"].(map[string]any)["priority"] != "HIGH" {
		t.Fatalf("sent = %v", sent)
	}
	s.SendURL = srv.URL + "/send?gone=1"
	if err := s.Send(context.Background(), "device-3", "t", "b", nil); !errors.Is(err, ErrUnregistered) {
		t.Fatalf("unregistered token: %v", err)
	}
}

func TestServiceAccountMustBeComplete(t *testing.T) {
	if _, err := FromServiceAccount([]byte(`{"project_id":"x"}`)); err == nil {
		t.Fatal("accepted an incomplete service account")
	}
	if _, err := FromServiceAccount([]byte(`{"project_id":"x","client_email":"a@b","private_key":"not a key"}`)); err == nil {
		t.Fatal("accepted a bad key")
	}
}
