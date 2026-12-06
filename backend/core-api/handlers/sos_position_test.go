package handlers

import (
	"encoding/json"
	"testing"

	"github.com/go-playground/validator/v10"
)

func TestSOSIsAcceptedWithoutAPosition(t *testing.T) {
	v := validator.New()
	for body, want := range map[string]string{
		`{}`: "UNKNOWN",
		`{"location_source":"UNKNOWN","latitude":0,"longitude":0}`:          "UNKNOWN",
		`{"latitude":0.0,"longitude":36.82}`:                                "GPS",
		`{"latitude":5.6,"longitude":-0.19,"location_source":"LAST_KNOWN"}`: "LAST_KNOWN",
	} {
		var req SOSRequest
		if err := json.Unmarshal([]byte(body), &req); err != nil {
			t.Fatal(err)
		}
		if err := v.Struct(req); err != nil {
			t.Errorf("%s refused: %v", body, err)
		}
		if _, _, got := req.position(); got != want {
			t.Errorf("%s: source %s, want %s", body, got, want)
		}
	}
	var bad SOSRequest
	_ = json.Unmarshal([]byte(`{"latitude":120,"longitude":0}`), &bad)
	if v.Struct(bad) == nil {
		t.Fatal("accepted latitude 120")
	}
}
