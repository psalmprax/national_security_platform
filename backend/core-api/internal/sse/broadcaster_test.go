package sse

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"national_security_platform/backend/core-api/internal/middleware"
)

func receive(t *testing.T, c *client) map[string]interface{} {
	t.Helper()
	select {
	case msg := <-c.ch:
		var out map[string]interface{}
		if err := json.Unmarshal([]byte(msg), &out); err != nil {
			t.Fatalf("invalid JSON on stream: %v", err)
		}
		return out
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for event")
		return nil
	}
}

func newTestClient(rank int32) *client {
	c := &client{ch: make(chan string, 1)}
	c.clearance.Store(rank)
	return c
}

func TestBroadcastAlertRedactsBelowClassification(t *testing.T) {
	Init()

	low := newTestClient(2)  // RESTRICTED
	high := newTestClient(4) // SECRET
	Stream.newClients <- low
	Stream.newClients <- high

	BroadcastAlert([]byte(`{
		"id": "a1",
		"user_id": "11111111-1111-1111-1111-111111111111",
		"content_text": "sensitive",
		"content_media_url": "alerts/a1/x.jpg",
		"risk_keywords": ["PERSON:Musa Bello"],
		"classification_level": "SECRET",
		"alert_type": "KIDNAPPING"
	}`))

	gotLow := receive(t, low)
	if gotLow["content_text"] != redactedText {
		t.Errorf("low-clearance content_text = %v, want redacted", gotLow["content_text"])
	}
	if gotLow["user_id"] != nilUUID {
		t.Errorf("low-clearance user_id = %v, want nil UUID", gotLow["user_id"])
	}
	if _, ok := gotLow["content_media_url"]; ok {
		t.Errorf("low-clearance event still carries content_media_url")
	}
	if _, ok := gotLow["risk_keywords"]; ok {
		t.Errorf("low-clearance event still carries risk_keywords (extracted names)")
	}
	if gotLow["alert_type"] != "KIDNAPPING" {
		t.Errorf("non-sensitive fields should be kept, got alert_type=%v", gotLow["alert_type"])
	}

	gotHigh := receive(t, high)
	if gotHigh["content_text"] != "sensitive" {
		t.Errorf("cleared content_text = %v, want original", gotHigh["content_text"])
	}
	if gotHigh["user_id"] != "11111111-1111-1111-1111-111111111111" {
		t.Errorf("cleared user_id = %v, want original", gotHigh["user_id"])
	}
}

func TestBroadcastAlertDropsNonJSON(t *testing.T) {
	Init()
	c := newTestClient(5)
	Stream.newClients <- c

	BroadcastAlert([]byte("not json"))

	select {
	case msg := <-c.ch:
		t.Fatalf("expected no event for invalid payload, got %q", msg)
	case <-time.After(200 * time.Millisecond):
	}
}

// The stream opens at once, outlives the server's write timeout and sends
// keep-alive comments while quiet.
func TestStreamOutlivesWriteTimeout(t *testing.T) {
	Init()
	KeepAlive = 100 * time.Millisecond
	defer func() { KeepAlive = 20 * time.Second }()
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), middleware.UserClearanceKey, "SECRET")
		Stream.HandleEvents(w, r.WithContext(ctx))
	}))
	srv.Config.WriteTimeout = 300 * time.Millisecond
	srv.Start()
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL, nil)
	start := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || time.Since(start) > time.Second {
		t.Fatalf("stream opened with %d after %v", resp.StatusCode, time.Since(start))
	}
	lines := make(chan string, 100)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	time.Sleep(700 * time.Millisecond) // past the write timeout
	BroadcastAlert([]byte(`{"id":"late-1","classification_level":"RESTRICTED"}`))
	var keepAlives int
	for {
		select {
		case l, open := <-lines:
			if !open {
				t.Fatalf("stream closed before the event (%d keep-alives)", keepAlives)
			}
			if strings.HasPrefix(l, ": keep-alive") {
				keepAlives++
			}
			if strings.Contains(l, "late-1") {
				if keepAlives == 0 {
					t.Error("no keep-alive comments while quiet")
				}
				return
			}
		case <-ctx.Done():
			t.Fatal("event after the write timeout never arrived")
		}
	}
}
