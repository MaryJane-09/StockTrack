-- Stockra individual accounts and server-side sessions.
-- Run after 001_init.sql and 002_student_names.sql.
-- Safe to run more than once.

CREATE TABLE IF NOT EXISTS users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    full_name TEXT NOT NULL CHECK (LENGTH(TRIM(full_name)) > 0),
    email TEXT NOT NULL UNIQUE
        CHECK (email = LOWER(BTRIM(email))),
    password_hash TEXT NOT NULL,
    role TEXT NOT NULL DEFAULT 'staff'
        CHECK (role IN ('admin', 'staff')),
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_by UUID REFERENCES users(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_users_active_role
    ON users(role, is_active);

CREATE TABLE IF NOT EXISTS user_sessions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    token_hash BYTEA NOT NULL UNIQUE
        CHECK (OCTET_LENGTH(token_hash) = 32),
    csrf_token_hash BYTEA NOT NULL
        CHECK (OCTET_LENGTH(csrf_token_hash) = 32),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_user_sessions_user_id
    ON user_sessions(user_id);

CREATE INDEX IF NOT EXISTS idx_user_sessions_expires_at
    ON user_sessions(expires_at);

-- Store one-way email and client IP digests for temporary login throttling.
CREATE TABLE IF NOT EXISTS auth_login_attempts (
    id BIGSERIAL PRIMARY KEY,
    email_hash BYTEA NOT NULL
        CHECK (OCTET_LENGTH(email_hash) = 32),
    client_ip_hash BYTEA NOT NULL
        CHECK (OCTET_LENGTH(client_ip_hash) = 32),
    attempted_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_auth_login_attempts_ip_time
    ON auth_login_attempts(client_ip_hash, attempted_at DESC);

CREATE INDEX IF NOT EXISTS idx_auth_login_attempts_ip_email_time
    ON auth_login_attempts(client_ip_hash, email_hash, attempted_at DESC);

CREATE INDEX IF NOT EXISTS idx_auth_login_attempts_attempted_at
    ON auth_login_attempts(attempted_at);
