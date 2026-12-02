package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"national_security_platform/backend/core-api/internal/db"
	"national_security_platform/backend/core-api/internal/exchange"
)

// Sharing incidents with partner deployments (internal/exchange):
//
//	GET    /api/v1/exchange/identity               this deployment's code and public key (no sign-in)
//	POST   /api/v1/exchange/incidents              a partner shares an incident (signed)
//	POST   /api/v1/exchange/acks                   a partner acknowledges one we shared (signed)
//	GET    /api/v1/exchange/peers                  partners (exchange.share)
//	POST   /api/v1/exchange/peers                  add or update a partner (exchange.manage)
//	DELETE /api/v1/exchange/peers/{code}           stop trusting a partner (exchange.manage)
//	POST   /api/v1/alerts/{id}/share               share an incident (exchange.share)
//	GET    /api/v1/alerts/{id}/shares              what was shared about it, and the answers
//	GET    /api/v1/exchange/received               incidents partners shared
//	POST   /api/v1/exchange/received/{id}/ack      acknowledge or close one; the partner is told

var (
	exchangeSvc  *exchange.Service
	exchangeKick = make(chan struct{}, 1)
)

func startExchange(ctx context.Context) {
	key, err := exchange.LoadKey()
	if err != nil {
		log.Printf("🤝 [Exchange] off: %v", err)
		return
	}
	name := strings.TrimSpace(os.Getenv("NSP_EXCHANGE_NAME"))
	if name == "" {
		name = deploymentCountry.Name
	}
	exchangeSvc = &exchange.Service{Pool: db.Pool, Key: key,
		Self: exchange.Party{Code: tenant(), Country: deploymentCountry.ISO2, Name: name}}
	go exchangeSvc.Run(ctx, exchangeKick)
	log.Printf("🤝 [Exchange] on as %s (%s); public key %s", tenant(), name, exchange.PublicKey(key))
}

func kickExchange() {
	select {
	case exchangeKick <- struct{}{}:
	default:
	}
}

func exchangeError(w http.ResponseWriter, err error, action string) {
	var inv *exchange.InvalidError
	switch {
	case exchangeSvc == nil:
		respondJSON(w, http.StatusServiceUnavailable, Response{Success: false, Message: "Sharing with partners is off on this deployment (NSP_EXCHANGE_KEY)"})
	case errors.As(err, &inv):
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: inv.Msg})
	case errors.Is(err, exchange.ErrUnknownPeer):
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "Unknown partner"})
	case errors.Is(err, exchange.ErrNotFound):
		respondJSON(w, http.StatusNotFound, Response{Success: false, Message: "Not found"})
	case errors.Is(err, exchange.ErrTooSensitive):
		respondJSON(w, http.StatusForbidden, Response{Success: false, Message: err.Error()})
	case errors.Is(err, exchange.ErrBadSignature):
		respondJSON(w, http.StatusUnauthorized, Response{Success: false, Message: "Unknown partner or bad signature"})
	default:
		log.Printf("exchange %s failed: %v", action, err)
		respondJSON(w, http.StatusInternalServerError, Response{Success: false, Message: "Failed to " + action})
	}
}

// GET /api/v1/exchange/identity
func handleExchangeIdentity(w http.ResponseWriter, r *http.Request) {
	if exchangeSvc == nil {
		http.NotFound(w, r)
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{
		"code": exchangeSvc.Self.Code, "country": exchangeSvc.Self.Country, "name": exchangeSvc.Self.Name,
		"public_key": exchange.PublicKey(exchangeSvc.Key), "url": baseURL(r),
	})
}

// POST /api/v1/exchange/incidents and /api/v1/exchange/acks
func handlePartnerMessage(w http.ResponseWriter, r *http.Request) {
	if exchangeSvc == nil {
		http.NotFound(w, r)
		return
	}
	p, body, err := exchangeSvc.Authenticate(r)
	if err != nil {
		exchangeError(w, err, "receive")
		return
	}
	if strings.HasSuffix(r.URL.Path, "/acks") {
		if err := exchangeSvc.ReceiveAck(r.Context(), p, body); err != nil {
			exchangeError(w, err, "receive acknowledgement")
			return
		}
		respondJSON(w, http.StatusAccepted, Response{Success: true})
		return
	}
	rec, created, err := exchangeSvc.Receive(r.Context(), p, body)
	if err != nil {
		exchangeError(w, err, "receive incident")
		return
	}
	if created {
		log.Printf("🤝 [Exchange] %s shared %s %s (ref %s)", p.Code, rec.Priority, rec.Type, rec.Ref)
	}
	respondJSON(w, http.StatusAccepted, map[string]any{"received": rec.ID, "new": created})
}

