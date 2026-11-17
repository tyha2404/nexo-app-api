package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/tyha2404/nexo-app-api/internal/constant"
	"github.com/tyha2404/nexo-app-api/internal/dto"
	"github.com/tyha2404/nexo-app-api/internal/service"
	"go.uber.org/zap"
)

type TransactionHandler struct {
	transactionService  service.TransactionService
	receiptParseService service.ReceiptParseService
	errorHandler        *ErrorHandler
}

func NewTransactionHandler(transactionService service.TransactionService, log *zap.Logger) *TransactionHandler {
	return &TransactionHandler{
		transactionService: transactionService,
		errorHandler:       NewErrorHandler(log),
	}
}

// SetReceiptParseService attaches the AI receipt/screenshot parser service.
func (h *TransactionHandler) SetReceiptParseService(s service.ReceiptParseService) {
	h.receiptParseService = s
}

// CreateTransaction creates a new transaction
// @Summary Create a new transaction
// @Description Create a new transaction (INCOME, EXPENSE or INVESTMENT). When walletId is set the wallet must belong to the user and its balance moves atomically: INCOME adds, EXPENSE and INVESTMENT (HOLDING) subtract, a closed INVESTMENT (SOLD/MATURED/CANCELLED) nets +realizedPnl.
// @Tags transactions
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param request body dto.CreateTransactionRequest true "Create transaction request"
// @Success 201 {object} TransactionEnvelope
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse "Category or wallet not found"
// @Failure 500 {object} response.ErrorResponse
// @Router /transactions [post]
func (h *TransactionHandler) CreateTransaction(w http.ResponseWriter, r *http.Request) {
	var req dto.CreateTransactionRequest
	if !h.errorHandler.decodeAndValidate(w, r, &req, "create_transaction") {
		return
	}

	user, err := GetUserFromContext(r)
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusUnauthorized, "Unauthorized", "create_transaction")
		return
	}

	transaction, err := h.transactionService.CreateTransaction(r.Context(), user.ID, req)
	if err != nil {
		if IsNotFoundError(err) {
			h.errorHandler.HandleError(w, err, http.StatusNotFound, "Category or wallet not found", "create_transaction")
			return
		}
		if errors.Is(err, constant.ErrInvalidInput) {
			h.errorHandler.HandleError(w, err, http.StatusBadRequest, "Invalid transaction", "create_transaction")
			return
		}
		h.errorHandler.HandleError(w, err, http.StatusInternalServerError, "Failed to create transaction", "create_transaction")
		return
	}

	h.errorHandler.HandleSuccess(w, http.StatusCreated, *transaction)
}

// GetTransaction returns a single transaction
// @Summary Get a transaction by ID
// @Description Get a transaction by ID
// @Tags transactions
// @Produce json
// @Security BearerAuth
// @Param id path string true "Transaction ID"
// @Success 200 {object} TransactionEnvelope
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /transactions/{id} [get]
func (h *TransactionHandler) GetTransaction(w http.ResponseWriter, r *http.Request) {
	id, err := ParseUUIDFromPath(r, "id")
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusBadRequest, "Invalid ID format", "get_transaction")
		return
	}

	user, err := GetUserFromContext(r)
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusUnauthorized, "Unauthorized", "get_transaction")
		return
	}

	transaction, err := h.transactionService.GetTransaction(r.Context(), user.ID, id)
	if err != nil {
		if IsNotFoundError(err) {
			h.errorHandler.HandleError(w, err, http.StatusNotFound, "Transaction not found", "get_transaction")
			return
		}
		h.errorHandler.HandleError(w, err, http.StatusInternalServerError, "Failed to get transaction", "get_transaction")
		return
	}

	h.errorHandler.HandleSuccess(w, http.StatusOK, *transaction)
}

// ListTransactions returns a list of transactions
// @Summary List transactions
// @Param keyword query string false "Search transaction descriptions (case-insensitive literal text)"
// @Param tag query string false "Only transactions carrying this tag (exact match)"
// @Description List transactions
// @Tags transactions
// @Produce json
// @Security BearerAuth
// @Param type query string false "Transaction type" Enums(INCOME, EXPENSE, INVESTMENT)
// @Param status query string false "Investment status (HOLDING also matches transactions without a status)" Enums(HOLDING, SOLD, MATURED, CANCELLED)
// @Param categoryId query string false "Category ID (UUID); invalid IDs are ignored"
// @Param startDate query string false "Only transactions on or after this date (YYYY-MM-DD); invalid dates are ignored"
// @Param endDate query string false "Only transactions up to this date (YYYY-MM-DD); invalid dates are ignored"
// @Param page query int false "Page number"
// @Param limit query int false "Page limit (default 10, max 100)"
// @Success 200 {object} TransactionPage
// @Failure 401 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /transactions [get]
func (h *TransactionHandler) ListTransactions(w http.ResponseWriter, r *http.Request) {
	page, limit := ParsePagination(r)

	filters := BuildFilterMap(r, []string{"type", "status", "categoryId", "startDate", "endDate", "keyword", "tag"})

	user, err := GetUserFromContext(r)
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusUnauthorized, "Unauthorized", "list_transactions")
		return
	}

	transactions, total, summary, err := h.transactionService.ListTransactions(r.Context(), user.ID, page, limit, filters)
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusInternalServerError, "Failed to list transactions", "list_transactions")
		return
	}

	h.errorHandler.HandlePaginated(w, http.StatusOK, transactions, int(total), page, limit, summary)
}

