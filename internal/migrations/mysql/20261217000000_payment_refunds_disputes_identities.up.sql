-- Refunds, disputes and provider payer identities. See the sqlite change set.

CREATE TABLE payment_refunds (
    id VARCHAR(36) NOT NULL,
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
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    KEY paymentrefund_site_id_order_id (site_id, order_id),
    UNIQUE KEY paymentrefund_site_id_user_id_idempotency_key (site_id, user_id, idempotency_key)
);

CREATE TABLE payment_disputes (
    id VARCHAR(36) NOT NULL,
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
    resolved_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    KEY paymentdispute_site_id_order_id (site_id, order_id),
    UNIQUE KEY paymentdispute_provider_provider_dispute_id (provider, provider_dispute_id)
);

CREATE TABLE payment_identities (
    id VARCHAR(36) NOT NULL,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    provider VARCHAR(20) NOT NULL,
    open_id VARCHAR(128) NOT NULL,
    union_id VARCHAR(128) NULL,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY paymentidentity_site_id_user_id_provider (site_id, user_id, provider),
    UNIQUE KEY paymentidentity_site_id_provider_open_id (site_id, provider, open_id)
);

ALTER TABLE payment_orders ADD COLUMN refunded_minor BIGINT NOT NULL DEFAULT 0;
