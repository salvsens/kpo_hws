package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
	"github.com/salvsens/kpo_hws/hw4/internal/events"
)

type inboxRecord struct {
	messageID string
	orderID   string
	userID    string
	amount    int64
}

type outboxRecord struct {
	id      string
	payload []byte
}

// SaveInboxMessage stores a payment task idempotently by order_id.
// It returns true when a new row is inserted and false for duplicate orders.
func (s *PostgresStore) SaveInboxMessage(ctx context.Context, event events.OrderPaymentRequested) (bool, error) {
	const query = `
		INSERT INTO inbox_messages (message_id, order_id, user_id, amount, status)
		VALUES ($1, $2, $3, $4, 'PENDING')
		ON CONFLICT (order_id) DO NOTHING
	`

	tag, err := s.pool.Exec(ctx, query, event.MessageID, event.OrderID, event.UserID, event.Amount)
	if err != nil {
		return false, fmt.Errorf("insert inbox message: %w", err)
	}

	return tag.RowsAffected() > 0, nil
}

// ProcessNextInbox processes one pending inbox task in a single ACID transaction.
// It performs a CAS debit, marks the inbox row PROCESSED, and writes the outbox result.
func (s *PostgresStore) ProcessNextInbox(ctx context.Context) (bool, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return false, fmt.Errorf("begin inbox transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx) // Rollback is a no-op after Commit.
	}()

	msg, found, err := claimPendingInbox(ctx, tx)
	if err != nil || !found {
		return false, err
	}

	status, reason, err := debitAccountCAS(ctx, tx, msg.userID, msg.amount)
	if err != nil {
		return false, err
	}

	if err := recordPaymentOutcome(ctx, tx, msg, status, reason); err != nil {
		return false, err
	}

	if err := tx.Commit(ctx); err != nil {
		return false, fmt.Errorf("commit inbox transaction: %w", err)
	}

	return true, nil
}

// PublishOutboxBatch publishes up to limit unsent outbox rows and marks delivered rows as sent.
func (s *PostgresStore) PublishOutboxBatch(
	ctx context.Context,
	limit int,
	publish func(ctx context.Context, msgID string, payload []byte) error,
) (int, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin outbox transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx) // Rollback is a no-op after Commit.
	}()

	records, err := loadUnsentOutbox(ctx, tx, limit)
	if err != nil || len(records) == 0 {
		return 0, err
	}

	published, pubErr := publishAndMarkOutbox(ctx, tx, records, publish)
	if published > 0 {
		if err := tx.Commit(ctx); err != nil {
			return 0, fmt.Errorf("commit outbox batch: %w", err)
		}
	}

	return published, pubErr
}

func claimPendingInbox(ctx context.Context, tx pgx.Tx) (inboxRecord, bool, error) {
	const query = `
		SELECT message_id, order_id, user_id, amount
		FROM inbox_messages
		WHERE status = 'PENDING'
		ORDER BY received_at
		LIMIT 1
		FOR UPDATE SKIP LOCKED
	`

	var msg inboxRecord
	err := tx.QueryRow(ctx, query).Scan(&msg.messageID, &msg.orderID, &msg.userID, &msg.amount)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return inboxRecord{}, false, nil
		}
		return inboxRecord{}, false, fmt.Errorf("claim pending inbox message: %w", err)
	}

	return msg, true, nil
}

func debitAccountCAS(
	ctx context.Context,
	tx pgx.Tx,
	userID string,
	amount int64,
) (events.PaymentResultStatus, string, error) {
	const selectQuery = `SELECT balance, version FROM accounts WHERE user_id = $1`
	const updateQuery = `
		UPDATE accounts
		SET balance = balance - $1, version = version + 1, updated_at = NOW()
		WHERE user_id = $2 AND version = $3 AND balance >= $1
	`

	for range defaultMaxCASRetries {
		var balance, version int64
		err := tx.QueryRow(ctx, selectQuery, userID).Scan(&balance, &version)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return events.PaymentStatusFailed, events.ReasonAccountNotFound, nil
			}
			return "", "", fmt.Errorf("load account for debit: %w", err)
		}

		if balance < amount {
			return events.PaymentStatusFailed, events.ReasonInsufficientFunds, nil
		}

		tag, err := tx.Exec(ctx, updateQuery, amount, userID, version)
		if err != nil {
			return "", "", fmt.Errorf("debit account with CAS: %w", err)
		}
		if tag.RowsAffected() == 1 {
			return events.PaymentStatusSucceeded, "", nil
		}
	}

	return "", "", ErrConcurrentUpdate
}

func recordPaymentOutcome(
	ctx context.Context,
	tx pgx.Tx,
	msg inboxRecord,
	status events.PaymentResultStatus,
	reason string,
) error {
	const markInboxQuery = `
		UPDATE inbox_messages
		SET status = 'PROCESSED', processed_at = NOW()
		WHERE message_id = $1
	`
	const insertOutboxQuery = `
		INSERT INTO outbox_messages (id, order_id, event_type, payload)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (order_id) DO NOTHING
	`

	if _, err := tx.Exec(ctx, markInboxQuery, msg.messageID); err != nil {
		return fmt.Errorf("mark inbox processed: %w", err)
	}

	resultEvent := events.PaymentOrderResult{
		MessageID:  api.NewUUID(),
		OrderID:    msg.orderID,
		UserID:     msg.userID,
		Status:     status,
		Reason:     reason,
		OccurredAt: time.Now().UTC(),
	}
	payload, err := json.Marshal(resultEvent)
	if err != nil {
		return fmt.Errorf("marshal payment result: %w", err)
	}

	eventType := events.TypePaymentFailed
	if status == events.PaymentStatusSucceeded {
		eventType = events.TypePaymentSucceeded
	}

	if _, err := tx.Exec(ctx, insertOutboxQuery, resultEvent.MessageID, msg.orderID, eventType, payload); err != nil {
		return fmt.Errorf("insert payment outbox message: %w", err)
	}

	return nil
}

func loadUnsentOutbox(ctx context.Context, tx pgx.Tx, limit int) ([]outboxRecord, error) {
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
		return nil, fmt.Errorf("select unsent outbox messages: %w", err)
	}
	defer rows.Close()

	var records []outboxRecord
	for rows.Next() {
		var rec outboxRecord
		if err := rows.Scan(&rec.id, &rec.payload); err != nil {
			return nil, fmt.Errorf("scan outbox message: %w", err)
		}
		records = append(records, rec)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate outbox messages: %w", err)
	}

	return records, nil
}

func publishAndMarkOutbox(
	ctx context.Context,
	tx pgx.Tx,
	records []outboxRecord,
	publish func(ctx context.Context, msgID string, payload []byte) error,
) (int, error) {
	const markQuery = `UPDATE outbox_messages SET sent_at = NOW() WHERE id = $1`

	published := 0
	for _, rec := range records {
		if err := publish(ctx, rec.id, rec.payload); err != nil {
			return published, err
		}
		if _, err := tx.Exec(ctx, markQuery, rec.id); err != nil {
			return published, fmt.Errorf("mark outbox message sent: %w", err)
		}
		published++
	}

	return published, nil
}
