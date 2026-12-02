package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTwilioSendsTheMessage(t *testing.T) {
	var got *http.Request
	var form map[string]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r
		_ = r.ParseForm()
		form = map[string]string{"To": r.PostForm.Get("To"), "From": r.PostForm.Get("From"), "Body": r.PostForm.Get("Body"), "MessagingServiceSid": r.PostForm.Get("MessagingServiceSid")}
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()

	s := NewTwilioService("AC123", "secret", "+15005550006", "")
	s.BaseURL = srv.URL
	if err := s.SendSMS(context.Background(), "+233201234567", "SOS near you"); err != nil {
		t.Fatal(err)
	}
	user, pass, _ := got.BasicAuth()
	if got.URL.Path != "/2010-04-01/Accounts/AC123/Messages.json" || user != "AC123" || pass != "secret" {
		t.Fatalf("request %s as %s", got.URL.Path, user)
	}
	if form["To"] != "+233201234567" || form["From"] != "+15005550006" || form["Body"] != "SOS near you" {
		t.Fatalf("form %v", form)
	}

	s.MessagingServiceSID = "MG9"
	_ = s.SendSMS(context.Background(), "+1", "x")
	if form["MessagingServiceSid"] != "MG9" || form["From"] != "" {
		t.Fatalf("messaging service form %v", form)
	}
}

func TestTwilioReportsRefusals(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"message":"The 'To' number is not valid"}`))
	}))
	defer srv.Close()
	s := NewTwilioService("AC1", "t", "+1", "")
	s.BaseURL = srv.URL
	if err := s.SendSMS(context.Background(), "bad", "x"); err == nil {
		t.Fatal("a refusal was taken as sent")
	}
}

func TestSMSProviderChoice(t *testing.T) {
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"SMS_PROVIDER": ""}, "none (SMS_PROVIDER not set)"},
		{map[string]string{"SMS_PROVIDER": "africastalking", "AT_USERNAME": "u", "AT_API_KEY": "k"}, "Africa's Talking"},
		{map[string]string{"SMS_PROVIDER": "twilio", "TWILIO_ACCOUNT_SID": "AC", "TWILIO_AUTH_TOKEN": "t", "TWILIO_FROM": "+1"}, "Twilio"},
		{map[string]string{"SMS_PROVIDER": "twilio", "TWILIO_ACCOUNT_SID": "AC"}, "none (Twilio credentials missing)"},
	} {
		for _, k := range []string{"SMS_PROVIDER", "AT_USERNAME", "AT_API_KEY", "TWILIO_ACCOUNT_SID", "TWILIO_AUTH_TOKEN", "TWILIO_FROM", "TWILIO_MESSAGING_SERVICE_SID"} {
			t.Setenv(k, c.env[k])
		}
		if _, got := SMSFromEnv(); got != c.want {
			t.Errorf("%v: got %q, want %q", c.env, got, c.want)
		}
	}
}
