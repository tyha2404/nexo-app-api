package repository

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/tyha2404/nexo-app-api/internal/constant"
	"github.com/tyha2404/nexo-app-api/internal/model"
	"gorm.io/gorm"
)

func TestApplyStatementPayment(t *testing.T) {
	paid, status, err := ApplyStatementPayment(5000000, 0, 2000000)
	require.NoError(t, err)
	require.Equal(t, 2000000.0, paid)
	require.Equal(t, model.StatementStatusPartiallyPaid, status)

	paid, status, err = ApplyStatementPayment(5000000, 2000000, 3000000)
	require.NoError(t, err)
	require.Equal(t, 5000000.0, paid)
	require.Equal(t, model.StatementStatusPaid, status)

	// Float noise at 2-decimal precision is not an overpayment.
	_, status, err = ApplyStatementPayment(0.3, 0.1, 0.2)
	require.NoError(t, err)
	require.Equal(t, model.StatementStatusPaid, status)

	for _, amount := range []float64{0, -1, 3000000.01} {
		_, _, err = ApplyStatementPayment(5000000, 2000000, amount)
		require.ErrorIs(t, err, ErrStatementInvalidPayment, "amount %v", amount)
	}
	_, _, err = ApplyStatementPayment(5000000, 5000000, 1)
	require.ErrorIs(t, err, ErrStatementInvalidPayment)
}

func TestDebtDeletionWalletReversals(t *testing.T) {
	walletA, walletB := uuid.New(), uuid.New()

	// Payable 1000 borrowed into A (+1000), repaid 300 from A and 200 from B.
	payable := &model.Debt{Type: model.DebtTypePayable, TotalAmount: 1000, WalletID: &walletA}
	got := DebtDeletionWalletReversals(payable, []model.Repayment{
		{Amount: 300, WalletID: &walletA},
		{Amount: 200, WalletID: &walletB},
		{Amount: 50}, // no wallet -> no effect
	})
	require.Equal(t, []WalletDelta{{WalletID: walletA, Delta: -1000 + 300}, {WalletID: walletB, Delta: 200}}, got)

	// Receivable 500 lent from A (-500), repaid 500 into A: net zero, nothing to do.
	receivable := &model.Debt{Type: model.DebtTypeReceivable, TotalAmount: 500, WalletID: &walletA}
	got = DebtDeletionWalletReversals(receivable, []model.Repayment{{Amount: 500, WalletID: &walletA}})
	require.Equal(t, []WalletDelta{{WalletID: walletA, Delta: 0}}, got)

	// Legacy debt without wallets.
	require.Empty(t, DebtDeletionWalletReversals(&model.Debt{Type: model.DebtTypePayable, TotalAmount: 10}, nil))
}

func TestSameWallet(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	a2 := a
	require.True(t, sameWallet(nil, nil))
	require.True(t, sameWallet(&a, &a2))
	require.False(t, sameWallet(&a, &b))
	require.False(t, sameWallet(&a, nil))
	require.False(t, sameWallet(nil, &b))
}

// ---- Integration tests (skipped unless NEXO_TEST_DATABASE_URL is set) ----

func walletBalance(t *testing.T, db *gorm.DB, id uuid.UUID) float64 {
	t.Helper()
	var b float64
	require.NoError(t, db.Raw("SELECT balance FROM wallets WHERE id = ?", id).Scan(&b).Error)
	return b
}

