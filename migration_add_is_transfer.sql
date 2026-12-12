ALTER TABLE transactions ADD COLUMN is_transfer BOOLEAN NOT NULL DEFAULT FALSE;
CREATE INDEX idx_transactions_is_transfer ON transactions(is_transfer) WHERE is_transfer = TRUE;