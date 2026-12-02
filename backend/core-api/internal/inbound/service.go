package inbound

import (
	"context"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// SubmitFunc stores a report and returns its reference. channel is SMS or
// USSD; detail is the reporter's own words, if any.
type SubmitFunc func(ctx context.Context, phone, channel string, s Submission, detail string) (ref string, err error)

// Service answers SMS and USSD gateways.
type Service struct {
	Places *Places
	Menu   Menu
	Submit SubmitFunc
	// Emergency is the country's emergency number, added to replies
	// (NSP_EMERGENCY_NUMBER).
	Emergency string
	Lang      string

	mu      sync.Mutex
	limits  map[string]*rate.Limiter
	swept   time.Time
	limitFn func() *rate.Limiter
}

// allow limits each number to 5 reports, then one every 2 minutes, so a
// stuck phone or a prank cannot flood responders. A call for help is never
// refused.
func (s *Service) allow(phone, typ string) bool {
	if typ == "SOS" {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.limits == nil {
		s.limits = map[string]*rate.Limiter{}
	}
	if time.Since(s.swept) > 10*time.Minute {
		for k, l := range s.limits {
			if l.Tokens() >= 5 {
				delete(s.limits, k)
			}
		}
		s.swept = time.Now()
	}
	l, ok := s.limits[phone]
	if !ok {
		if s.limitFn != nil {
			l = s.limitFn()
		} else {
			l = rate.NewLimiter(rate.Every(2*time.Minute), 5)
		}
		s.limits[phone] = l
	}
	return l.Allow()
}

func (s *Service) lang() string {
	if s.Lang != "" {
		return s.Lang
	}
	return "en"
}

func (s *Service) confirmation(ref string, sub Submission) string {
	lang := s.lang()
	key := "received"
	if sub.Type == "SOS" {
		key = "sos"
	}
	out := fmt.Sprintf(msg(lang, key), ref)
	if name := sub.Place.Name(); name != "" {
		out += fmt.Sprintf(msg(lang, "place"), name)
	} else {
		out += msg(lang, "noplace")
	}
	if s.Emergency != "" {
		out += fmt.Sprintf(msg(lang, "emergency"), s.Emergency)
	}
	return out
}

// SMS handles one text message and returns the reply to send back.
func (s *Service) SMS(ctx context.Context, phone, body string) string {
	lang := s.lang()
	r := ParseSMS(body)
	if strings.TrimSpace(r.Detail) == "" && r.Type == "OTHER" {
		return msg(lang, "empty")
	}
	if !s.allow(phone, r.Type) {
		return msg(lang, "limited")
	}
	sub := Submission{Type: r.Type, Place: s.Places.Match(ctx, r.Detail)}
	ref, err := s.Submit(ctx, phone, "SMS", sub, body)
	if err != nil {
		log.Printf("inbound SMS report from %s failed: %v", maskPhone(phone), err)
		return msg(lang, "error")
	}
	return s.confirmation(ref, sub)
}

// USSD handles one step of a USSD session; the reply starts with CON when
// the session goes on and END when it closes (Africa's Talking's format).
func (s *Service) USSD(ctx context.Context, phone, text string) string {
	m := s.Menu
	m.Places, m.Lang = s.Places, s.lang()
	out := m.Step(ctx, text)
	if out.Submit != nil {
		if !s.allow(phone, out.Submit.Type) {
			return "END " + msg(m.Lang, "limited")
		}
		ref, err := s.Submit(ctx, phone, "USSD", *out.Submit, "")
		if err != nil {
			log.Printf("inbound USSD report from %s failed: %v", maskPhone(phone), err)
			return "END " + msg(m.Lang, "error")
		}
		return "END " + s.confirmation(ref, *out.Submit)
	}
	if out.End {
		return "END " + out.Reply
	}
	return "CON " + out.Reply
}

// maskPhone keeps logs from holding reporters' numbers.
func maskPhone(p string) string {
	if len(p) <= 4 {
		return "****"
	}
	return strings.Repeat("*", len(p)-4) + p[len(p)-4:]
}
