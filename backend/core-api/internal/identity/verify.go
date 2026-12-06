package identity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// Request is what a verifier is asked: does this number belong to this
// person in the authority's register?
type Request struct {
	Country     string `json:"country"`
	Scheme      string `json:"scheme"`
	IDNumber    string `json:"id_number"`
	FullName    string `json:"full_name,omitempty"`
	PhoneNumber string `json:"phone_number,omitempty"`
}

// Result is the verifier's answer. Reference is the verifier's own record of
// the check, kept in the audit trail.
type Result struct {
	Matched   bool   `json:"match"`
	Reference string `json:"reference"`
}

// Verifier checks numbers against an authority's register.
type Verifier interface {
	Name() string
	Verify(ctx context.Context, req Request) (Result, error)
}

// ErrNoVerifier means no verification service is configured: a number can be
// checked for format, but not confirmed as belonging to anyone.
var ErrNoVerifier = errors.New("no identity verification service is configured")

// VerifierFromEnv is the verifier this deployment uses:
//
//   - NSP_ID_VERIFY_URL: an HTTPS service that speaks to the authority's
//     register (the authority's own API, or a licensed verification partner
//     in between). See HTTPVerifier for the contract.
//   - otherwise, outside production (ENV != production), a simulator, so
//     development and tests run without a register. It is never used in
//     production, where nobody is verified until a service is configured.
func VerifierFromEnv(s *Scheme) (Verifier, error) {
	if s == nil {
		return nil, ErrNoVerifier
	}
	if u := strings.TrimSpace(os.Getenv("NSP_ID_VERIFY_URL")); u != "" {
		name := os.Getenv("NSP_ID_VERIFY_NAME")
		if name == "" {
			name = s.Authority
		}
		return &HTTPVerifier{URL: u, Token: os.Getenv("NSP_ID_VERIFY_TOKEN"), Label: name,
			Client: &http.Client{Timeout: 20 * time.Second}}, nil
	}
	if strings.EqualFold(os.Getenv("ENV"), "production") {
		return nil, ErrNoVerifier
	}
	return Simulator{}, nil
}

// HTTPVerifier asks a verification service over HTTPS.
//
// Contract: POST to URL with a JSON Request and "Authorization: Bearer
// <token>"; the service answers 200 with {"match": true|false,
// "reference": "..."}. "match" is true only when the register holds the
// number and its record agrees with the name (and, where the register keeps
// one, the phone number) given. Any other status is an error, and nobody is
// marked verified.
type HTTPVerifier struct {
	URL, Token, Label string
	Client            *http.Client
}

func (v *HTTPVerifier) Name() string { return v.Label }

func (v *HTTPVerifier) Verify(ctx context.Context, req Request) (Result, error) {
	body, _ := json.Marshal(req)
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, v.URL, bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	hr.Header.Set("Content-Type", "application/json")
	if v.Token != "" {
		hr.Header.Set("Authorization", "Bearer "+v.Token)
	}
	resp, err := v.Client.Do(hr)
	if err != nil {
		return Result{}, fmt.Errorf("verification service unreachable: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("verification service answered %d", resp.StatusCode)
	}
	var out Result
	if err := json.Unmarshal(raw, &out); err != nil {
		return Result{}, fmt.Errorf("verification service answer unreadable: %w", err)
	}
	return out, nil
}

// Simulator stands in for a register outside production: a number whose
// last digit is 0 is not found, one ending in 9 makes the register
// unavailable, and any other matches.
type Simulator struct{}

func (Simulator) Name() string { return "simulator (development only)" }

func (Simulator) Verify(ctx context.Context, req Request) (Result, error) {
	last := req.IDNumber[len(req.IDNumber)-1]
	switch last {
	case '0':
		return Result{Matched: false, Reference: "SIM-NOT-FOUND"}, nil
	case '9':
		return Result{}, errors.New("simulated register unavailable")
	}
	return Result{Matched: true, Reference: fmt.Sprintf("SIM-%d", time.Now().UnixNano())}, nil
}
