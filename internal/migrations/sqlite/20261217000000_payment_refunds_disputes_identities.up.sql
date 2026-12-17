-- Refunds, disputes (chargebacks) and provider payer identities for WeChat
-- JSAPI. payment_orders gains refunded_minor so a partially refunded order can
-- tell how much of its original amount has already been returned.

CREATE TABLE payment_refunds (
    id VARCHAR(36) NOT NULL PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    order_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    provider VARCHAR(20) NOT NULL,
    amount_minor BIGINT NOT NULL,
    currency VARCHAR(3) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    provider_refund_id VARCHAR(128) NULL,
    idempotency_key VARCHAR(100) NULL,
    reason VARCHAR(200) NOT NULL DEFAULT '',
    note VARCHAR(500) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL
);

CREATE INDEX paymentrefund_site_id_order_id ON payment_refunds (site_id, order_id);
CREATE UNIQUE INDEX paymentrefund_site_id_user_id_idempotency_key
    ON payment_refunds (site_id, user_id, idempotency_key);

CREATE TABLE payment_disputes (
    id VARCHAR(36) NOT NULL PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    order_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    provider VARCHAR(20) NOT NULL,
    provider_dispute_id VARCHAR(128) NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'open',
    reason VARCHAR(200) NOT NULL DEFAULT '',
    amount_minor BIGINT NOT NULL,
    currency VARCHAR(3) NOT NULL,
    note VARCHAR(500) NOT NULL DEFAULT '',
    resolved_at DATETIME NULL,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL
);

CREATE INDEX paymentdispute_site_id_order_id ON payment_disputes (site_id, order_id);
CREATE UNIQUE INDEX paymentdispute_provider_provider_dispute_id
    ON payment_disputes (provider, provider_dispute_id);

CREATE TABLE payment_identities (
    id VARCHAR(36) NOT NULL PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    provider VARCHAR(20) NOT NULL,
    open_id VARCHAR(128) NOT NULL,
    union_id VARCHAR(128) NULL,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL
);

CREATE UNIQUE INDEX paymentidentity_site_id_user_id_provider
    ON payment_identities (site_id, user_id, provider);
CREATE UNIQUE INDEX paymentidentity_site_id_provider_open_id
    ON payment_identities (site_id, provider, open_id);

ALTER TABLE payment_orders ADD COLUMN refunded_minor BIGINT NOT NULL DEFAULT 0;
