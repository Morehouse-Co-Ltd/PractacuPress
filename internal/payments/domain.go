// Package payments owns money: gateway orders, the stored wallet and its ledger,
// points, VIP periods and article entitlements.
//
// The package is transport agnostic. It reports failures with sentinel errors and
// lets the HTTP layer translate them into Problems; it never reads a gin context.
//
// Money is int64 minor units everywhere. The gateway boundary is the only place a
// decimal string exists, and those conversions use the exact decimal helpers below,
// never float64.
package payments

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/practacu/practacu-press/internal/site"
)

// Provider identifiers. The same list is exposed by the options endpoint and
// stored in payment_orders.provider.
const (
	ProviderStripe   = "stripe"
	ProviderPayPal   = "paypal"
	ProviderWeChat   = "wechat"
	ProviderAlipay   = "alipay"
	ProviderEpay     = "epay"
	ProviderEpayCard = "epay_card"
	ProviderBalance  = "balance"
)

// Purposes a payment order can have.
const (
	PurposeRecharge = "recharge"
	PurposeArticle  = "article"
	PurposeVIP      = "vip"
)

// Order statuses.
const (
	StatusPending           = "pending"
	StatusPaid              = "paid"
	StatusFailed            = "failed"
	StatusExpired           = "expired"
	StatusReview            = "review"
	StatusCancelled         = "cancelled"
	StatusRefunded          = "refunded"
	StatusPartiallyRefunded = "partially_refunded"
	StatusDisputed          = "disputed"
)

// Ledger entry kinds.
const (
	EntryRecharge        = "recharge"
	EntryPointsEarn      = "points_earn"
	EntryPurchaseArticle = "purchase_article"
	EntryPurchaseVIP     = "purchase_vip"
	EntryAdjustment      = "adjustment"
	EntryRefund          = "refund"
	EntryDispute         = "dispute"
)

// Currency minor unit exponents. The set is deliberately small: a site picks one
// currency, and every provider declares whether it supports it.
var currencyExponents = map[string]int{
	"CNY": 2, "USD": 2, "EUR": 2, "GBP": 2, "HKD": 2,
	"SGD": 2, "AUD": 2, "CAD": 2, "JPY": 0,
}

// SupportedCurrency reports whether the site currency table knows the code.
func SupportedCurrency(currency string) bool {
	_, ok := currencyExponents[strings.ToUpper(strings.TrimSpace(currency))]
	return ok
}

// CurrencyMinorUnits returns the number of minor units in one major unit.
func CurrencyMinorUnits(currency string) int {
	if exponent, ok := currencyExponents[strings.ToUpper(strings.TrimSpace(currency))]; ok {
		return exponent
	}
	return 2
}

// ParseMajorAmount converts a gateway or browser decimal string into minor units.
//
// It is exact: "12.3" becomes 1230 for a two-decimal currency, "100" becomes 100
// for JPY, and more fractional digits than the currency has are rejected instead of
// rounded.
func ParseMajorAmount(currency, value string) (int64, error) {
	currency = strings.ToUpper(strings.TrimSpace(currency))
	if !SupportedCurrency(currency) {
		return 0, fmt.Errorf("%w: unsupported currency %q", ErrInvalidInput, currency)
	}
	exponent := CurrencyMinorUnits(currency)
	text := strings.TrimSpace(value)
	if text == "" {
		return 0, fmt.Errorf("%w: empty amount", ErrInvalidInput)
	}
	if strings.HasPrefix(text, "+") || strings.HasPrefix(text, "-") {
		return 0, fmt.Errorf("%w: amount must be positive", ErrInvalidInput)
	}
	integer, fraction, hasFraction := strings.Cut(text, ".")
	if integer == "" || (hasFraction && fraction == "") {
		return 0, fmt.Errorf("%w: malformed amount %q", ErrInvalidInput, value)
	}
	if len(fraction) > exponent {
		return 0, fmt.Errorf("%w: amount has more than %d decimal places", ErrInvalidInput, exponent)
	}
	for _, part := range []string{integer, fraction} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, fmt.Errorf("%w: malformed amount %q", ErrInvalidInput, value)
			}
		}
	}
	whole, err := strconv.ParseInt(integer, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("%w: amount is too large", ErrInvalidInput)
	}
	for len(fraction) < exponent {
		fraction += "0"
	}
	var frac int64
	if fraction != "" {
		frac, err = strconv.ParseInt(fraction, 10, 64)
		if err != nil {
			return 0, fmt.Errorf("%w: malformed amount", ErrInvalidInput)
		}
	}
	if whole > math.MaxInt64/1000000 || frac > math.MaxInt64 {
		return 0, fmt.Errorf("%w: amount is too large", ErrInvalidInput)
	}
	return whole*pow10(exponent) + frac, nil
}

