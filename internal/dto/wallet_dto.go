package dto

import (
	"math"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/tyha2404/nexo-app-api/internal/model"
)

type CreateWalletRequest struct {
	Name        string           `json:"name" example:"Ví Tiền mặt" validate:"required,min=1,max=100"`
	Type        model.WalletType `json:"type" example:"CASH" validate:"required,oneof=CASH BANK E_WALLET SAVINGS CREDIT JAR CD STOCK OTHER_ASSET"`
	Balance     float64          `json:"balance" example:"1000000"`
	Currency    string           `json:"currency" example:"VND"`
	Icon        string           `json:"icon" example:"💵"`
	JarCategory *string          `json:"jarCategory,omitempty" example:"NEC"`
	// MaturityDate (YYYY-MM-DD) and InterestRate (% per year) of a term deposit / CD.
	MaturityDate      *string  `json:"maturityDate,omitempty" example:"2027-06-30" validate:"omitempty,datetime=2006-01-02"`
	InterestRate      *float64 `json:"interestRate,omitempty" example:"5.2" validate:"omitempty,gte=0,lte=100"`
	AllocationPercent float64  `json:"allocationPercent" example:"50.0" validate:"gte=0,lte=100"`
	IsIncludedInTotal *bool    `json:"isIncludedInTotal,omitempty"`
	CreditLimit       *float64 `json:"creditLimit,omitempty" example:"30000000" validate:"omitempty,gte=0"`
	StatementDay      *int     `json:"statementDay,omitempty" example:"20" validate:"omitempty,gte=1,lte=31"`
	DueDay            *int     `json:"dueDay,omitempty" example:"5" validate:"omitempty,gte=1,lte=31"`
	StatementBalance  *float64 `json:"statementBalance,omitempty" example:"5000000" validate:"omitempty,gte=0"`
	MinimumPayment    *float64 `json:"minimumPayment,omitempty" example:"250000" validate:"omitempty,gte=0"`
	PreviousBalance   *float64 `json:"previousBalance,omitempty" example:"0" validate:"omitempty,gte=0"`
}

type UpdateWalletRequest struct {
	Name        *string           `json:"name,omitempty" example:"Ví Tiền mặt" validate:"omitempty,min=1,max=100"`
	Type        *model.WalletType `json:"type,omitempty" example:"CASH" validate:"omitempty,oneof=CASH BANK E_WALLET SAVINGS CREDIT JAR CD STOCK OTHER_ASSET"`
	Balance     *float64          `json:"balance,omitempty" example:"1000000"`
	Currency    *string           `json:"currency,omitempty" example:"VND"`
	Icon        *string           `json:"icon,omitempty" example:"💵"`
	JarCategory *string           `json:"jarCategory,omitempty" example:"NEC"`
	// MaturityDate replaces the date ("" clears it); InterestRate replaces the rate (0 clears it).
	MaturityDate      *string  `json:"maturityDate,omitempty" example:"2027-06-30" validate:"omitempty,datetime=2006-01-02"`
	InterestRate      *float64 `json:"interestRate,omitempty" example:"5.2" validate:"omitempty,gte=0,lte=100"`
	AllocationPercent *float64 `json:"allocationPercent,omitempty" example:"50.0" validate:"omitempty,gte=0,lte=100"`
	IsIncludedInTotal *bool    `json:"isIncludedInTotal,omitempty"`
	CreditLimit       *float64 `json:"creditLimit,omitempty" example:"30000000" validate:"omitempty,gte=0"`
	StatementDay      *int     `json:"statementDay,omitempty" example:"20" validate:"omitempty,gte=1,lte=31"`
	DueDay            *int     `json:"dueDay,omitempty" example:"5" validate:"omitempty,gte=1,lte=31"`
	StatementBalance  *float64 `json:"statementBalance,omitempty" example:"5000000" validate:"omitempty,gte=0"`
	MinimumPayment    *float64 `json:"minimumPayment,omitempty" example:"250000" validate:"omitempty,gte=0"`
	PreviousBalance   *float64 `json:"previousBalance,omitempty" example:"0" validate:"omitempty,gte=0"`
}

type TransferMoneyRequest struct {
	FromWalletID uuid.UUID   `json:"fromWalletId" validate:"required,uuid"`
	ToWalletID   uuid.UUID   `json:"toWalletId" validate:"required,uuid"`
	Amount       float64     `json:"amount" validate:"required,gt=0"`
	Fee          float64     `json:"fee" validate:"gte=0"`
	Note         *string     `json:"note,omitempty"`
	TransferDate *CustomTime `json:"transferDate,omitempty"`
}

