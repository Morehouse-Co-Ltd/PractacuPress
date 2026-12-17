-- Refunds, disputes and provider payer identities. See the sqlite change set.

CREATE TABLE IF NOT EXISTS payment_refunds (
    id VARCHAR(36) PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    order_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    provider VARCHAR(20) NOT NULL,
    amount_minor BIGINT NOT NULL,
    currency VARCHAR(3) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    provider_refund_id VARCHAR(128),
    idempotency_key VARCHAR(100),
    reason VARCHAR(200) NOT NULL DEFAULT '',
    note VARCHAR(500) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS paymentrefund_site_id_order_id ON payment_refunds (site_id, order_id);
CREATE UNIQUE INDEX IF NOT EXISTS paymentrefund_site_id_user_id_idempotency_key
    ON payment_refunds (site_id, user_id, idempotency_key);

CREATE TABLE IF NOT EXISTS payment_disputes (
    id VARCHAR(36) PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    order_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    provider VARCHAR(20) NOT NULL,
    provider_dispute_id VARCHAR(128),
    status VARCHAR(20) NOT NULL DEFAULT 'open',
    reason VARCHAR(200) NOT NULL DEFAULT '',
    amount_minor BIGINT NOT NULL,
    currency VARCHAR(3) NOT NULL,
    note VARCHAR(500) NOT NULL DEFAULT '',
    resolved_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS paymentdispute_site_id_order_id ON payment_disputes (site_id, order_id);
CREATE UNIQUE INDEX IF NOT EXISTS paymentdispute_provider_provider_dispute_id
    ON payment_disputes (provider, provider_dispute_id);

CREATE TABLE IF NOT EXISTS payment_identities (
    id VARCHAR(36) PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    provider VARCHAR(20) NOT NULL,
    open_id VARCHAR(128) NOT NULL,
    union_id VARCHAR(128),
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS paymentidentity_site_id_user_id_provider
    ON payment_identities (site_id, user_id, provider);
CREATE UNIQUE INDEX IF NOT EXISTS paymentidentity_site_id_provider_open_id
    ON payment_identities (site_id, provider, open_id);

ALTER TABLE payment_orders ADD COLUMN IF NOT EXISTS refunded_minor BIGINT NOT NULL DEFAULT 0;
