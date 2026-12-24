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
	ProviderStripe  = "stripe"
	ProviderPayPal  = "paypal"
	ProviderWeChat  = "wechat"
	ProviderAlipay  = "alipay"
	ProviderEpay    = "epay"
	ProviderBalance = "balance"
)

// WeChat Pay product scenes supported by the direct-merchant APIv3 integration.
const (
	WeChatSceneJSAPI  = "jsapi"
	WeChatSceneH5     = "h5"
	WeChatSceneNative = "native"
)

// Alipay product scenes. Every value maps to one official open-platform
// product and therefore to one gateway method:
//
//	jsapi → alipay.trade.create   (JSAPI 支付，由 my.tradePay 唤起收银台)
//	wap   → alipay.trade.wap.pay  (手机网站支付)
//	page  → alipay.trade.page.pay (电脑网站支付)
//	face  → alipay.trade.pay      (当面付 · 付款码支付，scene=bar_code)
const (
	AlipaySceneJSAPI = "jsapi"
	AlipaySceneWAP   = "wap"
	AlipayScenePage  = "page"
	AlipaySceneFace  = "face"
)

// Epay signing protocol versions. v1 uses MD5 with the merchant key; v2 uses
// SHA256WithRSA with the merchant private key and platform public key.
const (
	EpayAlgorithmV1 = "v1"
	EpayAlgorithmV2 = "v2"
)

// configuredWeChatScene returns the explicitly selected scene, or an empty
// string for a legacy setting which used user-agent routing.
func configuredWeChatScene(settings ProviderSettings) string {
	scene := strings.ToLower(strings.TrimSpace(settings.WeChatScene))
	switch scene {
	case WeChatSceneJSAPI, WeChatSceneH5, WeChatSceneNative:
		return scene
	default:
		return ""
	}
}

func configuredEpayAlgorithm(settings ProviderSettings) string {
	if strings.EqualFold(strings.TrimSpace(settings.EpayAlgorithm), EpayAlgorithmV2) {
		return EpayAlgorithmV2
	}
	return EpayAlgorithmV1
}

// configuredAlipayScene returns the explicitly selected Alipay product, or an
// empty string when the stored document predates the product selector.
func configuredAlipayScene(settings ProviderSettings) string {
	switch strings.ToLower(strings.TrimSpace(settings.AlipayScene)) {
	case AlipaySceneJSAPI, AlipaySceneWAP, AlipayScenePage, AlipaySceneFace:
		return strings.ToLower(strings.TrimSpace(settings.AlipayScene))
	default:
		return ""
	}
}

// effectiveAlipayScenes lists the Alipay products a site may pay with.
//
// Explicit payment-interface cards win, so an administrator can offer desktop
// web, mobile web, JSAPI and face-to-face side by side. Documents without any
// Alipay card fall back to the single stored scene, and a document saved before
// the selector existed keeps the desktop web product the first integration used.
func (s Settings) effectiveAlipayScenes() []string {
	out := make([]string, 0, 4)
	seen := map[string]bool{}
	for _, item := range s.PaymentInterfaces {
		if item.Provider != ProviderAlipay {
			continue
		}
		option := strings.ToLower(strings.TrimSpace(item.Option))
		switch option {
		case AlipaySceneJSAPI, AlipaySceneWAP, AlipayScenePage, AlipaySceneFace:
		default:
			continue
		}
		if seen[option] {
			continue
		}
		seen[option] = true
		out = append(out, option)
	}
	if len(out) > 0 {
		return out
	}
	if scene := configuredAlipayScene(s.Providers[ProviderAlipay]); scene != "" {
		return []string{scene}
	}
	return []string{AlipayScenePage}
}

// alipaySceneAllowed reports whether one Alipay product may be used right now.
func (s Settings) alipaySceneAllowed(scene string) bool {
	scene = strings.ToLower(strings.TrimSpace(scene))
	for _, item := range s.effectiveAlipayScenes() {
		if item == scene {
			return true
		}
	}
	return false
}

// defaultAlipayScene picks the product used when the caller did not choose one.
// Desktop web first, then mobile web, face-to-face and finally JSAPI, which
// needs an authorized buyer and therefore should never be the silent default.
func defaultAlipayScene(scenes []string) string {
	for _, preferred := range []string{AlipayScenePage, AlipaySceneWAP, AlipaySceneFace, AlipaySceneJSAPI} {
		for _, scene := range scenes {
			if scene == preferred {
				return preferred
			}
		}
	}
	if len(scenes) > 0 {
		return scenes[0]
	}
	return AlipayScenePage
}