func TestTransactionWalletBalanceLifecycle(t *testing.T) {
	db := testDatabase(t)
	repo := NewTransactionRepository(db)
	ctx := context.Background()
	user, walletA, walletB, foreign := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, w := range []struct {
		id, user uuid.UUID
	}{{walletA, user}, {walletB, user}, {foreign, uuid.New()}} {
		require.NoError(t, db.Exec("INSERT INTO wallets (id,user_id,balance) VALUES (?,?,1000)", w.id, w.user).Error)
	}

	tx := &model.Transaction{UserID: user, CategoryID: uuid.New(), WalletID: &walletA, Amount: 200, Type: model.TransactionTypeExpense, TransactionDate: time.Now()}
	require.NoError(t, repo.Create(ctx, tx))
	require.Equal(t, 800.0, walletBalance(t, db, walletA))

	// Amount + type change on the same wallet: reverse -200, apply +300.
	tx.Amount, tx.Type = 300, model.TransactionTypeIncome
	require.NoError(t, repo.Update(ctx, tx))
	require.Equal(t, 1300.0, walletBalance(t, db, walletA))

	// Move to wallet B.
	tx.WalletID = &walletB
	require.NoError(t, repo.Update(ctx, tx))
	require.Equal(t, 1000.0, walletBalance(t, db, walletA))
	require.Equal(t, 1300.0, walletBalance(t, db, walletB))

	// Foreign wallet is rejected and nothing changes.
	tx.WalletID = &foreign
	require.ErrorIs(t, repo.Update(ctx, tx), constant.ErrNotFound)
	require.Equal(t, 1300.0, walletBalance(t, db, walletB))
	require.Equal(t, 1000.0, walletBalance(t, db, foreign))

	// Delete reverses (soft delete).
	require.NoError(t, repo.Delete(ctx, tx.UserID, tx.ID))
	require.Equal(t, 1000.0, walletBalance(t, db, walletB))
	var deleted int64
	require.NoError(t, db.Raw("SELECT count(*) FROM transactions WHERE id = ? AND deleted_at IS NOT NULL", tx.ID).Scan(&deleted).Error)
	require.EqualValues(t, 1, deleted)

	// Create against a foreign wallet rolls back the insert.
	bad := &model.Transaction{UserID: user, CategoryID: uuid.New(), WalletID: &foreign, Amount: 1, Type: model.TransactionTypeExpense, TransactionDate: time.Now()}
	require.ErrorIs(t, repo.Create(ctx, bad), constant.ErrNotFound)
	var n int64
	require.NoError(t, db.Raw("SELECT count(*) FROM transactions WHERE id = ?", bad.ID).Scan(&n).Error)
	require.Zero(t, n)
}

func TestDebtDeleteReversesWalletEffects(t *testing.T) {
	db := testDatabase(t)
	repo := NewDebtRepository(db)
	ctx := context.Background()
	user, wallet := uuid.New(), uuid.New()
	require.NoError(t, db.Exec("INSERT INTO wallets (id,user_id,balance) VALUES (?,?,1000)", wallet, user).Error)

	debt := &model.Debt{UserID: user, Type: model.DebtTypePayable, TotalAmount: 500, Status: model.DebtStatusPending, WalletID: &wallet}
	require.NoError(t, repo.CreateWithWallet(ctx, debt, &wallet, model.DebtCreationWalletDelta(debt.Type, 500)))
	require.NoError(t, repo.AddRepaymentWithWallet(ctx, debt, &model.Repayment{DebtID: debt.ID, Amount: 200, PaidAt: time.Now(), WalletID: &wallet}, &wallet, model.DebtRepaymentWalletDelta(debt.Type, 200)))
	require.Equal(t, 1300.0, walletBalance(t, db, wallet))

	require.NoError(t, repo.Delete(ctx, user, debt.ID))
	require.Equal(t, 1000.0, walletBalance(t, db, wallet))
	require.ErrorIs(t, repo.Delete(ctx, user, debt.ID), ErrDebtNotFound)
}

func TestRepaymentRejectedOnCompletedDebtAndOverdueSummary(t *testing.T) {
	db := testDatabase(t)
	repo := NewDebtRepository(db)
	ctx := context.Background()
	user := uuid.New()
	past := time.Now().AddDate(0, 0, -3)
	done := model.Debt{ID: uuid.New(), UserID: user, Type: model.DebtTypePayable, TotalAmount: 100, PaidAmount: 100, Status: model.DebtStatusCompleted, DueDate: &past}
	stale := model.Debt{ID: uuid.New(), UserID: user, Type: model.DebtTypePayable, TotalAmount: 100, Status: model.DebtStatusPending, DueDate: &past}
	require.NoError(t, db.Create(&done).Error)
	require.NoError(t, db.Create(&stale).Error)

	require.ErrorIs(t, repo.AddRepaymentWithWallet(ctx, &done, &model.Repayment{DebtID: done.ID, Amount: 1, PaidAt: time.Now()}, nil, 0), ErrInvalidRepayment)

	summary, err := repo.GetSummaryByUserID(ctx, user)
	require.NoError(t, err)
	require.EqualValues(t, 1, summary.OverdueCount, "stored PENDING but past due counts as overdue")
	require.EqualValues(t, 0, summary.PendingCount)
}

