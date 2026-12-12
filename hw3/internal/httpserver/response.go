package httpserver

import (
	"encoding/json"
	"log/slog"
	"net/http"
)

// WriteJSON sends value with the given HTTP status.
func WriteJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(value); err != nil {
		slog.Error("send JSON response", "error", err)
	}
}
