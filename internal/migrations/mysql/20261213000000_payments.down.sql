DROP TABLE content_entitlements;
DROP TABLE memberships;
DROP TABLE payment_orders;
DROP TABLE wallet_entries;
DROP TABLE wallets;
DROP TABLE payment_settings;

ALTER TABLE content_items DROP COLUMN attachment_ids;
ALTER TABLE content_items DROP COLUMN lock_attachments;
ALTER TABLE content_items DROP COLUMN preview_html;
ALTER TABLE content_items DROP COLUMN preview_percent;
ALTER TABLE content_items DROP COLUMN price_minor;
ALTER TABLE content_items DROP COLUMN paywall_enabled;
