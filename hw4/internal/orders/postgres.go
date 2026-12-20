package orders

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
	"github.com/salvsens/kpo_hws/hw4/internal/events"
)

const (
	connectRetries    = 20
	connectRetryDelay = 500 * time.Millisecond
)

//go:embed migrations/001_init.sql
var initSchemaSQL string

type outboxItem struct {
	id      string
	payload []byte
}

// PostgresStore implements order and outbox persistence in PostgreSQL.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// OpenPostgres connects to PostgreSQL with startup retries and applies the schema migration.
func OpenPostgres(ctx context.Context, databaseURL string) (*PostgresStore, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("create orders postgres pool: %w", err)
	}

	if err := waitForOrdersDB(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}

	store := &PostgresStore{
		pool: pool,
	}
	if err := store.Migrate(ctx); err != nil {
		pool.Close()
		return nil, err
	}

	return store, nil
}

// Close releases all connections held by the pool.
func (s *PostgresStore) Close() {
	if s == nil || s.pool == nil {
		return
	}

	s.pool.Close()
}

// Migrate applies the idempotent Orders Service schema migration.
func (s *PostgresStore) Migrate(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, initSchemaSQL); err != nil {
		return fmt.Errorf("apply orders schema: %w", err)
	}

	return nil
}

// CreateOrderWithOutbox inserts a NEW order and its payment request outbox row in one transaction.
func (s *PostgresStore) CreateOrderWithOutbox(
	ctx context.Context,
	userID string,
	amount int64,
	description string,
) (Order, error) {
	const insertOrderQuery = `
		INSERT INTO orders (id, user_id, amount, description, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $6)
	`
	const insertOutboxQuery = `
		INSERT INTO outbox_messages (id, aggregate_id, event_type, payload, created_at)
		VALUES ($1, $2, $3, $4, $5)
	`

	now := time.Now().UTC()
	order := Order{
		ID:          api.NewUUID(),
		UserID:      userID,
		Amount:      amount,
		Description: description,
		Status:      api.OrderStatusNew,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	msgID := api.NewUUID()
	payload, err := json.Marshal(events.OrderPaymentRequested{
		MessageID: msgID,
		OrderID:   order.ID,
		UserID:    order.UserID,
		Amount:    order.Amount,
		CreatedAt: now,
	})
	if err != nil {
		return Order{}, fmt.Errorf("marshal order payment request: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Order{}, fmt.Errorf("begin create order transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx) // Rollback is a no-op after Commit.
	}()

	if _, err := tx.Exec(ctx, insertOrderQuery, order.ID, order.UserID, order.Amount, order.Description, string(order.Status), now); err != nil {
		return Order{}, fmt.Errorf("insert order: %w", err)
	}
	if _, err := tx.Exec(ctx, insertOutboxQuery, msgID, order.ID, events.TypeOrderPaymentRequested, payload, now); err != nil {
		return Order{}, fmt.Errorf("insert order outbox message: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Order{}, fmt.Errorf("commit create order transaction: %w", err)
	}

	return order, nil
}

// ListOrders returns all orders of userID sorted from newest to oldest.
func (s *PostgresStore) ListOrders(ctx context.Context, userID string) ([]Order, error) {
	const query = `
		SELECT id, user_id, amount, description, status, created_at, updated_at
		FROM orders
		WHERE user_id = $1
		ORDER BY created_at DESC, id ASC
	`

	rows, err := s.pool.Query(ctx, query, userID)
	if err != nil {
		return nil, fmt.Errorf("list orders: %w", err)
	}
	defer rows.Close()

	var result []Order
	for rows.Next() {
		var item Order
		var status string
		if err := rows.Scan(&item.ID, &item.UserID, &item.Amount, &item.Description, &status, &item.CreatedAt, &item.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan order row: %w", err)
		}
		item.Status = api.OrderStatus(status)
		result = append(result, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate orders: %w", err)
	}

	return result, nil
}

// GetOrder loads one order belonging to userID.
func (s *PostgresStore) GetOrder(ctx context.Context, userID string, orderID string) (Order, error) {
	const query = `
		SELECT id, user_id, amount, description, status, created_at, updated_at
		FROM orders
		WHERE id = $1 AND user_id = $2
	`

	var item Order
	var status string
	err := s.pool.QueryRow(ctx, query, orderID, userID).Scan(
		&item.ID,
		&item.UserID,
		&item.Amount,
		&item.Description,
		&status,
		&item.CreatedAt,
		&item.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Order{}, ErrOrderNotFound
		}
		return Order{}, fmt.Errorf("select order: %w", err)
	}

	item.Status = api.OrderStatus(status)
	return item, nil
}

// ApplyPaymentResult transitions a NEW order to targetStatus idempotently.
func (s *PostgresStore) ApplyPaymentResult(ctx context.Context, orderID string, targetStatus api.OrderStatus) (bool, error) {
	const query = `
		UPDATE orders
		SET status = $1, updated_at = NOW()
		WHERE id = $2 AND status = 'NEW'
	`

	tag, err := s.pool.Exec(ctx, query, string(targetStatus), orderID)
	if err != nil {
		return false, fmt.Errorf("update order status: %w", err)
	}

	return tag.RowsAffected() > 0, nil
}

// PublishOutboxBatch publishes up to limit unsent outbox rows and marks delivered rows as sent.
func (s *PostgresStore) PublishOutboxBatch(
	ctx context.Context,
	limit int,
	publish func(ctx context.Context, msgID string, payload []byte) error,
) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin orders outbox tx: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx) // Rollback is a no-op after Commit.
	}()

	items, err := fetchUnsentOutbox(ctx, tx, limit)
	if err != nil || len(items) == 0 {
		return 0, err
	}

	published, pubErr := deliverOutboxItems(ctx, tx, items, publish)
	if published > 0 {
		if err := tx.Commit(ctx); err != nil {
			return 0, fmt.Errorf("commit orders outbox batch: %w", err)
		}
	}

	return published, pubErr
}

