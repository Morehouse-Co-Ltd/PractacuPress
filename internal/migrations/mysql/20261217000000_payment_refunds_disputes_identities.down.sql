DROP TABLE payment_identities;
DROP TABLE payment_disputes;
DROP TABLE payment_refunds;
ALTER TABLE payment_orders DROP COLUMN refunded_minor;