type AutoAllocateRequest struct {
	SourceWalletID uuid.UUID              `json:"sourceWalletId,omitempty" validate:"omitempty,uuid"`
	IncomeAmount   float64                `json:"incomeAmount" validate:"required,gt=0"`
	Preset         model.AllocationPreset `json:"preset,omitempty" example:"50_30_20"`
}

type AllocatedWalletDetail struct {
	WalletID          uuid.UUID `json:"walletId"`
	WalletName        string    `json:"walletName"`
	AllocationPercent float64   `json:"allocationPercent"`
	AllocatedAmount   float64   `json:"allocatedAmount"`
	NewBalance        float64   `json:"newBalance"`
}

type AutoAllocateResponse struct {
	SourceWalletID *uuid.UUID              `json:"sourceWalletId,omitempty"`
	IncomeAmount   float64                 `json:"incomeAmount"`
	Allocations    []AllocatedWalletDetail `json:"allocations"`
	TotalAllocated float64                 `json:"totalAllocated"`
}

type WalletResponse struct {
	ID                uuid.UUID        `json:"id"`
	UserID            uuid.UUID        `json:"userId"`
	Name              string           `json:"name"`
	Type              model.WalletType `json:"type"`
	Balance           float64          `json:"balance"`
	Currency          string           `json:"currency"`
	Icon              string           `json:"icon"`
	JarCategory       *string          `json:"jarCategory,omitempty"`
	MaturityDate      *string          `json:"maturityDate,omitempty"`
	InterestRate      *float64         `json:"interestRate,omitempty"`
	AllocationPercent float64          `json:"allocationPercent"`
	IsIncludedInTotal bool             `json:"isIncludedInTotal"`
	CreditLimit       *float64         `json:"creditLimit,omitempty"`
	StatementDay      *int             `json:"statementDay,omitempty"`
	DueDay            *int             `json:"dueDay,omitempty"`
	StatementBalance  *float64         `json:"statementBalance,omitempty"`
	MinimumPayment    *float64         `json:"minimumPayment,omitempty"`
	PreviousBalance   *float64         `json:"previousBalance,omitempty"`
	AvailableCredit   *float64         `json:"availableCredit,omitempty"`
	OutstandingDebt   *float64         `json:"outstandingDebt,omitempty"`
	CreatedAt         string           `json:"createdAt"`
	UpdatedAt         string           `json:"updatedAt"`
}

func ToWalletResponse(w *model.Wallet) WalletResponse {
	resp := WalletResponse{
		ID:                w.ID,
		UserID:            w.UserID,
		Name:              w.Name,
		Type:              w.Type,
		Balance:           w.Balance,
		Currency:          w.Currency,
		Icon:              w.Icon,
		JarCategory:       w.JarCategory,
		InterestRate:      w.InterestRate,
		AllocationPercent: w.AllocationPercent,
		IsIncludedInTotal: w.IsIncludedInTotal,
		CreditLimit:       w.CreditLimit,
		StatementDay:      w.StatementDay,
		DueDay:            w.DueDay,
		StatementBalance:  w.StatementBalance,
		MinimumPayment:    w.MinimumPayment,
		PreviousBalance:   w.PreviousBalance,
		CreatedAt:         w.CreatedAt.Format(time.RFC3339),
		UpdatedAt:         w.UpdatedAt.Format(time.RFC3339),
	}

	if w.MaturityDate != nil {
		d := w.MaturityDate.Format(time.DateOnly)
		resp.MaturityDate = &d
	}

	if w.Type == model.WalletTypeCredit {
		debt := w.Balance
		if debt < 0 {
			debt = -debt
		}
		resp.OutstandingDebt = &debt

		if w.CreditLimit != nil && *w.CreditLimit > 0 {
			avail := *w.CreditLimit + w.Balance
			if avail < 0 {
				avail = 0
			}
			resp.AvailableCredit = &avail
		}

		// Calculate default statement balance and minimum payment if not explicitly configured
		if resp.StatementBalance == nil || *resp.StatementBalance == 0 {
			if debt > 0 {
				resp.StatementBalance = &debt
			}
		}

		if resp.MinimumPayment == nil || *resp.MinimumPayment == 0 {
			if resp.StatementBalance != nil && *resp.StatementBalance > 0 {
				minPay := *resp.StatementBalance * 0.05 // 5% standard minimum payment
				if minPay < 50000 && *resp.StatementBalance >= 50000 {
					minPay = 50000
				}
				resp.MinimumPayment = &minPay
			}
		}
	}

	return resp
}

