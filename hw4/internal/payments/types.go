package payments

import (
	"context"
	"time"
)

// Account stores the current balance and optimistic-locking version for one user.
type Account struct {
	UserID    string
	Balance   int64
	Version   int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// AccountStore persists user accounts and executes single-step CAS top-up updates.
type AccountStore interface {
	CreateAccount(ctx context.Context, userID string) (Account, error)
	GetAccount(ctx context.Context, userID string) (Account, error)
	TopUpCAS(ctx context.Context, userID string, amount int64, expectedVersion int64) (Account, bool, error)
}
