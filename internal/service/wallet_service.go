package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/tyha2404/nexo-app-api/internal/constant"

	"github.com/google/uuid"
	"github.com/tyha2404/nexo-app-api/internal/dto"
	"github.com/tyha2404/nexo-app-api/internal/model"
	"github.com/tyha2404/nexo-app-api/internal/repository"
	"github.com/tyha2404/nexo-app-api/internal/util"
)

var (
	ErrWalletNotFound      = repository.ErrWalletNotFound
	ErrSameWalletTransfer  = errors.New("fromWalletId and toWalletId cannot be the same")
	ErrInsufficientBalance = constant.ErrInsufficientBalance
	ErrInvalidTransfer     = fmt.Errorf("transfer amount must be > 0 and fee must not be negative: %w", constant.ErrInvalidInput)
	// ErrAllocationPercentExceeded: a user's wallets may allocate at most 100% in total.
	ErrAllocationPercentExceeded = repository.ErrAllocationPercentExceeded
	ErrWalletNotEmpty            = constant.NewKindError(constant.ErrInvalidInput,
		"Ví vẫn còn số dư. Hãy chuyển tiền sang ví khác (hoặc trả hết dư nợ) rồi mới xóa ví.")
	ErrWalletHasOpenPositions = constant.NewKindError(constant.ErrInvalidInput,
		"Ví đang nắm giữ khoản đầu tư chưa bán / chưa đáo hạn. Hãy chốt các khoản đó trước khi xóa ví.")
	ErrWalletTypeChangeWithBalance = constant.NewKindError(constant.ErrInvalidInput,
		"Đổi ví thường thành thẻ tín dụng (hoặc ngược lại) sẽ đổi nghĩa dấu của số dư. Hãy nhập lại số dư (dư nợ) cùng lúc khi đổi loại.")
	ErrInvalidAllocationPercent = fmt.Errorf("allocationPercent must be between 0 and 100: %w", constant.ErrInvalidInput)
)

// validateAllocationPercent rejects a wallet allocation that would push the
// total of the user's wallets above 100%. excludeWalletID is the wallet being
// updated (its current percent is replaced by percent).
func (s *walletService) validateAllocationPercent(ctx context.Context, userID uuid.UUID, excludeWalletID *uuid.UUID, percent float64) error {
	if percent < 0 || percent > 100 || math.IsNaN(percent) {
		return ErrInvalidAllocationPercent
	}
	if percent == 0 {
		return nil
	}
	others, err := s.repo.SumAllocationPercent(ctx, userID, excludeWalletID)
	if err != nil {
		return err
	}
	if others+percent > 100.0001 {
		return ErrAllocationPercentExceeded
	}
	return nil
}

type WalletService interface {
	CreateWallet(ctx context.Context, userID uuid.UUID, req dto.CreateWalletRequest) (*dto.WalletResponse, error)
	GetWallets(ctx context.Context, userID uuid.UUID) (*dto.WalletSummaryResponse, error)
	GetWalletByID(ctx context.Context, userID uuid.UUID, id uuid.UUID) (*dto.WalletResponse, error)
	UpdateWallet(ctx context.Context, userID uuid.UUID, id uuid.UUID, req dto.UpdateWalletRequest) (*dto.WalletResponse, error)
	DeleteWallet(ctx context.Context, userID uuid.UUID, id uuid.UUID) error
	TransferMoney(ctx context.Context, userID uuid.UUID, req dto.TransferMoneyRequest) (*dto.WalletTransferResponse, error)
	AutoAllocateIncome(ctx context.Context, userID uuid.UUID, req dto.AutoAllocateRequest) (*dto.AutoAllocateResponse, error)
}

type walletService struct {
	repo repository.WalletRepository
}

func NewWalletService(repo repository.WalletRepository) WalletService {
	return &walletService{repo: repo}
}

