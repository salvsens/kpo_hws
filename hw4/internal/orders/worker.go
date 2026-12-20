package orders

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
	"github.com/salvsens/kpo_hws/hw4/internal/events"
)

const (
	// ConsumerDurablePaymentResults names the durable JetStream consumer for payment results.
	ConsumerDurablePaymentResults = "orders-payment-results"

	defaultPollInterval = 50 * time.Millisecond
	defaultOutboxBatch  = 16
)

// HandlePaymentResult decodes a payment outcome event and updates the order status idempotently.
func HandlePaymentResult(ctx context.Context, updater StatusUpdater, payload []byte) error {
	var event events.PaymentOrderResult
	if err := json.Unmarshal(payload, &event); err != nil {
		return fmt.Errorf("decode payment result: %w", err)
	}
	if err := event.Validate(); err != nil {
		return fmt.Errorf("validate payment result: %w", err)
	}

	targetStatus := api.OrderStatusCancelled
	if event.Status == events.PaymentStatusSucceeded {
		targetStatus = api.OrderStatusFinished
	}

	if _, err := updater.ApplyPaymentResult(ctx, event.OrderID, targetStatus); err != nil {
		return fmt.Errorf("apply payment result for order %s: %w", event.OrderID, err)
	}

	return nil
}

// RunOutboxPublisher delivers unsent order payment requests to the broker until ctx is canceled.
func RunOutboxPublisher(ctx context.Context, store OutboxStore, pub Publisher, pollInterval time.Duration) {
	interval := cmp.Or(pollInterval, defaultPollInterval)
	publishFn := func(callCtx context.Context, msgID string, payload []byte) error {
		return pub.Publish(callCtx, events.SubjectOrderPaymentRequested, msgID, payload)
	}

	for ctx.Err() == nil {
		published, err := store.PublishOutboxBatch(ctx, defaultOutboxBatch, publishFn)
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("publish orders outbox", "error", err)
				sleepContext(ctx, interval)
			}
			continue
		}
		if published == 0 {
			sleepContext(ctx, interval)
		}
	}
}

func sleepContext(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
