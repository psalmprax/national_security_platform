package service

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// TwilioSMSService sends SMS through Twilio, which reaches most countries;
// Africa's Talking covers a set of African countries only.
type TwilioSMSService struct {
	AccountSID          string
	AuthToken           string
	From                string // sender number or ID; or use MessagingServiceSID
	MessagingServiceSID string
	BaseURL             string
	Client              *http.Client
}

func NewTwilioService(sid, token, from, messagingServiceSID string) *TwilioSMSService {
	return &TwilioSMSService{
		AccountSID: sid, AuthToken: token, From: from, MessagingServiceSID: messagingServiceSID,
		BaseURL: "https://api.twilio.com",
		Client:  &http.Client{Timeout: 15 * time.Second},
	}
}

func (s *TwilioSMSService) SendSMS(ctx context.Context, phone, message string) error {
	form := url.Values{}
	form.Set("To", phone)
	form.Set("Body", message)
	if s.MessagingServiceSID != "" {
		form.Set("MessagingServiceSid", s.MessagingServiceSID)
	} else {
		form.Set("From", s.From)
	}
	endpoint := fmt.Sprintf("%s/2010-04-01/Accounts/%s/Messages.json", strings.TrimRight(s.BaseURL, "/"), url.PathEscape(s.AccountSID))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}
	req.SetBasicAuth(s.AccountSID, s.AuthToken)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := s.Client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("twilio returned %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	log.Printf("📡 [Twilio] SMS sent")
	return nil
}

func (s *TwilioSMSService) SendOTP(ctx context.Context, phone, code string) error {
	return s.SendSMS(ctx, phone, fmt.Sprintf("National Security Platform: Your verification code is %s. DO NOT SHARE.", code))
}

// SMSFromEnv picks the SMS provider from SMS_PROVIDER: "africastalking"
// (AT_USERNAME, AT_API_KEY), "twilio" (TWILIO_ACCOUNT_SID,
// TWILIO_AUTH_TOKEN and TWILIO_FROM or TWILIO_MESSAGING_SERVICE_SID), or
// none: messages are only logged. It also says which it chose.
func SMSFromEnv() (SMSService, string) {
	switch strings.ToLower(os.Getenv("SMS_PROVIDER")) {
	case "africastalking":
		user, key := os.Getenv("AT_USERNAME"), os.Getenv("AT_API_KEY")
		if user != "" && key != "" {
			return NewAfricasTalkingService(user, key), "Africa's Talking"
		}
		return NewMockSMSService(), "none (Africa's Talking credentials missing)"
	case "twilio":
		sid, token := os.Getenv("TWILIO_ACCOUNT_SID"), os.Getenv("TWILIO_AUTH_TOKEN")
		from, msid := os.Getenv("TWILIO_FROM"), os.Getenv("TWILIO_MESSAGING_SERVICE_SID")
		if sid != "" && token != "" && (from != "" || msid != "") {
			return NewTwilioService(sid, token, from, msid), "Twilio"
		}
		return NewMockSMSService(), "none (Twilio credentials missing)"
	}
	return NewMockSMSService(), "none (SMS_PROVIDER not set)"
}
