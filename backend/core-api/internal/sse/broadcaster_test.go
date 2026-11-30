package sse

import (
	"encoding/json"
	"testing"
	"time"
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
