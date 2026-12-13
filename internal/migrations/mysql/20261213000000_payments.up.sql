-- Payment, wallet, points, VIP and paid content.
--
-- See the sqlite change set for the full rationale. Types follow this dialect:
-- DATETIME(6) for instants, TINYINT(1) for booleans, BIGINT for minor-unit money and
-- counters, LONGTEXT for documents/bodies, and VARCHAR for identifiers and closed
-- value sets. TEXT/LONGTEXT defaults use the MySQL 8.0.13+ expression form DEFAULT
-- ('') because plain TEXT columns cannot carry a literal default.
--
-- MySQL has no IF NOT EXISTS for columns/tables in this form, so this script is
-- applied exactly once, per migrations/README.md.

CREATE TABLE payment_settings (
    id VARCHAR(36) NOT NULL,
    site_id VARCHAR(36) NOT NULL,
    document LONGTEXT NOT NULL DEFAULT ('{}'),
    secrets LONGTEXT NOT NULL DEFAULT ('{}'),
    revision INT NOT NULL DEFAULT 1,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY paymentsetting_site_id (site_id)
);

CREATE TABLE wallets (
    id VARCHAR(36) NOT NULL,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    currency VARCHAR(3) NOT NULL DEFAULT 'CNY',
    balance_minor BIGINT NOT NULL DEFAULT 0,
    points BIGINT NOT NULL DEFAULT 0,
    `version` INT NOT NULL DEFAULT 0,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY wallet_site_id_user_id (site_id, user_id)
);

CREATE TABLE wallet_entries (
    id VARCHAR(36) NOT NULL,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    kind VARCHAR(30) NOT NULL,
    balance_delta_minor BIGINT NOT NULL DEFAULT 0,
    points_delta BIGINT NOT NULL DEFAULT 0,
    balance_after_minor BIGINT NOT NULL DEFAULT 0,
    points_after BIGINT NOT NULL DEFAULT 0,
    order_id VARCHAR(36) NULL,
    content_id VARCHAR(36) NULL,
    actor_id VARCHAR(36) NULL,
    note VARCHAR(200) NOT NULL DEFAULT '',
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    KEY walletentry_site_id_user_id_created_at (site_id, user_id, created_at),
    UNIQUE KEY walletentry_order_id_kind (order_id, kind)
);

CREATE TABLE payment_orders (
    id VARCHAR(36) NOT NULL,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    out_trade_no VARCHAR(32) NOT NULL,
    provider VARCHAR(20) NOT NULL,
    purpose VARCHAR(20) NOT NULL,
    target_id VARCHAR(36) NULL,
    amount_minor BIGINT NOT NULL,
    currency VARCHAR(3) NOT NULL,
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    provider_order_id VARCHAR(128) NULL,
    provider_trade_no VARCHAR(128) NULL,
    provider_event_id VARCHAR(128) NULL,
    idempotency_key VARCHAR(100) NULL,
    request_hash VARCHAR(64) NOT NULL DEFAULT '',
    pay_payload LONGTEXT NOT NULL DEFAULT (''),
    note VARCHAR(500) NOT NULL DEFAULT '',
    expires_at DATETIME(6) NOT NULL,
    paid_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY paymentorder_out_trade_no (out_trade_no),
    KEY paymentorder_site_id_status_created_at (site_id, status, created_at),
    UNIQUE KEY paymentorder_site_id_user_id_idempotency_key (site_id, user_id, idempotency_key),
    KEY paymentorder_provider_provider_trade_no (provider, provider_trade_no)
);

CREATE TABLE memberships (
    id VARCHAR(36) NOT NULL,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    starts_at DATETIME(6) NOT NULL,
    expires_at DATETIME(6) NOT NULL,
    order_id VARCHAR(36) NULL,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    KEY membership_site_id_user_id_expires_at (site_id, user_id, expires_at)
);

CREATE TABLE content_entitlements (
    id VARCHAR(36) NOT NULL,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    content_id VARCHAR(36) NOT NULL,
    order_id VARCHAR(36) NULL,
    created_at DATETIME(6) NOT NULL,
    PRIMARY KEY (id),
    UNIQUE KEY contententitlement_site_id_user_id_content_id (site_id, user_id, content_id),
    KEY contententitlement_site_id_content_id (site_id, content_id)
);

ALTER TABLE content_items ADD COLUMN paywall_enabled TINYINT(1) NOT NULL DEFAULT 0;
ALTER TABLE content_items ADD COLUMN price_minor BIGINT NOT NULL DEFAULT 0;
ALTER TABLE content_items ADD COLUMN preview_percent INT NOT NULL DEFAULT 30;
ALTER TABLE content_items ADD COLUMN preview_html LONGTEXT NOT NULL DEFAULT ('');
ALTER TABLE content_items ADD COLUMN lock_attachments TINYINT(1) NOT NULL DEFAULT 1;
ALTER TABLE content_items ADD COLUMN attachment_ids LONGTEXT NOT NULL DEFAULT ('[]');
