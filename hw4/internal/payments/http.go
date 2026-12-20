package payments

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
	"github.com/salvsens/kpo_hws/hw4/internal/httpserver"
)

// Handler serves Payments Service HTTP endpoints.
type Handler struct {
	svc *Service
}

// NewHandler creates an HTTP handler backed by svc.
func NewHandler(svc *Service) *Handler {
	return &Handler{
		svc: svc,
	}
}

// RegisterRoutes attaches Payments Service routes to mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /accounts", h.handleCreateAccount)
	mux.HandleFunc("POST /accounts/top-up", h.handleTopUp)
	mux.HandleFunc("GET /accounts/balance", h.handleGetBalance)
}

func (h *Handler) handleCreateAccount(w http.ResponseWriter, r *http.Request) {
	userID, err := api.UserIDFromRequest(r)
	if err != nil {
		httpserver.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Header X-User-Id is required and must be valid.")
		return
	}

	acc, err := h.svc.CreateAccount(r.Context(), userID)
	if err != nil {
		writeDomainError(w, err)
		return
	}

	httpserver.WriteJSON(w, http.StatusCreated, toAccountResponse(acc))
}

func (h *Handler) handleTopUp(w http.ResponseWriter, r *http.Request) {
	userID, err := api.UserIDFromRequest(r)
	if err != nil {
		httpserver.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Header X-User-Id is required and must be valid.")
		return
	}

	var req api.TopUpRequest
	if err := httpserver.DecodeJSON(w, r, &req); err != nil {
		httpserver.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Request body must be a valid JSON object.")
		return
	}

	acc, err := h.svc.TopUp(r.Context(), userID, req.Amount)
	if err != nil {
		writeDomainError(w, err)
		return
	}

	httpserver.WriteJSON(w, http.StatusOK, toAccountResponse(acc))
}

func (h *Handler) handleGetBalance(w http.ResponseWriter, r *http.Request) {
	userID, err := api.UserIDFromRequest(r)
	if err != nil {
		httpserver.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Header X-User-Id is required and must be valid.")
		return
	}

	acc, err := h.svc.GetBalance(r.Context(), userID)
	if err != nil {
		writeDomainError(w, err)
		return
	}

	httpserver.WriteJSON(w, http.StatusOK, toAccountResponse(acc))
}

func toAccountResponse(acc Account) api.AccountResponse {
	return api.AccountResponse{
		UserID:    acc.UserID,
		Balance:   acc.Balance,
		UpdatedAt: acc.UpdatedAt.UTC(),
	}
}

func writeDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, api.ErrInvalidAmount), errors.Is(err, ErrBalanceOverflow):
		httpserver.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Amount must be a positive integer within balance limits.")
	case errors.Is(err, ErrAccountExists):
		httpserver.WriteError(w, http.StatusConflict, api.CodeAccountAlreadyExists, "An account already exists for this user.")
	case errors.Is(err, ErrAccountNotFound):
		httpserver.WriteError(w, http.StatusNotFound, api.CodeAccountNotFound, "Account does not exist for this user.")
	case errors.Is(err, ErrConcurrentUpdate):
		httpserver.WriteError(w, http.StatusConflict, api.CodeConcurrentModification, "Concurrent balance update conflict. Retry the request.")
	default:
		slog.Error("handle payments request", "error", err)
		httpserver.WriteError(w, http.StatusServiceUnavailable, api.CodeServiceUnavailable, "Payments storage is temporarily unavailable.")
	}
}