func TestPayStatementAtomic(t *testing.T) {
	db := testDatabase(t)
	repo := NewCreditCardStatementRepository(db)
	ctx := context.Background()
	user, card, bank := uuid.New(), uuid.New(), uuid.New()
	require.NoError(t, db.Exec("INSERT INTO wallets (id,user_id,balance) VALUES (?,?,-5000), (?,?,10000)", card, user, bank, user).Error)
	stmt := model.CreditCardStatement{ID: uuid.New(), UserID: user, WalletID: card, StatementDate: time.Now(), DueDate: time.Now(), StatementBalance: 5000, Status: model.StatementStatusUnpaid}
	require.NoError(t, db.Create(&stmt).Error)

	missing := uuid.New()
	_, err := repo.PayStatement(ctx, user, stmt.ID, 1000, &missing)
	require.ErrorIs(t, err, constant.ErrNotFound)
	require.Equal(t, -5000.0, walletBalance(t, db, card), "rolled back")

	_, err = repo.PayStatement(ctx, user, stmt.ID, 6000, &bank)
	require.ErrorIs(t, err, ErrStatementInvalidPayment)

	res, err := repo.PayStatement(ctx, user, stmt.ID, 5000, &bank)
	require.NoError(t, err)
	require.Equal(t, model.StatementStatusPaid, res.Status)
	require.Equal(t, 0.0, walletBalance(t, db, card))
	require.Equal(t, 5000.0, walletBalance(t, db, bank))

	_, err = repo.PayStatement(ctx, user, stmt.ID, 1, &bank)
	require.ErrorIs(t, err, ErrStatementAlreadyPaid)
}

func TestRolloverLatestBudgetsDistinctAndIdempotentCreate(t *testing.T) {
	db := testDatabase(t)
	repo := NewRolloverRepository(db)
	ctx := context.Background()
	user, cat := uuid.New(), uuid.New()
	for i, amount := range []float64{100, 200, 300} {
		start := time.Date(2026, time.Month(6+i), 1, 0, 0, 0, 0, time.UTC)
		require.NoError(t, db.Create(&model.Budget{UserID: user, CategoryID: cat, Amount: amount, PeriodType: "monthly", PeriodStart: start}).Error)
	}
	target := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)
	latest, err := repo.GetLatestMonthlyBudgetsBefore(ctx, user, target)
	require.NoError(t, err)
	require.Len(t, latest, 1)
	require.Equal(t, 300.0, latest[0].Amount)

	b := []model.Budget{{UserID: user, CategoryID: cat, Amount: 300, PeriodType: "monthly", PeriodStart: target}}
	require.NoError(t, repo.CreateBudgets(ctx, b))
	b2 := []model.Budget{{UserID: user, CategoryID: cat, Amount: 300, PeriodType: "monthly", PeriodStart: target}}
	require.NoError(t, repo.CreateBudgets(ctx, b2), "second rollover is a no-op")
	var n int64
	require.NoError(t, db.Model(&model.Budget{}).Where("user_id = ? AND period_start = ?", user, target).Count(&n).Error)
	require.EqualValues(t, 1, n)
}

func TestWalletReversalOnlyForAppliedRows(t *testing.T) {
	w := uuid.New()
	legacy := &model.Transaction{WalletID: &w, Type: model.TransactionTypeExpense, Amount: 100, BalanceApplied: false}
	_, ok := walletReversal(legacy)
	require.False(t, ok, "legacy row: effect never applied, never reversed")

	applied := &model.Transaction{WalletID: &w, Type: model.TransactionTypeExpense, Amount: 100, BalanceApplied: true}
	delta, ok := walletReversal(applied)
	require.True(t, ok)
	require.Equal(t, 100.0, delta)

	_, ok = walletReversal(&model.Transaction{Type: model.TransactionTypeIncome, Amount: 5, BalanceApplied: true})
	require.False(t, ok, "no wallet, nothing to reverse")
}

func insertLegacyTransaction(t *testing.T, db *gorm.DB, user, wallet uuid.UUID, amount float64) *model.Transaction {
	t.Helper()
	tx := &model.Transaction{ID: uuid.New(), UserID: user, CategoryID: uuid.New(), WalletID: &wallet, Amount: amount, Type: model.TransactionTypeExpense, TransactionDate: time.Now()}
	// Insert directly, bypassing the repository: like a pre-migration row (balance_applied = false).
	require.NoError(t, db.Omit("Category", "Wallet", "User").Create(tx).Error)
	return tx
}

