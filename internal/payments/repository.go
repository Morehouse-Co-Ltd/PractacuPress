package payments

import (
	"context"
	"time"
)

// Repository is the persistence contract. Every method is site scoped: a token
// is the only tenant boundary, so no caller supplied site may widen a query.
type Repository interface {
	Setting(ctx context.Context, siteID string) (SettingRecord, error)
	// SaveSetting upserts the document with a revision compare-and-swap. A stale
	// expectedRevision reports ErrConflict.
	SaveSetting(ctx context.Context, in SettingInput) (SettingRecord, error)
	Audit(ctx context.Context, audit Audit) error

	Wallet(ctx context.Context, siteID, userID string) (Wallet, error)
	Entries(ctx context.Context, siteID, userID string, limit int, after Cursor) ([]WalletEntry, string, error)

	CreateOrder(ctx context.Context, order Order) (Order, error)
	Order(ctx context.Context, siteID, orderID string) (Order, error)
	OrderByOutTradeNo(ctx context.Context, outTradeNo string) (Order, error)
	OrderByProviderTradeNo(ctx context.Context, provider, providerTradeNo string) (Order, error)
	OrderByIdempotency(ctx context.Context, siteID, userID, key string) (Order, error)
	UpdateOrderPayload(ctx context.Context, orderID, providerOrderID, payload string) error
	SetOrderStatus(ctx context.Context, orderID string, from []string, to, note string) (bool, error)

	// SettleOrder marks an external order paid and applies its fulfilment in one
	// transaction. A repeat settlement of an already paid order is a no-op that
	// returns the current wallet.
	SettleOrder(ctx context.Context, in Settlement) (Wallet, error)
	// BuyWithBalanceDebit debits the wallet and fulfils an article/VIP purchase in
	// one transaction. It is idempotent on an existing entitlement/membership.
	BuyWithBalance(ctx context.Context, in BalancePurchase) (Order, Wallet, error)

	ActiveMembership(ctx context.Context, siteID, userID string, at time.Time) (Membership, bool, error)
	HasEntitlement(ctx context.Context, siteID, userID, contentID string) (bool, error)
	Entitlement(ctx context.Context, siteID, userID, contentID string) (Entitlement, bool, error)
	LatestMembership(ctx context.Context, siteID, userID string) (Membership, bool, error)

	ListOrders(ctx context.Context, filter OrderFilter) ([]Order, string, error)
	Summary(ctx context.Context, siteID string) (Summary, error)
	BatchWallets(ctx context.Context, siteID string, userIDs []string) (map[string]MemberWallet, error)
	AdjustWallet(ctx context.Context, in Adjustment) (Wallet, error)
	// CurrencyChangeAllowed reports whether the site has no non-zero wallet and no
	// order history, the only state in which the settlement currency may change.
	CurrencyChangeAllowed(ctx context.Context, siteID string) (bool, error)

	CreateRefund(ctx context.Context, refund Refund) (Refund, error)
	Refund(ctx context.Context, siteID, refundID string) (Refund, error)
	RefundByIdempotency(ctx context.Context, siteID, userID, key string) (Refund, error)
	SetRefundStatus(ctx context.Context, refundID, status, providerRefundID, note string) error
	ListRefunds(ctx context.Context, filter RefundFilter) ([]Refund, error)
	// ApplyRefund succeeds a pending refund and reverses the wallet/entitlement
	// effects in one transaction.
	ApplyRefund(ctx context.Context, in RefundApplication) (Order, Wallet, error)

	CreateDispute(ctx context.Context, dispute Dispute) (Dispute, error)
	Dispute(ctx context.Context, siteID, disputeID string) (Dispute, error)
	DisputeByProviderID(ctx context.Context, provider, providerDisputeID string) (Dispute, error)
	ListDisputes(ctx context.Context, filter DisputeFilter) ([]Dispute, error)
	SetDisputeStatus(ctx context.Context, disputeID, status, note string, resolvedAt *time.Time) error
	// ApplyDispute revokes the benefits of the order and marks it disputed. It is
	// idempotent through the wallet entry keyed by the order and dispute kind.
	ApplyDispute(ctx context.Context, in DisputeApplication) (Order, Wallet, error)

	Identity(ctx context.Context, siteID, userID, provider string) (PaymentIdentity, error)
	SaveIdentity(ctx context.Context, identity PaymentIdentity) (PaymentIdentity, error)
}

