// Package main starts API Gateway.
package main

import (
	"cmp"
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/salvsens/kpo_hws/hw4/internal/gateway"
	"github.com/salvsens/kpo_hws/hw4/internal/httpserver"
)

const (
	defaultHTTPAddr    = "127.0.0.1:8080"
	defaultPaymentsURL = "http://127.0.0.1:8081"
	defaultOrdersURL   = "http://127.0.0.1:8082"
	defaultOpenAPIPath = "docs/openapi.yaml"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	paymentsURL := cmp.Or(os.Getenv("PAYMENTS_URL"), defaultPaymentsURL)
	ordersURL := cmp.Or(os.Getenv("ORDERS_URL"), defaultOrdersURL)
	openAPIPath := cmp.Or(os.Getenv("OPENAPI_PATH"), defaultOpenAPIPath)

	spec, err := readOpenAPISpec(openAPIPath)
	if err != nil {
		return err
	}

	gw, err := gateway.New(paymentsURL, ordersURL, spec, 0, nil)
	if err != nil {
		return err
	}

	mux := httpserver.NewMux()
	gw.RegisterRoutes(mux)

	return httpserver.Run(ctx, defaultHTTPAddr, mux)
}

func readOpenAPISpec(path string) ([]byte, error) {
	cleanPath := filepath.Clean(path)
	root, err := os.OpenRoot(filepath.Dir(cleanPath))
	if err != nil {
		return nil, fmt.Errorf("open openapi directory: %w", err)
	}
	defer func() {
		_ = root.Close()
	}()

	data, err := root.ReadFile(filepath.Base(cleanPath))
	if err != nil {
		return nil, fmt.Errorf("read openapi file: %w", err)
	}

	return data, nil
}