// PaymentInterface is one added payment-interface card. A provider may appear
// multiple times with different options (for example WeChat JSAPI and H5), so
// the unique key is the combination of provider and option, not the provider
// alone. Credentials remain on ProviderSettings and are shared by its cards.
type PaymentInterface struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Option   string `json:"option,omitempty"`
	// Options holds Epay v1/v2 payment channels selected together. Other
	// providers keep using the single Option field above.
	Options   []string `json:"options,omitempty"`
	ImageURL  string   `json:"image_url,omitempty"`
	Algorithm string   `json:"algorithm,omitempty"`
}

// Payment options shown by the payment-interface dialog. The frontend keeps a
// matching list; validation uses this one so duplicate provider+option pairs
// cannot be persisted even if a client bypasses the UI.
var paymentInterfaceChoices = map[string][]string{
	ProviderWeChat: {WeChatSceneJSAPI, WeChatSceneH5, WeChatSceneNative},
	ProviderAlipay: {AlipaySceneJSAPI, AlipaySceneWAP, AlipayScenePage, AlipaySceneFace},
	ProviderEpay:   {"wxpay", "alipay", "qqpay"},
}

func defaultPaymentInterfaceOption(provider string, settings ProviderSettings) string {
	switch provider {
	case ProviderWeChat:
		if scene := configuredWeChatScene(settings); scene != "" {
			return scene
		}
		return WeChatSceneJSAPI
	case ProviderAlipay:
		if scene := configuredAlipayScene(settings); scene != "" {
			return scene
		}
		return AlipaySceneJSAPI
	case ProviderEpay:
		switch settings.CardType {
		case "wxpay", "alipay", "qqpay":
			return settings.CardType
		}
		return "wxpay"
	default:
		return ""
	}
}

