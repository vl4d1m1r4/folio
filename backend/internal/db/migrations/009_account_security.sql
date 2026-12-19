ALTER TABLE admin_users ADD COLUMN totp_secret TEXT NOT NULL DEFAULT '';
ALTER TABLE admin_users ADD COLUMN totp_enabled INTEGER NOT NULL DEFAULT 0;
ALTER TABLE admin_users ADD COLUMN totp_last_step INTEGER NOT NULL DEFAULT 0;
ALTER TABLE admin_users ADD COLUMN sessions_valid_after DATETIME;

CREATE TABLE admin_recovery_codes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id INTEGER NOT NULL REFERENCES admin_users(id) ON DELETE CASCADE,
    code_hash TEXT NOT NULL,
    used_at DATETIME
);

CREATE INDEX idx_admin_recovery_codes_user_hash ON admin_recovery_codes(user_id, code_hash);
