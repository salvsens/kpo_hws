package httpserver

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
)

const maxJSONBodyBytes = 1 << 20

// ErrInvalidJSON indicates that the request body is not a single valid JSON object.
var ErrInvalidJSON = errors.New("invalid JSON request body")

// WriteJSON sends value as JSON with the given HTTP status.
func WriteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("send JSON response", "error", err)
	}
}

// WriteError sends a JSON error payload with code and message.
func WriteError(w http.ResponseWriter, status int, code string, message string) {
	WriteJSON(w, status, api.ErrorResponse{
		Code:    code,
		Message: message,
	})
}

// WriteServiceError sends a JSON error payload that includes the failing service name.
func WriteServiceError(w http.ResponseWriter, status int, code string, message string, service string) {
	WriteJSON(w, status, api.ErrorResponse{
		Code:    code,
		Message: message,
		Service: service,
	})
}

// DecodeJSON decodes a single JSON value from r into dst and rejects unknown fields.
func DecodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	body := http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	dec := json.NewDecoder(body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidJSON, err)
	}

	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: trailing data", ErrInvalidJSON)
	}

	return nil
}
