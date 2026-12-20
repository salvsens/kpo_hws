package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
	"github.com/salvsens/kpo_hws/hw4/internal/gateway"
	"github.com/salvsens/kpo_hws/hw4/internal/httpserver"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestGatewayRouting(t *testing.T) {
	t.Parallel()

	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		rec := httptest.NewRecorder()
		var body []byte
		if r.Body != nil {
			body, _ = io.ReadAll(r.Body)
		}

		switch r.URL.Host {
		case "payments.local":
			httpserver.WriteJSON(rec, http.StatusOK, map[string]string{
				"service": "payments",
				"method":  r.Method,
				"path":    r.URL.Path,
				"user_id": r.Header.Get(api.HeaderUserID),
				"body":    string(body),
			})
		case "orders.local":
			httpserver.WriteJSON(rec, http.StatusCreated, map[string]string{
				"service": "orders",
				"method":  r.Method,
				"path":    r.URL.Path,
				"user_id": r.Header.Get(api.HeaderUserID),
				"body":    string(body),
			})
		default:
			rec.WriteHeader(http.StatusNotFound)
		}

		return rec.Result(), nil
	})

	gw, err := gateway.New("http://payments.local", "http://orders.local", nil, time.Second, transport)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}

	mux := httpserver.NewMux()
	gw.RegisterRoutes(mux)

	cases := []struct {
		name        string
		method      string
		path        string
		body        string
		wantService string
		wantStatus  int
	}{
		{
			name:        "route create account to payments",
			method:      http.MethodPost,
			path:        "/accounts",
			wantService: "payments",
			wantStatus:  http.StatusOK,
		},
		{
			name:        "route top-up to payments",
			method:      http.MethodPost,
			path:        "/accounts/top-up",
			body:        `{"amount":100}`,
			wantService: "payments",
			wantStatus:  http.StatusOK,
		},
		{
			name:        "route balance to payments",
			method:      http.MethodGet,
			path:        "/accounts/balance",
			wantService: "payments",
			wantStatus:  http.StatusOK,
		},
		{
			name:        "route create order to orders",
			method:      http.MethodPost,
			path:        "/orders",
			body:        `{"amount":50,"description":"mug"}`,
			wantService: "orders",
			wantStatus:  http.StatusCreated,
		},
		{
			name:        "route list orders to orders",
			method:      http.MethodGet,
			path:        "/orders",
			wantService: "orders",
			wantStatus:  http.StatusCreated,
		},
		{
			name:        "route get order to orders",
			method:      http.MethodGet,
			path:        "/orders/550e8400-e29b-41d4-a716-446655440000",
			wantService: "orders",
			wantStatus:  http.StatusCreated,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
			req.Header.Set(api.HeaderUserID, "student-1")
			rec := httptest.NewRecorder()

			mux.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}

			var got map[string]string
			if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
				t.Fatalf("decode proxied body: %v", err)
			}
			if got["service"] != tc.wantService || got["path"] != tc.path || got["user_id"] != "student-1" || got["body"] != tc.body {
				t.Errorf("proxied payload = %+v, want service=%s path=%s user_id=student-1 body=%q",
					got, tc.wantService, tc.path, tc.body)
			}
		})
	}
}

func TestGatewayDocs(t *testing.T) {
	t.Parallel()

	specBytes, err := os.ReadFile("../../docs/openapi.yaml")
	if err != nil {
		t.Fatalf("read docs/openapi.yaml: %v", err)
	}

	gw, err := gateway.New("http://payments.local", "http://orders.local", specBytes, time.Second, nil)
	if err != nil {
		t.Fatalf("gateway.New: %v", err)
	}

	mux := httpserver.NewMux()
	gw.RegisterRoutes(mux)

	reqSpec := httptest.NewRequest(http.MethodGet, "/openapi.yaml", nil)
	recSpec := httptest.NewRecorder()
	mux.ServeHTTP(recSpec, reqSpec)
	if recSpec.Code != http.StatusOK || !strings.Contains(recSpec.Body.String(), "openapi: 3.0.3") {
		t.Errorf("GET /openapi.yaml = %d, unexpected body", recSpec.Code)
	}

	reqSwagger := httptest.NewRequest(http.MethodGet, "/swagger", nil)
	recSwagger := httptest.NewRecorder()
	mux.ServeHTTP(recSwagger, reqSwagger)
	if recSwagger.Code != http.StatusOK || !strings.Contains(recSwagger.Body.String(), "SwaggerUIBundle") {
		t.Errorf("GET /swagger = %d, unexpected body", recSwagger.Code)
	}
}

func TestGatewayUpstreamErrors(t *testing.T) {
	t.Parallel()

	t.Run("invalid upstream URL rejected", func(t *testing.T) {
		t.Parallel()

		_, err := gateway.New("://bad", "http://127.0.0.1:8082", nil, time.Second, nil)
		if !errors.Is(err, gateway.ErrInvalidUpstreamURL) {
			t.Fatalf("gateway.New() error = %v, want %v", err, gateway.ErrInvalidUpstreamURL)
		}
	})

	t.Run("unavailable upstream returns 503 with service name", func(t *testing.T) {
		t.Parallel()

		failTransport := roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return nil, errors.New("connection refused")
		})
		gw, err := gateway.New("http://payments.local", "http://orders.local", nil, time.Second, failTransport)
		if err != nil {
			t.Fatalf("gateway.New: %v", err)
		}

		mux := httpserver.NewMux()
		gw.RegisterRoutes(mux)

		req := httptest.NewRequest(http.MethodGet, "/accounts/balance", nil)
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}

		var errResp api.ErrorResponse
		if err := json.NewDecoder(rec.Body).Decode(&errResp); err != nil {
			t.Fatalf("decode error body: %v", err)
		}
		if errResp.Code != api.CodeServiceUnavailable || errResp.Service != "payments" {
			t.Errorf("error body = %+v, want code=%s service=payments", errResp, api.CodeServiceUnavailable)
		}
	})

	t.Run("slow upstream returns 504 timeout", func(t *testing.T) {
		t.Parallel()

		timeoutTransport := roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return nil, context.DeadlineExceeded
		})
		gw, err := gateway.New("http://payments.local", "http://orders.local", nil, time.Second, timeoutTransport)
		if err != nil {
			t.Fatalf("gateway.New: %v", err)
		}

		mux := httpserver.NewMux()
		gw.RegisterRoutes(mux)

		req := httptest.NewRequest(http.MethodGet, "/orders", nil)
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusGatewayTimeout {
			t.Fatalf("status = %d, want 504", rec.Code)
		}

		var errResp api.ErrorResponse
		if err := json.NewDecoder(rec.Body).Decode(&errResp); err != nil {
			t.Fatalf("decode error body: %v", err)
		}
		if errResp.Code != api.CodeServiceTimeout || errResp.Service != "orders" {
			t.Errorf("error body = %+v, want code=%s service=orders", errResp, api.CodeServiceTimeout)
		}
	})
}
