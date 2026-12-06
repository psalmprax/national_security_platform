package exchange

// Two deployments sharing an incident, against a real CockroachDB:
//
//	NSP_TEST_DATABASE_URL=postgresql://root@localhost:26257/defaultdb?sslmode=disable
//
// Both sides use the same database here (their partner codes differ); in
// CI's end-to-end run they are separate deployments with separate
// databases.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"national_security_platform/backend/core-api/internal/db"
)

var dbOnce sync.Once
var dbErr error

func requireDB(t *testing.T) {
	url := os.Getenv("NSP_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("NSP_TEST_DATABASE_URL not set")
	}
	dbOnce.Do(func() {
		os.Setenv("DATABASE_URL", url)
		if dbErr = db.RunMigrations(); dbErr == nil {
			dbErr = db.InitDB()
		}
	})
	if dbErr != nil {
		t.Fatal(dbErr)
	}
}

// partnerHandler answers a partner's requests as cmd/server does.
func partnerHandler(s *Service) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, body, err := s.Authenticate(r)
		if err != nil {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case IncidentsPath:
			_, _, err = s.Receive(r.Context(), p, body)
		case AcksPath:
			err = s.ReceiveAck(r.Context(), p, body)
		}
		var inv *InvalidError
		switch {
		case errors.As(err, &inv), errors.Is(err, ErrBadSignature):
			w.WriteHeader(http.StatusBadRequest)
		case err != nil:
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusAccepted)
		}
	})
}