// effectiveWeChatScenes returns the enabled WeChat products. Explicit payment
// interface records win; documents without them keep the previous single-scene
// or independent-toggle behaviour.
func (s Settings) effectiveWeChatScenes() []string {
	if len(s.PaymentInterfaces) > 0 {
		out := []string{}
		for _, item := range s.PaymentInterfaces {
			if item.Provider != ProviderWeChat {
				continue
			}
			option := strings.TrimSpace(item.Option)
			if option == "" {
				continue
			}
			found := false
			for _, existing := range out {
				if existing == option {
					found = true
					break
				}
			}
			if !found {
				out = append(out, option)
			}
		}
		return out
	}
	provider := s.Providers[ProviderWeChat]
	if scene := configuredWeChatScene(provider); scene != "" {
		return []string{scene}
	}
	out := []string{}
	if !provider.WeChatJSAPIDisabled {
		out = append(out, WeChatSceneJSAPI)
	}
	if !provider.WeChatH5Disabled {
		out = append(out, WeChatSceneH5)
	}
	out = append(out, WeChatSceneNative)
	return out
}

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
	Enabled       bool   `json:"enabled"`
	GatewayURL    string `json:"gateway_url,omitempty"`
	PID           string `json:"pid,omitempty"`
	CardType      string `json:"card_type,omitempty"`
	EpayAlgorithm string `json:"epay_algorithm,omitempty"`
	ClientID      string `json:"client_id,omitempty"`
	AppID         string `json:"app_id,omitempty"`
	MchID         string `json:"mchid,omitempty"`
	SerialNo      string `json:"serial_no,omitempty"`
	Sandbox       bool   `json:"sandbox,omitempty"`
	// ImageURL is the uploaded logo shown on the payment-interface card.
	ImageURL string `json:"image_url,omitempty"`
	// Per-product choices and their optional display/configuration fields for
	// the payment-interface page. WeChatScene remains the canonical scene used by
	// the WeChat APIv3 adapter.
	AlipayScene       string `json:"alipay_scene,omitempty"`
	AlipayJSAPIDomain string `json:"alipay_jsapi_domain,omitempty"`
	AlipayWAPDomain   string `json:"alipay_wap_domain,omitempty"`
	AlipayPageDomain  string `json:"alipay_page_domain,omitempty"`
	AlipayStoreID     string `json:"alipay_store_id,omitempty"`
	// AlipayTerminalID is the optional 机具终端编号 sent with 当面付 orders.
	AlipayTerminalID string `json:"alipay_terminal_id,omitempty"`
	// AlipayOpAppID is the 小程序 AppID (op_app_id) required by JSAPI 支付 when
	// the payment is raised inside an Alipay mini program.
	AlipayOpAppID string `json:"alipay_op_app_id,omitempty"`
	// AlipaySellerID is the optional 卖家支付宝用户 ID (seller_id) that receives
	// the money; empty means the account that signed the product.
	AlipaySellerID string `json:"alipay_seller_id,omitempty"`
	// CardType is the existing epay channel type (wxpay/alipay/qqpay/bank).
	// WeChat H5 and JSAPI are on by default. The disabled spellings let an
	// existing stored document (which has neither field) keep working without a
	// migration that would have to guess at the administrator's intent.
	WeChatH5Disabled    bool `json:"wechat_h5_disabled,omitempty"`
	WeChatJSAPIDisabled bool `json:"wechat_jsapi_disabled,omitempty"`
	// WeChatScene selects which official WeChat Pay product is used at checkout.
	// Empty keeps the legacy user-agent routing for settings saved before the
	// product selector existed.
	WeChatScene string `json:"wechat_scene,omitempty"`
	// WeChatPublicKeyID is the PUB_KEY_ID_… used in WeChat Pay public key
	// verification mode. Platform certificate mode derives the expected
	// Wechatpay-Serial from the configured certificate instead.
	WeChatPublicKeyID      string `json:"wechat_public_key_id,omitempty"`
	WeChatJSAPIAuthDir     string `json:"wechat_jsapi_auth_dir,omitempty"`
	WeChatJSAPIOAuthDomain string `json:"wechat_jsapi_oauth_domain,omitempty"`
	WeChatH5Domain         string `json:"wechat_h5_domain,omitempty"`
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
	// PaymentInterfaces drives the payment-interface cards and the Web UI.
	// Empty remains valid for old documents and falls back to legacy providers.
	PaymentInterfaces []PaymentInterface `json:"payment_interfaces,omitempty"`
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
			ProviderStripe: {},
			ProviderPayPal: {Sandbox: true},
			ProviderWeChat: {},
			ProviderAlipay: {},
			ProviderEpay:   {},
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
	// The legacy Epay bank-card channel was removed. Drop its stored settings so
	// an existing site can save settings again without hitting an unknown
	// provider during validation.
	delete(out.Providers, "epay_card")
	for id, provider := range out.Providers {
		provider.GatewayURL = strings.TrimSpace(provider.GatewayURL)
		provider.PID = strings.TrimSpace(provider.PID)
		provider.CardType = strings.TrimSpace(provider.CardType)
		provider.EpayAlgorithm = strings.ToLower(strings.TrimSpace(provider.EpayAlgorithm))
		provider.ClientID = strings.TrimSpace(provider.ClientID)
		provider.AppID = strings.TrimSpace(provider.AppID)
		provider.MchID = strings.TrimSpace(provider.MchID)
		provider.SerialNo = strings.TrimSpace(provider.SerialNo)
		provider.ImageURL = strings.TrimSpace(provider.ImageURL)
		provider.AlipayScene = strings.ToLower(strings.TrimSpace(provider.AlipayScene))
		provider.AlipayJSAPIDomain = strings.TrimSpace(provider.AlipayJSAPIDomain)
		provider.AlipayWAPDomain = strings.TrimSpace(provider.AlipayWAPDomain)
		provider.AlipayPageDomain = strings.TrimSpace(provider.AlipayPageDomain)
		provider.AlipayStoreID = strings.TrimSpace(provider.AlipayStoreID)
		provider.AlipayTerminalID = strings.TrimSpace(provider.AlipayTerminalID)
		provider.AlipayOpAppID = strings.TrimSpace(provider.AlipayOpAppID)
		provider.AlipaySellerID = strings.TrimSpace(provider.AlipaySellerID)
		provider.WeChatScene = strings.ToLower(strings.TrimSpace(provider.WeChatScene))
		provider.WeChatPublicKeyID = strings.TrimSpace(provider.WeChatPublicKeyID)
		provider.WeChatJSAPIAuthDir = strings.TrimSpace(provider.WeChatJSAPIAuthDir)
		provider.WeChatJSAPIOAuthDomain = strings.TrimSpace(provider.WeChatJSAPIOAuthDomain)
		provider.WeChatH5Domain = strings.TrimSpace(provider.WeChatH5Domain)
		out.Providers[id] = provider
	}
	if len(out.PaymentInterfaces) > 0 {
		activeInterfaces := out.PaymentInterfaces[:0]
		for _, item := range out.PaymentInterfaces {
			if item.Provider != "epay_card" {
				activeInterfaces = append(activeInterfaces, item)
			}
		}
		out.PaymentInterfaces = activeInterfaces
	}
	for index := range out.PaymentInterfaces {
		out.PaymentInterfaces[index].ID = strings.TrimSpace(out.PaymentInterfaces[index].ID)
		out.PaymentInterfaces[index].Provider = strings.ToLower(strings.TrimSpace(out.PaymentInterfaces[index].Provider))
		out.PaymentInterfaces[index].Option = strings.ToLower(strings.TrimSpace(out.PaymentInterfaces[index].Option))
		options := out.PaymentInterfaces[index].Options
		for optionIndex := range options {
			options[optionIndex] = strings.ToLower(strings.TrimSpace(options[optionIndex]))
		}
		out.PaymentInterfaces[index].Options = options
		out.PaymentInterfaces[index].ImageURL = strings.TrimSpace(out.PaymentInterfaces[index].ImageURL)
		out.PaymentInterfaces[index].Algorithm = strings.ToLower(strings.TrimSpace(out.PaymentInterfaces[index].Algorithm))
		if out.PaymentInterfaces[index].Provider == ProviderEpay &&
			len(out.PaymentInterfaces[index].Options) == 0 &&
			out.PaymentInterfaces[index].Option != "" {
			out.PaymentInterfaces[index].Options = []string{out.PaymentInterfaces[index].Option}
		}
	}
	// 银行卡支付原先以 debit / credit 两个选项存储。现在借记卡与信用卡合并为
	// 同一个 Stripe 银行卡接口：保留第一张卡片、清空选项并尽量保留一张图片。
	if len(out.PaymentInterfaces) > 0 {
		merged := make([]PaymentInterface, 0, len(out.PaymentInterfaces))
		stripeIndex := -1
		for _, item := range out.PaymentInterfaces {
			if item.Provider != ProviderStripe {
				merged = append(merged, item)
				continue
			}
			item.Option = ""
			item.Algorithm = ""
			if stripeIndex < 0 {
				stripeIndex = len(merged)
				merged = append(merged, item)
			} else if merged[stripeIndex].ImageURL == "" && item.ImageURL != "" {
				merged[stripeIndex].ImageURL = item.ImageURL
			}
		}
		out.PaymentInterfaces = merged
	}
	syncEpayCardTypeFromInterfaces(&out)
	out.NotifyBaseURL = strings.TrimRight(strings.TrimSpace(out.NotifyBaseURL), "/")
	out.VIPPlans = normalizeVIPPlans(out.VIP, out.VIPPlans)
	if len(out.VIPPlans) > 0 {
		out.VIP = out.VIPPlans[0]
	}
	return out
}

