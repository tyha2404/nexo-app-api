package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/tyha2404/nexo-app-api/internal/constant"
	"github.com/tyha2404/nexo-app-api/internal/dto"
	"github.com/tyha2404/nexo-app-api/internal/model"
	"github.com/tyha2404/nexo-app-api/internal/repository"
	"github.com/tyha2404/nexo-app-api/internal/util"
)

type TransactionService interface {
	CreateTransaction(ctx context.Context, userID uuid.UUID, req dto.CreateTransactionRequest) (*dto.TransactionResponse, error)
	GetTransaction(ctx context.Context, userID, id uuid.UUID) (*dto.TransactionResponse, error)
	ListTransactions(ctx context.Context, userID uuid.UUID, page, limit int, filters map[string]interface{}) ([]dto.TransactionResponse, int64, *dto.TransactionSummaryDTO, error)
	UpdateTransaction(ctx context.Context, userID, id uuid.UUID, req dto.UpdateTransactionRequest) (*dto.TransactionResponse, error)
	DeleteTransaction(ctx context.Context, userID, id uuid.UUID) error
	// RestoreTransaction undoes a delete (soft delete) and returns the
	// restored transaction.
	RestoreTransaction(ctx context.Context, userID, id uuid.UUID) (*dto.TransactionResponse, error)
	// ListTags returns the user's tags with usage totals, most recent first.
	ListTags(ctx context.Context, userID uuid.UUID) ([]dto.TagSummary, error)
}

type transactionService struct {
	transactionRepo repository.TransactionRepository
	categoryRepo    repository.CategoryRepo
	budgetRepo      repository.BudgetRepository
	alertRepo       repository.AlertRepository
	walletRepo      repository.WalletRepository
}

func NewTransactionService(
	transactionRepo repository.TransactionRepository,
	categoryRepo repository.CategoryRepo,
	budgetRepo repository.BudgetRepository,
	alertRepo repository.AlertRepository,
	walletRepo repository.WalletRepository,
) TransactionService {
	s := &transactionService{
		transactionRepo: transactionRepo,
		categoryRepo:    categoryRepo,
		budgetRepo:      budgetRepo,
		alertRepo:       alertRepo,
		walletRepo:      walletRepo,
	}
	return s
}

// ensureWalletOwned verifies the wallet exists and belongs to the user. The
// repository re-checks ownership inside the DB transaction that moves the balance.
func (s *transactionService) ensureWalletOwned(ctx context.Context, userID uuid.UUID, walletID *uuid.UUID) error {
	if walletID == nil || *walletID == uuid.Nil {
		return nil
	}
	_, err := s.walletRepo.GetByIDForUser(ctx, userID, *walletID)
	return err
}

// errHoldingWalletInvalid: the holding wallet of an investment must be a stock /
// CD / other-asset wallet, different from the wallet the cash came from.
var errHoldingWalletInvalid = fmt.Errorf("investmentWalletId must be a CD, stock or other-asset wallet and differ from walletId: %w", constant.ErrInvalidInput)

// validateHoldingWallet checks an INVESTMENT's holding wallet (the user's own,
// in the investment group, not the cash wallet). A nil id is fine.
func (s *transactionService) validateHoldingWallet(ctx context.Context, userID uuid.UUID, holdingID, cashID *uuid.UUID) error {
	if holdingID == nil || *holdingID == uuid.Nil {
		return nil
	}
	w, err := s.walletRepo.GetByIDForUser(ctx, userID, *holdingID)
	if err != nil {
		return err
	}
	if w.Type.Group() != model.WalletGroupInvestment || (cashID != nil && *cashID == *holdingID) {
		return errHoldingWalletInvalid
	}
	return nil
}

// errTransactionCategoryTypeMismatch: a transaction must have the type of its
// category (a 400 through constant.ErrInvalidInput).
var errTransactionCategoryTypeMismatch = fmt.Errorf("transaction type does not match category type: %w", constant.ErrInvalidInput)