func TestLegacyTransactionEditAppliesWithoutReversal(t *testing.T) {
	db := testDatabase(t)
	repo := NewTransactionRepository(db)
	ctx := context.Background()
	user, wallet := uuid.New(), uuid.New()
	require.NoError(t, db.Exec("INSERT INTO wallets (id,user_id,balance) VALUES (?,?,1000)", wallet, user).Error)
	legacy := insertLegacyTransaction(t, db, user, wallet, 200)
	require.False(t, legacy.BalanceApplied)

	legacy.Amount = 300
	require.NoError(t, repo.Update(ctx, legacy))
	require.Equal(t, 700.0, walletBalance(t, db, wallet), "no +200 reversal, only the new -300")
	var flag bool
	require.NoError(t, db.Raw("SELECT balance_applied FROM transactions WHERE id = ?", legacy.ID).Scan(&flag).Error)
	require.True(t, flag)

	// Now applied: a further edit reverses -300 and applies -100.
	legacy.Amount = 100
	require.NoError(t, repo.Update(ctx, legacy))
	require.Equal(t, 900.0, walletBalance(t, db, wallet))
}

func TestLegacyTransactionDeleteDoesNotReverse(t *testing.T) {
	db := testDatabase(t)
	repo := NewTransactionRepository(db)
	user, wallet := uuid.New(), uuid.New()
	require.NoError(t, db.Exec("INSERT INTO wallets (id,user_id,balance) VALUES (?,?,1000)", wallet, user).Error)
	legacy := insertLegacyTransaction(t, db, user, wallet, 200)

	require.NoError(t, repo.Delete(context.Background(), user, legacy.ID))
	require.Equal(t, 1000.0, walletBalance(t, db, wallet))
}

func TestNewTransactionEditAndDeleteReverse(t *testing.T) {
	db := testDatabase(t)
	repo := NewTransactionRepository(db)
	ctx := context.Background()
	user, wallet := uuid.New(), uuid.New()
	require.NoError(t, db.Exec("INSERT INTO wallets (id,user_id,balance) VALUES (?,?,1000)", wallet, user).Error)
	tx := &model.Transaction{UserID: user, CategoryID: uuid.New(), WalletID: &wallet, Amount: 200, Type: model.TransactionTypeExpense, TransactionDate: time.Now()}
	require.NoError(t, repo.Create(ctx, tx))
	require.True(t, tx.BalanceApplied)
	require.Equal(t, 800.0, walletBalance(t, db, wallet))

	tx.Amount = 50
	require.NoError(t, repo.Update(ctx, tx))
	require.Equal(t, 950.0, walletBalance(t, db, wallet))

	require.NoError(t, repo.Delete(ctx, tx.UserID, tx.ID))
	require.Equal(t, 1000.0, walletBalance(t, db, wallet))
}

func TestTransactionPreloadsSoftDeletedCategoryName(t *testing.T) {
	db := testDatabase(t)
	repo := NewTransactionRepository(db)
	user, cat := uuid.New(), uuid.New()
	require.NoError(t, db.Exec("INSERT INTO categories (id,user_id,name,type,deleted_at) VALUES (?,?,'Old','EXPENSE',now())", cat, user).Error)
	tx := &model.Transaction{UserID: user, CategoryID: cat, Amount: 1, Type: model.TransactionTypeExpense, TransactionDate: time.Now()}
	require.NoError(t, repo.Create(context.Background(), tx))

	got, err := repo.GetByIDForUser(context.Background(), tx.UserID, tx.ID)
	require.NoError(t, err)
	require.NotNil(t, got.Category)
	require.Equal(t, "Old", got.Category.Name)

	list, _, err := repo.ListByUserID(context.Background(), user, 10, 0, map[string]interface{}{})
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "Old", list[0].Category.Name)
}

