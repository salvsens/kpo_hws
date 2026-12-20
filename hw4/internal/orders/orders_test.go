package orders_test

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
	"github.com/salvsens/kpo_hws/hw4/internal/events"
	"github.com/salvsens/kpo_hws/hw4/internal/httpserver"
	"github.com/salvsens/kpo_hws/hw4/internal/orders"
)

type fakeOutboxEntry struct {
	id      string
	payload []byte
	sent    bool
}

type fakeOrderStore struct {
	mu     sync.Mutex
	orders map[string]orders.Order
	outbox []*fakeOutboxEntry
	clock  time.Time
}

func newFakeOrderStore() *fakeOrderStore {
	return &fakeOrderStore{
		orders: make(map[string]orders.Order),
		clock:  time.Date(2026, time.December, 20, 10, 0, 0, 0, time.UTC),
	}
}

func (s *fakeOrderStore) CreateOrderWithOutbox(
	_ context.Context,
	userID string,
	amount int64,
	description string,
) (orders.Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.clock = s.clock.Add(time.Second)
	order := orders.Order{
		ID:          api.NewUUID(),
		UserID:      userID,
		Amount:      amount,
		Description: description,
		Status:      api.OrderStatusNew,
		CreatedAt:   s.clock,
		UpdatedAt:   s.clock,
	}

	msgID := api.NewUUID()
	payload, err := json.Marshal(events.OrderPaymentRequested{
		MessageID: msgID,
		OrderID:   order.ID,
		UserID:    order.UserID,
		Amount:    order.Amount,
		CreatedAt: s.clock,
	})
	if err != nil {
		return orders.Order{}, err
	}

	s.orders[order.ID] = order
	s.outbox = append(s.outbox, &fakeOutboxEntry{
		id:      msgID,
		payload: payload,
	})
	return order, nil
}

func (s *fakeOrderStore) ListOrders(_ context.Context, userID string) ([]orders.Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var result []orders.Order
	for _, item := range s.orders {
		if item.UserID == userID {
			result = append(result, item)
		}
	}

	slices.SortFunc(result, func(a, b orders.Order) int {
		if c := b.CreatedAt.Compare(a.CreatedAt); c != 0 {
			return c
		}
		return cmp.Compare(a.ID, b.ID)
	})
	return result, nil
}

func (s *fakeOrderStore) GetOrder(_ context.Context, userID string, orderID string) (orders.Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.orders[orderID]
	if !ok || item.UserID != userID {
		return orders.Order{}, orders.ErrOrderNotFound
	}
	return item, nil
}

func (s *fakeOrderStore) ApplyPaymentResult(_ context.Context, orderID string, targetStatus api.OrderStatus) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	item, ok := s.orders[orderID]
	if !ok || item.Status != api.OrderStatusNew {
		return false, nil
	}

	item.Status = targetStatus
	item.UpdatedAt = s.clock.Add(time.Second)
	s.orders[orderID] = item
	return true, nil
}

func (s *fakeOrderStore) PublishOutboxBatch(
	ctx context.Context,
	limit int,
	publish func(ctx context.Context, msgID string, payload []byte) error,
) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	published := 0
	for _, entry := range s.outbox {
		if published >= limit {
			break
		}
		if entry.sent {
			continue
		}
		if err := publish(ctx, entry.id, entry.payload); err != nil {
			return published, err
		}
		entry.sent = true
		published++
	}
	return published, nil
}

type fakePublisher struct {
	mu           sync.Mutex
	failAttempts int
	subjects     []string
	events       []events.OrderPaymentRequested
}

func (p *fakePublisher) Publish(_ context.Context, subject string, _ string, payload []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	if p.failAttempts > 0 {
		p.failAttempts--
		return errors.New("nats unavailable")
	}

	var ev events.OrderPaymentRequested
	if err := json.Unmarshal(payload, &ev); err != nil {
		return err
	}
	p.subjects = append(p.subjects, subject)
	p.events = append(p.events, ev)
	return nil
}

