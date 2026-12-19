package payments

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	pgUniqueViolationCode = "23505"
	connectRetries        = 20
	connectRetryDelay     = 500 * time.Millisecond
)

//go:embed migrations/001_init.sql
var initSchemaSQL string

// PostgresStore implements account, inbox, and outbox persistence in PostgreSQL.
type PostgresStore struct {
	pool *pgxpool.Pool
}

// OpenPostgres connects to PostgreSQL with startup retries and applies the schema migration.
func OpenPostgres(ctx context.Context, databaseURL string) (*PostgresStore, error) {
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("create postgres pool: %w", err)
	}

	if err := waitForDB(ctx, pool); err != nil {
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

// Close releases all connections held by the underlying pool.
func (s *PostgresStore) Close() {
	if s == nil || s.pool == nil {
		return
	}

	s.pool.Close()
}

// Migrate applies the idempotent Payments Service schema migration.
func (s *PostgresStore) Migrate(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, initSchemaSQL); err != nil {
		return fmt.Errorf("apply payments schema: %w", err)
	}

	return nil
}

// CreateAccount inserts a new zero-balance account for userID.
func (s *PostgresStore) CreateAccount(ctx context.Context, userID string) (Account, error) {
	const query = `
		INSERT INTO accounts (user_id)
		VALUES ($1)
		RETURNING user_id, balance, version, created_at, updated_at
	`

	var acc Account
	err := s.pool.QueryRow(ctx, query, userID).Scan(
		&acc.UserID,
		&acc.Balance,
		&acc.Version,
		&acc.CreatedAt,
		&acc.UpdatedAt,
	)
	if err != nil {
		if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == pgUniqueViolationCode {
			return Account{}, ErrAccountExists
		}
		return Account{}, fmt.Errorf("insert account: %w", err)
	}

	return acc, nil
}

// GetAccount loads the current account state for userID.
func (s *PostgresStore) GetAccount(ctx context.Context, userID string) (Account, error) {
	const query = `
		SELECT user_id, balance, version, created_at, updated_at
		FROM accounts
		WHERE user_id = $1
	`

	var acc Account
	err := s.pool.QueryRow(ctx, query, userID).Scan(
		&acc.UserID,
		&acc.Balance,
		&acc.Version,
		&acc.CreatedAt,
		&acc.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Account{}, ErrAccountNotFound
		}
		return Account{}, fmt.Errorf("select account: %w", err)
	}

	return acc, nil
}

// TopUpCAS adds amount to balance only when the stored version matches expectedVersion.
// It returns applied=false when a concurrent write already updated the row.
func (s *PostgresStore) TopUpCAS(ctx context.Context, userID string, amount int64, expectedVersion int64) (Account, bool, error) {
	const query = `
		UPDATE accounts
		SET balance = balance + $1, version = version + 1, updated_at = NOW()
		WHERE user_id = $2 AND version = $3
		RETURNING user_id, balance, version, created_at, updated_at
	`

	var acc Account
	err := s.pool.QueryRow(ctx, query, amount, userID, expectedVersion).Scan(
		&acc.UserID,
		&acc.Balance,
		&acc.Version,
		&acc.CreatedAt,
		&acc.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Account{}, false, nil
		}
		return Account{}, false, fmt.Errorf("update account balance with CAS: %w", err)
	}

	return acc, true, nil
}

func waitForDB(ctx context.Context, pool *pgxpool.Pool) error {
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
			return fmt.Errorf("wait for postgres: %w", ctx.Err())
		case <-timer.C:
		}
	}

	return fmt.Errorf("ping postgres: %w", lastErr)
}
