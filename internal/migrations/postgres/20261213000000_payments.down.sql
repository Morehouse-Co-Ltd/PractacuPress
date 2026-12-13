DROP INDEX IF EXISTS contententitlement_site_id_content_id;
DROP INDEX IF EXISTS contententitlement_site_id_user_id_content_id;
DROP TABLE IF EXISTS content_entitlements;

DROP INDEX IF EXISTS membership_site_id_user_id_expires_at;
DROP TABLE IF EXISTS memberships;

DROP INDEX IF EXISTS paymentorder_provider_provider_trade_no;
DROP INDEX IF EXISTS paymentorder_site_id_user_id_idempotency_key;
DROP INDEX IF EXISTS paymentorder_site_id_status_created_at;
DROP INDEX IF EXISTS paymentorder_out_trade_no;
DROP TABLE IF EXISTS payment_orders;

DROP INDEX IF EXISTS walletentry_order_id_kind;
DROP INDEX IF EXISTS walletentry_site_id_user_id_created_at;
DROP TABLE IF EXISTS wallet_entries;

DROP INDEX IF EXISTS wallet_site_id_user_id;
DROP TABLE IF EXISTS wallets;

DROP INDEX IF EXISTS paymentsetting_site_id;
DROP TABLE IF EXISTS payment_settings;

ALTER TABLE content_items DROP COLUMN IF EXISTS attachment_ids;
ALTER TABLE content_items DROP COLUMN IF EXISTS lock_attachments;
ALTER TABLE content_items DROP COLUMN IF EXISTS preview_html;
ALTER TABLE content_items DROP COLUMN IF EXISTS preview_percent;
ALTER TABLE content_items DROP COLUMN IF EXISTS price_minor;
ALTER TABLE content_items DROP COLUMN IF EXISTS paywall_enabled;
