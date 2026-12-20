package events_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/salvsens/kpo_hws/hw4/internal/events"
)

const (
	validMessageID = "11111111-1111-4111-8111-111111111111"
	validOrderID   = "22222222-2222-4222-8222-222222222222"
)

func TestOrderPaymentRequestedValidate(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 19, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name    string
		event   events.OrderPaymentRequested
		wantErr error
	}{
		{
			name: "valid payment request",
			event: events.OrderPaymentRequested{
				MessageID: validMessageID,
				OrderID:   validOrderID,
				UserID:    "user-1",
				Amount:    350,
				CreatedAt: now,
			},
			wantErr: nil,
		},
		{
			name: "invalid message id",
			event: events.OrderPaymentRequested{
				MessageID: "bad",
				OrderID:   validOrderID,
				UserID:    "user-1",
				Amount:    350,
				CreatedAt: now,
			},
			wantErr: events.ErrInvalidEvent,
		},
		{
			name: "invalid order id",
			event: events.OrderPaymentRequested{
				MessageID: validMessageID,
				OrderID:   "bad",
				UserID:    "user-1",
				Amount:    350,
				CreatedAt: now,
			},
			wantErr: events.ErrInvalidEvent,
		},
		{
			name: "invalid user id",
			event: events.OrderPaymentRequested{
				MessageID: validMessageID,
				OrderID:   validOrderID,
				UserID:    "",
				Amount:    350,
				CreatedAt: now,
			},
			wantErr: events.ErrInvalidEvent,
		},
		{
			name: "non positive amount",
			event: events.OrderPaymentRequested{
				MessageID: validMessageID,
				OrderID:   validOrderID,
				UserID:    "user-1",
				Amount:    0,
				CreatedAt: now,
			},
			wantErr: events.ErrInvalidEvent,
		},
		{
			name: "zero timestamp",
			event: events.OrderPaymentRequested{
				MessageID: validMessageID,
				OrderID:   validOrderID,
				UserID:    "user-1",
				Amount:    350,
			},
			wantErr: events.ErrInvalidEvent,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := tc.event.Validate()

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Validate() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestPaymentOrderResultValidate(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, time.December, 19, 12, 5, 0, 0, time.UTC)

	cases := []struct {
		name    string
		event   events.PaymentOrderResult
		wantErr error
	}{
		{
			name: "valid succeeded result",
			event: events.PaymentOrderResult{
				MessageID:  validMessageID,
				OrderID:    validOrderID,
				UserID:     "user-1",
				Status:     events.PaymentStatusSucceeded,
				OccurredAt: now,
			},
			wantErr: nil,
		},
		{
			name: "valid failed result",
			event: events.PaymentOrderResult{
				MessageID:  validMessageID,
				OrderID:    validOrderID,
				UserID:     "user-1",
				Status:     events.PaymentStatusFailed,
				Reason:     events.ReasonInsufficientFunds,
				OccurredAt: now,
			},
			wantErr: nil,
		},
		{
			name: "failed result without reason",
			event: events.PaymentOrderResult{
				MessageID:  validMessageID,
				OrderID:    validOrderID,
				UserID:     "user-1",
				Status:     events.PaymentStatusFailed,
				OccurredAt: now,
			},
			wantErr: events.ErrInvalidEvent,
		},
		{
			name: "unknown status",
			event: events.PaymentOrderResult{
				MessageID:  validMessageID,
				OrderID:    validOrderID,
				UserID:     "user-1",
				Status:     "PENDING",
				OccurredAt: now,
			},
			wantErr: events.ErrInvalidEvent,
		},
		{
			name: "zero timestamp",
			event: events.PaymentOrderResult{
				MessageID: validMessageID,
				OrderID:   validOrderID,
				UserID:    "user-1",
				Status:    events.PaymentStatusSucceeded,
			},
			wantErr: events.ErrInvalidEvent,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			err := tc.event.Validate()

			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Validate() error = %v, want %v", err, tc.wantErr)
			}
		})
	}
}

func TestEventsJSONRoundTrip(t *testing.T) {
	t.Parallel()

	want := events.PaymentOrderResult{
		MessageID:  validMessageID,
		OrderID:    validOrderID,
		UserID:     "user-1",
		Status:     events.PaymentStatusFailed,
		Reason:     events.ReasonAccountNotFound,
		OccurredAt: time.Date(2026, time.December, 19, 12, 10, 0, 0, time.UTC),
	}

	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("json.Marshal() error = %v", err)
	}

	var got events.PaymentOrderResult
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatalf("json.Unmarshal() error = %v", err)
	}

	if got != want {
		t.Errorf("round-trip result = %+v, want %+v", got, want)
	}
}
