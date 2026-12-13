DROP INDEX contententitlement_site_id_content_id;
DROP INDEX contententitlement_site_id_user_id_content_id;
DROP TABLE content_entitlements;

DROP INDEX membership_site_id_user_id_expires_at;
DROP TABLE memberships;

DROP INDEX paymentorder_provider_provider_trade_no;
DROP INDEX paymentorder_site_id_user_id_idempotency_key;
DROP INDEX paymentorder_site_id_status_created_at;
DROP INDEX paymentorder_out_trade_no;
DROP TABLE payment_orders;

DROP INDEX walletentry_order_id_kind;
DROP INDEX walletentry_site_id_user_id_created_at;
DROP TABLE wallet_entries;

DROP INDEX wallet_site_id_user_id;
DROP TABLE wallets;

DROP INDEX paymentsetting_site_id;
DROP TABLE payment_settings;

ALTER TABLE content_items DROP COLUMN attachment_ids;
ALTER TABLE content_items DROP COLUMN lock_attachments;
ALTER TABLE content_items DROP COLUMN preview_html;
ALTER TABLE content_items DROP COLUMN preview_percent;
ALTER TABLE content_items DROP COLUMN price_minor;
ALTER TABLE content_items DROP COLUMN paywall_enabled;
