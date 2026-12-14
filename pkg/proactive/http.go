package proactive

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// MaxRequestBodyBytes caps every proactive HTTP request body at 1 MiB.
const MaxRequestBodyBytes int64 = 1 << 20

const (
	HTTPCodeUnauthorized     = "unauthorized"
	HTTPCodeMethodNotAllowed = "method-not-allowed"
	HTTPCodeNotEnabled       = "not-enabled"
	HTTPCodeInvalidJSON      = "invalid-json"
	HTTPCodeTooLarge         = "request-too-large"
	HTTPCodeInvalidTarget    = "invalid-target"
	HTTPCodeNotFound         = "not-found"
	HTTPCodeAlreadyExists    = "already-exists"
	HTTPCodeLimitReached     = "limit-reached"
	HTTPCodeInternal         = "internal-error"
	HTTPCodeDeliveryFailed   = "delivery-failed"
)

// Authorize is injected by the host (dashboard authentication). A nil
// Authorize denies every request.
type Authorize func(*http.Request) bool

// HTTPHandler serves POST /api/proactive/send. It is only active when
// allowHTTP is true.
type HTTPHandler struct {
	service   *Service
	authorize Authorize
	enabled   atomic.Bool
}

// NewHTTPHandler creates the send endpoint handler.
func NewHTTPHandler(service *Service, authorize Authorize, allowHTTP bool) *HTTPHandler {
	h := &HTTPHandler{service: service, authorize: authorize}
	h.enabled.Store(allowHTTP)
	return h
}

// SetEnabled atomically updates the allow_http gate for later requests.
func (h *HTTPHandler) SetEnabled(enabled bool) {
	if h != nil {
		h.enabled.Store(enabled)
	}
}

type sendRequest struct {
	BotID    string `json:"bot_id"`
	TargetID string `json:"target_id"`
	Text     string `json:"text"`
	Format   string `json:"format"`
}

type sendResponse struct {
	OK        bool   `json:"ok"`
	Outcome   string `json:"outcome,omitempty"`
	MessageID string `json:"message_id"`
}

type errorResponse struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code"`
	Error   string `json:"error,omitempty"`
	Outcome string `json:"outcome,omitempty"`
}

func (h *HTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.enabled.Load() {
		writeError(w, http.StatusNotFound, errorResponse{Code: HTTPCodeNotEnabled, Error: "proactive HTTP API is disabled"})
		return
	}
	if !authorized(h.authorize, r) {
		writeError(w, http.StatusUnauthorized, errorResponse{Code: HTTPCodeUnauthorized, Error: "unauthorized"})
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, http.StatusMethodNotAllowed, errorResponse{Code: HTTPCodeMethodNotAllowed, Error: "method not allowed"})
		return
	}

	var req sendRequest
	if err := decodeJSONBody(w, r, &req); err != nil {
		status := http.StatusBadRequest
		code := HTTPCodeInvalidJSON
		if isBodyTooLarge(err) {
			status = http.StatusRequestEntityTooLarge
			code = HTTPCodeTooLarge
		}
		writeError(w, status, errorResponse{Code: code, Error: err.Error()})
		return
	}

	if h.service == nil {
		writeError(w, http.StatusInternalServerError, errorResponse{Code: HTTPCodeInternal, Error: "service unavailable"})
		return
	}

	receipt, err := h.service.Send(r.Context(), req.BotID, req.TargetID, req.Text, req.Format)
	if err != nil {
		status, code := deliveryHTTPStatus(err)
		writeError(w, status, errorResponse{
			Code:    code,
			Error:   err.Error(),
			Outcome: OutcomeFailed,
		})
		return
	}

	if receipt.Outcome != OutcomeSent {
		writeError(w, http.StatusBadGateway, errorResponse{
			Code:    HTTPCodeDeliveryFailed,
			Error:   "delivery not confirmed: " + receipt.Outcome,
			Outcome: receipt.Outcome,
		})
		return
	}
	writeJSON(w, http.StatusOK, sendResponse{
		OK:        true,
		Outcome:   receipt.Outcome,
		MessageID: receipt.MessageID,
	})
}

// TargetsHTTPHandler serves GET/POST/PUT/DELETE /api/proactive/targets.
// It uses the same injected dashboard authorization as HTTPHandler.
type TargetsHTTPHandler struct {
	registry  *Registry
	authorize Authorize
	enabled   atomic.Bool
}

// NewTargetsHTTPHandler creates the target CRUD handler.
func NewTargetsHTTPHandler(registry *Registry, authorize Authorize, allowHTTP bool) *TargetsHTTPHandler {
	h := &TargetsHTTPHandler{registry: registry, authorize: authorize}
	h.enabled.Store(allowHTTP)
	return h
}

// SetEnabled atomically updates the allow_http gate for later requests.
func (h *TargetsHTTPHandler) SetEnabled(enabled bool) {
	if h != nil {
		h.enabled.Store(enabled)
	}
}

type targetsListResponse struct {
	OK      bool     `json:"ok"`
	Targets []Target `json:"targets"`
}

type targetResponse struct {
	OK     bool   `json:"ok"`
	Target Target `json:"target"`
}

type deleteOKResponse struct {
	OK bool `json:"ok"`
}

type deleteTargetRequest struct {
	BotID    string `json:"bot_id"`
	TargetID string `json:"target_id"`
}

