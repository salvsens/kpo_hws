package httpserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
	"github.com/salvsens/kpo_hws/hw4/internal/httpserver"
)

func TestNewMuxHealthz(t *testing.T) {
	t.Parallel()

	mux := httpserver.NewMux()
	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()

	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("GET /healthz status = %d, want %d", rec.Code, http.StatusNoContent)
	}
}

func TestWriteErrorAndServiceError(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	httpserver.WriteError(rec, http.StatusBadRequest, api.CodeInvalidRequest, "bad input")

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusBadRequest)
	}

	var got api.ErrorResponse
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode error response: %v", err)
	}
	want := api.ErrorResponse{
		Code:    api.CodeInvalidRequest,
		Message: "bad input",
	}
	if got != want {
		t.Errorf("error response = %+v, want %+v", got, want)
	}

	svcRec := httptest.NewRecorder()
	httpserver.WriteServiceError(svcRec, http.StatusServiceUnavailable, api.CodeServiceUnavailable, "down", "payments")

	var gotSvc api.ErrorResponse
	if err := json.NewDecoder(svcRec.Body).Decode(&gotSvc); err != nil {
		t.Fatalf("decode service error response: %v", err)
	}
	wantSvc := api.ErrorResponse{
		Code:    api.CodeServiceUnavailable,
		Message: "down",
		Service: "payments",
	}
	if gotSvc != wantSvc {
		t.Errorf("service error response = %+v, want %+v", gotSvc, wantSvc)
	}
}

func TestDecodeJSON(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		body       string
		wantAmount int64
		wantErr    error
	}{
		{
			name:       "valid json",
			body:       `{"amount": 250}`,
			wantAmount: 250,
			wantErr:    nil,
		},
		{
			name:    "unknown field rejected",
			body:    `{"amount": 250, "extra": true}`,
			wantErr: httpserver.ErrInvalidJSON,
		},
		{
			name:    "trailing json rejected",
			body:    `{"amount": 250}{"amount": 100}`,
			wantErr: httpserver.ErrInvalidJSON,
		},
		{
			name:    "empty body rejected",
			body:    "",
			wantErr: httpserver.ErrInvalidJSON,
		},
		{
			name:    "malformed json rejected",
			body:    `{"amount":`,
			wantErr: httpserver.ErrInvalidJSON,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/accounts/top-up", strings.NewReader(tc.body))
			var dst api.TopUpRequest

			err := httpserver.DecodeJSON(rec, req, &dst)

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("DecodeJSON(%q) error = %v, want %v", tc.body, err, tc.wantErr)
			}
			if tc.wantErr == nil && dst.Amount != tc.wantAmount {
				t.Errorf("DecodeJSON(%q) amount = %d, want %d", tc.body, dst.Amount, tc.wantAmount)
			}
		})
	}
}

func TestRunGracefulShutdown(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	err := httpserver.Run(ctx, "127.0.0.1:0", httpserver.NewMux())
	if err != nil {
		t.Fatalf("Run() error = %v, want nil", err)
	}
}