func (s *transactionService) CreateTransaction(ctx context.Context, userID uuid.UUID, req dto.CreateTransactionRequest) (*dto.TransactionResponse, error) {
	// Verify category exists and belongs to user
	category, err := s.categoryRepo.GetByIDForUser(ctx, userID, req.CategoryID)
	if err != nil {
		return nil, categoryLookupError(err)
	}

	if string(category.Type) != string(req.Type) {
		return nil, errTransactionCategoryTypeMismatch
	}

	if err := s.ensureWalletOwned(ctx, userID, req.WalletID); err != nil {
		return nil, err
	}

	// Only an INVESTMENT has a holding wallet; for other types the field is ignored.
	holdingID := req.InvestmentWalletID
	if req.Type != string(model.TransactionTypeInvestment) || (holdingID != nil && *holdingID == uuid.Nil) {
		holdingID = nil
	}
	if err := s.validateHoldingWallet(ctx, userID, holdingID, req.WalletID); err != nil {
		return nil, err
	}

	transaction := &model.Transaction{
		UserID:             userID,
		CategoryID:         req.CategoryID,
		WalletID:           req.WalletID,
		InvestmentWalletID: holdingID,
		Amount:             req.Amount,
		Type:               model.TransactionType(req.Type),
		Description:        req.Description,
		ReceiptURL:         req.ReceiptURL,
		Tags:               NormalizeTags(req.Tags),
		TransactionDate:    req.TransactionDate.Time,
	}

	if transaction.Type == model.TransactionTypeInvestment {
		status := model.InvestmentStatusHolding
		if req.Status != nil {
			status = model.InvestmentStatus(*req.Status)
		}
		transaction.Status = &status
		transaction.RealizedPnL = req.RealizedPnL
		if status == model.InvestmentStatusHolding {
			zero := 0.0
			transaction.RealizedPnL = &zero
		}
	}

	if err := s.transactionRepo.Create(ctx, transaction); err != nil {
		return nil, err
	}

	transaction.Category = category

	// Auto check budget alert if transaction is Expense
	if transaction.Type == model.TransactionTypeExpense {
		s.checkBudgetLimit(ctx, userID, req.CategoryID, req.TransactionDate.Time)
	}

	return s.toResponse(transaction), nil
}

func (s *transactionService) GetTransaction(ctx context.Context, userID, id uuid.UUID) (*dto.TransactionResponse, error) {
	transaction, err := s.transactionRepo.GetByIDForUser(ctx, userID, id)
	if err != nil {
		return nil, err
	}

	return s.toResponse(transaction), nil
}

func (s *transactionService) ListTransactions(ctx context.Context, userID uuid.UUID, page, limit int, filters map[string]interface{}) ([]dto.TransactionResponse, int64, *dto.TransactionSummaryDTO, error) {
	offset := (page - 1) * limit
	transactions, total, err := s.transactionRepo.ListByUserID(ctx, userID, limit, offset, filters)
	if err != nil {
		return nil, 0, nil, err
	}

	sum, err := s.transactionRepo.GetSummaryByUserID(ctx, userID, filters)
	if err != nil {
		return nil, 0, nil, err
	}

	var responses []dto.TransactionResponse
	for _, t := range transactions {
		responses = append(responses, *s.toResponse(&t))
	}

	summary := &dto.TransactionSummaryDTO{
		SumAmount:           sum.SumAmount,
		SumAmountForAverage: sum.SumAmountForAverage,
		Total:               sum.Total,
		HoldingAmount:       sum.HoldingAmount,
		HoldingCount:        sum.HoldingCount,
		RealizedPnL:         sum.RealizedPnL,
	}

	return responses, total, summary, nil
}