func TestHandlerOrdersLifecycle(t *testing.T) {
	t.Parallel()

	store := newFakeOrderStore()
	mux := httpserver.NewMux()
	orders.NewHandler(store).RegisterRoutes(mux)

	reqEmpty := httptest.NewRequest(http.MethodGet, "/orders", nil)
	reqEmpty.Header.Set(api.HeaderUserID, "u1")
	recEmpty := httptest.NewRecorder()
	mux.ServeHTTP(recEmpty, reqEmpty)

	if recEmpty.Code != http.StatusOK {
		t.Fatalf("GET /orders empty status = %d, want 200", recEmpty.Code)
	}
	if !strings.Contains(recEmpty.Body.String(), `"orders":[]`) {
		t.Errorf("empty list body = %s, want empty JSON array", recEmpty.Body.String())
	}

	reqCreate := httptest.NewRequest(http.MethodPost, "/orders", strings.NewReader(`{"amount": 250, "description": "Термос ВШЭ"}`))
	reqCreate.Header.Set(api.HeaderUserID, "u1")
	recCreate := httptest.NewRecorder()
	mux.ServeHTTP(recCreate, reqCreate)

	if recCreate.Code != http.StatusCreated {
		t.Fatalf("POST /orders status = %d, want 201 (body=%s)", recCreate.Code, recCreate.Body.String())
	}

	var created api.OrderResponse
	if err := json.NewDecoder(recCreate.Body).Decode(&created); err != nil {
		t.Fatalf("decode created order: %v", err)
	}
	if created.Status != api.OrderStatusNew || created.Amount != 250 || created.Description != "Термос ВШЭ" {
		t.Errorf("created order = %+v, unexpected fields", created)
	}

	reqGet := httptest.NewRequest(http.MethodGet, "/orders/"+created.ID, nil)
	reqGet.Header.Set(api.HeaderUserID, "u1")
	recGet := httptest.NewRecorder()
	mux.ServeHTTP(recGet, reqGet)
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET /orders/{id} status = %d, want 200", recGet.Code)
	}

	reqOtherUser := httptest.NewRequest(http.MethodGet, "/orders/"+created.ID, nil)
	reqOtherUser.Header.Set(api.HeaderUserID, "u2")
	recOtherUser := httptest.NewRecorder()
	mux.ServeHTTP(recOtherUser, reqOtherUser)
	if recOtherUser.Code != http.StatusNotFound {
		t.Fatalf("GET foreign order status = %d, want 404", recOtherUser.Code)
	}

	invalidCases := []struct {
		name   string
		method string
		path   string
		userID string
		body   string
	}{
		{
			name:   "missing user header",
			method: http.MethodPost,
			path:   "/orders",
			body:   `{"amount": 100, "description": "item"}`,
		},
		{
			name:   "non positive amount",
			method: http.MethodPost,
			path:   "/orders",
			userID: "u1",
			body:   `{"amount": 0, "description": "item"}`,
		},
		{
			name:   "empty description",
			method: http.MethodPost,
			path:   "/orders",
			userID: "u1",
			body:   `{"amount": 100, "description": "   "}`,
		},
		{
			name:   "invalid order uuid",
			method: http.MethodGet,
			path:   "/orders/not-a-uuid",
			userID: "u1",
		},
	}

	for _, tc := range invalidCases {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.userID != "" {
			req.Header.Set(api.HeaderUserID, tc.userID)
		}
		rec := httptest.NewRecorder()

		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: status = %d, want 400", tc.name, rec.Code)
		}
	}
}

