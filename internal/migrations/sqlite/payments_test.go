package sqlite_migrations

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestPaymentsMigrationCreatesTablesAndContentColumns(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if _, err := db.Exec("CREATE TABLE content_items (id TEXT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}

	if err := executeMigration(db, "20261213000000_payments.up.sql"); err != nil {
		t.Fatal(err)
	}

	for _, table := range []string{
		"payment_settings", "wallets", "wallet_entries", "payment_orders",
		"memberships", "content_entitlements",
	} {
		if _, err := db.Exec("SELECT COUNT(*) FROM " + table); err != nil {
			t.Fatalf("table %s missing: %v", table, err)
		}
	}
	for _, column := range []string{
		"paywall_enabled", "price_minor", "preview_percent", "preview_html",
		"lock_attachments", "attachment_ids",
	} {
		if _, err := db.Exec("SELECT " + column + " FROM content_items LIMIT 0"); err != nil {
			t.Fatalf("content column %s missing: %v", column, err)
		}
	}

	// A wallet is unique per site and member, and a null idempotency key never
	// collides with another null (that is what makes the partial semantics work
	// on all three dialects).
	if _, err := db.Exec(`INSERT INTO wallets (id, site_id, user_id, created_at, updated_at)
		VALUES ('w1', 's1', 'u1', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO wallets (id, site_id, user_id, created_at, updated_at)
		VALUES ('w2', 's1', 'u1', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`); err == nil {
		t.Fatal("wallets allowed a duplicate (site_id, user_id)")
	}
	if _, err := db.Exec(`INSERT INTO payment_orders
		(id, site_id, user_id, out_trade_no, provider, purpose, amount_minor, currency, expires_at, created_at, updated_at)
		VALUES ('o1', 's1', 'u1', 'n1', 'stripe', 'recharge', 100, 'CNY', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO payment_orders
		(id, site_id, user_id, out_trade_no, provider, purpose, amount_minor, currency, expires_at, created_at, updated_at)
		VALUES ('o2', 's1', 'u1', 'n2', 'stripe', 'recharge', 100, 'CNY', CURRENT_TIMESTAMP, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)`); err != nil {
		t.Fatalf("two orders with a null idempotency key must coexist: %v", err)
	}

	if err := executeMigration(db, "20261213000000_payments.down.sql"); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{
		"payment_settings", "wallets", "wallet_entries", "payment_orders",
		"memberships", "content_entitlements",
	} {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?", table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("rollback left %s behind", table)
		}
	}
	if _, err := db.Exec("SELECT paywall_enabled FROM content_items LIMIT 0"); err == nil {
		t.Fatal("rollback left content paywall columns behind")
	}
}