type WalletTransferResponse struct {
	ID           uuid.UUID `json:"id"`
	UserID       uuid.UUID `json:"userId"`
	FromWalletID uuid.UUID `json:"fromWalletId"`
	ToWalletID   uuid.UUID `json:"toWalletId"`
	Amount       float64   `json:"amount"`
	Fee          float64   `json:"fee"`
	Note         *string   `json:"note,omitempty"`
	TransferDate string    `json:"transferDate"`
	CreatedAt    string    `json:"createdAt"`
}

type WalletSummaryResponse struct {
	// TotalBalance sums only wallets in BaseCurrency (VND) that are included in total.
	TotalBalance float64 `json:"totalBalance"`
	// BaseCurrency is the currency of TotalBalance.
	BaseCurrency string `json:"baseCurrency" example:"VND"`
	// TotalsByCurrency sums included wallets per currency (no FX conversion).
	TotalsByCurrency map[string]float64 `json:"totalsByCurrency"`
	Wallets          []WalletResponse   `json:"wallets"`
	TotalWallets     int                `json:"totalWallets"`
	Breakdown        WalletBreakdown    `json:"breakdown"`
	// UnlinkedTransactions counts transactions with no wallet: they never moved a
	// wallet balance, so balances can drift from reality while this is > 0.
	UnlinkedTransactions int64 `json:"unlinkedTransactions"`
}

// BalanceShare is one slice of the wallet-balance breakdown.
type BalanceShare struct {
	// Key is the wallet id (ByWallet) or the model.WalletGroup (ByGroup).
	Key     string  `json:"key"`
	Label   string  `json:"label"`
	Balance float64 `json:"balance"`
	// Percent is Balance / TotalAssets * 100 (0 when there are no assets).
	Percent float64 `json:"percent"`
	// Count is how many wallets are in the slice.
	Count int `json:"count"`
}

// CreditSummary totals the user's credit cards (a liability, never an asset).
type CreditSummary struct {
	Cards int `json:"cards"`
	// TotalLimit sums the limits of the cards that have one.
	TotalLimit float64 `json:"totalLimit"`
	// TotalDebt is what is owed across the cards.
	TotalDebt float64 `json:"totalDebt"`
	// AvailableCredit is the unused limit of the cards that have a limit.
	AvailableCredit float64 `json:"availableCredit"`
}

// WalletBreakdown splits the base-currency balance. Only wallets in
// BaseCurrency that are included in the total count. Assets are every
// non-credit wallet with a positive balance, grouped by model.WalletGroup
// (available / savings / investment); credit cards are reported in
// Credit and subtracted in NetWorth.
type WalletBreakdown struct {
	TotalAssets float64 `json:"totalAssets"`
	TotalDebt   float64 `json:"totalDebt"`
	// Overdrawn is the sum of the negative balances of non-credit wallets (an
	// unrecorded income, usually). It is subtracted in NetWorth and listed in
	// OverdrawnWallets so it never silently disappears.
	Overdrawn        float64        `json:"overdrawn"`
	OverdrawnWallets []BalanceShare `json:"overdrawnWallets"`
	// NetWorth = TotalAssets - TotalDebt - Overdrawn.
	NetWorth float64        `json:"netWorth"`
	ByWallet []BalanceShare `json:"byWallet"`
	// ByGroup lists the groups that hold money, biggest first.
	ByGroup []BalanceShare `json:"byGroup"`
	// Investment splits the INVESTMENT group by wallet type (CD, STOCK, OTHER_ASSET),
	// biggest first; Key is the wallet type and Percent is of TotalAssets.
	Investment []BalanceShare `json:"investment"`
	Credit     CreditSummary  `json:"credit"`
}

var walletGroupLabels = map[model.WalletGroup]string{
	model.WalletGroupAvailable:  "Khả dụng",
	model.WalletGroupSavings:    "Tiết kiệm",
	model.WalletGroupInvestment: "Đầu tư",
}