func (s *transactionService) UpdateTransaction(ctx context.Context, userID, id uuid.UUID, req dto.UpdateTransactionRequest) (*dto.TransactionResponse, error) {
	transaction, err := s.transactionRepo.GetByIDForUser(ctx, userID, id)
	if err != nil {
		return nil, err
	}

	if req.CategoryID != nil {
		category, err := s.categoryRepo.GetByIDForUser(ctx, userID, *req.CategoryID)
		if err != nil {
			return nil, categoryLookupError(err)
		}

		expectedType := transaction.Type
		if req.Type != nil {
			expectedType = model.TransactionType(*req.Type)
		}
		if string(category.Type) != string(expectedType) {
			return nil, errTransactionCategoryTypeMismatch
		}

		transaction.CategoryID = *req.CategoryID
		transaction.Category = category
	} else if req.Type != nil {
		category, err := s.categoryRepo.GetByIDForUser(ctx, userID, transaction.CategoryID)
		if err == nil {
			if string(category.Type) != *req.Type {
				return nil, errTransactionCategoryTypeMismatch
			}
		}
	}

	if req.WalletID != nil {
		if transaction.WalletID == nil || *transaction.WalletID != *req.WalletID {
			if err := s.ensureWalletOwned(ctx, userID, req.WalletID); err != nil {
				return nil, err
			}
		}
		transaction.WalletID = req.WalletID
	}
	if req.Amount != nil {
		transaction.Amount = *req.Amount
	}
	if req.Type != nil {
		transaction.Type = model.TransactionType(*req.Type)
	}
	if req.InvestmentWalletID != nil {
		transaction.InvestmentWalletID = req.InvestmentWalletID
		if *req.InvestmentWalletID == uuid.Nil {
			transaction.InvestmentWalletID = nil
		}
	}
	// Only an INVESTMENT has a holding wallet; changing the type away drops it.
	if transaction.Type != model.TransactionTypeInvestment {
		transaction.InvestmentWalletID = nil
	}
	if err := s.validateHoldingWallet(ctx, userID, transaction.InvestmentWalletID, transaction.WalletID); err != nil {
		return nil, err
	}
	if req.Status != nil {
		st := model.InvestmentStatus(*req.Status)
		transaction.Status = &st
	}
	if req.RealizedPnL != nil {
		transaction.RealizedPnL = req.RealizedPnL
	}
	if req.Description != nil {
		transaction.Description = req.Description
	}
	if req.ReceiptURL != nil {
		transaction.ReceiptURL = req.ReceiptURL
	}
	if req.Tags != nil {
		transaction.Tags = NormalizeTags(*req.Tags)
	}
	if req.TransactionDate != nil {
		transaction.TransactionDate = req.TransactionDate.Time
	}

	if err := s.transactionRepo.Update(ctx, transaction); err != nil {
		return nil, err
	}

	// Trigger budget limit verification if transaction is an Expense
	if transaction.Type == model.TransactionTypeExpense {
		s.checkBudgetLimit(ctx, userID, transaction.CategoryID, transaction.TransactionDate)
	}

	return s.toResponse(transaction), nil
}

func (s *transactionService) DeleteTransaction(ctx context.Context, userID, id uuid.UUID) error {
	return s.transactionRepo.Delete(ctx, userID, id)
}

func (s *transactionService) RestoreTransaction(ctx context.Context, userID, id uuid.UUID) (*dto.TransactionResponse, error) {
	if err := s.transactionRepo.Restore(ctx, userID, id); err != nil {
		return nil, err
	}
	return s.GetTransaction(ctx, userID, id)
}

func (s *transactionService) ListTags(ctx context.Context, userID uuid.UUID) ([]dto.TagSummary, error) {
	rows, err := s.transactionRepo.ListTags(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]dto.TagSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, dto.TagSummary{
			Name:         row.Name,
			Count:        row.Count,
			TotalExpense: row.TotalExpense,
			TotalIncome:  row.TotalIncome,
			LastUsed:     row.LastUsed.Format(time.DateOnly),
		})
	}
	return out, nil
}

// NormalizeTags trims each tag, collapses inner whitespace, drops a leading
// '#', removes empty ones and de-duplicates case-insensitively (the first
// spelling wins). Order is kept. Length/count limits are validated on the DTO.
func NormalizeTags(tags []string) model.StringArray {
	out := model.StringArray{}
	seen := make(map[string]bool, len(tags))
	for _, tag := range tags {
		tag = strings.Join(strings.Fields(strings.TrimPrefix(strings.TrimSpace(tag), "#")), " ")
		key := strings.ToLower(tag)
		if tag == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, tag)
	}
	return out
}

