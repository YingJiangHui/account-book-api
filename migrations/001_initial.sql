CREATE TABLE IF NOT EXISTS users (
    id VARCHAR(64) PRIMARY KEY,
    logto_sub VARCHAR(255) NOT NULL,
    email VARCHAR(320),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX IF NOT EXISTS ix_users_logto_sub ON users (logto_sub);
CREATE INDEX IF NOT EXISTS ix_users_email ON users (email);

CREATE TABLE IF NOT EXISTS ledgers (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    name VARCHAR(128) NOT NULL,
    theme_key VARCHAR(32) NOT NULL,
    archived BOOLEAN NOT NULL DEFAULT false,
    field_clocks JSONB NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX IF NOT EXISTS ix_ledgers_user_id ON ledgers (user_id);

CREATE TABLE IF NOT EXISTS records (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    category VARCHAR(8) NOT NULL,
    base VARCHAR(64) NOT NULL,
    explore_id VARCHAR(64) NOT NULL,
    overlay_explore_id VARCHAR(64) NOT NULL,
    income_tag_id VARCHAR(64) NOT NULL,
    amount NUMERIC(18, 2) NOT NULL,
    note TEXT NOT NULL,
    create_at VARCHAR(64) NOT NULL,
    ledger_id VARCHAR(64) NOT NULL,
    voucher_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    field_clocks JSONB NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX IF NOT EXISTS ix_records_user_id ON records (user_id);
CREATE INDEX IF NOT EXISTS ix_records_ledger_id ON records (ledger_id);

CREATE TABLE IF NOT EXISTS main_tags (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    name VARCHAR(64) NOT NULL,
    field_clocks JSONB NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX IF NOT EXISTS ix_main_tags_user_id ON main_tags (user_id);

CREATE TABLE IF NOT EXISTS explore_tags (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    text VARCHAR(128) NOT NULL,
    parent VARCHAR(64) NOT NULL,
    field_clocks JSONB NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX IF NOT EXISTS ix_explore_tags_user_id ON explore_tags (user_id);

CREATE TABLE IF NOT EXISTS income_tags (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    text VARCHAR(128) NOT NULL,
    field_clocks JSONB NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX IF NOT EXISTS ix_income_tags_user_id ON income_tags (user_id);

CREATE TABLE IF NOT EXISTS vouchers (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    deleted_at TIMESTAMPTZ,
    object_key VARCHAR(512) NOT NULL,
    content_type VARCHAR(128) NOT NULL,
    field_clocks JSONB NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX IF NOT EXISTS ix_vouchers_user_id ON vouchers (user_id);

CREATE TABLE IF NOT EXISTS idempotency_keys (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) NOT NULL,
    key VARCHAR(128) NOT NULL,
    response_json TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT uq_idempotency_user_key UNIQUE (user_id, key)
);
CREATE INDEX IF NOT EXISTS ix_idempotency_keys_user_id ON idempotency_keys (user_id);
