// Package main starts Payments Service.
package main

import (
	"cmp"
	"context"
	"errors"
	"log"
	"log/slog"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/salvsens/kpo_hws/hw4/internal/events"
	"github.com/salvsens/kpo_hws/hw4/internal/httpserver"
	"github.com/salvsens/kpo_hws/hw4/internal/mq"
	"github.com/salvsens/kpo_hws/hw4/internal/payments"
)

const (
	defaultHTTPAddr     = "127.0.0.1:8081"
	defaultNATSURL      = "nats://127.0.0.1:4222"
	defaultPollInterval = 50 * time.Millisecond
)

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

	broker, err := setupBroker(ctx, cmp.Or(os.Getenv("NATS_URL"), defaultNATSURL))
	if err != nil {
		return err
	}
	defer broker.Close()

	workerCtx, cancelWorkers := context.WithCancel(ctx)
	var wg sync.WaitGroup
	startWorkers(workerCtx, &wg, store, broker)

	mux := httpserver.NewMux()
	payments.NewHandler(payments.NewService(store)).RegisterRoutes(mux)

	httpErr := httpserver.Run(ctx, defaultHTTPAddr, mux)
	cancelWorkers()
	wg.Wait()

	return httpErr
}

func setupBroker(ctx context.Context, natsURL string) (*mq.Client, error) {
	broker, err := mq.Connect(natsURL)
	if err != nil {
		return nil, err
	}

	streams := []mq.StreamConfig{
		{
			Name:     events.StreamOrders,
			Subjects: []string{events.SubjectOrderPaymentRequested},
		},
		{
			Name:     events.StreamPayments,
			Subjects: []string{events.SubjectPaymentOrderResult},
		},
	}
	for _, stream := range streams {
		if err := broker.EnsureStream(ctx, stream); err != nil {
			broker.Close()
			return nil, err
		}
	}

	return broker, nil
}

func startWorkers(ctx context.Context, wg *sync.WaitGroup, store *payments.PostgresStore, broker *mq.Client) {
	wg.Go(func() {
		err := broker.Consume(ctx, mq.ConsumerConfig{
			Stream:        events.StreamOrders,
			Durable:       payments.ConsumerDurableInbox,
			FilterSubject: events.SubjectOrderPaymentRequested,
		}, func(callCtx context.Context, _ string, payload []byte) error {
			return payments.HandlePaymentRequest(callCtx, store, payload)
		})
		if err != nil && ctx.Err() == nil {
			slog.Error("payments inbox consumer stopped", "error", err)
		}
	})

	wg.Go(func() {
		payments.RunInboxProcessor(ctx, store, defaultPollInterval)
	})

	wg.Go(func() {
		payments.RunOutboxPublisher(ctx, store, broker, defaultPollInterval)
	})
}