func TestHandlePaymentResultIdempotency(t *testing.T) {
	t.Parallel()

	store := newFakeOrderStore()
	now := time.Date(2026, time.December, 20, 10, 5, 0, 0, time.UTC)

	orderOK, err := store.CreateOrderWithOutbox(t.Context(), "u1", 100, "Кружка")
	if err != nil {
		t.Fatalf("CreateOrderWithOutbox 1: %v", err)
	}
	orderFail, err := store.CreateOrderWithOutbox(t.Context(), "u1", 500, "Худи")
	if err != nil {
		t.Fatalf("CreateOrderWithOutbox 2: %v", err)
	}

	okPayload, err := json.Marshal(events.PaymentOrderResult{
		MessageID:  api.NewUUID(),
		OrderID:    orderOK.ID,
		UserID:     "u1",
		Status:     events.PaymentStatusSucceeded,
		OccurredAt: now,
	})
	if err != nil {
		t.Fatalf("marshal ok result: %v", err)
	}
	conflictingFail, err := json.Marshal(events.PaymentOrderResult{
		MessageID:  api.NewUUID(),
		OrderID:    orderOK.ID,
		UserID:     "u1",
		Status:     events.PaymentStatusFailed,
		Reason:     events.ReasonInsufficientFunds,
		OccurredAt: now,
	})
	if err != nil {
		t.Fatalf("marshal conflicting fail: %v", err)
	}
	failPayload, err := json.Marshal(events.PaymentOrderResult{
		MessageID:  api.NewUUID(),
		OrderID:    orderFail.ID,
		UserID:     "u1",
		Status:     events.PaymentStatusFailed,
		Reason:     events.ReasonInsufficientFunds,
		OccurredAt: now,
	})
	if err != nil {
		t.Fatalf("marshal fail result: %v", err)
	}

	if err := orders.HandlePaymentResult(t.Context(), store, okPayload); err != nil {
		t.Fatalf("HandlePaymentResult ok: %v", err)
	}
	if err := orders.HandlePaymentResult(t.Context(), store, conflictingFail); err != nil {
		t.Fatalf("HandlePaymentResult duplicate: %v", err)
	}
	if err := orders.HandlePaymentResult(t.Context(), store, failPayload); err != nil {
		t.Fatalf("HandlePaymentResult fail: %v", err)
	}
	if err := orders.HandlePaymentResult(t.Context(), store, []byte(`{"bad":1}`)); err == nil {
		t.Fatalf("HandlePaymentResult(invalid) = nil, want error")
	}

	gotOK, err := store.GetOrder(t.Context(), "u1", orderOK.ID)
	if err != nil {
		t.Fatalf("GetOrder ok: %v", err)
	}
	if gotOK.Status != api.OrderStatusFinished {
		t.Errorf("orderOK status = %q, want %q", gotOK.Status, api.OrderStatusFinished)
	}

	gotFail, err := store.GetOrder(t.Context(), "u1", orderFail.ID)
	if err != nil {
		t.Fatalf("GetOrder fail: %v", err)
	}
	if gotFail.Status != api.OrderStatusCancelled {
		t.Errorf("orderFail status = %q, want %q", gotFail.Status, api.OrderStatusCancelled)
	}
}

func TestOutboxPublisherRetry(t *testing.T) {
	t.Parallel()

	store := newFakeOrderStore()
	pub := &fakePublisher{
		failAttempts: 1,
	}

	order, err := store.CreateOrderWithOutbox(t.Context(), "u1", 300, "Блокнот")
	if err != nil {
		t.Fatalf("CreateOrderWithOutbox: %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	wg.Go(func() {
		orders.RunOutboxPublisher(ctx, store, pub, 5*time.Millisecond)
	})

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		pub.mu.Lock()
		done := len(pub.events) == 1
		pub.mu.Unlock()
		if done {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	cancel()
	wg.Wait()

	pub.mu.Lock()
	defer pub.mu.Unlock()

	if len(pub.events) != 1 {
		t.Fatalf("published events = %d, want 1", len(pub.events))
	}
	if pub.subjects[0] != events.SubjectOrderPaymentRequested {
		t.Errorf("subject = %q, want %q", pub.subjects[0], events.SubjectOrderPaymentRequested)
	}
	if pub.events[0].OrderID != order.ID || pub.events[0].Amount != 300 {
		t.Errorf("published event = %+v, want order %s amount 300", pub.events[0], order.ID)
	}
}
