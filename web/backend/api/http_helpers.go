package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const defaultMaxJSONBodyBytes int64 = 1 << 20

// readBodyWithLimit reads the entire request body up to maxBytes using
// http.MaxBytesReader so oversized payloads return *http.MaxBytesError instead
// of being silently truncated.
func readBodyWithLimit(w http.ResponseWriter, r *http.Request, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = defaultMaxJSONBodyBytes
	}
	if r.Body == nil {
		return nil, io.EOF
	}
	defer r.Body.Close()
	return io.ReadAll(http.MaxBytesReader(w, r.Body, maxBytes))
}

// decodeJSONBody decodes a single JSON value from r.Body with a hard size limit
// enforced via http.MaxBytesReader. Callers can check isBodyTooLarge(err) or use
// writeBodyError(w, err) to respond with HTTP 413 for oversized payloads.
func decodeJSONBody[T any](w http.ResponseWriter, r *http.Request, maxBytes int64) (T, error) {
	var zero T
	if maxBytes <= 0 {
		maxBytes = defaultMaxJSONBodyBytes
	}
	if r.Body == nil {
		return zero, io.EOF
	}
	defer r.Body.Close()

	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBytes))
	var v T
	if err := dec.Decode(&v); err != nil {
		return zero, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if isBodyTooLarge(err) {
			return zero, err
		}
		return zero, fmt.Errorf("unexpected trailing JSON value")
	}
	return v, nil
}

// isBodyTooLarge reports whether err indicates the request body exceeded the
// configured http.MaxBytesReader limit.
func isBodyTooLarge(err error) bool {
	var maxErr *http.MaxBytesError
	return errors.As(err, &maxErr)
}

// writeBodyDecodeError writes HTTP 413 for oversized bodies and HTTP 400 for
// malformed JSON / read errors.
func writeBodyDecodeError(w http.ResponseWriter, err error) {
	if isBodyTooLarge(err) {
		http.Error(w, "Request body too large", http.StatusRequestEntityTooLarge)
		return
	}
	http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
}

// writeJSON encodes v as JSON with the given HTTP status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeAPIError writes a JSON error payload with the given HTTP status code.
func writeAPIError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
