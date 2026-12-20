package payments

import (
	"context"
	"math"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
)

const defaultMaxCASRetries = 32

// Service coordinates account creation, balance reads, and CAS-protected top-ups.
type Service struct {
	store         AccountStore
	maxCASRetries int
}

// NewService creates a Service with the default CAS retry limit.
func NewService(store AccountStore) *Service {
	return NewServiceWithRetries(store, defaultMaxCASRetries)
}

// NewServiceWithRetries creates a Service with an explicit CAS retry limit.
func NewServiceWithRetries(store AccountStore, maxRetries int) *Service {
	if maxRetries <= 0 {
		maxRetries = defaultMaxCASRetries
	}

	return &Service{
		store:         store,
		maxCASRetries: maxRetries,
	}
}

// CreateAccount creates a zero-balance account for userID.
func (s *Service) CreateAccount(ctx context.Context, userID string) (Account, error) {
	return s.store.CreateAccount(ctx, userID)
}

// GetBalance returns the current account state for userID.
func (s *Service) GetBalance(ctx context.Context, userID string) (Account, error) {
	return s.store.GetAccount(ctx, userID)
}

// TopUp adds a positive amount to userID's account using optimistic CAS retries.
func (s *Service) TopUp(ctx context.Context, userID string, amount int64) (Account, error) {
	if err := api.ValidateAmount(amount); err != nil {
		return Account{}, err
	}

	for range s.maxCASRetries {
		acc, err := s.store.GetAccount(ctx, userID)
		if err != nil {
			return Account{}, err
		}

		if amount > math.MaxInt64-acc.Balance {
			return Account{}, ErrBalanceOverflow
		}

		updated, applied, err := s.store.TopUpCAS(ctx, userID, amount, acc.Version)
		if err != nil {
			return Account{}, err
		}
		if applied {
			return updated, nil
		}
	}

	return Account{}, ErrConcurrentUpdate
}
