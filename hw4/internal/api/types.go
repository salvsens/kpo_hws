package api

import "time"

// OrderStatus represents the lifecycle state of an order.
type OrderStatus string

const (
	// OrderStatusNew marks an order that waits for asynchronous payment.
	OrderStatusNew OrderStatus = "NEW"
	// OrderStatusFinished marks an order with completed payment.
	OrderStatusFinished OrderStatus = "FINISHED"
	// OrderStatusCancelled marks an order whose payment failed.
	OrderStatusCancelled OrderStatus = "CANCELLED"
)

// AccountResponse represents a user account returned by Payments Service.
type AccountResponse struct {
	UserID    string    `json:"user_id"`
	Balance   int64     `json:"balance"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TopUpRequest carries the positive amount to add to an account balance.
type TopUpRequest struct {
	Amount int64 `json:"amount"`
}

// CreateOrderRequest carries the fields required to create an order.
type CreateOrderRequest struct {
	Amount      int64  `json:"amount"`
	Description string `json:"description"`
}

// OrderResponse represents an order returned by Orders Service.
type OrderResponse struct {
	ID          string      `json:"id"`
	UserID      string      `json:"user_id"`
	Amount      int64       `json:"amount"`
	Description string      `json:"description"`
	Status      OrderStatus `json:"status"`
	CreatedAt   time.Time   `json:"created_at"`
	UpdatedAt   time.Time   `json:"updated_at"`
}

// OrdersListResponse wraps a user's list of orders.
type OrdersListResponse struct {
	Orders []OrderResponse `json:"orders"`
}
