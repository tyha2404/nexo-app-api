-- +goose Up
-- Term deposits / CDs: when the principal comes due and the yearly rate (%), both optional.
ALTER TABLE wallets ADD COLUMN IF NOT EXISTS maturity_date date NULL;
ALTER TABLE wallets ADD COLUMN IF NOT EXISTS interest_rate numeric(5,2) NULL;

-- +goose Down
ALTER TABLE wallets DROP COLUMN IF EXISTS interest_rate;
ALTER TABLE wallets DROP COLUMN IF EXISTS maturity_date;