func (s *walletService) CreateWallet(ctx context.Context, userID uuid.UUID, req dto.CreateWalletRequest) (*dto.WalletResponse, error) {
	currency := model.BaseCurrency
	if req.Currency != "" {
		currency = req.Currency
	}
	isIncluded := true
	if req.IsIncludedInTotal != nil {
		isIncluded = *req.IsIncludedInTotal
	}
	if err := s.validateAllocationPercent(ctx, userID, nil, req.AllocationPercent); err != nil {
		return nil, err
	}

	wallet := &model.Wallet{
		UserID:            userID,
		Name:              req.Name,
		Type:              req.Type,
		Balance:           req.Balance,
		Currency:          currency,
		Icon:              req.Icon,
		JarCategory:       req.JarCategory,
		MaturityDate:      parseWalletDate(req.MaturityDate),
		InterestRate:      positiveRate(req.InterestRate),
		AllocationPercent: req.AllocationPercent,
		IsIncludedInTotal: isIncluded,
		CreditLimit:       req.CreditLimit,
		StatementDay:      req.StatementDay,
		DueDay:            req.DueDay,
		StatementBalance:  req.StatementBalance,
		MinimumPayment:    req.MinimumPayment,
		PreviousBalance:   req.PreviousBalance,
	}

	if err := s.repo.Create(ctx, wallet); err != nil {
		return nil, err
	}

	res := dto.ToWalletResponse(wallet)
	return &res, nil
}

func (s *walletService) GetWallets(ctx context.Context, userID uuid.UUID) (*dto.WalletSummaryResponse, error) {
	wallets, err := s.repo.ListByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}
	summary := dto.SummarizeWallets(wallets)
	if summary.UnlinkedTransactions, err = s.repo.CountUnlinkedTransactions(ctx, userID); err != nil {
		return nil, err
	}
	return summary, nil
}

func (s *walletService) GetWalletByID(ctx context.Context, userID uuid.UUID, id uuid.UUID) (*dto.WalletResponse, error) {
	wallet, err := s.repo.GetByIDForUser(ctx, userID, id)
	if err != nil {
		return nil, err
	}
	res := dto.ToWalletResponse(wallet)
	return &res, nil
}

func (s *walletService) UpdateWallet(ctx context.Context, userID uuid.UUID, id uuid.UUID, req dto.UpdateWalletRequest) (*dto.WalletResponse, error) {
	wallet, err := s.repo.GetByIDForUser(ctx, userID, id)
	if err != nil {
		return nil, err
	}

	if req.Name != nil {
		wallet.Name = *req.Name
	}
	if req.Type != nil {
		// A credit card's balance is negative while owed, so turning a wallet into
		// (or out of) a card flips what its balance means. That is fine when the
		// request restates the balance, but not when the old one is carried over.
		if (wallet.Type == model.WalletTypeCredit) != (*req.Type == model.WalletTypeCredit) &&
			wallet.Balance != 0 && req.Balance == nil {
			return nil, ErrWalletTypeChangeWithBalance
		}
		wallet.Type = *req.Type
	}
	if req.Balance != nil {
		wallet.Balance = *req.Balance
	}
	if req.Currency != nil {
		wallet.Currency = *req.Currency
	}
	if req.Icon != nil {
		wallet.Icon = *req.Icon
	}
	if req.JarCategory != nil {
		wallet.JarCategory = req.JarCategory
	}
	if req.MaturityDate != nil {
		wallet.MaturityDate = parseWalletDate(req.MaturityDate)
	}
	if req.InterestRate != nil {
		wallet.InterestRate = positiveRate(req.InterestRate)
	}
	if req.AllocationPercent != nil {
		if err := s.validateAllocationPercent(ctx, userID, &wallet.ID, *req.AllocationPercent); err != nil {
			return nil, err
		}
		wallet.AllocationPercent = *req.AllocationPercent
	}
	if req.IsIncludedInTotal != nil {
		wallet.IsIncludedInTotal = *req.IsIncludedInTotal
	}
	if req.CreditLimit != nil {
		wallet.CreditLimit = req.CreditLimit
	}
	if req.StatementDay != nil {
		wallet.StatementDay = req.StatementDay
	}
	if req.DueDay != nil {
		wallet.DueDay = req.DueDay
	}
	if req.StatementBalance != nil {
		wallet.StatementBalance = req.StatementBalance
	}
	if req.MinimumPayment != nil {
		wallet.MinimumPayment = req.MinimumPayment
	}
	if req.PreviousBalance != nil {
		wallet.PreviousBalance = req.PreviousBalance
	}

	if err := s.repo.Update(ctx, wallet, req.Balance != nil); err != nil {
		return nil, err
	}

	res := dto.ToWalletResponse(wallet)
	return &res, nil
}

