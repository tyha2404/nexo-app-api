-- +goose Up
-- The wallet that holds an INVESTMENT position (a stock / CD wallet). While the
-- position is HOLDING its amount counts in that wallet's balance; the cash side
-- still moves the transaction's own wallet_id. investment_balance_applied marks
-- rows whose holding effect was applied, like balance_applied does for wallet_id.
ALTER TABLE transactions ADD COLUMN IF NOT EXISTS investment_wallet_id uuid NULL
    REFERENCES wallets(id) ON UPDATE CASCADE ON DELETE SET NULL;
ALTER TABLE transactions ADD COLUMN IF NOT EXISTS investment_balance_applied boolean NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS idx_transactions_investment_wallet_id ON transactions (investment_wallet_id);

-- +goose Down
DROP INDEX IF EXISTS idx_transactions_investment_wallet_id;
ALTER TABLE transactions DROP COLUMN IF EXISTS investment_balance_applied;
ALTER TABLE transactions DROP COLUMN IF EXISTS investment_wallet_id;