// FormatMajorAmount renders minor units in the exact decimal form gateways want.
func FormatMajorAmount(currency string, minor int64) string {
	exponent := CurrencyMinorUnits(currency)
	if exponent == 0 {
		return strconv.FormatInt(minor, 10)
	}
	if minor < 0 {
		return "-" + FormatMajorAmount(currency, -minor)
	}
	scale := pow10(exponent)
	return fmt.Sprintf("%d.%0*d", minor/scale, exponent, minor%scale)
}

func pow10(exponent int) int64 {
	out := int64(1)
	for i := 0; i < exponent; i++ {
		out *= 10
	}
	return out
}

// PointsFor returns the integer points awarded for one paid amount. Rate is points
// per whole major unit, so a 1.00 CNY payment at rate 10 earns 10 points and a 0.50
// payment earns 5.
func PointsFor(currency string, amountMinor, rate int64) int64 {
	if amountMinor <= 0 || rate <= 0 {
		return 0
	}
	units := pow10(CurrencyMinorUnits(currency))
	return amountMinor * rate / units
}

// Actor is the authenticated caller as the payments module needs it.
type Actor struct {
	UserID        string
	SiteID        string
	Role          site.Role
	CanManageSite bool
}

// CanManage reports whether the caller holds the manage_site capability.
func (a Actor) CanManage() bool {
	return a.CanManageSite || a.Role.AtLeast(site.RoleSiteAdmin)
}

// VIPPlan is the one configurable membership product.
type VIPPlan struct {
	// ID identifies the plan inside one site. Orders store it in target_id so a
	// membership row can still be attributed after the plan list changes.
	ID           string            `json:"id"`
	Enabled      bool              `json:"enabled"`
	PriceMinor   int64             `json:"price_minor"`
	DurationDays int               `json:"duration_days"`
	Names        map[string]string `json:"names"`
	Icon         string            `json:"icon"`
	Color        string            `json:"color"`
}

// Name picks a display name for a locale, falling back to zh-CN and then English.
func (p VIPPlan) Name(locale string) string {
	for _, candidate := range []string{locale, "zh-CN", "en"} {
		if value := strings.TrimSpace(p.Names[candidate]); value != "" {
			return value
		}
	}
	return ""
}

// ProviderSettings is the non-secret part of one gateway configuration.
type ProviderSettings struct {
	Enabled    bool   `json:"enabled"`
	GatewayURL string `json:"gateway_url,omitempty"`
	PID        string `json:"pid,omitempty"`
	CardType   string `json:"card_type,omitempty"`
	ClientID   string `json:"client_id,omitempty"`
	AppID      string `json:"app_id,omitempty"`
	MchID      string `json:"mchid,omitempty"`
	SerialNo   string `json:"serial_no,omitempty"`
	Sandbox    bool   `json:"sandbox,omitempty"`
	// WeChat H5 and JSAPI are on by default. The disabled spellings let an
	// existing stored document (which has neither field) keep working without a
	// migration that would have to guess at the administrator's intent.
	WeChatH5Disabled    bool `json:"wechat_h5_disabled,omitempty"`
	WeChatJSAPIDisabled bool `json:"wechat_jsapi_disabled,omitempty"`
}

