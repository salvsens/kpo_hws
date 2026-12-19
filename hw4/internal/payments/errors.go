package payments

import "errors"

// Sentinel errors returned by Payments Service operations.
var (
	// ErrAccountExists indicates that the user already has an account.
	ErrAccountExists = errors.New("account already exists")
	// ErrAccountNotFound indicates that the user does not have an account.
	ErrAccountNotFound = errors.New("account not found")
	// ErrInsufficientFunds indicates that the account balance is lower than the debit amount.
	ErrInsufficientFunds = errors.New("insufficient funds")
	// ErrConcurrentUpdate indicates that CAS retries were exhausted due to concurrent writes.
	ErrConcurrentUpdate = errors.New("concurrent account update")
	// ErrBalanceOverflow indicates that adding an amount would exceed int64 capacity.
	ErrBalanceOverflow = errors.New("balance overflow")
)
