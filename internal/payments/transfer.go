package payments

import (
	"context"
	"encoding/json"
	"time"
)

// PaymentTransfer is the payments.json document carried by a whole-site export.
// Gateway secrets are deliberately excluded: fieldcrypto envelopes are bound to
// the exporting deployment's key, and copying ciphertext into an archive would
// turn a portable content package into a credential leak.
type PaymentTransfer struct {
	Version      int                    `json:"version"`
	Settings     json.RawMessage        `json:"settings,omitempty"`
	Wallets      []Wallet               `json:"wallets,omitempty"`
	Entries      []PaymentTransferEntry `json:"entries,omitempty"`
	Orders       []PaymentTransferOrder `json:"orders,omitempty"`
	Memberships  []Membership           `json:"memberships,omitempty"`
	Entitlements []Entitlement          `json:"entitlements,omitempty"`
	Refunds      []Refund               `json:"refunds,omitempty"`
	Disputes     []Dispute              `json:"disputes,omitempty"`
	Identities   []PaymentIdentity      `json:"identities,omitempty"`
}

// PaymentTransferEntry is the ledger row in a site export. WalletEntry has
// internal fields without JSON tags, so the portable shape is explicit.
type PaymentTransferEntry struct {
	ID                string    `json:"id"`
	UserID            string    `json:"user_id"`
	Kind              string    `json:"kind"`
	BalanceDeltaMinor int64     `json:"balance_delta_minor"`
	PointsDelta       int64     `json:"points_delta"`
	BalanceAfterMinor int64     `json:"balance_after_minor"`
	PointsAfter       int64     `json:"points_after"`
	OrderID           string    `json:"order_id,omitempty"`
	ContentID         string    `json:"content_id,omitempty"`
	ActorID           string    `json:"actor_id,omitempty"`
	Note              string    `json:"note,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

// PaymentTransferOrder carries the provider identifiers needed to refund a
// migrated paid order. The browser payload is intentionally not exported.
type PaymentTransferOrder struct {
	ID              string     `json:"id"`
	UserID          string     `json:"user_id"`
	OutTradeNo      string     `json:"out_trade_no"`
	Provider        string     `json:"provider"`
	Purpose         string     `json:"purpose"`
	TargetID        string     `json:"target_id,omitempty"`
	AmountMinor     int64      `json:"amount_minor"`
	Currency        string     `json:"currency"`
	Status          string     `json:"status"`
	ProviderOrderID string     `json:"provider_order_id,omitempty"`
	ProviderTradeNo string     `json:"provider_trade_no,omitempty"`
	ProviderEventID string     `json:"provider_event_id,omitempty"`
	IdempotencyKey  string     `json:"idempotency_key,omitempty"`
	RefundedMinor   int64      `json:"refunded_minor"`
	Note            string     `json:"note,omitempty"`
	ExpiresAt       time.Time  `json:"expires_at"`
	PaidAt          *time.Time `json:"paid_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// PaymentImportResult is returned to the site import report.
type PaymentImportResult struct {
	Imported bool   `json:"imported"`
	Skipped  bool   `json:"skipped,omitempty"`
	Notice   string `json:"notice,omitempty"`
	Wallets  int    `json:"wallets"`
	Orders   int    `json:"orders"`
	Entries  int    `json:"entries"`
}

// PaymentDataStore is the narrow port the backup service uses for payments.json.
type PaymentDataStore interface {
	ExportSitePayments(ctx context.Context, siteID string) ([]byte, error)
	ImportSitePayments(ctx context.Context, siteID string, data []byte, contentIDMap map[string]string) (PaymentImportResult, error)
}
