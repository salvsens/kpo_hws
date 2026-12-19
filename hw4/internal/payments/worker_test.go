package payments_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
	"github.com/salvsens/kpo_hws/hw4/internal/events"
	"github.com/salvsens/kpo_hws/hw4/internal/payments"
)

type fakeInboxRow struct {
	event     events.OrderPaymentRequested
	processed bool
}

type fakeOutboxRow struct {
	id      string
	orderID string
	payload []byte
	sent    bool
}

type fakeAsyncStore struct {
	*fakeAccountStore
	inboxByOrder  map[string]*fakeInboxRow
	inboxOrder    []string
	outboxByOrder map[string]*fakeOutboxRow
	outboxOrder   []string
}

func newFakeAsyncStore() *fakeAsyncStore {
	return &fakeAsyncStore{
		fakeAccountStore: newFakeAccountStore(),
		inboxByOrder:     make(map[string]*fakeInboxRow),
		outboxByOrder:    make(map[string]*fakeOutboxRow),
	}
}

func (s *fakeAsyncStore) SaveInboxMessage(_ context.Context, event events.OrderPaymentRequested) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.inboxByOrder[event.OrderID]; exists {
		return false, nil
	}

	s.inboxByOrder[event.OrderID] = &fakeInboxRow{
		event: event,
	}
	s.inboxOrder = append(s.inboxOrder, event.OrderID)
	return true, nil
}

func (s *fakeAsyncStore) ProcessNextInbox(_ context.Context) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var target *fakeInboxRow
	for _, orderID := range s.inboxOrder {
		row := s.inboxByOrder[orderID]
		if !row.processed {
			target = row
			break
		}
	}
	if target == nil {
		return false, nil
	}

	status := events.PaymentStatusFailed
	reason := events.ReasonAccountNotFound

	if acc, ok := s.accounts[target.event.UserID]; ok {
		if acc.Balance < target.event.Amount {
			reason = events.ReasonInsufficientFunds
		} else {
			acc.Balance -= target.event.Amount
			acc.Version++
			s.accounts[target.event.UserID] = acc
			status = events.PaymentStatusSucceeded
			reason = ""
		}
	}

	target.processed = true

	result := events.PaymentOrderResult{
		MessageID:  api.NewUUID(),
		OrderID:    target.event.OrderID,
		UserID:     target.event.UserID,
		Status:     status,
		Reason:     reason,
		OccurredAt: s.now,
	}
	payload, err := json.Marshal(result)
	if err != nil {
		return false, err
	}

	if _, exists := s.outboxByOrder[target.event.OrderID]; !exists {
		s.outboxByOrder[target.event.OrderID] = &fakeOutboxRow{
			id:      result.MessageID,
			orderID: target.event.OrderID,
			payload: payload,
		}
		s.outboxOrder = append(s.outboxOrder, target.event.OrderID)
	}

	return true, nil
}

func (s *fakeAsyncStore) PublishOutboxBatch(
	ctx context.Context,
	limit int,
	publish func(ctx context.Context, msgID string, payload []byte) error,
) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	published := 0
	for _, orderID := range s.outboxOrder {
		if published >= limit {
			break
		}
		row := s.outboxByOrder[orderID]
		if row.sent {
			continue
		}
		if err := publish(ctx, row.id, row.payload); err != nil {
			return published, err
		}
		row.sent = true
		published++
	}

	return published, nil
}

type fakePublisher struct {
	mu           sync.Mutex
	failAttempts int
	published    []events.PaymentOrderResult
	subjects     []string
}

func (p *fakePublisher) Publish(_ context.Context, subject string, _ string, payload []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.failAttempts > 0 {
		p.failAttempts--
		return errors.New("broker temporarily unavailable")
	}

	var res events.PaymentOrderResult
	if err := json.Unmarshal(payload, &res); err != nil {
		return err
	}
	p.subjects = append(p.subjects, subject)
	p.published = append(p.published, res)
	return nil
}

