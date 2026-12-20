package gateway

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"time"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
	"github.com/salvsens/kpo_hws/hw4/internal/httpserver"
)

const (
	defaultUpstreamTimeout = 5 * time.Second
	servicePayments        = "payments"
	serviceOrders          = "orders"
)

//go:embed swagger.html
var swaggerPage []byte

// ErrInvalidUpstreamURL indicates that a backend service URL is malformed.
var ErrInvalidUpstreamURL = errors.New("invalid upstream URL")

// Gateway forwards public HTTP routes to Payments Service and Orders Service.
type Gateway struct {
	paymentsProxy *httputil.ReverseProxy
	ordersProxy   *httputil.ReverseProxy
	openAPISpec   []byte
}

// New creates a Gateway that routes requests to paymentsURL and ordersURL.
// When transport is nil, New uses an HTTP transport with the given timeout.
func New(
	paymentsURL string,
	ordersURL string,
	openAPISpec []byte,
	timeout time.Duration,
	transport http.RoundTripper,
) (*Gateway, error) {
	paymentsTarget, err := parseUpstreamURL(paymentsURL)
	if err != nil {
		return nil, fmt.Errorf("parse payments URL: %w", err)
	}
	ordersTarget, err := parseUpstreamURL(ordersURL)
	if err != nil {
		return nil, fmt.Errorf("parse orders URL: %w", err)
	}

	upstreamTimeout := cmp.Or(timeout, defaultUpstreamTimeout)
	rt := transport
	if rt == nil {
		dialer := &net.Dialer{
			Timeout: upstreamTimeout,
		}
		rt = &http.Transport{
			DialContext:           dialer.DialContext,
			ResponseHeaderTimeout: upstreamTimeout,
		}
	}

	return &Gateway{
		paymentsProxy: newServiceProxy(paymentsTarget, servicePayments, rt),
		ordersProxy:   newServiceProxy(ordersTarget, serviceOrders, rt),
		openAPISpec:   openAPISpec,
	}, nil
}

// RegisterRoutes attaches public proxy routes and OpenAPI documentation endpoints to mux.
func (g *Gateway) RegisterRoutes(mux *http.ServeMux) {
	mux.Handle("POST /accounts", g.paymentsProxy)
	mux.Handle("POST /accounts/top-up", g.paymentsProxy)
	mux.Handle("GET /accounts/balance", g.paymentsProxy)

	mux.Handle("POST /orders", g.ordersProxy)
	mux.Handle("GET /orders", g.ordersProxy)
	mux.Handle("GET /orders/{order_id}", g.ordersProxy)

	mux.HandleFunc("GET /openapi.yaml", g.handleOpenAPI)
	mux.HandleFunc("GET /swagger", handleSwaggerUI)
}

func (g *Gateway) handleOpenAPI(w http.ResponseWriter, _ *http.Request) {
	if len(g.openAPISpec) == 0 {
		httpserver.WriteError(w, http.StatusNotFound, api.CodeInvalidRequest, "OpenAPI specification is not configured.")
		return
	}

	w.Header().Set("Content-Type", "application/yaml; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(g.openAPISpec); err != nil {
		slog.Error("write openapi spec", "error", err)
	}
}

func handleSwaggerUI(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(swaggerPage); err != nil {
		slog.Error("write swagger page", "error", err)
	}
}

func parseUpstreamURL(raw string) (*url.URL, error) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return nil, ErrInvalidUpstreamURL
	}

	return parsed, nil
}

func newServiceProxy(target *url.URL, serviceName string, transport http.RoundTripper) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
		},
		Transport: transport,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			if isTimeoutError(err) {
				httpserver.WriteServiceError(
					w,
					http.StatusGatewayTimeout,
					api.CodeServiceTimeout,
					"Upstream service timed out.",
					serviceName,
				)
				return
			}

			httpserver.WriteServiceError(
				w,
				http.StatusServiceUnavailable,
				api.CodeServiceUnavailable,
				"Upstream service is temporarily unavailable.",
				serviceName,
			)
		},
	}
}

func isTimeoutError(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}

	netErr, ok := errors.AsType[net.Error](err)
	return ok && netErr.Timeout()
}