func TestTransactionWalletDetachInvestmentAndOwnership(t *testing.T) {
	db := testDatabase(t)
	repo := NewTransactionRepository(db)
	ctx := context.Background()
	user, wallet := uuid.New(), uuid.New()
	require.NoError(t, db.Exec("INSERT INTO wallets (id,user_id,balance) VALUES (?,?,1000)", wallet, user).Error)

	tx := &model.Transaction{UserID: user, CategoryID: uuid.New(), WalletID: &wallet, Amount: 200, Type: model.TransactionTypeExpense, TransactionDate: time.Now()}
	require.NoError(t, repo.Create(ctx, tx))
	require.Equal(t, 800.0, walletBalance(t, db, wallet))

	// Detaching the wallet reverses the effect and clears the flag.
	tx.WalletID = nil
	require.NoError(t, repo.Update(ctx, tx))
	require.False(t, tx.BalanceApplied)
	require.Equal(t, 1000.0, walletBalance(t, db, wallet))

	// Deleting a row with no wallet touches nothing.
	require.NoError(t, repo.Delete(ctx, tx.UserID, tx.ID))
	require.Equal(t, 1000.0, walletBalance(t, db, wallet))

	// Holding investment debits the amount; realizing it applies only the PnL.
	inv := &model.Transaction{UserID: user, CategoryID: uuid.New(), WalletID: &wallet, Amount: 500, Type: model.TransactionTypeInvestment, TransactionDate: time.Now()}
	require.NoError(t, repo.Create(ctx, inv))
	require.Equal(t, 500.0, walletBalance(t, db, wallet))
	sold, pnl := model.InvestmentStatusSold, 120.0
	inv.Status, inv.RealizedPnL = &sold, &pnl
	require.NoError(t, repo.Update(ctx, inv))
	require.Equal(t, 1120.0, walletBalance(t, db, wallet))

	// Another user cannot update the row, and the balance is untouched.
	stolen := *inv
	stolen.UserID, stolen.Amount = uuid.New(), 1
	require.Error(t, repo.Update(ctx, &stolen))
	require.Equal(t, 1120.0, walletBalance(t, db, wallet))
}

func TestTransactionRestoreReappliesWalletEffect(t *testing.T) {
	db := testDatabase(t)
	repo := NewTransactionRepository(db)
	ctx := context.Background()
	user, wallet := uuid.New(), uuid.New()
	require.NoError(t, db.Exec("INSERT INTO wallets (id,user_id,balance) VALUES (?,?,1000)", wallet, user).Error)

	tx := &model.Transaction{UserID: user, CategoryID: uuid.New(), WalletID: &wallet, Amount: 200, Type: model.TransactionTypeExpense, TransactionDate: time.Now()}
	require.NoError(t, repo.Create(ctx, tx))

	// A live row and another user's row cannot be restored.
	require.ErrorIs(t, repo.Restore(ctx, user, tx.ID), constant.ErrNotFound)
	require.NoError(t, repo.Delete(ctx, tx.UserID, tx.ID))
	require.Equal(t, 1000.0, walletBalance(t, db, wallet))
	require.ErrorIs(t, repo.Restore(ctx, uuid.New(), tx.ID), constant.ErrNotFound)

	require.NoError(t, repo.Restore(ctx, user, tx.ID))
	require.Equal(t, 800.0, walletBalance(t, db, wallet))
	got, err := repo.GetByIDForUser(ctx, tx.UserID, tx.ID)
	require.NoError(t, err)
	require.True(t, got.BalanceApplied)

	// Restoring twice is a not-found, not a second debit.
	require.ErrorIs(t, repo.Restore(ctx, user, tx.ID), constant.ErrNotFound)
	require.Equal(t, 800.0, walletBalance(t, db, wallet))

	// Delete again reverses again.
	require.NoError(t, repo.Delete(ctx, tx.UserID, tx.ID))
	require.Equal(t, 1000.0, walletBalance(t, db, wallet))
}

func TestTransactionRestoreAfterWalletDeletedClearsFlag(t *testing.T) {
	db := testDatabase(t)
	repo := NewTransactionRepository(db)
	ctx := context.Background()
	user, wallet := uuid.New(), uuid.New()
	require.NoError(t, db.Exec("INSERT INTO wallets (id,user_id,balance) VALUES (?,?,1000)", wallet, user).Error)
	tx := &model.Transaction{UserID: user, CategoryID: uuid.New(), WalletID: &wallet, Amount: 200, Type: model.TransactionTypeExpense, TransactionDate: time.Now()}
	require.NoError(t, repo.Create(ctx, tx))
	require.NoError(t, repo.Delete(ctx, tx.UserID, tx.ID))
	require.NoError(t, db.Exec("UPDATE wallets SET deleted_at = now() WHERE id = ?", wallet).Error)

	require.NoError(t, repo.Restore(ctx, user, tx.ID))
	got, err := repo.GetByIDForUser(ctx, tx.UserID, tx.ID)
	require.NoError(t, err)
	require.False(t, got.BalanceApplied, "effect not applied, so a later delete must not reverse it")
}