// SettingRecord is the raw stored configuration plus its revision.
type SettingRecord struct {
	SiteID    string
	Document  []byte
	Secrets   []byte
	Revision  int
	UpdatedAt time.Time
}

// SettingInput is one reviewed save.
type SettingInput struct {
	SiteID           string
	Document         []byte
	Secrets          []byte
	ExpectedRevision int
	Audit            Audit
}

// Audit is one audit row written in the same transaction as the change it
// describes.
type Audit struct {
	SiteID    string
	ActorID   string
	Action    string
	Target    string
	RequestID string
	Detail    map[string]any
	At        time.Time
}

// Settlement is one verified external payment.
type Settlement struct {
	OrderID         string
	ProviderOrderID string
	ProviderTradeNo string
	ProviderEventID string
	AmountMinor     int64
	Currency        string
	PaidAt          time.Time
	// Points are computed by the service so the store stays policy free.
	Points int64
	// VIPDurationDays is the plan duration at settlement time.
	VIPDurationDays int
	Note            string
	Audit           Audit
}

// BalancePurchase is one wallet debit plus its fulfilment.
type BalancePurchase struct {
	Order           Order
	WalletSiteID    string
	WalletUserID    string
	AmountMinor     int64
	Currency        string
	Purpose         string
	TargetID        string
	Points          int64
	VIPDurationDays int
	Note            string
	Audit           Audit
}

// OrderFilter narrows the admin order list.
type OrderFilter struct {
	SiteID   string
	Status   string
	Provider string
	Purpose  string
	UserID   string
	Limit    int
	After    Cursor
}

// Cursor is a keyset page cursor for order and ledger listings.
type Cursor struct {
	CreatedAt time.Time
	ID        string
}

// Summary is the dashboard headline numbers.
type Summary struct {
	Currency           string `json:"currency"`
	PaidOrders         int    `json:"paid_orders"`
	RevenueMinor       int64  `json:"revenue_minor"`
	ActiveVIPs         int    `json:"active_vips"`
	WalletBalanceMinor int64  `json:"wallet_balance_minor"`
	PointsOutstanding  int64  `json:"points_outstanding"`
	PendingOrders      int    `json:"pending_orders"`
	ReviewOrders       int    `json:"review_orders"`
	RefundedMinor      int64  `json:"refunded_minor"`
	OpenDisputes       int    `json:"open_disputes"`
}

// RefundFilter narrows the admin after-sales list.
type RefundFilter struct {
	SiteID  string
	OrderID string
	Status  string
	Limit   int
}

// DisputeFilter narrows the admin chargeback list.
type DisputeFilter struct {
	SiteID  string
	OrderID string
	Status  string
	Limit   int
}

// RefundApplication succeeds a refund row and applies its financial reversal.
type RefundApplication struct {
	RefundID         string
	SiteID           string
	ProviderRefundID string
	Note             string
	Audit            Audit
	At               time.Time
}

// DisputeApplication applies the financial reversal for one dispute row.
type DisputeApplication struct {
	DisputeID string
	SiteID    string
	Note      string
	Audit     Audit
	At        time.Time
}

// PaymentIdentity is one provider payer identity (currently WeChat OpenID).
type PaymentIdentity struct {
	ID        string    `json:"id"`
	SiteID    string    `json:"site_id"`
	UserID    string    `json:"user_id"`
	Provider  string    `json:"provider"`
	OpenID    string    `json:"open_id"`
	UnionID   string    `json:"union_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// MemberWallet is one row of the admin member asset table.
type MemberWallet struct {
	UserID       string     `json:"user_id"`
	BalanceMinor int64      `json:"balance_minor"`
	Points       int64      `json:"points"`
	VIPActive    bool       `json:"vip_active"`
	VIPExpiresAt *time.Time `json:"vip_expires_at,omitempty"`
}

// Adjustment is an administrator balance/points correction.
type Adjustment struct {
	SiteID            string
	UserID            string
	ActorID           string
	Currency          string
	BalanceDeltaMinor int64
	PointsDelta       int64
	Note              string
	Audit             Audit
}