// Settings is the stored non-secret configuration of one site.
type Settings struct {
	Enabled               bool    `json:"enabled"`
	Currency              string  `json:"currency"`
	WalletEnabled         bool    `json:"wallet_enabled"`
	PointsEnabled         bool    `json:"points_enabled"`
	PointsPerUnit         int64   `json:"points_per_unit"`
	RechargeMinMinor      int64   `json:"recharge_min_minor"`
	RechargeMaxMinor      int64   `json:"recharge_max_minor"`
	DefaultPreviewPercent int     `json:"default_preview_percent"`
	AttachmentsLocked     bool    `json:"attachments_locked"`
	NotifyBaseURL         string  `json:"notify_base_url"`
	VIP                   VIPPlan `json:"vip"`
	// VIPPlans is the current list. VIP mirrors the first plan so older stored
	// documents and older clients keep working; this field wins when non-empty.
	VIPPlans  []VIPPlan                   `json:"vip_plans"`
	Providers map[string]ProviderSettings `json:"providers"`
}

// DefaultSettings is the state of a site that never opened the payments page.
//
// It is intentionally harmless: the module is on, no provider is configured, the
// wallet exists but no recharge can be created, and the VIP plan is off. An
// administrator has to add credentials before any money can move.
func DefaultSettings() Settings {
	return Settings{
		Enabled:               true,
		Currency:              "CNY",
		WalletEnabled:         true,
		PointsEnabled:         true,
		PointsPerUnit:         0,
		RechargeMinMinor:      100,
		RechargeMaxMinor:      500000,
		DefaultPreviewPercent: 30,
		AttachmentsLocked:     true,
		VIP: VIPPlan{
			Enabled:      false,
			PriceMinor:   0,
			DurationDays: 30,
			Names:        map[string]string{"zh-CN": "会员", "en": "Member"},
			Icon:         "sparkle",
			Color:        "#8b5cf6",
		},
		Providers: map[string]ProviderSettings{
			ProviderStripe:   {},
			ProviderPayPal:   {Sandbox: true},
			ProviderWeChat:   {},
			ProviderAlipay:   {},
			ProviderEpay:     {CardType: "bank"},
			ProviderEpayCard: {CardType: "bank"},
		},
	}
}

// NormalizeSettings fills defaults and trims user supplied strings. It does not
// reject: ValidateSettings is the gate the save path uses.
func NormalizeSettings(in Settings) Settings {
	out := in
	out.Currency = strings.ToUpper(strings.TrimSpace(out.Currency))
	if out.Currency == "" {
		out.Currency = "CNY"
	}
	if out.Providers == nil {
		out.Providers = map[string]ProviderSettings{}
	}
	for id, provider := range out.Providers {
		provider.GatewayURL = strings.TrimSpace(provider.GatewayURL)
		provider.PID = strings.TrimSpace(provider.PID)
		provider.CardType = strings.TrimSpace(provider.CardType)
		provider.ClientID = strings.TrimSpace(provider.ClientID)
		provider.AppID = strings.TrimSpace(provider.AppID)
		provider.MchID = strings.TrimSpace(provider.MchID)
		provider.SerialNo = strings.TrimSpace(provider.SerialNo)
		out.Providers[id] = provider
	}
	out.NotifyBaseURL = strings.TrimRight(strings.TrimSpace(out.NotifyBaseURL), "/")
	out.VIPPlans = normalizeVIPPlans(out.VIP, out.VIPPlans)
	if len(out.VIPPlans) > 0 {
		out.VIP = out.VIPPlans[0]
	}
	return out
}