// UpdateTransaction updates an existing transaction
// @Summary Update a transaction
// @Description Update a transaction. The previous wallet effect is reversed and the new one applied atomically (wallet, amount, type or status change).
// @Tags transactions
// @Accept json
// @Produce json
// @Security BearerAuth
// @Param id path string true "Transaction ID"
// @Param request body dto.UpdateTransactionRequest true "Update transaction request"
// @Success 200 {object} TransactionEnvelope
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /transactions/{id} [put]
func (h *TransactionHandler) UpdateTransaction(w http.ResponseWriter, r *http.Request) {
	id, err := ParseUUIDFromPath(r, "id")
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusBadRequest, "Invalid ID format", "update_transaction")
		return
	}

	var req dto.UpdateTransactionRequest
	if !h.errorHandler.decodeAndValidate(w, r, &req, "update_transaction") {
		return
	}

	user, err := GetUserFromContext(r)
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusUnauthorized, "Unauthorized", "update_transaction")
		return
	}

	transaction, err := h.transactionService.UpdateTransaction(r.Context(), user.ID, id, req)
	if err != nil {
		if IsNotFoundError(err) {
			h.errorHandler.HandleError(w, err, http.StatusNotFound, "Transaction, category or wallet not found", "update_transaction")
			return
		}
		if errors.Is(err, constant.ErrInvalidInput) {
			h.errorHandler.HandleError(w, err, http.StatusBadRequest, "Invalid transaction", "update_transaction")
			return
		}
		h.errorHandler.HandleError(w, err, http.StatusInternalServerError, "Failed to update transaction", "update_transaction")
		return
	}

	h.errorHandler.HandleSuccess(w, http.StatusOK, *transaction)
}

// DeleteTransaction deletes a transaction
// @Summary Delete a transaction
// @Description Soft-delete a transaction and reverse its effect on the wallet balance.
// @Tags transactions
// @Produce json
// @Security BearerAuth
// @Param id path string true "Transaction ID"
// @Success 200 {object} MessageResponse
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /transactions/{id} [delete]
func (h *TransactionHandler) DeleteTransaction(w http.ResponseWriter, r *http.Request) {
	id, err := ParseUUIDFromPath(r, "id")
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusBadRequest, "Invalid ID format", "delete_transaction")
		return
	}

	user, err := GetUserFromContext(r)
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusUnauthorized, "Unauthorized", "delete_transaction")
		return
	}

	if err := h.transactionService.DeleteTransaction(r.Context(), user.ID, id); err != nil {
		if IsNotFoundError(err) {
			h.errorHandler.HandleError(w, err, http.StatusNotFound, "Transaction not found", "delete_transaction")
			return
		}
		h.errorHandler.HandleError(w, err, http.StatusInternalServerError, "Failed to delete transaction", "delete_transaction")
		return
	}

	h.errorHandler.HandleSuccessWithMessage(w, http.StatusOK, nil, "Transaction deleted successfully")
}

// RestoreTransaction undoes the deletion of a transaction
// @Summary Restore a deleted transaction
// @Description Undo a delete: clears the soft delete and re-applies the wallet effect (when the wallet still exists). Only the owner's deleted transactions can be restored.
// @Tags transactions
// @Produce json
// @Security BearerAuth
// @Param id path string true "Transaction ID"
// @Success 200 {object} TransactionEnvelope
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 404 {object} response.ErrorResponse "No deleted transaction with this id"
// @Failure 500 {object} response.ErrorResponse
// @Router /transactions/{id}/restore [post]
func (h *TransactionHandler) RestoreTransaction(w http.ResponseWriter, r *http.Request) {
	id, err := ParseUUIDFromPath(r, "id")
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusBadRequest, "Invalid ID format", "restore_transaction")
		return
	}

	user, err := GetUserFromContext(r)
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusUnauthorized, "Unauthorized", "restore_transaction")
		return
	}

	transaction, err := h.transactionService.RestoreTransaction(r.Context(), user.ID, id)
	if err != nil {
		if IsNotFoundError(err) {
			h.errorHandler.HandleError(w, err, http.StatusNotFound, "Deleted transaction not found", "restore_transaction")
			return
		}
		h.errorHandler.HandleError(w, err, http.StatusInternalServerError, "Failed to restore transaction", "restore_transaction")
		return
	}

	h.errorHandler.HandleSuccess(w, http.StatusOK, *transaction)
}

