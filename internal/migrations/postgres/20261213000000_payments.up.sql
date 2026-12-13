-- Payment, wallet, points, VIP and paid content.
--
-- See the sqlite change set for the full rationale. Types follow this dialect:
-- TIMESTAMPTZ for instants, native BOOLEAN, BIGINT for minor-unit money and counters,
-- TEXT for documents, and VARCHAR for identifiers and closed value sets.
--
-- This script is idempotent: the tables and indexes use IF NOT EXISTS and the
-- content_items columns use ADD COLUMN IF NOT EXISTS.

CREATE TABLE IF NOT EXISTS payment_settings (
    id VARCHAR(36) PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    document TEXT NOT NULL DEFAULT '{}',
    secrets TEXT NOT NULL DEFAULT '{}',
    revision INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS paymentsetting_site_id ON payment_settings (site_id);

CREATE TABLE IF NOT EXISTS wallets (
    id VARCHAR(36) PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    currency VARCHAR(3) NOT NULL DEFAULT 'CNY',
    balance_minor BIGINT NOT NULL DEFAULT 0,
    points BIGINT NOT NULL DEFAULT 0,
    "version" INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS wallet_site_id_user_id ON wallets (site_id, user_id);

CREATE TABLE IF NOT EXISTS wallet_entries (
    id VARCHAR(36) PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    kind VARCHAR(30) NOT NULL,
    balance_delta_minor BIGINT NOT NULL DEFAULT 0,
    points_delta BIGINT NOT NULL DEFAULT 0,
    balance_after_minor BIGINT NOT NULL DEFAULT 0,
    points_after BIGINT NOT NULL DEFAULT 0,
    order_id VARCHAR(36),
    content_id VARCHAR(36),
    actor_id VARCHAR(36),
    note VARCHAR(200) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS walletentry_site_id_user_id_created_at
    ON wallet_entries (site_id, user_id, created_at);
CREATE UNIQUE INDEX IF NOT EXISTS walletentry_order_id_kind ON wallet_entries (order_id, kind);

CREATE TABLE IF NOT EXISTS payment_orders (
    id VARCHAR(36) PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    out_trade_no VARCHAR(32) NOT NULL,
    provider VARCHAR(20) NOT NULL,
    purpose VARCHAR(20) NOT NULL,
    target_id VARCHAR(36),
    amount_minor BIGINT NOT NULL,
    currency VARCHAR(3) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    provider_order_id VARCHAR(128),
    provider_trade_no VARCHAR(128),
    provider_event_id VARCHAR(128),
    idempotency_key VARCHAR(100),
    request_hash VARCHAR(64) NOT NULL DEFAULT '',
    pay_payload TEXT NOT NULL DEFAULT '',
    note VARCHAR(500) NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ NOT NULL,
    paid_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS paymentorder_out_trade_no ON payment_orders (out_trade_no);
CREATE INDEX IF NOT EXISTS paymentorder_site_id_status_created_at
    ON payment_orders (site_id, status, created_at);
CREATE UNIQUE INDEX IF NOT EXISTS paymentorder_site_id_user_id_idempotency_key
    ON payment_orders (site_id, user_id, idempotency_key);
CREATE INDEX IF NOT EXISTS paymentorder_provider_provider_trade_no
    ON payment_orders (provider, provider_trade_no);

CREATE TABLE IF NOT EXISTS memberships (
    id VARCHAR(36) PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    starts_at TIMESTAMPTZ NOT NULL,
    expires_at TIMESTAMPTZ NOT NULL,
    order_id VARCHAR(36),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS membership_site_id_user_id_expires_at
    ON memberships (site_id, user_id, expires_at);

CREATE TABLE IF NOT EXISTS content_entitlements (
    id VARCHAR(36) PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    content_id VARCHAR(36) NOT NULL,
    order_id VARCHAR(36),
    created_at TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS contententitlement_site_id_user_id_content_id
    ON content_entitlements (site_id, user_id, content_id);
CREATE INDEX IF NOT EXISTS contententitlement_site_id_content_id
    ON content_entitlements (site_id, content_id);

ALTER TABLE content_items ADD COLUMN IF NOT EXISTS paywall_enabled BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE content_items ADD COLUMN IF NOT EXISTS price_minor BIGINT NOT NULL DEFAULT 0;
ALTER TABLE content_items ADD COLUMN IF NOT EXISTS preview_percent INTEGER NOT NULL DEFAULT 30;
ALTER TABLE content_items ADD COLUMN IF NOT EXISTS preview_html TEXT NOT NULL DEFAULT '';
ALTER TABLE content_items ADD COLUMN IF NOT EXISTS lock_attachments BOOLEAN NOT NULL DEFAULT TRUE;
ALTER TABLE content_items ADD COLUMN IF NOT EXISTS attachment_ids TEXT NOT NULL DEFAULT '[]';