func normalizeVIPPlans(legacy VIPPlan, plans []VIPPlan) []VIPPlan {
	if len(plans) == 0 {
		plans = []VIPPlan{legacy}
	}
	out := make([]VIPPlan, 0, len(plans))
	for index, plan := range plans {
		plan.ID = strings.TrimSpace(plan.ID)
		if plan.ID == "" {
			if index == 0 {
				plan.ID = "default"
			} else {
				plan.ID = fmt.Sprintf("vip-%d", index+1)
			}
		}
		plan.Names = normalizeNames(plan.Names)
		plan.Icon = strings.TrimSpace(plan.Icon)
		plan.Color = strings.ToUpper(strings.TrimSpace(plan.Color))
		out = append(out, plan)
	}
	return out
}

// EffectiveVIPPlans returns the stored list or the legacy single plan projected
// as a one-item list.
func (s Settings) EffectiveVIPPlans() []VIPPlan {
	if len(s.VIPPlans) > 0 {
		return s.VIPPlans
	}
	return normalizeVIPPlans(s.VIP, nil)
}

// EnabledVIPPlans returns enabled plans in display order.
func (s Settings) EnabledVIPPlans() []VIPPlan {
	out := make([]VIPPlan, 0)
	for _, plan := range s.EffectiveVIPPlans() {
		if plan.Enabled {
			out = append(out, plan)
		}
	}
	return out
}

// VIPPlanByID finds one plan by its stable id.
func (s Settings) VIPPlanByID(id string) (VIPPlan, bool) {
	id = strings.TrimSpace(id)
	if id == "" {
		return VIPPlan{}, false
	}
	for _, plan := range s.EffectiveVIPPlans() {
		if plan.ID == id {
			return plan, true
		}
	}
	return VIPPlan{}, false
}

// FirstVIPPlan returns the first enabled plan, falling back to the first plan.
func (s Settings) FirstVIPPlan() (VIPPlan, bool) {
	plans := s.EffectiveVIPPlans()
	for _, plan := range plans {
		if plan.Enabled {
			return plan, true
		}
	}
	if len(plans) > 0 {
		return plans[0], true
	}
	return VIPPlan{}, false
}

