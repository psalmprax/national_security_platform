package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"encoding/xml"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/geo"
	igrpc "national_security_platform/backend/core-api/internal/grpc"
	"national_security_platform/backend/core-api/internal/inbound"
	"national_security_platform/backend/core-api/internal/middleware"
	"national_security_platform/backend/core-api/internal/service"
)

// Reports by SMS and USSD come in through the SMS gateway's webhooks:
//
//	POST /api/v1/inbound/sms/africastalking/{token}  incoming SMS (form)
//	POST /api/v1/inbound/ussd/africastalking/{token} USSD session step (form)
//	POST /api/v1/inbound/sms/twilio                  incoming SMS, signed by Twilio
//	POST /api/v1/inbound/sms/generic/{token}         {"from","text"} → {"reply"}, for a
//	                                                 local GSM modem gateway or any other
//
// {token} is NSP_INBOUND_TOKEN, set in the gateway's callback URL; without
// it those routes are off. Twilio's requests are checked with
// TWILIO_AUTH_TOKEN against the URL Twilio called (NSP_PUBLIC_URL + path).

var inboundSvc *inbound.Service

// areaLister reads the deployment country's areas for SMS and USSD.
type areaLister struct{}

func (areaLister) Areas(ctx context.Context, level int) ([]geo.Area, error) {
	return geo.Store{Pool: db.Pool}.Areas(ctx, deploymentCountry.ISO2, level, false, 0)
}

func startInbound(alerts *service.AlertService, sms service.SMSService, intel *igrpc.IntelligenceClient) {
	labels := geo.AdminLabels(deploymentCountry.ISO2)
	inboundSvc = &inbound.Service{
		Places:    &inbound.Places{Source: areaLister{}},
		Menu:      inbound.Menu{Level1: labels.Level1, Level2: labels.Level2},
		Emergency: strings.TrimSpace(os.Getenv("NSP_EMERGENCY_NUMBER")),
		Lang:      inbound.Language(),
		Submit: func(ctx context.Context, phone, channel string, s inbound.Submission, detail string) (string, error) {
			var lat, lon float64
			if s.Place != nil {
				lat, lon = s.Place.Lat, s.Place.Lon
			}
			content := detail
			if content == "" {
				content = s.Type
				if name := s.Place.Name(); name != "" {
					content += " in " + name
				}
			}
			a, err := alerts.SubmitFromPhone(ctx, phone, channel, s.Type, lat, lon, s.Place != nil, content)
			if err != nil {
				return "", err
			}
			if intel != nil {
				go intel.AnalyzeAlert(context.Background(), a.ID.String(), content, inbound.Language())
			}
			notify(func(ctx context.Context) { notifier.NewIncident(ctx, a.ID) })
			return strings.ToUpper(a.ID.String()[:8]), nil
		},
	}
	if os.Getenv("NSP_INBOUND_TOKEN") == "" {
		log.Printf("📨 [Inbound] SMS and USSD reporting off (NSP_INBOUND_TOKEN not set)")
	}
	// Replies to Africa's Talking SMS go out through the outbound SMS API.
	inboundReply = func(phone, text string) {
		go func() {
			if err := sms.SendSMS(context.Background(), phone, text); err != nil {
				log.Printf("inbound reply not sent: %v", err)
			}
		}()
	}
}

var inboundReply = func(phone, text string) {}

// inboundToken checks the token in the gateway's callback URL.
func inboundToken(r *http.Request) bool {
	want := os.Getenv("NSP_INBOUND_TOKEN")
	got := chi.URLParam(r, "token")
	return inboundSvc != nil && want != "" && subtle.ConstantTimeCompare([]byte(want), []byte(got)) == 1
}

func handleATSMS(w http.ResponseWriter, r *http.Request) {
	if !inboundToken(r) {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	from, text := r.PostForm.Get("from"), r.PostForm.Get("text")
	if from == "" {
		http.Error(w, "missing from", http.StatusBadRequest)
		return
	}
	inboundReply(from, inboundSvc.SMS(r.Context(), from, text))
	w.WriteHeader(http.StatusOK)
}

func handleATUSSD(w http.ResponseWriter, r *http.Request) {
	if !inboundToken(r) {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	phone := r.PostForm.Get("phoneNumber")
	if phone == "" {
		http.Error(w, "missing phoneNumber", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte(inboundSvc.USSD(r.Context(), phone, r.PostForm.Get("text"))))
}

func handleGenericSMS(w http.ResponseWriter, r *http.Request) {
	if !inboundToken(r) {
		http.NotFound(w, r)
		return
	}
	var in struct {
		From string `json:"from"`
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil || in.From == "" {
		http.Error(w, "expected {\"from\", \"text\"}", http.StatusBadRequest)
		return
	}
	respondJSON(w, http.StatusOK, map[string]string{"reply": inboundSvc.SMS(r.Context(), in.From, in.Text)})
}

// publicURL is the URL a gateway called: NSP_PUBLIC_URL (as configured in
// the gateway) plus the path and query, or what the request itself says.
func publicURL(r *http.Request) string {
	if base := strings.TrimRight(os.Getenv("NSP_PUBLIC_URL"), "/"); base != "" {
		return base + r.URL.RequestURI()
	}
	scheme := "http"
	if middleware.SecureRequest(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host + r.URL.RequestURI()
}

func handleTwilioSMS(w http.ResponseWriter, r *http.Request) {
	token := os.Getenv("TWILIO_AUTH_TOKEN")
	if inboundSvc == nil || token == "" {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return
	}
	if !inbound.ValidTwilioSignature(token, publicURL(r), r.PostForm, r.Header.Get("X-Twilio-Signature")) {
		http.Error(w, "bad signature", http.StatusForbidden)
		return
	}
	reply := inboundSvc.SMS(r.Context(), r.PostForm.Get("From"), r.PostForm.Get("Body"))
	type message struct {
		XMLName xml.Name `xml:"Response"`
		Message string   `xml:"Message"`
	}
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Write([]byte(xml.Header))
	xml.NewEncoder(w).Encode(message{Message: reply})
}

func registerInboundRoutes(r chi.Router) {
	r.Post("/api/v1/inbound/sms/africastalking/{token}", handleATSMS)
	r.Post("/api/v1/inbound/ussd/africastalking/{token}", handleATUSSD)
	r.Post("/api/v1/inbound/sms/generic/{token}", handleGenericSMS)
	r.Post("/api/v1/inbound/sms/twilio", handleTwilioSMS)
}
