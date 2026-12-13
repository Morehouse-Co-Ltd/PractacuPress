-- Payment, wallet, points, VIP and paid content.
--
-- Six new site scoped tables:
--   * payment_settings   one non-secret configuration document plus a JSON object
--                        of fieldcrypto sealed gateway credentials. A dedicated table
--                        keeps payment secrets out of the browser-visible site config.
--   * wallets            one balance and points row per (site_id, user_id). Money is
--                        int64 minor units, and version is the optimistic concurrency token.
--   * wallet_entries     the append-only ledger behind a wallet. (order_id, kind) is
--                        unique so a replayed provider callback cannot pay twice.
--   * payment_orders     one purchase attempt. out_trade_no is 32 hex characters
--                        because WeChat Pay caps that field at 32.
--   * memberships        append-only VIP periods, with active state derived from expires_at.
--   * content_entitlements one permanent article unlock per (site, user, content).
--
-- content_items gains the paid reading overlay. access_mode stays public on purpose:
-- paid items remain listable, searchable, feedable and sitemap-eligible, and only the
-- rendered body is projected down to preview_html for a reader who has not paid.
--
-- Every column has a default that mirrors the Ent schema, so existing rows need no
-- backfill. Apply before deploying the API that reads these tables.

CREATE TABLE payment_settings (
    id VARCHAR(36) NOT NULL PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    document TEXT NOT NULL DEFAULT '{}',
    secrets TEXT NOT NULL DEFAULT '{}',
    revision INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL
);

CREATE UNIQUE INDEX paymentsetting_site_id ON payment_settings (site_id);

CREATE TABLE wallets (
    id VARCHAR(36) NOT NULL PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    currency VARCHAR(3) NOT NULL DEFAULT 'CNY',
    balance_minor BIGINT NOT NULL DEFAULT 0,
    points BIGINT NOT NULL DEFAULT 0,
    "version" INTEGER NOT NULL DEFAULT 0,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL
);

CREATE UNIQUE INDEX wallet_site_id_user_id ON wallets (site_id, user_id);

CREATE TABLE wallet_entries (
    id VARCHAR(36) NOT NULL PRIMARY KEY,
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
    created_at DATETIME NOT NULL
);

CREATE INDEX walletentry_site_id_user_id_created_at ON wallet_entries (site_id, user_id, created_at);
CREATE UNIQUE INDEX walletentry_order_id_kind ON wallet_entries (order_id, kind);

CREATE TABLE payment_orders (
    id VARCHAR(36) NOT NULL PRIMARY KEY,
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
    pay_payload TEXT NOT NULL DEFAULT '',
    note VARCHAR(500) NOT NULL DEFAULT '',
    expires_at DATETIME NOT NULL,
    paid_at DATETIME NULL,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL
);

CREATE UNIQUE INDEX paymentorder_out_trade_no ON payment_orders (out_trade_no);
CREATE INDEX paymentorder_site_id_status_created_at ON payment_orders (site_id, status, created_at);
CREATE UNIQUE INDEX paymentorder_site_id_user_id_idempotency_key
    ON payment_orders (site_id, user_id, idempotency_key);
CREATE INDEX paymentorder_provider_provider_trade_no ON payment_orders (provider, provider_trade_no);

CREATE TABLE memberships (
    id VARCHAR(36) NOT NULL PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    starts_at DATETIME NOT NULL,
    expires_at DATETIME NOT NULL,
    order_id VARCHAR(36) NULL,
    created_at DATETIME NOT NULL,
    updated_at DATETIME NOT NULL
);

CREATE INDEX membership_site_id_user_id_expires_at ON memberships (site_id, user_id, expires_at);

CREATE TABLE content_entitlements (
    id VARCHAR(36) NOT NULL PRIMARY KEY,
    site_id VARCHAR(36) NOT NULL,
    user_id VARCHAR(36) NOT NULL,
    content_id VARCHAR(36) NOT NULL,
    order_id VARCHAR(36) NULL,
    created_at DATETIME NOT NULL
);

CREATE UNIQUE INDEX contententitlement_site_id_user_id_content_id
    ON content_entitlements (site_id, user_id, content_id);
CREATE INDEX contententitlement_site_id_content_id ON content_entitlements (site_id, content_id);

ALTER TABLE content_items ADD COLUMN paywall_enabled BOOLEAN NOT NULL DEFAULT 0;
ALTER TABLE content_items ADD COLUMN price_minor BIGINT NOT NULL DEFAULT 0;
ALTER TABLE content_items ADD COLUMN preview_percent INTEGER NOT NULL DEFAULT 30;
ALTER TABLE content_items ADD COLUMN preview_html TEXT NOT NULL DEFAULT '';
ALTER TABLE content_items ADD COLUMN lock_attachments BOOLEAN NOT NULL DEFAULT 1;
ALTER TABLE content_items ADD COLUMN attachment_ids TEXT NOT NULL DEFAULT '[]';