func mustMarshalRequest(t *testing.T, orderID string, userID string, amount int64) []byte {
	t.Helper()

	data, err := json.Marshal(events.OrderPaymentRequested{
		MessageID: api.NewUUID(),
		OrderID:   orderID,
		UserID:    userID,
		Amount:    amount,
		CreatedAt: time.Date(2026, time.December, 19, 16, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("marshal payment request: %v", err)
	}
	return data
}

func drainStore(t *testing.T, store *fakeAsyncStore, pub *fakePublisher) {
	t.Helper()

	for {
		processed, err := store.ProcessNextInbox(t.Context())
		if err != nil {
			t.Fatalf("ProcessNextInbox: %v", err)
		}
		if !processed {
			break
		}
	}

	_, err := store.PublishOutboxBatch(t.Context(), 16, func(ctx context.Context, msgID string, payload []byte) error {
		return pub.Publish(ctx, events.SubjectPaymentOrderResult, msgID, payload)
	})
	if err != nil {
		t.Fatalf("PublishOutboxBatch: %v", err)
	}
}

func TestInboxOutboxOutcomes(t *testing.T) {
	t.Parallel()

	store := newFakeAsyncStore()
	pub := &fakePublisher{}
	svc := payments.NewService(store)

	if _, err := svc.CreateAccount(t.Context(), "u1"); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := svc.TopUp(t.Context(), "u1", 1000); err != nil {
		t.Fatalf("TopUp: %v", err)
	}

	orderOK := api.NewUUID()
	orderPoor := api.NewUUID()
	orderNoAcc := api.NewUUID()

	for _, payload := range [][]byte{
		mustMarshalRequest(t, orderOK, "u1", 350),
		mustMarshalRequest(t, orderPoor, "u1", 800),
		mustMarshalRequest(t, orderNoAcc, "u-missing", 100),
	} {
		if err := payments.HandlePaymentRequest(t.Context(), store, payload); err != nil {
			t.Fatalf("HandlePaymentRequest: %v", err)
		}
	}

	if err := payments.HandlePaymentRequest(t.Context(), store, []byte(`{"bad":true}`)); err == nil {
		t.Fatalf("HandlePaymentRequest(invalid) = nil, want error")
	}

	drainStore(t, store, pub)

	acc, err := svc.GetBalance(t.Context(), "u1")
	if err != nil {
		t.Fatalf("GetBalance: %v", err)
	}
	if acc.Balance != 650 {
		t.Errorf("balance = %d, want 650", acc.Balance)
	}

	if len(pub.published) != 3 {
		t.Fatalf("published events = %d, want 3", len(pub.published))
	}

	wantOutcomes := []struct {
		orderID string
		status  events.PaymentResultStatus
		reason  string
	}{
		{
			orderID: orderOK,
			status:  events.PaymentStatusSucceeded,
			reason:  "",
		},
		{
			orderID: orderPoor,
			status:  events.PaymentStatusFailed,
			reason:  events.ReasonInsufficientFunds,
		},
		{
			orderID: orderNoAcc,
			status:  events.PaymentStatusFailed,
			reason:  events.ReasonAccountNotFound,
		},
	}

	for i, want := range wantOutcomes {
		got := pub.published[i]
		if got.OrderID != want.orderID || got.Status != want.status || got.Reason != want.reason {
			t.Errorf("event[%d] = {%s %s %s}, want {%s %s %s}",
				i, got.OrderID, got.Status, got.Reason, want.orderID, want.status, want.reason)
		}
		if pub.subjects[i] != events.SubjectPaymentOrderResult {
			t.Errorf("subject[%d] = %q, want %q", i, pub.subjects[i], events.SubjectPaymentOrderResult)
		}
	}
}

func TestExactlyOnceOnDuplicateOrder(t *testing.T) {
	t.Parallel()

	store := newFakeAsyncStore()
	pub := &fakePublisher{}
	svc := payments.NewService(store)

	if _, err := svc.CreateAccount(t.Context(), "u1"); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := svc.TopUp(t.Context(), "u1", 1000); err != nil {
		t.Fatalf("TopUp: %v", err)
	}

	dupOrderID := api.NewUUID()
	for range 3 {
		payload := mustMarshalRequest(t, dupOrderID, "u1", 400)
		if err := payments.HandlePaymentRequest(t.Context(), store, payload); err != nil {
			t.Fatalf("HandlePaymentRequest duplicate: %v", err)
		}
	}

	drainStore(t, store, pub)

	acc, err := svc.GetBalance(t.Context(), "u1")
	if err != nil {
		t.Fatalf("GetBalance: %v", err)
	}
	if acc.Balance != 600 {
		t.Errorf("balance after 3 duplicate deliveries = %d, want 600", acc.Balance)
	}
	if len(pub.published) != 1 {
		t.Errorf("published events = %d, want 1", len(pub.published))
	}
}

func TestOutboxRetryAfterBrokerFailure(t *testing.T) {
	t.Parallel()

	store := newFakeAsyncStore()
	pub := &fakePublisher{
		failAttempts: 1,
	}

	if err := payments.HandlePaymentRequest(t.Context(), store, mustMarshalRequest(t, api.NewUUID(), "u-missing", 50)); err != nil {
		t.Fatalf("HandlePaymentRequest: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	wg.Go(func() {
		payments.RunInboxProcessor(ctx, store, 5*time.Millisecond)
	})
	wg.Go(func() {
		payments.RunOutboxPublisher(ctx, store, pub, 5*time.Millisecond)
	})

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		pub.mu.Lock()
		count := len(pub.published)
		pub.mu.Unlock()
		if count == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	wg.Wait()

	pub.mu.Lock()
	defer pub.mu.Unlock()
	if len(pub.published) != 1 {
		t.Fatalf("published events after retry = %d, want 1", len(pub.published))
	}
}

func TestConcurrentTopUpAndOrderDebit(t *testing.T) {
	t.Parallel()

	const (
		initialBalance = int64(500)
		topUpCount     = 10
		topUpAmount    = int64(100)
		orderCount     = 10
		orderAmount    = int64(150)
	)

	store := newFakeAsyncStore()
	pub := &fakePublisher{}
	svc := payments.NewService(store)

	if _, err := svc.CreateAccount(t.Context(), "u-mix"); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := svc.TopUp(t.Context(), "u-mix", initialBalance); err != nil {
		t.Fatalf("initial TopUp: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	var workersWG sync.WaitGroup
	workersWG.Go(func() {
		payments.RunInboxProcessor(ctx, store, 2*time.Millisecond)
	})
	workersWG.Go(func() {
		payments.RunOutboxPublisher(ctx, store, pub, 2*time.Millisecond)
	})

	var opsWG sync.WaitGroup
	errCh := make(chan error, topUpCount+orderCount)

	for range topUpCount {
		opsWG.Go(func() {
			_, err := svc.TopUp(t.Context(), "u-mix", topUpAmount)
			errCh <- err
		})
	}
	for range orderCount {
		payload := mustMarshalRequest(t, api.NewUUID(), "u-mix", orderAmount)
		opsWG.Go(func() {
			errCh <- payments.HandlePaymentRequest(t.Context(), store, payload)
		})
	}
	opsWG.Wait()
	close(errCh)

	for err := range errCh {
		if err != nil {
			t.Fatalf("concurrent operation error = %v", err)
		}
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		pub.mu.Lock()
		done := len(pub.published) == orderCount
		pub.mu.Unlock()
		if done {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	cancel()
	workersWG.Wait()

	acc, err := svc.GetBalance(t.Context(), "u-mix")
	if err != nil {
		t.Fatalf("GetBalance: %v", err)
	}

	pub.mu.Lock()
	defer pub.mu.Unlock()

	if len(pub.published) != orderCount {
		t.Fatalf("published results = %d, want %d", len(pub.published), orderCount)
	}

	var succeeded int64
	for _, res := range pub.published {
		if res.Status == events.PaymentStatusSucceeded {
			succeeded++
		}
	}

	wantBalance := initialBalance + topUpCount*topUpAmount - succeeded*orderAmount
	if acc.Balance < 0 {
		t.Fatalf("balance went negative: %d", acc.Balance)
	}
	if acc.Balance != wantBalance {
		t.Errorf("final balance = %d, want %d (succeeded=%d)", acc.Balance, wantBalance, succeeded)
	}
}
