// Package push sends phone notifications through Firebase Cloud Messaging,
// so officers learn about assignments while the app is closed.
//
// Notifications say only that a message is waiting ("New message"); what it
// is about stays on the platform and is fetched by the app. Nothing about an
// incident passes through Google or Apple.
package push

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// ErrUnregistered means the token no longer belongs to an app install; it
// should be forgotten.
var ErrUnregistered = errors.New("push token no longer registered")

// Sender sends through the FCM HTTP v1 API with a service account.
type Sender struct {
	ProjectID string
	Email     string
	TokenURL  string
	Key       *rsa.PrivateKey
	SendURL   string // default https://fcm.googleapis.com/v1/projects/<id>/messages:send
	HTTP      *http.Client

	mu      sync.Mutex
	access  string
	expires time.Time
}

type serviceAccount struct {
	ProjectID   string `json:"project_id"`
	ClientEmail string `json:"client_email"`
	PrivateKey  string `json:"private_key"`
	TokenURI    string `json:"token_uri"`
}

// FromServiceAccount builds a sender from a Google service account JSON.
func FromServiceAccount(data []byte) (*Sender, error) {
	var sa serviceAccount
	if err := json.Unmarshal(data, &sa); err != nil {
		return nil, fmt.Errorf("service account: %w", err)
	}
	if sa.ProjectID == "" || sa.ClientEmail == "" || sa.PrivateKey == "" {
		return nil, errors.New("service account needs project_id, client_email and private_key")
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM([]byte(sa.PrivateKey))
	if err != nil {
		return nil, fmt.Errorf("service account key: %w", err)
	}
	if sa.TokenURI == "" {
		sa.TokenURI = "https://oauth2.googleapis.com/token"
	}
	return &Sender{ProjectID: sa.ProjectID, Email: sa.ClientEmail, TokenURL: sa.TokenURI, Key: key, HTTP: &http.Client{Timeout: 10 * time.Second}}, nil
}

// FromEnv reads FCM_SERVICE_ACCOUNT_JSON or the file named by
// FCM_SERVICE_ACCOUNT_FILE. It returns nil, nil when neither is set.
func FromEnv() (*Sender, error) {
	data := []byte(os.Getenv("FCM_SERVICE_ACCOUNT_JSON"))
	if len(data) == 0 {
		path := os.Getenv("FCM_SERVICE_ACCOUNT_FILE")
		if path == "" {
			return nil, nil
		}
		var err error
		if data, err = os.ReadFile(path); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, nil
			}
			return nil, err
		}
	}
	return FromServiceAccount(data)
}

func (s *Sender) token(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.access != "" && time.Until(s.expires) > time.Minute {
		return s.access, nil
	}
	now := time.Now()
	assertion, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss":   s.Email,
		"scope": "https://www.googleapis.com/auth/firebase.messaging",
		"aud":   s.TokenURL,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	}).SignedString(s.Key)
	if err != nil {
		return "", err
	}
	form := url.Values{"grant_type": {"urn:ietf:params:oauth:grant-type:jwt-bearer"}, "assertion": {assertion}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, s.TokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&out) != nil || out.AccessToken == "" {
		return "", fmt.Errorf("google token endpoint answered %s", resp.Status)
	}
	s.access, s.expires = out.AccessToken, now.Add(time.Duration(out.ExpiresIn)*time.Second)
	return s.access, nil
}

// Send delivers one notification to one app install.
func (s *Sender) Send(ctx context.Context, deviceToken, title, body string, data map[string]string) error {
	access, err := s.token(ctx)
	if err != nil {
		return err
	}
	msg := map[string]any{"message": map[string]any{
		"token":        deviceToken,
		"notification": map[string]string{"title": title, "body": body},
		"data":         data,
		"android":      map[string]any{"priority": "HIGH"},
		"apns":         map[string]any{"headers": map[string]string{"apns-priority": "10"}},
	}}
	b, _ := json.Marshal(msg)
	endpoint := s.SendURL
	if endpoint == "" {
		endpoint = fmt.Sprintf("https://fcm.googleapis.com/v1/projects/%s/messages:send", s.ProjectID)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+access)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		return nil
	}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<10))
	if resp.StatusCode == http.StatusNotFound || bytes.Contains(raw, []byte("UNREGISTERED")) {
		return ErrUnregistered
	}
	return fmt.Errorf("FCM answered %s: %s", resp.Status, strings.TrimSpace(string(raw)))
}
