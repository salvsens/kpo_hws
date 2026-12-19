// Package main starts Payments Service.
package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/salvsens/kpo_hws/hw4/internal/httpserver"
	"github.com/salvsens/kpo_hws/hw4/internal/payments"
)

const defaultHTTPAddr = "127.0.0.1:8081"

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	dbURL := os.Getenv("DATABASE_URL")
	if dbURL == "" {
		return errors.New("DATABASE_URL is required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	store, err := payments.OpenPostgres(ctx, dbURL)
	if err != nil {
		return err
	}
	defer store.Close()

	svc := payments.NewService(store)
	handler := payments.NewHandler(svc)

	mux := httpserver.NewMux()
	handler.RegisterRoutes(mux)

	return httpserver.Run(ctx, defaultHTTPAddr, mux)
}