// Epay's type field accepts one channel. When the v1/v2 interface selects
// several channels, leave card_type empty so the aggregated Epay cashier lets
// the buyer choose; a single selected channel keeps the direct type parameter.
func syncEpayCardTypeFromInterfaces(settings *Settings) {
	provider, ok := settings.Providers[ProviderEpay]
	if !ok {
		return
	}
	hasInterface := false
	seen := map[string]bool{}
	methods := make([]string, 0, 3)
	for _, item := range settings.PaymentInterfaces {
		if item.Provider != ProviderEpay {
			continue
		}
		hasInterface = true
		options := item.Options
		if len(options) == 0 && item.Option != "" {
			options = []string{item.Option}
		}
		for _, option := range options {
			if !seen[option] {
				seen[option] = true
				methods = append(methods, option)
			}
		}
	}
	if !hasInterface {
		return
	}
	if len(methods) == 1 {
		provider.CardType = methods[0]
	} else {
		provider.CardType = ""
	}
	settings.Providers[ProviderEpay] = provider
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
	seenInterfaceIDs := map[string]struct{}{}
	seenInterfaceChoices := map[string]struct{}{}
	for _, item := range in.PaymentInterfaces {
		if item.ID == "" || len([]rune(item.ID)) > 100 {
			return fmt.Errorf("%w: invalid payment interface id", ErrInvalidInput)
		}
		if _, exists := seenInterfaceIDs[item.ID]; exists {
			return fmt.Errorf("%w: duplicate payment interface id", ErrInvalidInput)
		}
		seenInterfaceIDs[item.ID] = struct{}{}
		switch item.Provider {
		case ProviderStripe, ProviderPayPal, ProviderWeChat, ProviderAlipay, ProviderEpay:
		default:
			return fmt.Errorf("%w: unknown payment interface provider %q", ErrInvalidInput, item.Provider)
		}
		choices, hasChoices := paymentInterfaceChoices[item.Provider]
		if item.Provider == ProviderEpay {
			options := item.Options
			if len(options) == 0 && item.Option != "" {
				options = []string{item.Option}
			}
			if len(options) == 0 {
				return fmt.Errorf("%w: at least one Epay payment method is required", ErrInvalidInput)
			}
			for _, option := range options {
				valid := false
				for _, choice := range choices {
					if choice == option {
						valid = true
						break
					}
				}
				if !valid {
					return fmt.Errorf("%w: invalid payment interface option", ErrInvalidInput)
				}
				key := item.Provider + "\x00" + option
				if _, exists := seenInterfaceChoices[key]; exists {
					return fmt.Errorf("%w: duplicate payment interface option", ErrInvalidInput)
				}
				seenInterfaceChoices[key] = struct{}{}
			}
		} else if hasChoices {
			if len(item.Options) > 0 {
				return fmt.Errorf("%w: multiple payment interface options are only valid for Epay", ErrInvalidInput)
			}
			valid := false
			for _, choice := range choices {
				if choice == item.Option {
					valid = true
					break
				}
			}
			if !valid {
				return fmt.Errorf("%w: invalid payment interface option", ErrInvalidInput)
			}
			key := item.Provider + "\x00" + item.Option
			if _, exists := seenInterfaceChoices[key]; exists {
				return fmt.Errorf("%w: duplicate payment interface option", ErrInvalidInput)
			}
			seenInterfaceChoices[key] = struct{}{}
		} else if item.Option != "" || len(item.Options) > 0 {
			return fmt.Errorf("%w: invalid payment interface option", ErrInvalidInput)
		}
		if item.Provider == ProviderEpay {
			if item.Algorithm != "" && item.Algorithm != EpayAlgorithmV1 && item.Algorithm != EpayAlgorithmV2 {
				return fmt.Errorf("%w: invalid Epay algorithm", ErrInvalidInput)
			}
		} else if item.Algorithm != "" {
			return fmt.Errorf("%w: Epay algorithm is only valid for Epay interfaces", ErrInvalidInput)
		}
		if len([]rune(item.ImageURL)) > 500 {
			return fmt.Errorf("%w: payment interface image is too long", ErrInvalidInput)
		}
	}
	return nil
}