func fetchUnsentOutbox(ctx context.Context, tx pgx.Tx, limit int) ([]outboxItem, error) {
	const query = `
		SELECT id, payload
		FROM outbox_messages
		WHERE sent_at IS NULL
		ORDER BY created_at
		LIMIT $1
		FOR UPDATE SKIP LOCKED
	`

	rows, err := tx.Query(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("query orders outbox: %w", err)
	}
	defer rows.Close()

	var items []outboxItem
	for rows.Next() {
		var item outboxItem
		if err := rows.Scan(&item.id, &item.payload); err != nil {
			return nil, fmt.Errorf("scan orders outbox row: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate orders outbox rows: %w", err)
	}

	return items, nil
}

func deliverOutboxItems(
	ctx context.Context,
	tx pgx.Tx,
	items []outboxItem,
	publish func(ctx context.Context, msgID string, payload []byte) error,
) (int, error) {
	const markQuery = `UPDATE outbox_messages SET sent_at = NOW() WHERE id = $1`

	published := 0
	for _, item := range items {
		if err := publish(ctx, item.id, item.payload); err != nil {
			return published, err
		}
		if _, err := tx.Exec(ctx, markQuery, item.id); err != nil {
			return published, fmt.Errorf("mark orders outbox row sent: %w", err)
		}
		published++
	}

	return published, nil
}

func waitForOrdersDB(ctx context.Context, pool *pgxpool.Pool) error {
	var lastErr error
	for range connectRetries {
		err := pool.Ping(ctx)
		if err == nil {
			return nil
		}
		lastErr = err

		timer := time.NewTimer(connectRetryDelay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("wait for orders postgres: %w", ctx.Err())
		case <-timer.C:
		}
	}

	return fmt.Errorf("ping orders postgres: %w", lastErr)
}