// ListTags returns the user's transaction tags
// @Summary List transaction tags
// @Description Every tag used on the user's transactions, with count, total expense/income and last use date. Most recently used first (for suggestions).
// @Tags transactions
// @Produce json
// @Security BearerAuth
// @Success 200 {object} TagListResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 500 {object} response.ErrorResponse
// @Router /tags [get]
func (h *TransactionHandler) ListTags(w http.ResponseWriter, r *http.Request) {
	user, err := GetUserFromContext(r)
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusUnauthorized, "Unauthorized", "list_tags")
		return
	}

	tags, err := h.transactionService.ListTags(r.Context(), user.ID)
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusInternalServerError, "Failed to list tags", "list_tags")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(TagListResponse{
		Status:  http.StatusOK,
		Success: true,
		Data:    tags,
	})
}

// TagListResponse describes the tag list envelope for Swagger.
type TagListResponse struct {
	Status  int              `json:"status"`
	Success bool             `json:"success"`
	Data    []dto.TagSummary `json:"data"`
}

// ParseTransactionImageEnvelope describes the parsed transaction draft envelope for Swagger.
type ParseTransactionImageEnvelope struct {
	Status  int                               `json:"status"`
	Success bool                              `json:"success"`
	Data    dto.ParseTransactionImageResponse `json:"data"`
}

// ParseTransactionImage extracts transaction fields from an uploaded receipt or bank transfer screenshot.
// @Summary Parse receipt or transfer screenshot with AI
// @Description Upload an image (JPEG, PNG, WebP, max 10MB) and let AI extract amount, type (EXPENSE/INCOME/INVESTMENT), date, category, wallet, and description to pre-fill a transaction form.
// @Tags transactions
// @Accept multipart/form-data
// @Produce json
// @Security BearerAuth
// @Param image formData file true "Receipt or transfer screenshot image"
// @Success 200 {object} ParseTransactionImageEnvelope
// @Failure 400 {object} response.ErrorResponse
// @Failure 401 {object} response.ErrorResponse
// @Failure 502 {object} response.ErrorResponse
// @Router /transactions/parse-image [post]
func (h *TransactionHandler) ParseTransactionImage(w http.ResponseWriter, r *http.Request) {
	user, err := GetUserFromContext(r)
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusUnauthorized, "Unauthorized", "parse_transaction_image")
		return
	}

	if h.receiptParseService == nil {
		h.errorHandler.HandleError(w, errors.New("receipt parse service not configured"), http.StatusServiceUnavailable, "AI parser unavailable", "parse_transaction_image")
		return
	}

	const maxUploadSize = 10 << 20 // 10MB
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadSize)
	if err := r.ParseMultipartForm(maxUploadSize); err != nil {
		h.errorHandler.HandleError(w, err, http.StatusBadRequest, "Image too large or invalid multipart form (max 10MB)", "parse_transaction_image")
		return
	}

	file, header, err := r.FormFile("image")
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusBadRequest, "Missing 'image' file field", "parse_transaction_image")
		return
	}
	defer file.Close()

	imageBytes, err := io.ReadAll(io.LimitReader(file, maxUploadSize+1))
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusBadRequest, "Failed to read uploaded image", "parse_transaction_image")
		return
	}
	if len(imageBytes) > maxUploadSize {
		h.errorHandler.HandleError(w, errors.New("file exceeds 10MB"), http.StatusBadRequest, "Image exceeds 10MB limit", "parse_transaction_image")
		return
	}

	mimeType := http.DetectContentType(imageBytes)
	if ct := header.Header.Get("Content-Type"); ct == "image/webp" || ct == "image/png" || ct == "image/jpeg" {
		mimeType = ct
	}
	if mimeType != "image/jpeg" && mimeType != "image/png" && mimeType != "image/webp" {
		h.errorHandler.HandleError(w, errors.New("unsupported image type: "+mimeType), http.StatusBadRequest, "Unsupported image format (use JPEG, PNG, or WebP)", "parse_transaction_image")
		return
	}

	parsed, err := h.receiptParseService.ParseImage(r.Context(), user.ID, imageBytes, mimeType)
	if err != nil {
		h.errorHandler.HandleError(w, err, http.StatusBadGateway, "Failed to analyze image with AI", "parse_transaction_image")
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(ParseTransactionImageEnvelope{
		Status:  http.StatusOK,
		Success: true,
		Data:    *parsed,
	})
}