func TestLegacyTransactionRestoreDoesNotApply(t *testing.T) {
	db := testDatabase(t)
	repo := NewTransactionRepository(db)
	ctx := context.Background()
	user, wallet := uuid.New(), uuid.New()
	require.NoError(t, db.Exec("INSERT INTO wallets (id,user_id,balance) VALUES (?,?,1000)", wallet, user).Error)
	legacy := insertLegacyTransaction(t, db, user, wallet, 200)

	require.NoError(t, repo.Delete(ctx, legacy.UserID, legacy.ID))
	require.NoError(t, repo.Restore(ctx, user, legacy.ID))
	require.Equal(t, 1000.0, walletBalance(t, db, wallet))
}

func TestDailyIncomeExpenseGroupsByDayAndSkipsDeleted(t *testing.T) {
	db := testDatabase(t)
	txRepo := NewTransactionRepository(db)
	reports := NewReportRepository(db)
	ctx := context.Background()
	user := uuid.New()
	day := func(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }
	add := func(d int, typ model.TransactionType, amount float64) *model.Transaction {
		tx := &model.Transaction{UserID: user, CategoryID: uuid.New(), Amount: amount, Type: typ, TransactionDate: day(d)}
		require.NoError(t, txRepo.Create(ctx, tx))
		return tx
	}
	add(2, model.TransactionTypeExpense, 100)
	add(2, model.TransactionTypeExpense, 50)
	add(2, model.TransactionTypeIncome, 1000)
	add(9, model.TransactionTypeInvestment, 500)
	deleted := add(9, model.TransactionTypeExpense, 999)
	require.NoError(t, txRepo.Delete(ctx, deleted.UserID, deleted.ID))
	add(31, model.TransactionTypeExpense, 70) // outside the range below

	rows, err := reports.GetDailyIncomeExpense(ctx, user, "2026-03-01", "2026-03-30")
	require.NoError(t, err)
	require.Equal(t, []DailyTotal{
		{Date: "2026-03-02", Income: 1000, Expense: 150, Count: 3},
		{Date: "2026-03-09", Investment: 500, Count: 1},
	}, rows)
}

func TestTransactionTagsRoundTripFilterAndList(t *testing.T) {
	db := testDatabase(t)
	repo := NewTransactionRepository(db)
	ctx := context.Background()
	user := uuid.New()
	add := func(day int, typ model.TransactionType, amount float64, tags ...string) *model.Transaction {
		tx := &model.Transaction{UserID: user, CategoryID: uuid.New(), Amount: amount, Type: typ, Tags: tags, TransactionDate: time.Date(2026, 4, day, 0, 0, 0, 0, time.UTC)}
		require.NoError(t, repo.Create(ctx, tx))
		return tx
	}
	add(1, model.TransactionTypeExpense, 100, "Đà Lạt", `quote "x"`)
	add(2, model.TransactionTypeExpense, 50, "Đà Lạt")
	add(3, model.TransactionTypeIncome, 70, "Công tác")
	untagged := add(4, model.TransactionTypeExpense, 9)
	gone := add(5, model.TransactionTypeExpense, 999, "Đà Lạt")
	require.NoError(t, repo.Delete(ctx, gone.UserID, gone.ID))

	got, err := repo.GetByIDForUser(ctx, untagged.UserID, untagged.ID)
	require.NoError(t, err)
	require.Equal(t, model.StringArray{}, got.Tags, "default '{}' scans as empty, not nil")

	list, total, err := repo.ListByUserID(ctx, user, 10, 0, map[string]interface{}{"tag": "Đà Lạt"})
	require.NoError(t, err)
	require.EqualValues(t, 2, total)
	require.Contains(t, list[1].Tags, `quote "x"`)

	sum, err := repo.GetSummaryByUserID(ctx, user, map[string]interface{}{"tag": "Đà Lạt"})
	require.NoError(t, err)
	require.EqualValues(t, 2, sum.Total)
	require.Equal(t, 150.0, sum.SumAmount)

	tags, err := repo.ListTags(ctx, user)
	require.NoError(t, err)
	require.Len(t, tags, 3)
	require.Equal(t, "Công tác", tags[0].Name) // most recently used first
	require.Equal(t, 70.0, tags[0].TotalIncome)
	require.Equal(t, "Đà Lạt", tags[1].Name)
	require.EqualValues(t, 2, tags[1].Count)
	require.Equal(t, 150.0, tags[1].TotalExpense)
}