func validateProviderSettings(id string, provider ProviderSettings) error {
	switch id {
	case ProviderStripe, ProviderPayPal, ProviderWeChat, ProviderAlipay, ProviderEpay:
	default:
		return fmt.Errorf("%w: unknown provider %q", ErrInvalidInput, id)
	}
	for name, value := range map[string]string{
		"gateway_url":               provider.GatewayURL,
		"pid":                       provider.PID,
		"card_type":                 provider.CardType,
		"client_id":                 provider.ClientID,
		"app_id":                    provider.AppID,
		"mchid":                     provider.MchID,
		"serial_no":                 provider.SerialNo,
		"wechat_public_key_id":      provider.WeChatPublicKeyID,
		"wechat_jsapi_auth_dir":     provider.WeChatJSAPIAuthDir,
		"wechat_jsapi_oauth_domain": provider.WeChatJSAPIOAuthDomain,
		"wechat_h5_domain":          provider.WeChatH5Domain,
		"image_url":                 provider.ImageURL,
		"alipay_jsapi_domain":       provider.AlipayJSAPIDomain,
		"alipay_wap_domain":         provider.AlipayWAPDomain,
		"alipay_page_domain":        provider.AlipayPageDomain,
		"alipay_store_id":           provider.AlipayStoreID,
		"alipay_terminal_id":        provider.AlipayTerminalID,
		"alipay_op_app_id":          provider.AlipayOpAppID,
		"alipay_seller_id":          provider.AlipaySellerID,
	} {
		if len([]rune(value)) > 500 {
			return fmt.Errorf("%w: %s.%s is too long", ErrInvalidInput, id, name)
		}
	}
	if id == ProviderWeChat && provider.WeChatScene != "" &&
		provider.WeChatScene != WeChatSceneJSAPI &&
		provider.WeChatScene != WeChatSceneH5 &&
		provider.WeChatScene != WeChatSceneNative {
		return fmt.Errorf("%w: invalid WeChat payment scene", ErrInvalidInput)
	}
	if id == ProviderWeChat && !validWeChatH5Domain(provider.WeChatH5Domain) {
		return fmt.Errorf("%w: WeChat H5 domain must be a hostname without scheme, path or port", ErrInvalidInput)
	}
	if id == ProviderAlipay && provider.AlipayScene != "" {
		switch provider.AlipayScene {
		case AlipaySceneJSAPI, AlipaySceneWAP, AlipayScenePage, AlipaySceneFace:
		default:
			return fmt.Errorf("%w: invalid Alipay payment scene", ErrInvalidInput)
		}
	}
	if id == ProviderEpay && provider.EpayAlgorithm != "" &&
		provider.EpayAlgorithm != EpayAlgorithmV1 && provider.EpayAlgorithm != EpayAlgorithmV2 {
		return fmt.Errorf("%w: invalid Epay algorithm", ErrInvalidInput)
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

// The merchant platform requires H5支付域名 without http(s)://, port or path,
// and H5 does not support Chinese domains. The value is the exact hostname of
// both the page that starts the payment and the redirect_url domain.
func validWeChatH5Domain(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return true
	}
	if len(value) > 253 || strings.HasPrefix(value, ".") || strings.HasSuffix(value, ".") {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '-' {
				return false
			}
		}
	}
	return true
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
	case ProviderEpay:
		return provider.GatewayURL != "" && provider.PID != ""
	}
	return false
}