func validVIPPlanID(value string) bool {
	if len(value) == 0 || len(value) > 40 {
		return false
	}
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func normalizeNames(in map[string]string) map[string]string {
	out := map[string]string{}
	for key, value := range in {
		if !utf8.ValidString(key) || !utf8.ValidString(value) {
			continue
		}
		out[key] = strings.TrimSpace(value)
	}
	if out["zh-CN"] == "" && out["en"] == "" {
		out["zh-CN"] = "会员"
	}
	return out
}

// ValidateSettings bounds every field the dashboard can write.
func ValidateSettings(in Settings) error {
	if !SupportedCurrency(in.Currency) {
		return fmt.Errorf("%w: unsupported currency %q", ErrInvalidInput, in.Currency)
	}
	if in.PointsPerUnit < 0 || in.PointsPerUnit > 100000 {
		return fmt.Errorf("%w: points_per_unit must be between 0 and 100000", ErrInvalidInput)
	}
	if in.RechargeMinMinor <= 0 || in.RechargeMaxMinor <= 0 || in.RechargeMinMinor > in.RechargeMaxMinor {
		return fmt.Errorf("%w: recharge bounds are invalid", ErrInvalidInput)
	}
	if in.RechargeMaxMinor > 100_000_000 {
		return fmt.Errorf("%w: recharge_max_minor is too large", ErrInvalidInput)
	}
	if in.DefaultPreviewPercent < 0 || in.DefaultPreviewPercent > 95 {
		return fmt.Errorf("%w: default_preview_percent must be between 0 and 95", ErrInvalidInput)
	}
	plans := NormalizeSettings(in).VIPPlans
	if len(plans) > 12 {
		return fmt.Errorf("%w: at most 12 VIP plans are allowed", ErrInvalidInput)
	}
	seenPlans := map[string]struct{}{}
	for _, plan := range plans {
		if !validVIPPlanID(plan.ID) {
			return fmt.Errorf("%w: VIP plan id is invalid", ErrInvalidInput)
		}
		if _, exists := seenPlans[plan.ID]; exists {
			return fmt.Errorf("%w: duplicate VIP plan id %q", ErrInvalidInput, plan.ID)
		}
		seenPlans[plan.ID] = struct{}{}
		if plan.Enabled {
			if plan.PriceMinor <= 0 {
				return fmt.Errorf("%w: VIP price must be positive when the plan is enabled", ErrInvalidInput)
			}
			if plan.DurationDays < 1 || plan.DurationDays > 3650 {
				return fmt.Errorf("%w: VIP duration must be between 1 and 3650 days", ErrInvalidInput)
			}
			if strings.TrimSpace(plan.Names["zh-CN"]) == "" {
				return fmt.Errorf("%w: VIP needs a zh-CN name", ErrInvalidInput)
			}
		}
		if plan.PriceMinor < 0 || plan.PriceMinor > 100_000_000 {
			return fmt.Errorf("%w: VIP price is out of range", ErrInvalidInput)
		}
		if plan.Icon != "" && !validIconName(plan.Icon) {
			return fmt.Errorf("%w: VIP icon must be a lowercase icon name", ErrInvalidInput)
		}
		if plan.Color != "" && !validHexColor(plan.Color) {
			return fmt.Errorf("%w: VIP color must be #RRGGBB", ErrInvalidInput)
		}
	}
	for id, provider := range in.Providers {
		if err := validateProviderSettings(id, provider); err != nil {
			return err
		}
	}
	return nil
}

func validateProviderSettings(id string, provider ProviderSettings) error {
	switch id {
	case ProviderStripe, ProviderPayPal, ProviderWeChat, ProviderAlipay, ProviderEpay, ProviderEpayCard:
	default:
		return fmt.Errorf("%w: unknown provider %q", ErrInvalidInput, id)
	}
	for name, value := range map[string]string{
		"gateway_url": provider.GatewayURL,
		"pid":         provider.PID,
		"card_type":   provider.CardType,
		"client_id":   provider.ClientID,
		"app_id":      provider.AppID,
		"mchid":       provider.MchID,
		"serial_no":   provider.SerialNo,
	} {
		if len([]rune(value)) > 500 {
			return fmt.Errorf("%w: %s.%s is too long", ErrInvalidInput, id, name)
		}
	}
	if provider.GatewayURL != "" {
		if !strings.HasPrefix(provider.GatewayURL, "https://") && !strings.HasPrefix(provider.GatewayURL, "http://") {
			return fmt.Errorf("%w: %s.gateway_url must be an http(s) URL", ErrInvalidInput, id)
		}
		if strings.ContainsAny(provider.GatewayURL, " \t\r\n") {
			return fmt.Errorf("%w: %s.gateway_url contains whitespace", ErrInvalidInput, id)
		}
	}
	return nil
}

func validIconName(value string) bool {
	if len(value) == 0 || len(value) > 32 {
		return false
	}
	for _, r := range value {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return false
		}
	}
	return true
}

func validHexColor(value string) bool {
	if len(value) != 7 || value[0] != '#' {
		return false
	}
	for _, r := range value[1:] {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') && (r < 'A' || r > 'F') {
			return false
		}
	}
	return true
}

// IsConfiguredProvider reports whether the provider should be offered at checkout.
// The secret check is done by the service, which owns the cipher.
func (s Settings) IsConfiguredProvider(id string) bool {
	provider, ok := s.Providers[id]
	if !ok || !provider.Enabled {
		return false
	}
	switch id {
	case ProviderStripe:
		return true
	case ProviderPayPal:
		return provider.ClientID != ""
	case ProviderWeChat:
		return provider.AppID != "" && provider.MchID != "" && provider.SerialNo != ""
	case ProviderAlipay:
		return provider.AppID != ""
	case ProviderEpay, ProviderEpayCard:
		return provider.GatewayURL != "" && provider.PID != ""
	}
	return false
}

