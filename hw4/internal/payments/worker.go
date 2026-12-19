package payments

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/salvsens/kpo_hws/hw4/internal/events"
)

const (
	// ConsumerDurableInbox names the durable JetStream consumer for payment requests.
	ConsumerDurableInbox = "payments-inbox"

	defaultPollInterval = 50 * time.Millisecond
	defaultOutboxBatch  = 16
)

// Publisher sends serialized outbox messages to the message broker.
type Publisher interface {
	Publish(ctx context.Context, subject string, msgID string, payload []byte) error
}

// InboxStore persists incoming payment requests idempotently by order_id.
type InboxStore interface {
	SaveInboxMessage(ctx context.Context, event events.OrderPaymentRequested) (bool, error)
}

// ProcessorStore executes one pending inbox payment atomically with outbox creation.
type ProcessorStore interface {
	ProcessNextInbox(ctx context.Context) (bool, error)
}

// OutboxStore reads and marks unsent payment result messages.
type OutboxStore interface {
	PublishOutboxBatch(
		ctx context.Context,
		limit int,
		publish func(ctx context.Context, msgID string, payload []byte) error,
	) (int, error)
}

// HandlePaymentRequest validates payload and stores the task in the transactional inbox.
func HandlePaymentRequest(ctx context.Context, store InboxStore, payload []byte) error {
	var event events.OrderPaymentRequested
	if err := json.Unmarshal(payload, &event); err != nil {
		return fmt.Errorf("decode payment request: %w", err)
	}
	if err := event.Validate(); err != nil {
		return fmt.Errorf("validate payment request: %w", err)
	}

	if _, err := store.SaveInboxMessage(ctx, event); err != nil {
		return fmt.Errorf("save inbox message for order %s: %w", event.OrderID, err)
	}

	return nil
}

// RunInboxProcessor drains pending inbox tasks until ctx is canceled.
func RunInboxProcessor(ctx context.Context, store ProcessorStore, pollInterval time.Duration) {
	interval := cmp.Or(pollInterval, defaultPollInterval)

	for ctx.Err() == nil {
		processed, err := store.ProcessNextInbox(ctx)
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("process payments inbox", "error", err)
				sleepContext(ctx, interval)
			}
			continue
		}
		if !processed {
			sleepContext(ctx, interval)
		}
	}
}

// RunOutboxPublisher delivers unsent payment results to the broker until ctx is canceled.
func RunOutboxPublisher(ctx context.Context, store OutboxStore, pub Publisher, pollInterval time.Duration) {
	interval := cmp.Or(pollInterval, defaultPollInterval)
	publishFn := func(callCtx context.Context, msgID string, payload []byte) error {
		return pub.Publish(callCtx, events.SubjectPaymentOrderResult, msgID, payload)
	}

	for ctx.Err() == nil {
		published, err := store.PublishOutboxBatch(ctx, defaultOutboxBatch, publishFn)
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("publish payments outbox", "error", err)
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