func (h *TargetsHTTPHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.enabled.Load() {
		writeError(w, http.StatusNotFound, errorResponse{Code: HTTPCodeNotEnabled, Error: "proactive HTTP API is disabled"})
		return
	}
	if !authorized(h.authorize, r) {
		writeError(w, http.StatusUnauthorized, errorResponse{Code: HTTPCodeUnauthorized, Error: "unauthorized"})
		return
	}
	if h.registry == nil {
		writeError(w, http.StatusInternalServerError, errorResponse{Code: HTTPCodeInternal, Error: "registry unavailable"})
		return
	}

	switch r.Method {
	case http.MethodGet:
		h.list(w, r)
	case http.MethodPost:
		h.create(w, r)
	case http.MethodPut:
		h.update(w, r)
	case http.MethodDelete:
		h.delete(w, r)
	default:
		w.Header().Set("Allow", "GET, POST, PUT, DELETE")
		writeError(w, http.StatusMethodNotAllowed, errorResponse{Code: HTTPCodeMethodNotAllowed, Error: "method not allowed"})
	}
}

func (h *TargetsHTTPHandler) list(w http.ResponseWriter, r *http.Request) {
	botID := strings.TrimSpace(r.URL.Query().Get("bot_id"))
	targets := h.registry.List()
	if botID != "" {
		targets = h.registry.ListByBot(botID)
	}
	if targets == nil {
		targets = []Target{}
	}
	writeJSON(w, http.StatusOK, targetsListResponse{OK: true, Targets: targets})
}

func (h *TargetsHTTPHandler) create(w http.ResponseWriter, r *http.Request) {
	var target Target
	if err := decodeJSONBody(w, r, &target); err != nil {
		writeDecodeError(w, err)
		return
	}
	// Creation always allocates identity and timestamps on the server.
	target.TargetID = ""
	target.CreatedAt = time.Time{}
	created, err := h.registry.Create(target)
	if err != nil {
		writeRegistryError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, targetResponse{OK: true, Target: created})
}

func (h *TargetsHTTPHandler) update(w http.ResponseWriter, r *http.Request) {
	var target Target
	if err := decodeJSONBody(w, r, &target); err != nil {
		writeDecodeError(w, err)
		return
	}
	updated, err := h.registry.Update(target)
	if err != nil {
		writeRegistryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, targetResponse{OK: true, Target: updated})
}

func (h *TargetsHTTPHandler) delete(w http.ResponseWriter, r *http.Request) {
	botID := strings.TrimSpace(r.URL.Query().Get("bot_id"))
	targetID := strings.TrimSpace(r.URL.Query().Get("target_id"))

	if botID == "" || targetID == "" {
		var req deleteTargetRequest
		if err := decodeJSONBody(w, r, &req); err != nil {
			writeDecodeError(w, err)
			return
		}
		if botID == "" {
			botID = strings.TrimSpace(req.BotID)
		}
		if targetID == "" {
			targetID = strings.TrimSpace(req.TargetID)
		}
	}

	if botID == "" || targetID == "" {
		writeError(w, http.StatusBadRequest, errorResponse{
			Code:  HTTPCodeInvalidTarget,
			Error: "bot_id and target_id are required",
		})
		return
	}
	if err := h.registry.Delete(botID, targetID); err != nil {
		writeRegistryError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, deleteOKResponse{OK: true})
}

func authorized(authorize Authorize, r *http.Request) bool {
	return authorize != nil && authorize(r)
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, MaxRequestBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("body must contain a single JSON object")
	}
	return nil
}

func isBodyTooLarge(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}

func writeDecodeError(w http.ResponseWriter, err error) {
	status := http.StatusBadRequest
	code := HTTPCodeInvalidJSON
	if isBodyTooLarge(err) {
		status = http.StatusRequestEntityTooLarge
		code = HTTPCodeTooLarge
	}
	writeError(w, status, errorResponse{Code: code, Error: err.Error()})
}

func writeRegistryError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := HTTPCodeInternal
	switch {
	case errors.Is(err, ErrInvalidTarget):
		status, code = http.StatusBadRequest, HTTPCodeInvalidTarget
	case errors.Is(err, ErrTargetNotFound):
		status, code = http.StatusNotFound, HTTPCodeNotFound
	case errors.Is(err, ErrTargetExists):
		status, code = http.StatusConflict, HTTPCodeAlreadyExists
	case errors.Is(err, ErrTargetLimit):
		status, code = http.StatusUnprocessableEntity, HTTPCodeLimitReached
	}
	writeError(w, status, errorResponse{Code: code, Error: err.Error()})
}

func deliveryHTTPStatus(err error) (int, string) {
	switch ErrorCode(err) {
	case CodeUnknownBot, CodeUnknownTarget:
		return http.StatusNotFound, ErrorCode(err)
	case CodeNotEnabled:
		return http.StatusNotFound, CodeNotEnabled
	case CodeTargetNotConnected:
		return http.StatusConflict, CodeTargetNotConnected
	case CodeInvalidRequest:
		return http.StatusBadRequest, CodeInvalidRequest
	default:
		return http.StatusBadGateway, CodeDeliveryFailed
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, resp errorResponse) {
	resp.OK = false
	writeJSON(w, status, resp)
}
