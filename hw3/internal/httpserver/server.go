// Package httpserver starts HTTP servers for VysBuild.
package httpserver

import (
	"cmp"
	"net/http"
	"os"
	"time"
)

// readHeaderTimeout is the maximum time to read HTTP request headers.
const readHeaderTimeout = 5 * time.Second

// NewMux returns a router with a health endpoint.
func NewMux() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

// Run starts an HTTP server. HTTP_ADDR sets the address when it has a value.
func Run(defaultAddr string, handler http.Handler) error {
	server := &http.Server{
		Addr:              cmp.Or(os.Getenv("HTTP_ADDR"), defaultAddr),
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
	}

	return server.ListenAndServe()
}
