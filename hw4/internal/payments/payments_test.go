package payments_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
	"github.com/salvsens/kpo_hws/hw4/internal/httpserver"
	"github.com/salvsens/kpo_hws/hw4/internal/payments"
)

type fakeAccountStore struct {
	mu              sync.Mutex
	accounts        map[string]payments.Account
	forcedConflicts int
	topUpAttempts   int
	now             time.Time
}

func newFakeAccountStore() *fakeAccountStore {
	return &fakeAccountStore{
		accounts: make(map[string]payments.Account),
		now:      time.Date(2026, time.December, 19, 15, 0, 0, 0, time.UTC),
	}
}

func (s *fakeAccountStore) CreateAccount(_ context.Context, userID string) (payments.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.accounts[userID]; exists {
		return payments.Account{}, payments.ErrAccountExists
	}

	acc := payments.Account{
		UserID:    userID,
		Balance:   0,
		Version:   1,
		CreatedAt: s.now,
		UpdatedAt: s.now,
	}
	s.accounts[userID] = acc
	return acc, nil
}

func (s *fakeAccountStore) GetAccount(_ context.Context, userID string) (payments.Account, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	acc, ok := s.accounts[userID]
	if !ok {
		return payments.Account{}, payments.ErrAccountNotFound
	}
	return acc, nil
}

func (s *fakeAccountStore) TopUpCAS(_ context.Context, userID string, amount int64, expectedVersion int64) (payments.Account, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.topUpAttempts++
	if s.forcedConflicts > 0 {
		s.forcedConflicts--
		return payments.Account{}, false, nil
	}

	acc, ok := s.accounts[userID]
	if !ok || acc.Version != expectedVersion {
		return payments.Account{}, false, nil
	}

	acc.Balance += amount
	acc.Version++
	acc.UpdatedAt = s.now.Add(time.Duration(acc.Version) * time.Second)
	s.accounts[userID] = acc
	return acc, true, nil
}

func newTestMux(store payments.AccountStore) *http.ServeMux {
	mux := httpserver.NewMux()
	payments.NewHandler(payments.NewService(store)).RegisterRoutes(mux)
	return mux
}