func (s *walletService) DeleteWallet(ctx context.Context, userID uuid.UUID, id uuid.UUID) error {
	wallet, err := s.repo.GetByIDForUser(ctx, userID, id)
	if err != nil {
		return err
	}
	// Deleting a wallet that still holds money would silently drop it from the
	// net worth; make the user move or settle it first.
	if math.Abs(wallet.Balance) >= 0.005 {
		return ErrWalletNotEmpty
	}
	open, err := s.repo.CountOpenPositions(ctx, userID, id)
	if err != nil {
		return err
	}
	if open > 0 {
		return ErrWalletHasOpenPositions
	}
	return s.repo.Delete(ctx, userID, id)
}

func (s *walletService) TransferMoney(ctx context.Context, userID uuid.UUID, req dto.TransferMoneyRequest) (*dto.WalletTransferResponse, error) {
	if req.FromWalletID == req.ToWalletID {
		return nil, ErrSameWalletTransfer
	}
	// Enforced here too, not only by DTO validation (other callers, e.g. AI tools).
	if req.Fee < 0 || req.Amount <= 0 || math.IsNaN(req.Fee) || math.IsNaN(req.Amount) {
		return nil, ErrInvalidTransfer
	}

	transferDate := util.Now()
	if req.TransferDate != nil && !req.TransferDate.IsZero() {
		transferDate = req.TransferDate.Time
	}

	transfer := &model.WalletTransfer{
		UserID:       userID,
		FromWalletID: req.FromWalletID,
		ToWalletID:   req.ToWalletID,
		Amount:       req.Amount,
		Fee:          req.Fee,
		Note:         req.Note,
		TransferDate: transferDate,
	}

	if err := s.repo.TransferMoney(ctx, transfer); err != nil {
		return nil, err
	}

	return &dto.WalletTransferResponse{
		ID:           transfer.ID,
		UserID:       transfer.UserID,
		FromWalletID: transfer.FromWalletID,
		ToWalletID:   transfer.ToWalletID,
		Amount:       transfer.Amount,
		Fee:          transfer.Fee,
		Note:         transfer.Note,
		TransferDate: transfer.TransferDate.Format(time.DateOnly),
		CreatedAt:    transfer.CreatedAt.Format(time.RFC3339),
	}, nil
}

func (s *walletService) AutoAllocateIncome(ctx context.Context, userID uuid.UUID, req dto.AutoAllocateRequest) (*dto.AutoAllocateResponse, error) {
	alloc, err := s.repo.AutoAllocateIncome(ctx, userID, req.SourceWalletID, req.IncomeAmount)
	if err != nil {
		return nil, err
	}
	res := &dto.AutoAllocateResponse{
		IncomeAmount:   req.IncomeAmount,
		Allocations:    make([]dto.AllocatedWalletDetail, 0, len(alloc.Allocations)),
		TotalAllocated: alloc.TotalAllocated,
	}
	if req.SourceWalletID != uuid.Nil {
		source := req.SourceWalletID
		res.SourceWalletID = &source
	}
	for _, a := range alloc.Allocations {
		res.Allocations = append(res.Allocations, dto.AllocatedWalletDetail{
			WalletID: a.WalletID, WalletName: a.WalletName, AllocationPercent: a.AllocationPercent,
			AllocatedAmount: a.AllocatedAmount, NewBalance: a.NewBalance,
		})
	}
	return res, nil
}

// parseWalletDate parses a YYYY-MM-DD request value; nil or "" means no date.
func parseWalletDate(v *string) *time.Time {
	if v == nil || *v == "" {
		return nil
	}
	t, err := time.ParseInLocation(time.DateOnly, *v, util.AppLocation())
	if err != nil {
		return nil // already rejected by request validation
	}
	return &t
}

// positiveRate maps 0 (or nil) to "no rate".
func positiveRate(v *float64) *float64 {
	if v == nil || *v <= 0 {
		return nil
	}
	return v
}
