package orders

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/salvsens/kpo_hws/hw4/internal/api"
	"github.com/salvsens/kpo_hws/hw4/internal/httpserver"
)

// Handler serves Orders Service HTTP endpoints.
type Handler struct {
	store Store
}

// NewHandler creates an HTTP handler backed by store.
func NewHandler(store Store) *Handler {
	return &Handler{
		store: store,
	}
}

// RegisterRoutes attaches Orders Service routes to mux.
func (h *Handler) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /orders", h.handleCreateOrder)
	mux.HandleFunc("GET /orders", h.handleListOrders)
	mux.HandleFunc("GET /orders/{order_id}", h.handleGetOrder)
}

func (h *Handler) handleCreateOrder(w http.ResponseWriter, r *http.Request) {
	userID, err := api.UserIDFromRequest(r)
	if err != nil {
		httpserver.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Header X-User-Id is required and must be valid.")
		return
	}

	var req api.CreateOrderRequest
	if err := httpserver.DecodeJSON(w, r, &req); err != nil {
		httpserver.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Request body must be a valid JSON object.")
		return
	}

	if err := api.ValidateAmount(req.Amount); err != nil {
		httpserver.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Amount must be a positive integer.")
		return
	}

	desc, err := api.ParseDescription(req.Description)
	if err != nil {
		httpserver.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Description must contain 1 to 500 UTF-8 characters.")
		return
	}

	order, err := h.store.CreateOrderWithOutbox(r.Context(), userID, req.Amount, desc)
	if err != nil {
		writeStoreError(w, err)
		return
	}

	httpserver.WriteJSON(w, http.StatusCreated, toOrderResponse(order))
}

func (h *Handler) handleListOrders(w http.ResponseWriter, r *http.Request) {
	userID, err := api.UserIDFromRequest(r)
	if err != nil {
		httpserver.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Header X-User-Id is required and must be valid.")
		return
	}

	items, err := h.store.ListOrders(r.Context(), userID)
	if err != nil {
		writeStoreError(w, err)
		return
	}

	resp := make([]api.OrderResponse, 0, len(items))
	for _, item := range items {
		resp = append(resp, toOrderResponse(item))
	}

	httpserver.WriteJSON(w, http.StatusOK, api.OrdersListResponse{
		Orders: resp,
	})
}

func (h *Handler) handleGetOrder(w http.ResponseWriter, r *http.Request) {
	userID, err := api.UserIDFromRequest(r)
	if err != nil {
		httpserver.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Header X-User-Id is required and must be valid.")
		return
	}

	orderID, err := api.ParseUUID(r.PathValue("order_id"))
	if err != nil {
		httpserver.WriteError(w, http.StatusBadRequest, api.CodeInvalidRequest, "Order ID must be a valid UUID.")
		return
	}

	order, err := h.store.GetOrder(r.Context(), userID, orderID)
	if err != nil {
		writeStoreError(w, err)
		return
	}

	httpserver.WriteJSON(w, http.StatusOK, toOrderResponse(order))
}

func toOrderResponse(order Order) api.OrderResponse {
	return api.OrderResponse{
		ID:          order.ID,
		UserID:      order.UserID,
		Amount:      order.Amount,
		Description: order.Description,
		Status:      order.Status,
		CreatedAt:   order.CreatedAt.UTC(),
		UpdatedAt:   order.UpdatedAt.UTC(),
	}
}

func writeStoreError(w http.ResponseWriter, err error) {
	if errors.Is(err, ErrOrderNotFound) {
		httpserver.WriteError(w, http.StatusNotFound, api.CodeOrderNotFound, "Order was not found for this user.")
		return
	}

	slog.Error("handle orders request", "error", err)
	httpserver.WriteError(w, http.StatusServiceUnavailable, api.CodeServiceUnavailable, "Orders storage is temporarily unavailable.")
}
