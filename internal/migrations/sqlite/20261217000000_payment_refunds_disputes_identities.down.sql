DROP INDEX paymentidentity_site_id_provider_open_id;
DROP INDEX paymentidentity_site_id_user_id_provider;
DROP TABLE payment_identities;

DROP INDEX paymentdispute_provider_provider_dispute_id;
DROP INDEX paymentdispute_site_id_order_id;
DROP TABLE payment_disputes;

DROP INDEX paymentrefund_site_id_user_id_idempotency_key;
DROP INDEX paymentrefund_site_id_order_id;
DROP TABLE payment_refunds;

ALTER TABLE payment_orders DROP COLUMN refunded_minor;