func TestHandlerAccountLifecycle(t *testing.T) {
	t.Parallel()

	store := newFakeAccountStore()
	mux := newTestMux(store)

	cases := []struct {
		name        string
		method      string
		path        string
		userID      string
		body        string
		wantStatus  int
		wantCode    string
		wantBalance int64
	}{
		{
			name:       "missing user id header",
			method:     http.MethodPost,
			path:       "/accounts",
			wantStatus: http.StatusBadRequest,
			wantCode:   api.CodeInvalidRequest,
		},
		{
			name:       "balance before account creation",
			method:     http.MethodGet,
			path:       "/accounts/balance",
			userID:     "u1",
			wantStatus: http.StatusNotFound,
			wantCode:   api.CodeAccountNotFound,
		},
		{
			name:        "create account",
			method:      http.MethodPost,
			path:        "/accounts",
			userID:      "u1",
			wantStatus:  http.StatusCreated,
			wantBalance: 0,
		},
		{
			name:       "duplicate account rejected",
			method:     http.MethodPost,
			path:       "/accounts",
			userID:     "u1",
			wantStatus: http.StatusConflict,
			wantCode:   api.CodeAccountAlreadyExists,
		},
		{
			name:       "top up non positive amount rejected",
			method:     http.MethodPost,
			path:       "/accounts/top-up",
			userID:     "u1",
			body:       `{"amount": 0}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   api.CodeInvalidRequest,
		},
		{
			name:       "top up malformed json rejected",
			method:     http.MethodPost,
			path:       "/accounts/top-up",
			userID:     "u1",
			body:       `{"amount": 100, "extra": 1}`,
			wantStatus: http.StatusBadRequest,
			wantCode:   api.CodeInvalidRequest,
		},
		{
			name:        "top up succeeds",
			method:      http.MethodPost,
			path:        "/accounts/top-up",
			userID:      "u1",
			body:        `{"amount": 750}`,
			wantStatus:  http.StatusOK,
			wantBalance: 750,
		},
		{
			name:        "get updated balance",
			method:      http.MethodGet,
			path:        "/accounts/balance",
			userID:      "u1",
			wantStatus:  http.StatusOK,
			wantBalance: 750,
		},
		{
			name:       "top up missing account",
			method:     http.MethodPost,
			path:       "/accounts/top-up",
			userID:     "u-missing",
			body:       `{"amount": 100}`,
			wantStatus: http.StatusNotFound,
			wantCode:   api.CodeAccountNotFound,
		},
	}

	for _, tc := range cases {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.userID != "" {
			req.Header.Set(api.HeaderUserID, tc.userID)
		}
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != tc.wantStatus {
			t.Fatalf("%s: status = %d, want %d (body=%s)", tc.name, rec.Code, tc.wantStatus, rec.Body.String())
		}

		if tc.wantCode != "" {
			var errResp api.ErrorResponse
			if err := json.NewDecoder(rec.Body).Decode(&errResp); err != nil {
				t.Fatalf("%s: decode error body: %v", tc.name, err)
			}
			if errResp.Code != tc.wantCode {
				t.Errorf("%s: error code = %q, want %q", tc.name, errResp.Code, tc.wantCode)
			}
			continue
		}

		var accResp api.AccountResponse
		if err := json.NewDecoder(rec.Body).Decode(&accResp); err != nil {
			t.Fatalf("%s: decode account body: %v", tc.name, err)
		}
		if accResp.Balance != tc.wantBalance {
			t.Errorf("%s: balance = %d, want %d", tc.name, accResp.Balance, tc.wantBalance)
		}
	}
}

func TestTopUpCASRetryAndExhaustion(t *testing.T) {
	t.Parallel()

	t.Run("retries conflict and succeeds", func(t *testing.T) {
		t.Parallel()

		store := newFakeAccountStore()
		_, err := store.CreateAccount(t.Context(), "u1")
		if err != nil {
			t.Fatalf("CreateAccount: %v", err)
		}
		store.forcedConflicts = 2
		svc := payments.NewServiceWithRetries(store, 5)

		acc, err := svc.TopUp(t.Context(), "u1", 300)
		if err != nil {
			t.Fatalf("TopUp() error = %v, want nil", err)
		}
		if acc.Balance != 300 || acc.Version != 2 {
			t.Errorf("TopUp() = {balance:%d version:%d}, want {balance:300 version:2}", acc.Balance, acc.Version)
		}
		if store.topUpAttempts != 3 {
			t.Errorf("attempts = %d, want 3", store.topUpAttempts)
		}
	})

	t.Run("returns ErrConcurrentUpdate when retries exhausted", func(t *testing.T) {
		t.Parallel()

		store := newFakeAccountStore()
		_, err := store.CreateAccount(t.Context(), "u1")
		if err != nil {
			t.Fatalf("CreateAccount: %v", err)
		}
		store.forcedConflicts = 10
		svc := payments.NewServiceWithRetries(store, 3)

		_, err = svc.TopUp(t.Context(), "u1", 100)

		if !errors.Is(err, payments.ErrConcurrentUpdate) {
			t.Fatalf("TopUp() error = %v, want %v", err, payments.ErrConcurrentUpdate)
		}
	})
}

func TestTopUpConcurrentCAS(t *testing.T) {
	t.Parallel()

	const workers = 20
	const delta = 100

	store := newFakeAccountStore()
	if _, err := store.CreateAccount(t.Context(), "u-race"); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	svc := payments.NewService(store)

	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	for range workers {
		wg.Go(func() {
			_, err := svc.TopUp(t.Context(), "u-race", delta)
			errCh <- err
		})
	}
	wg.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			t.Fatalf("concurrent TopUp() error = %v", err)
		}
	}

	got, err := svc.GetBalance(t.Context(), "u-race")
	if err != nil {
		t.Fatalf("GetBalance() error = %v", err)
	}
	wantBalance := int64(workers * delta)
	wantVersion := int64(1 + workers)
	if got.Balance != wantBalance || got.Version != wantVersion {
		t.Errorf("final account = {balance:%d version:%d}, want {balance:%d version:%d}",
			got.Balance, got.Version, wantBalance, wantVersion)
	}
}