func handleListPeers(w http.ResponseWriter, r *http.Request) {
	if exchangeSvc == nil {
		exchangeError(w, nil, "")
		return
	}
	peers, err := exchangeSvc.Peers(r.Context())
	if err != nil {
		exchangeError(w, err, "load partners")
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"peers": peers, "self": exchangeSvc.Self, "public_key": exchange.PublicKey(exchangeSvc.Key)})
}

func handleAddPeer(w http.ResponseWriter, r *http.Request) {
	if exchangeSvc == nil {
		exchangeError(w, nil, "")
		return
	}
	var p exchange.Peer
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&p); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	out, err := exchangeSvc.AddPeer(r.Context(), p, callerID(r))
	if err != nil {
		exchangeError(w, err, "add partner")
		return
	}
	respondJSON(w, http.StatusCreated, out)
}

func handleRemovePeer(w http.ResponseWriter, r *http.Request) {
	if exchangeSvc == nil {
		exchangeError(w, nil, "")
		return
	}
	if err := exchangeSvc.RemovePeer(r.Context(), chi.URLParam(r, "code"), callerID(r)); err != nil {
		exchangeError(w, err, "remove partner")
		return
	}
	respondJSON(w, http.StatusOK, Response{Success: true, Message: "Partner removed"})
}

func handleShareIncident(w http.ResponseWriter, r *http.Request) {
	if exchangeSvc == nil {
		exchangeError(w, nil, "")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		exchangeError(w, exchange.ErrNotFound, "share")
		return
	}
	var in exchange.ShareInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&in); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	sh, err := exchangeSvc.ShareIncident(r.Context(), id, in, callerID(r), callerClearance(r))
	if err != nil {
		exchangeError(w, err, "share incident")
		return
	}
	kickExchange()
	respondJSON(w, http.StatusAccepted, sh)
}

func handleIncidentShares(w http.ResponseWriter, r *http.Request) {
	if exchangeSvc == nil {
		exchangeError(w, nil, "")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		exchangeError(w, exchange.ErrNotFound, "load shares")
		return
	}
	list, err := exchangeSvc.Shares(r.Context(), &id)
	if err != nil {
		exchangeError(w, err, "load shares")
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"shares": list})
}

func handleReceivedList(w http.ResponseWriter, r *http.Request) {
	if exchangeSvc == nil {
		exchangeError(w, nil, "")
		return
	}
	list, err := exchangeSvc.ReceivedList(r.Context(), callerClearance(r), r.URL.Query().Get("open") == "1")
	if err != nil {
		exchangeError(w, err, "load partner incidents")
		return
	}
	respondJSON(w, http.StatusOK, map[string]any{"received": list})
}

func handleAckReceived(w http.ResponseWriter, r *http.Request) {
	if exchangeSvc == nil {
		exchangeError(w, nil, "")
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		exchangeError(w, exchange.ErrNotFound, "acknowledge")
		return
	}
	var in struct {
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in); err != nil {
		respondJSON(w, http.StatusBadRequest, Response{Success: false, Message: "Invalid request"})
		return
	}
	rec, err := exchangeSvc.Acknowledge(r.Context(), id, in.Status, in.Note, callerID(r), callerClearance(r))
	if err != nil {
		exchangeError(w, err, "acknowledge")
		return
	}
	kickExchange()
	respondJSON(w, http.StatusOK, rec)
}

func registerExchangeRoutes(public chi.Router) {
	public.Get("/api/v1/exchange/identity", handleExchangeIdentity)
	public.Post("/api/v1/exchange/incidents", handlePartnerMessage)
	public.Post("/api/v1/exchange/acks", handlePartnerMessage)
}

func registerExchangeOperatorRoutes(r chi.Router, perm func(...string) func(http.Handler) http.Handler) {
	r.With(perm("exchange.share", "exchange.manage")).Get("/api/v1/exchange/peers", handleListPeers)
	r.With(perm("exchange.manage")).Post("/api/v1/exchange/peers", handleAddPeer)
	r.With(perm("exchange.manage")).Delete("/api/v1/exchange/peers/{code}", handleRemovePeer)
	r.With(perm("exchange.share")).Post("/api/v1/alerts/{id}/share", handleShareIncident)
	r.With(perm("exchange.share")).Get("/api/v1/alerts/{id}/shares", handleIncidentShares)
	r.With(perm("exchange.share")).Get("/api/v1/exchange/received", handleReceivedList)
	r.With(perm("exchange.share")).Post("/api/v1/exchange/received/{id}/ack", handleAckReceived)
}