var walletInvestmentLabels = map[model.WalletType]string{
	model.WalletTypeCD:         "Chứng chỉ tiền gửi",
	model.WalletTypeStock:      "Cổ phiếu / quỹ",
	model.WalletTypeOtherAsset: "Tài sản khác",
}

func buildWalletBreakdown(wallets []model.Wallet) WalletBreakdown {
	b := WalletBreakdown{ByWallet: []BalanceShare{}, ByGroup: []BalanceShare{}, Investment: []BalanceShare{}, OverdrawnWallets: []BalanceShare{}}
	investIdx := map[model.WalletType]int{}
	groupIdx := map[model.WalletGroup]int{}
	for i := range wallets {
		w := &wallets[i]
		if !w.IsIncludedInTotal {
			continue
		}
		cur := strings.ToUpper(strings.TrimSpace(w.Currency))
		if cur != "" && cur != model.BaseCurrency {
			continue
		}
		group := w.Type.Group()
		if group == model.WalletGroupCredit {
			b.Credit.Cards++
			if w.Balance < 0 {
				b.Credit.TotalDebt += -w.Balance
			}
			if w.CreditLimit != nil && *w.CreditLimit > 0 {
				b.Credit.TotalLimit += *w.CreditLimit
				if avail := *w.CreditLimit + w.Balance; avail > 0 {
					b.Credit.AvailableCredit += avail
				}
			}
			continue
		}
		if w.Balance < 0 {
			b.Overdrawn += -w.Balance
			b.OverdrawnWallets = append(b.OverdrawnWallets, BalanceShare{Key: w.ID.String(), Label: w.Name, Balance: w.Balance, Count: 1})
			continue
		}
		if w.Balance == 0 {
			continue
		}
		b.TotalAssets += w.Balance
		b.ByWallet = append(b.ByWallet, BalanceShare{Key: w.ID.String(), Label: w.Name, Balance: w.Balance, Count: 1})
		if group == model.WalletGroupInvestment {
			if i, ok := investIdx[w.Type]; ok {
				b.Investment[i].Balance += w.Balance
				b.Investment[i].Count++
			} else {
				investIdx[w.Type] = len(b.Investment)
				b.Investment = append(b.Investment, BalanceShare{Key: string(w.Type), Label: walletInvestmentLabels[w.Type], Balance: w.Balance, Count: 1})
			}
		}
		if i, ok := groupIdx[group]; ok {
			b.ByGroup[i].Balance += w.Balance
			b.ByGroup[i].Count++
		} else {
			groupIdx[group] = len(b.ByGroup)
			b.ByGroup = append(b.ByGroup, BalanceShare{Key: string(group), Label: walletGroupLabels[group], Balance: w.Balance, Count: 1})
		}
	}
	b.TotalDebt = b.Credit.TotalDebt
	b.NetWorth = b.TotalAssets - b.TotalDebt - b.Overdrawn
	fill := func(list []BalanceShare) {
		sort.SliceStable(list, func(i, j int) bool { return list[i].Balance > list[j].Balance })
		for i := range list {
			if b.TotalAssets > 0 {
				list[i].Percent = math.Round(list[i].Balance/b.TotalAssets*10000) / 100
			}
		}
	}
	fill(b.ByWallet)
	fill(b.ByGroup)
	fill(b.Investment)
	return b
}

// SummarizeWallets builds the wallet summary. Balances in different currencies
// are never added together (there is no FX conversion): TotalBalance only sums
// included wallets in model.BaseCurrency (an empty currency counts as VND, the
// column default), and TotalsByCurrency reports every currency separately.
func SummarizeWallets(wallets []model.Wallet) *WalletSummaryResponse {
	totals := make(map[string]float64)
	responses := make([]WalletResponse, 0, len(wallets))
	for i := range wallets {
		w := &wallets[i]
		if w.IsIncludedInTotal {
			currency := strings.ToUpper(strings.TrimSpace(w.Currency))
			if currency == "" {
				currency = model.BaseCurrency
			}
			totals[currency] += w.Balance
		}
		responses = append(responses, ToWalletResponse(w))
	}
	return &WalletSummaryResponse{
		TotalBalance:     totals[model.BaseCurrency],
		BaseCurrency:     model.BaseCurrency,
		TotalsByCurrency: totals,
		Wallets:          responses,
		TotalWallets:     len(wallets),
		Breakdown:        buildWalletBreakdown(wallets),
	}
}