func TestExchangeBetweenTwoDeployments(t *testing.T) {
	requireDB(t)
	ctx := context.Background()
	stamp := fmt.Sprint(time.Now().UnixNano() % 1e6)
	mk := func(code string) (*Service, string) {
		seed, pub, err := NewKey()
		if err != nil {
			t.Fatal(err)
		}
		t.Setenv("NSP_EXCHANGE_KEY", seed)
		key, _ := LoadKey()
		return &Service{Pool: db.Pool, Self: Party{Code: code, Country: "ZZ", Name: code}, Key: key}, pub
	}
	gh, ghPub := mk("gh" + stamp)
	tg, tgPub := mk("tg" + stamp)
	var got []*Received
	tg.Received = func(r *Received) { got = append(got, r) }
	ghSrv := httptest.NewServer(partnerHandler(gh))
	defer ghSrv.Close()
	tgSrv := httptest.NewServer(partnerHandler(tg))
	defer tgSrv.Close()

	// Each adds the other, by hand, with its public key.
	if _, err := gh.AddPeer(ctx, Peer{Code: tg.Self.Code, Country: "TG", Name: "Togo", URL: tgSrv.URL, PublicKey: tgPub}, uuid.Nil); err != nil {
		t.Fatal(err)
	}
	if _, err := tg.AddPeer(ctx, Peer{Code: gh.Self.Code, Country: "GH", Name: "Ghana", URL: ghSrv.URL, PublicKey: ghPub, MaxClassification: "SECRET"}, uuid.Nil); err != nil {
		t.Fatal(err)
	}
	if _, err := gh.AddPeer(ctx, Peer{Code: gh.Self.Code, Country: "GH", URL: ghSrv.URL, PublicKey: ghPub}, uuid.Nil); err == nil {
		t.Fatal("a deployment became its own partner")
	}

	// An incident near the border, and a secret one.
	alert, secret := uuid.New(), uuid.New()
	for _, a := range []struct {
		id    uuid.UUID
		class string
	}{{alert, "CONFIDENTIAL"}, {secret, "SECRET"}} {
		if _, err := db.Pool.Exec(ctx, `INSERT INTO alerts (id, status, priority_class, location, alert_type, location_source, classification_level, content_text)
			VALUES ($1, 'PENDING', 'URGENT', ST_SetSRID(ST_MakePoint(0.6312, 6.9021), 4326), 'ARMED_ROBBERY', 'GPS', $2, 'reporter words that must not leave')`, a.id, a.class); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := gh.ShareIncident(ctx, secret, ShareInput{Peer: tg.Self.Code}, uuid.Nil, "TOP_SECRET"); !errors.Is(err, ErrTooSensitive) {
		t.Fatalf("a SECRET incident went to a partner allowed CONFIDENTIAL: %v", err)
	}
	if _, err := gh.ShareIncident(ctx, alert, ShareInput{Peer: tg.Self.Code}, uuid.Nil, "RESTRICTED"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an operator shared an incident above their clearance: %v", err)
	}
	sh, err := gh.ShareIncident(ctx, alert, ShareInput{Peer: tg.Self.Code, Note: "Armed men crossed towards Kpalimé", Precision: "area"}, uuid.Nil, "SECRET")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := gh.DeliverDue(ctx); err != nil || n < 1 {
		t.Fatalf("delivered %d: %v", n, err)
	}
	if len(got) != 1 || got[0].RemoteID != sh.ID || got[0].Note != "Armed men crossed towards Kpalimé" || got[0].PrecisionM != 1000 ||
		*got[0].Latitude != 6.9 || *got[0].Longitude != 0.63 || got[0].Classification != "CONFIDENTIAL" {
		t.Fatalf("received %+v", got)
	}
	// Delivered again (a retry after a lost answer): kept once.
	if _, created, err := tg.Receive(ctx, mustPeer(t, tg, gh.Self.Code), mustPayload(t, sh.ID)); err != nil || created {
		t.Fatalf("a repeated message was stored again: %v %v", created, err)
	}
	list, _ := tg.ReceivedList(ctx, "SECRET", true)
	if !containsReceived(list, sh.ID) {
		t.Fatal("not listed for a cleared reader")
	}
	list, _ = tg.ReceivedList(ctx, "RESTRICTED", true)
	if containsReceived(list, sh.ID) {
		t.Fatal("listed for a reader without the clearance")
	}

	// Togo acknowledges; Ghana hears it.
	if _, err := tg.Acknowledge(ctx, got[0].ID, "ACKNOWLEDGED", "Patrol sent from Kpalimé", uuid.Nil, "SECRET"); err != nil {
		t.Fatal(err)
	}
	if n, err := tg.DeliverDue(ctx); err != nil || n < 1 {
		t.Fatalf("ack delivered %d: %v", n, err)
	}
	shares, err := gh.Shares(ctx, &alert)
	if err != nil || len(shares) != 1 || shares[0].Status != "SENT" || shares[0].AckStatus != "ACKNOWLEDGED" || shares[0].AckNote != "Patrol sent from Kpalimé" {
		t.Fatalf("shares %+v %v", shares, err)
	}

	// A partner no longer trusted cannot send.
	if err := tg.RemovePeer(ctx, gh.Self.Code, uuid.Nil); err != nil {
		t.Fatal(err)
	}
	sh2, err := gh.ShareIncident(ctx, alert, ShareInput{Peer: tg.Self.Code}, uuid.Nil, "SECRET")
	if err != nil {
		t.Fatal(err)
	}
	gh.DeliverDue(ctx)
	shares, _ = gh.Shares(ctx, &alert)
	for _, s := range shares {
		if s.ID == sh2.ID && (s.Status != "FAILED" || s.LastError == "") {
			t.Fatalf("a refused message should fail for good: %+v", s)
		}
	}
}

func mustPeer(t *testing.T, s *Service, code string) *Peer {
	p, err := s.peer(context.Background(), code)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func mustPayload(t *testing.T, id uuid.UUID) []byte {
	var b []byte
	if err := db.Pool.QueryRow(context.Background(), `SELECT payload FROM exchange_outbox WHERE id = $1`, id).Scan(&b); err != nil {
		t.Fatal(err)
	}
	return b
}

func containsReceived(list []Received, remote uuid.UUID) bool {
	for _, r := range list {
		if r.RemoteID == remote {
			return true
		}
	}
	return false
}