// ProviderSupportsCurrency is the checkout gate in front of every gateway.
func ProviderSupportsCurrency(provider, currency string) bool {
	currency = strings.ToUpper(currency)
	switch provider {
	case ProviderWeChat, ProviderAlipay, ProviderEpay:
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
	case ProviderStripe:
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
	// PayloadAlipayJSAPI carries the trade_no returned by alipay.trade.create.
	// The Alipay mini-program frontend hands it to my.tradePay as tradeNO.
	PayloadAlipayJSAPI PayloadKind = "alipay_jsapi"
	// PayloadAlipayFace asks the cashier to scan or enter the buyer's Alipay
	// payment code. The code is submitted separately through alipay.trade.pay.
	PayloadAlipayFace PayloadKind = "alipay_face"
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
	// Ignored marks a verified provider notification that is not a payment
	// success or dispute event. The callback endpoint acknowledges it without
	// looking up or changing an order.
	Ignored bool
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
	ErrInvalidInput           = errors.New("payments: invalid input")
	ErrNotFound               = errors.New("payments: not found")
	ErrDisabled               = errors.New("payments: disabled")
	ErrWalletDisabled         = errors.New("payments: wallet disabled")
	ErrInsufficientBalance    = errors.New("payments: insufficient balance")
	ErrPaymentRequired        = errors.New("payments: payment required")
	ErrNotConfigured          = errors.New("payments: provider not configured")
	ErrCurrencyUnsupported    = errors.New("payments: currency unsupported")
	ErrCurrencyLocked         = errors.New("payments: currency is locked")
	ErrNotPayable             = errors.New("payments: order is not payable")
	ErrAlreadyOwned           = errors.New("payments: already owned")
	ErrConflict               = errors.New("payments: conflict")
	ErrProvider               = errors.New("payments: provider request failed")
	ErrSignature              = errors.New("payments: invalid signature")
	ErrOpenIDRequired         = errors.New("payments: WeChat OpenID is required")
	ErrAlipayUserIDRequired   = errors.New("payments: Alipay buyer user ID is required")
	ErrWeChatSceneUnsupported = errors.New("payments: WeChat payment scene is unsupported in this browser")
	ErrRefundNotAllowed       = errors.New("payments: refund is not allowed")
	ErrDisputeExists          = errors.New("payments: dispute already exists")
)

// SortProviderIDs keeps the options payload deterministic.
func SortProviderIDs(ids []string) []string {
	sort.Strings(ids)
	return ids
}
