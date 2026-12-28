-- ==============================================================================
-- Natakas Security Remediation Migration (Backward-Compatible, Non-Destructive)
-- Findings: H02 (Email Change Verification), M02 (Refresh Token Rotation)
-- ==============================================================================
-- Catatan:
-- - Semua perubahan bersifat additive (IF NOT EXISTS) dan aman dijalankan sebelum
--   maupun bersamaan dengan deployment backend baru.
-- - Tidak menghapus atau memodifikasi data pengguna maupun sesi existing.
-- - Sesi refresh token yang sudah ada sebelum migration tetap valid; saat pertama
--   kali dirotasi, family_id akan diinisialisasi otomatis dari id token tersebut.
-- ==============================================================================

BEGIN;

-- 1. [M02] Kolom tambahan untuk Refresh Token Rotation, Family Tracking & Reuse Detection
ALTER TABLE refresh_tokens
    ADD COLUMN IF NOT EXISTS family_id uuid,
    ADD COLUMN IF NOT EXISTS replaced_by_id uuid,
    ADD COLUMN IF NOT EXISTS used_at timestamptz;

-- Backfill opsional & non-destruktif untuk token existing yang belum memiliki family_id
UPDATE refresh_tokens
SET family_id = id
WHERE family_id IS NULL;

CREATE INDEX IF NOT EXISTS idx_refresh_tokens_token
    ON refresh_tokens (token);

CREATE INDEX IF NOT EXISTS idx_refresh_tokens_family_id
    ON refresh_tokens (family_id);

CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user_active
    ON refresh_tokens (user_id, revoked_at)
    WHERE revoked_at IS NULL;

-- 2. [H02] Tabel token verifikasi perubahan email
CREATE TABLE IF NOT EXISTS email_change_tokens (
    id uuid PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id uuid NOT NULL REFERENCES users(id) ON UPDATE CASCADE ON DELETE CASCADE,
    new_email varchar(100) NOT NULL,
    token_hash varchar(255) NOT NULL,
    expires_at timestamptz NOT NULL,
    used_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_email_change_tokens_token_hash
    ON email_change_tokens (token_hash);

CREATE INDEX IF NOT EXISTS idx_email_change_tokens_user_id
    ON email_change_tokens (user_id);

COMMIT;
