package orders

import (
	"context"
	"errors"
	"time"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
)

// ErrOrderNotFound indicates that the order does not exist for the requested user.
var ErrOrderNotFound = errors.New("order not found")

// Order represents a customer order stored by Orders Service.
type Order struct {
	ID          string
	UserID      string
	Amount      int64
	Description string
	Status      api.OrderStatus
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// Store persists orders together with transactional outbox tasks.
type Store interface {
	CreateOrderWithOutbox(ctx context.Context, userID string, amount int64, description string) (Order, error)
	ListOrders(ctx context.Context, userID string) ([]Order, error)
	GetOrder(ctx context.Context, userID string, orderID string) (Order, error)
}

// StatusUpdater applies payment outcomes to NEW orders idempotently.
type StatusUpdater interface {
	ApplyPaymentResult(ctx context.Context, orderID string, targetStatus api.OrderStatus) (bool, error)
}

// OutboxStore reads and marks unsent order payment request messages.
type OutboxStore interface {
	PublishOutboxBatch(
		ctx context.Context,
		limit int,
		publish func(ctx context.Context, msgID string, payload []byte) error,
	) (int, error)
}

// Publisher sends serialized outbox messages to the message broker.
type Publisher interface {
	Publish(ctx context.Context, subject string, msgID string, payload []byte) error
}
