-- Hapus constraint/index unik global pada accounts.number agar nomor e-wallet/rekening
-- tidak bentrok antar user maupun antar beberapa e-wallet milik user yang sama.
ALTER TABLE accounts DROP CONSTRAINT IF EXISTS uni_accounts_number;
DROP INDEX IF EXISTS idx_accounts_number;