func TestInvestmentHoldingWalletLifecycle(t *testing.T) {
	db := testDatabase(t)
	repo := NewTransactionRepository(db)
	ctx := context.Background()
	user, cash, stock, foreign := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, w := range []struct{ id, user uuid.UUID }{{cash, user}, {stock, user}, {foreign, uuid.New()}} {
		require.NoError(t, db.Exec("INSERT INTO wallets (id,user_id,balance) VALUES (?,?,1000)", w.id, w.user).Error)
	}
	holding := model.InvestmentStatusHolding
	tx := &model.Transaction{UserID: user, CategoryID: uuid.New(), WalletID: &cash, InvestmentWalletID: &stock,
		Amount: 400, Type: model.TransactionTypeInvestment, Status: &holding, TransactionDate: time.Now()}

	// Buy: cash leaves the source wallet and lands in the holding wallet.
	require.NoError(t, repo.Create(ctx, tx))
	require.Equal(t, 600.0, walletBalance(t, db, cash))
	require.Equal(t, 1400.0, walletBalance(t, db, stock))

	// Amount change re-balances both.
	tx.Amount = 500
	require.NoError(t, repo.Update(ctx, tx))
	require.Equal(t, 500.0, walletBalance(t, db, cash))
	require.Equal(t, 1500.0, walletBalance(t, db, stock))

	// Sold with +50: the position leaves the holding wallet, proceeds (500+50) return to cash.
	sold, pnl := model.InvestmentStatusSold, 50.0
	tx.Status, tx.RealizedPnL = &sold, &pnl
	require.NoError(t, repo.Update(ctx, tx))
	require.Equal(t, 1050.0, walletBalance(t, db, cash))
	require.Equal(t, 1000.0, walletBalance(t, db, stock))

	// Back to holding, then delete reverses both; restore puts both back.
	tx.Status, tx.RealizedPnL = &holding, nil
	require.NoError(t, repo.Update(ctx, tx))
	require.NoError(t, repo.Delete(ctx, user, tx.ID))
	require.Equal(t, 1000.0, walletBalance(t, db, cash))
	require.Equal(t, 1000.0, walletBalance(t, db, stock))
	require.NoError(t, repo.Restore(ctx, user, tx.ID))
	require.Equal(t, 500.0, walletBalance(t, db, cash))
	require.Equal(t, 1500.0, walletBalance(t, db, stock))

	// A foreign holding wallet is rejected and the insert rolls back.
	bad := &model.Transaction{UserID: user, CategoryID: uuid.New(), WalletID: &cash, InvestmentWalletID: &foreign,
		Amount: 1, Type: model.TransactionTypeInvestment, Status: &holding, TransactionDate: time.Now()}
	require.ErrorIs(t, repo.Create(ctx, bad), constant.ErrNotFound)
	require.Equal(t, 500.0, walletBalance(t, db, cash))
}

func TestTransferFeeIsRecordedAsExpense(t *testing.T) {
	db := testDatabase(t)
	repo := NewWalletRepository(db)
	ctx := context.Background()
	user, from, to := uuid.New(), uuid.New(), uuid.New()
	for _, id := range []uuid.UUID{from, to} {
		require.NoError(t, db.Exec("INSERT INTO wallets (id,user_id,name,balance) VALUES (?,?,'w',1000)", id, user).Error)
	}

	for i := 0; i < 2; i++ { // the category is created once and reused
		tr := &model.WalletTransfer{UserID: user, FromWalletID: from, ToWalletID: to, Amount: 300, Fee: 10, TransferDate: time.Now()}
		require.NoError(t, repo.TransferMoney(ctx, tr))
	}
	require.Equal(t, 380.0, walletBalance(t, db, from))
	require.Equal(t, 1600.0, walletBalance(t, db, to))

	var fees, categories int64
	require.NoError(t, db.Raw("SELECT count(*) FROM transactions WHERE user_id = ? AND type = 'EXPENSE' AND amount = 10 AND balance_applied", user).Scan(&fees).Error)
	require.NoError(t, db.Raw("SELECT count(*) FROM categories WHERE user_id = ? AND name = 'Phí chuyển tiền'", user).Scan(&categories).Error)
	require.EqualValues(t, 2, fees)
	require.EqualValues(t, 1, categories)
}