func (s *transactionService) toResponse(t *model.Transaction) *dto.TransactionResponse {
	var categoryName string
	if t.Category != nil {
		categoryName = t.Category.Name
	}

	var deletedAt *string
	if t.DeletedAt.Valid {
		formatted := t.DeletedAt.Time.Format(time.RFC3339)
		deletedAt = &formatted
	}

	var statusStr *string
	if t.Status != nil {
		st := string(*t.Status)
		statusStr = &st
	}

	return &dto.TransactionResponse{
		ID:                 t.ID,
		UserID:             t.UserID,
		CategoryID:         t.CategoryID,
		CategoryName:       categoryName,
		WalletID:           t.WalletID,
		InvestmentWalletID: t.InvestmentWalletID,
		Amount:             t.Amount,
		Type:               string(t.Type),
		Status:             statusStr,
		RealizedPnL:        t.RealizedPnL,
		Description:        t.Description,
		ReceiptURL:         t.ReceiptURL,
		Tags:               append([]string{}, t.Tags...),
		TransactionDate:    t.TransactionDate.Format(time.DateOnly),
		CreatedAt:          t.CreatedAt.Format(time.RFC3339),
		UpdatedAt:          t.UpdatedAt.Format(time.RFC3339),
		DeletedAt:          deletedAt,
	}
}

func (s *transactionService) checkBudgetLimit(ctx context.Context, userID, categoryID uuid.UUID, transactionDate time.Time) {
	budget, err := s.budgetRepo.GetByCategoryAndPeriod(ctx, userID, categoryID, transactionDate)
	if err != nil || budget == nil {
		return // No budget configured for this category/time
	}

	var start, end time.Time
	if budget.Amount <= 0 {
		return
	}
	start, end = budgetSpendWindow(budget, transactionDate)

	filters := map[string]interface{}{
		"type":       string(model.TransactionTypeExpense),
		"categoryId": categoryID.String(),
		"startDate":  start.Format(time.DateOnly),
		"endDate":    end.Format(time.DateOnly),
	}

	spent, err := s.transactionRepo.GetSummaryByUserID(ctx, userID, filters)
	if err != nil {
		return
	}
	totalExpense := spent.SumAmount

	var alertType string
	var message string
	ratio := totalExpense / budget.Amount
	if ratio >= 1.0 {
		alertType = model.AlertTypeOverLimit
		message = "Bạn đã vượt hạn mức chi tiêu của danh mục này!"
	} else if ratio >= 0.8 {
		alertType = model.AlertTypeApproachingLimit
		message = "Chi tiêu của bạn đã đạt trên 80% ngân sách danh mục này."
	}

	if alertType != "" {
		alert := &model.Alert{
			UserID:    userID,
			BudgetID:  budget.ID,
			AlertType: alertType,
			Message:   message,
		}
		if _, err := s.alertRepo.Create(ctx, alert); err != nil {
			return
		}
	}
}

// categoryLookupError maps a failed user-scoped category lookup: a category that
// does not exist or belongs to another user is a 404 ("category not found"),
// anything else (DB failure) is returned as is.
func categoryLookupError(err error) error {
	if errors.Is(err, constant.ErrNotFound) {
		return fmt.Errorf("category %w", constant.ErrNotFound)
	}
	return err
}

// budgetSpendWindow returns the inclusive [start, end] dates of the budget period
// containing transactionDate. Month/year boundaries use the app timezone
// (util.AppLocation), never the server's or the parsed value's location.
func budgetSpendWindow(budget *model.Budget, transactionDate time.Time) (time.Time, time.Time) {
	switch budget.PeriodType {
	case model.BudgetPeriodMonthly:
		start, next := util.MonthRange(transactionDate)
		return start, next.Add(-time.Nanosecond)
	case model.BudgetPeriodYearly:
		y := transactionDate.In(util.AppLocation()).Year()
		start := time.Date(y, 1, 1, 0, 0, 0, 0, util.AppLocation())
		return start, start.AddDate(1, 0, 0).Add(-time.Nanosecond)
	default:
		start := budget.PeriodStart
		return start, start.AddDate(0, 1, 0)
	}
}