// ProviderSupportsCurrency is the checkout gate in front of every gateway.
func ProviderSupportsCurrency(provider, currency string) bool {
	currency = strings.ToUpper(currency)
	switch provider {
	case ProviderWeChat, ProviderAlipay, ProviderEpay, ProviderEpayCard:
		return currency == "CNY"
	case ProviderStripe, ProviderPayPal:
		return SupportedCurrency(currency)
	default:
		return false
	}
}

// ProviderLabel is stable metadata for the public options payload. The frontend
// translates the returned kind, not this English label.
func ProviderKind(provider string) string {
	switch provider {
	case ProviderStripe, ProviderEpayCard:
		return "card"
	case ProviderPayPal:
		return "paypal"
	case ProviderWeChat:
		return "wechat"
	case ProviderAlipay:
		return "alipay"
	case ProviderEpay:
		return "epay"
	}
	return "unknown"
}

// Wallet is one member's stored balance and points.
type Wallet struct {
	SiteID       string    `json:"site_id"`
	UserID       string    `json:"user_id"`
	Currency     string    `json:"currency"`
	BalanceMinor int64     `json:"balance_minor"`
	Points       int64     `json:"points"`
	Version      int       `json:"-"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// WalletEntry is one ledger row.
type WalletEntry struct {
	ID                string
	SiteID            string
	UserID            string
	Kind              string
	BalanceDeltaMinor int64
	PointsDelta       int64
	BalanceAfterMinor int64
	PointsAfter       int64
	OrderID           string
	ContentID         string
	ActorID           string
	Note              string
	CreatedAt         time.Time
}

// Order is one purchase attempt.
type Order struct {
	ID              string     `json:"id"`
	SiteID          string     `json:"site_id"`
	UserID          string     `json:"user_id"`
	OutTradeNo      string     `json:"out_trade_no"`
	Provider        string     `json:"provider"`
	Purpose         string     `json:"purpose"`
	TargetID        string     `json:"target_id,omitempty"`
	AmountMinor     int64      `json:"amount_minor"`
	Currency        string     `json:"currency"`
	Status          string     `json:"status"`
	ProviderOrderID string     `json:"-"`
	ProviderTradeNo string     `json:"-"`
	ProviderEventID string     `json:"-"`
	IdempotencyKey  string     `json:"-"`
	RequestHash     string     `json:"-"`
	PayPayload      string     `json:"-"`
	Note            string     `json:"-"`
	RefundedMinor   int64      `json:"refunded_minor"`
	ExpiresAt       time.Time  `json:"expires_at"`
	PaidAt          *time.Time `json:"paid_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// Membership is one VIP period.
type Membership struct {
	ID        string    `json:"id"`
	SiteID    string    `json:"site_id"`
	UserID    string    `json:"user_id"`
	StartsAt  time.Time `json:"starts_at"`
	ExpiresAt time.Time `json:"expires_at"`
	OrderID   string    `json:"order_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// Entitlement is one permanent article unlock.
type Entitlement struct {
	ID        string    `json:"id"`
	SiteID    string    `json:"site_id"`
	UserID    string    `json:"user_id"`
	ContentID string    `json:"content_id"`
	OrderID   string    `json:"order_id,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// PayloadKind is the discriminated union the SPA knows how to render.
type PayloadKind string

// Payment payload kinds.
const (
	PayloadRedirect    PayloadKind = "redirect"
	PayloadQR          PayloadKind = "qr"
	PayloadForm        PayloadKind = "form"
	PayloadWeChatJSAPI PayloadKind = "wechat_jsapi"
)

// PaymentPayload is safe to hand to the browser: no credential ever appears here.
type PaymentPayload struct {
	Kind      PayloadKind       `json:"kind"`
	URL       string            `json:"url,omitempty"`
	Value     string            `json:"value,omitempty"`
	Action    string            `json:"action,omitempty"`
	Method    string            `json:"method,omitempty"`
	Fields    map[string]string `json:"fields,omitempty"`
	ExpiresAt *time.Time        `json:"expires_at,omitempty"`
}

// CallbackResult is what a verified provider notification says about an order.
type CallbackResult struct {
	OutTradeNo      string
	ProviderOrderID string
	ProviderTradeNo string
	ProviderEventID string
	AmountMinor     int64
	Currency        string
	Paid            bool
	State           string
	// Dispute is set for a chargeback/dispute notification instead of a payment
	// success. The order is resolved from ProviderTradeNo then.
	Dispute *DisputeEvent
}

// DisputeEvent is the provider-side description of one chargeback.
type DisputeEvent struct {
	ProviderDisputeID string
	Status            string
	Reason            string
	AmountMinor       int64
	Currency          string
}

// RefundResult is the gateway answer to a refund request.
type RefundResult struct {
	ProviderRefundID string
}

// Refund is one refund row shown in the admin after-sales view.
type Refund struct {
	ID               string    `json:"id"`
	SiteID           string    `json:"site_id"`
	OrderID          string    `json:"order_id"`
	UserID           string    `json:"user_id"`
	Provider         string    `json:"provider"`
	ProviderRefundID string    `json:"provider_refund_id,omitempty"`
	IdempotencyKey   string    `json:"-"`
	AmountMinor      int64     `json:"amount_minor"`
	Currency         string    `json:"currency"`
	Status           string    `json:"status"`
	Reason           string    `json:"reason"`
	Note             string    `json:"note"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// Dispute is one chargeback row shown in the admin after-sales view.
type Dispute struct {
	ID                string     `json:"id"`
	SiteID            string     `json:"site_id"`
	OrderID           string     `json:"order_id"`
	UserID            string     `json:"user_id"`
	Provider          string     `json:"provider"`
	ProviderDisputeID string     `json:"provider_dispute_id,omitempty"`
	Status            string     `json:"status"`
	Reason            string     `json:"reason"`
	AmountMinor       int64      `json:"amount_minor"`
	Currency          string     `json:"currency"`
	Note              string     `json:"note"`
	ResolvedAt        *time.Time `json:"resolved_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
}

// QueryResult is the same information obtained by an active provider query.
type QueryResult = CallbackResult

// PaidAccess is the answer content asks before projecting a paid article.
type PaidAccess struct {
	Entitled   bool   `json:"entitled"`
	VIP        bool   `json:"vip"`
	Available  bool   `json:"available"`
	PriceMinor int64  `json:"price_minor,omitempty"`
	Currency   string `json:"currency,omitempty"`
}

// Sentinels.
var (
	ErrInvalidInput        = errors.New("payments: invalid input")
	ErrNotFound            = errors.New("payments: not found")
	ErrDisabled            = errors.New("payments: disabled")
	ErrWalletDisabled      = errors.New("payments: wallet disabled")
	ErrInsufficientBalance = errors.New("payments: insufficient balance")
	ErrPaymentRequired     = errors.New("payments: payment required")
	ErrNotConfigured       = errors.New("payments: provider not configured")
	ErrCurrencyUnsupported = errors.New("payments: currency unsupported")
	ErrCurrencyLocked      = errors.New("payments: currency is locked")
	ErrNotPayable          = errors.New("payments: order is not payable")
	ErrAlreadyOwned        = errors.New("payments: already owned")
	ErrConflict            = errors.New("payments: conflict")
	ErrProvider            = errors.New("payments: provider request failed")
	ErrSignature           = errors.New("payments: invalid signature")
	ErrOpenIDRequired      = errors.New("payments: WeChat OpenID is required")
	ErrRefundNotAllowed    = errors.New("payments: refund is not allowed")
	ErrDisputeExists       = errors.New("payments: dispute already exists")
)

// SortProviderIDs keeps the options payload deterministic.
func SortProviderIDs(ids []string) []string {
	sort.Strings(ids)
	return ids
}
