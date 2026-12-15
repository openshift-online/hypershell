package ciBroker

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
)

// Route is the broker endpoint below the API base path (PLAT-CITR-17).
const Route = "/ci/token"

const (
	maxSubjectTokenBytes = 16 * 1024
	// maxNameBytes bounds provider, audience, and service_account. These
	// values reach the decision log, so an oversized value is refused.
	maxNameBytes = 256
	// maxBodyBytes bounds the read; a body that contains a 16 KiB token
	// and the other fields is far below it.
	maxBodyBytes = 64 * 1024
)

// errorBody is the fixed body of each error code. It names no resource and
// carries no internal reason (PLAT-CITR-17 step 3).
type errorBody struct {
	Kind   string `json:"kind"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

var errorBodies = map[int]errorBody{
	http.StatusServiceUnavailable: {Kind: "Error", Code: "ci_broker_unavailable", Reason: "The CI token broker is not available."},
	http.StatusBadRequest:         {Kind: "Error", Code: "ci_token_request_invalid", Reason: "The request body is not a valid CI token request."},
	http.StatusForbidden:          {Kind: "Error", Code: "ci_token_rejected", Reason: "The CI token was rejected."},
	http.StatusBadGateway:         {Kind: "Error", Code: "ci_exchange_failed", Reason: "The token exchange failed."},
}

var outcomeStatus = map[string]int{
	outcomeAllowed:     http.StatusOK,
	outcomeDenied:      http.StatusForbidden,
	outcomeInvalid:     http.StatusBadRequest,
	outcomeFailed:      http.StatusBadGateway,
	outcomeUnavailable: http.StatusServiceUnavailable,
}

// Handler serves POST /api/hypershell/v1/ci/token. A nil Broker or a disabled configuration
// answers 503 for every request.
type Handler struct {
	Broker *Broker
	Probe  Probe
	// Logger records the underlying error of a failed request. Nil uses
	// slog.Default().
	Logger *slog.Logger
}

// ServeHTTP publishes exactly one decision fact for each request
// (PLAT-CITR-18).
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var result Result
	switch {
	case h.Broker == nil || !h.Broker.Config.Enabled():
		// PLAT-CITR-19: refused before the body is read.
		result = finish(Fact{Path: pathNone}, outcomeUnavailable, reasonBrokerDisabled)
	default:
		req, ok := parseRequest(r.Body)
		if !ok {
			result = finish(Fact{Path: pathNone}, outcomeInvalid, reasonRequestInvalid)
		} else {
			result = h.Broker.Exchange(r.Context(), req)
		}
	}
	if h.Probe != nil {
		h.Probe.Decision(r.Context(), result.Fact)
		// PLAT-PSA-25: a refused client assertion is a second, typed fact.
		// The decision fact above already counts the request once.
		if ap, ok := h.Probe.(AssertionProbe); ok && result.Refusal != nil {
			ap.AssertionRefused(r.Context(), *result.Refusal)
		}
	}
	if result.Err != nil {
		// The decision fact carries only the reason category. Log the cause
		// once so that operators can find it. Broker errors never carry a
		// token (see Result.Err).
		logger := h.Logger
		if logger == nil {
			logger = slog.Default()
		}
		logger.WarnContext(r.Context(), "CI token broker request failed",
			"outcome", result.Fact.Outcome, "path", result.Fact.Path,
			"reason", result.Fact.Reason, "error", result.Err.Error())
	}
	writeResult(w, result, h.audience(result))
}

func (h *Handler) audience(result Result) string {
	switch result.Fact.AudienceKind {
	case kindManagement:
		return AudienceManagement
	case kindTelemetry:
		return AudienceTelemetry
	}
	return result.Fact.GatewayID
}

func writeResult(w http.ResponseWriter, result Result, audience string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	status, ok := outcomeStatus[result.Fact.Outcome]
	if !ok {
		status = http.StatusBadGateway
	}
	w.WriteHeader(status)
	if status == http.StatusOK {
		_ = json.NewEncoder(w).Encode(struct {
			AccessToken string `json:"access_token"`
			TokenType   string `json:"token_type"`
			ExpiresIn   int64  `json:"expires_in"`
			Audience    string `json:"audience"`
		}{result.AccessToken, "Bearer", result.ExpiresIn, audience})
		return
	}
	_ = json.NewEncoder(w).Encode(errorBodies[status])
}

// requestFields are the body fields of PLAT-CITR-17 with their size limits.
// Keys match exactly: encoding/json would match them without case.
var requestFields = map[string]int{
	"provider":        maxNameBytes,
	"subject_token":   maxSubjectTokenBytes,
	"audience":        maxNameBytes,
	"service_account": maxNameBytes,
}

// parseRequest accepts only a JSON object with the fields of PLAT-CITR-17:
// each key exactly as written there and at most once, each value a non-empty
// string within its limit, and nothing after the object.
func parseRequest(body io.Reader) (Request, bool) {
	if body == nil {
		return Request{}, false
	}
	data, err := io.ReadAll(io.LimitReader(body, maxBodyBytes+1))
	if err != nil || len(data) > maxBodyBytes {
		return Request{}, false
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return Request{}, false
	}
	values := make(map[string]string, len(requestFields))
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return Request{}, false
		}
		key, ok := tok.(string)
		if !ok {
			return Request{}, false
		}
		limit, known := requestFields[key]
		if _, dup := values[key]; !known || dup {
			return Request{}, false
		}
		tok, err = dec.Token()
		if err != nil {
			return Request{}, false
		}
		value, ok := tok.(string)
		if !ok || value == "" || len(value) > limit {
			return Request{}, false
		}
		values[key] = value
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return Request{}, false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return Request{}, false
	}
	req := Request{
		Provider:       values["provider"],
		SubjectToken:   values["subject_token"],
		Audience:       values["audience"],
		ServiceAccount: values["service_account"],
	}
	if req.Provider == "" || req.SubjectToken == "" || req.Audience == "" {
		return Request{}, false
	}
	return req, true
}
