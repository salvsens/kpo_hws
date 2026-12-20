package events

import (
	"errors"
	"fmt"
	"time"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
)

// JetStream stream and subject names used by Orders and Payments services.
const (
	// StreamOrders stores payment requests published by Orders Service.
	StreamOrders = "ORDERS"
	// StreamPayments stores payment results published by Payments Service.
	StreamPayments = "PAYMENTS"
	// SubjectOrderPaymentRequested carries payment tasks from Orders to Payments.
	SubjectOrderPaymentRequested = "orders.payment.requested"
	// SubjectPaymentOrderResult carries payment outcomes from Payments to Orders.
	SubjectPaymentOrderResult = "payments.order.result"
)

// Outbox event type identifiers.
const (
	// TypeOrderPaymentRequested identifies an order payment request event.
	TypeOrderPaymentRequested = "order.payment_requested"
	// TypePaymentSucceeded identifies a completed payment event.
	TypePaymentSucceeded = "payment.succeeded"
	// TypePaymentFailed identifies a failed payment event.
	TypePaymentFailed = "payment.failed"
)

// Failure reasons reported in failed payment results.
const (
	// ReasonAccountNotFound reports that the user has no account.
	ReasonAccountNotFound = "account_not_found"
	// ReasonInsufficientFunds reports that the account balance is too low.
	ReasonInsufficientFunds = "insufficient_funds"
)

// ErrInvalidEvent indicates that an event payload violates the message contract.
var ErrInvalidEvent = errors.New("invalid event payload")

// PaymentResultStatus represents the outcome of an asynchronous payment.
type PaymentResultStatus string

const (
	// PaymentStatusSucceeded marks a successful debit for an order.
	PaymentStatusSucceeded PaymentResultStatus = "SUCCEEDED"
	// PaymentStatusFailed marks a rejected debit for an order.
	PaymentStatusFailed PaymentResultStatus = "FAILED"
)

// OrderPaymentRequested instructs Payments Service to debit an order amount.
type OrderPaymentRequested struct {
	MessageID string    `json:"message_id"`
	OrderID   string    `json:"order_id"`
	UserID    string    `json:"user_id"`
	Amount    int64     `json:"amount"`
	CreatedAt time.Time `json:"created_at"`
}

// Validate checks that all required fields of e match the contract.
func (e OrderPaymentRequested) Validate() error {
	if _, err := api.ParseUUID(e.MessageID); err != nil {
		return fmt.Errorf("validate message_id: %w", ErrInvalidEvent)
	}
	if _, err := api.ParseUUID(e.OrderID); err != nil {
		return fmt.Errorf("validate order_id: %w", ErrInvalidEvent)
	}
	if _, err := api.ParseUserID(e.UserID); err != nil {
		return fmt.Errorf("validate user_id: %w", ErrInvalidEvent)
	}
	if err := api.ValidateAmount(e.Amount); err != nil {
		return fmt.Errorf("validate amount: %w", ErrInvalidEvent)
	}
	if e.CreatedAt.IsZero() {
		return fmt.Errorf("validate created_at: %w", ErrInvalidEvent)
	}

	return nil
}

// PaymentOrderResult reports the payment outcome for an order.
type PaymentOrderResult struct {
	MessageID  string              `json:"message_id"`
	OrderID    string              `json:"order_id"`
	UserID     string              `json:"user_id"`
	Status     PaymentResultStatus `json:"status"`
	Reason     string              `json:"reason,omitempty"`
	OccurredAt time.Time           `json:"occurred_at"`
}

// Validate checks that all required fields of e match the contract.
func (e PaymentOrderResult) Validate() error {
	if _, err := api.ParseUUID(e.MessageID); err != nil {
		return fmt.Errorf("validate message_id: %w", ErrInvalidEvent)
	}
	if _, err := api.ParseUUID(e.OrderID); err != nil {
		return fmt.Errorf("validate order_id: %w", ErrInvalidEvent)
	}
	if _, err := api.ParseUserID(e.UserID); err != nil {
		return fmt.Errorf("validate user_id: %w", ErrInvalidEvent)
	}
	if e.Status != PaymentStatusSucceeded && e.Status != PaymentStatusFailed {
		return fmt.Errorf("validate status: %w", ErrInvalidEvent)
	}
	if e.Status == PaymentStatusFailed && e.Reason == "" {
		return fmt.Errorf("validate failure reason: %w", ErrInvalidEvent)
	}
	if e.OccurredAt.IsZero() {
		return fmt.Errorf("validate occurred_at: %w", ErrInvalidEvent)
	}

	return nil
}
