package dto

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/tyha2404/nexo-app-api/internal/model"
)

func TestSummarizeWalletsSeparatesCurrencies(t *testing.T) {
	s := SummarizeWallets([]model.Wallet{
		{Balance: 1000000, Currency: "VND", IsIncludedInTotal: true},
		{Balance: 500000, Currency: "", IsIncludedInTotal: true}, // legacy default VND
		{Balance: 200, Currency: "USD", IsIncludedInTotal: true},
		{Balance: 9999999, Currency: "VND", IsIncludedInTotal: false},
	})
	require.Equal(t, 1500000.0, s.TotalBalance)
	require.Equal(t, "VND", s.BaseCurrency)
	require.Equal(t, map[string]float64{"VND": 1500000, "USD": 200}, s.TotalsByCurrency)
	require.Equal(t, 4, s.TotalWallets)
	require.Len(t, s.Wallets, 4)
}

func TestSummarizeWalletsBreakdown(t *testing.T) {
	limit := 10000000.0
	s := SummarizeWallets([]model.Wallet{
		{Name: "MoMo", Type: model.WalletTypeEWallet, Balance: 1000000, IsIncludedInTotal: true},
		{Name: "ACB", Type: model.WalletTypeBank, Balance: 1000000, IsIncludedInTotal: true},
		{Name: "Tiền gửi ACB", Type: model.WalletTypeSavings, Balance: 2000000, IsIncludedInTotal: true},
		{Name: "CCTG MB", Type: model.WalletTypeCD, Balance: 4000000, IsIncludedInTotal: true},
		{Name: "ZaloPay CK", Type: model.WalletTypeStock, Balance: 2000000, IsIncludedInTotal: true},
		{Name: "Tiền mặt", Type: model.WalletTypeCash, Balance: 0, IsIncludedInTotal: true},
		{Name: "Thẻ", Type: model.WalletTypeCredit, Balance: -2000000, CreditLimit: &limit, IsIncludedInTotal: true},
		{Name: "USD", Type: model.WalletTypeBank, Balance: 100, Currency: "USD", IsIncludedInTotal: true},
		{Name: "Ẩn", Type: model.WalletTypeBank, Balance: 5000000, IsIncludedInTotal: false},
	})
	b := s.Breakdown
	require.Equal(t, 10000000.0, b.TotalAssets)
	require.Equal(t, 2000000.0, b.TotalDebt)
	require.Equal(t, 8000000.0, b.NetWorth)
	require.Len(t, b.ByWallet, 5)
	require.Equal(t, "CCTG MB", b.ByWallet[0].Label)
	require.Equal(t, 40.0, b.ByWallet[0].Percent)

	groups := map[string]BalanceShare{}
	for _, g := range b.ByGroup {
		groups[g.Key] = g
	}
	require.Len(t, groups, 3)
	require.Equal(t, "INVESTMENT", b.ByGroup[0].Key)
	require.Equal(t, 6000000.0, groups["INVESTMENT"].Balance)
	require.Equal(t, 2, groups["INVESTMENT"].Count)
	require.Equal(t, 60.0, groups["INVESTMENT"].Percent)
	require.Equal(t, 2000000.0, groups["AVAILABLE"].Balance)
	require.Equal(t, 2000000.0, groups["SAVINGS"].Balance)

	require.Len(t, b.Investment, 2)
	require.Equal(t, "CD", b.Investment[0].Key)
	require.Equal(t, 4000000.0, b.Investment[0].Balance)
	require.Equal(t, "STOCK", b.Investment[1].Key)
	require.Equal(t, 20.0, b.Investment[1].Percent)
	require.Equal(t, CreditSummary{Cards: 1, TotalLimit: 10000000, TotalDebt: 2000000, AvailableCredit: 8000000}, b.Credit)
}

func TestSummarizeWalletsCountsOverdrawnWallets(t *testing.T) {
	s := SummarizeWallets([]model.Wallet{
		{Name: "ACB", Type: model.WalletTypeBank, Balance: 5000000, IsIncludedInTotal: true},
		{Name: "MoMo", Type: model.WalletTypeEWallet, Balance: -700000, IsIncludedInTotal: true},
	})
	b := s.Breakdown
	require.Equal(t, 5000000.0, b.TotalAssets)
	require.Equal(t, 700000.0, b.Overdrawn)
	require.Len(t, b.OverdrawnWallets, 1)
	require.Equal(t, "MoMo", b.OverdrawnWallets[0].Label)
	// A negative wallet lowers the net worth instead of vanishing from it.
	require.Equal(t, 4300000.0, b.NetWorth)
	require.Equal(t, 4300000.0, s.TotalBalance)
}
