package api

import "errors"

// HeaderUserID names the HTTP header that carries the user identifier.
const HeaderUserID = "X-User-Id"

// Error codes returned in JSON error responses.
const (
	// CodeInvalidRequest reports malformed input or failed validation.
	CodeInvalidRequest = "invalid_request"
	// CodeAccountNotFound reports that the user has no account.
	CodeAccountNotFound = "account_not_found"
	// CodeOrderNotFound reports that the order does not exist for the user.
	CodeOrderNotFound = "order_not_found"
	// CodeAccountAlreadyExists reports that the user already has an account.
	CodeAccountAlreadyExists = "account_already_exists"
	// CodeConcurrentModification reports exhausted CAS retries on the account balance.
	CodeConcurrentModification = "concurrent_modification"
	// CodeUpstreamError reports an invalid response from an internal service.
	CodeUpstreamError = "upstream_error"
	// CodeServiceUnavailable reports a temporarily unavailable dependency.
	CodeServiceUnavailable = "service_unavailable"
	// CodeServiceTimeout reports a timed-out call to an internal service.
	CodeServiceTimeout = "service_timeout"
)

// Validation errors returned by input parsers.
var (
	// ErrInvalidUserID indicates a missing or malformed user identifier.
	ErrInvalidUserID = errors.New("invalid user id")
	// ErrInvalidAmount indicates a non-positive monetary amount.
	ErrInvalidAmount = errors.New("amount must be positive")
	// ErrInvalidDescription indicates an empty or too long order description.
	ErrInvalidDescription = errors.New("invalid order description")
	// ErrInvalidOrderID indicates a malformed order identifier.
	ErrInvalidOrderID = errors.New("invalid order id")
)

// ErrorResponse describes an HTTP error payload.
type ErrorResponse struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Service string `json:"service,omitempty"`
}
