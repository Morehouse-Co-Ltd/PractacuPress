package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/practacu/practacu-press/internal/platform/fieldcrypto"
)

// ContentPort is the narrow view of content the payment service needs. It is
// implemented by the content service; payments never reaches into the content
// store.
type ContentPort interface {
	PurchaseTarget(ctx context.Context, siteID, contentID string) (PurchaseTarget, error)
}

// PurchaseTarget is the server-side truth about a paid article.
type PurchaseTarget struct {
	ContentID  string
	Title      string
	PriceMinor int64
	Paywalled  bool
	Published  bool
}

// ServiceConfig wires the payment service.
type ServiceConfig struct {
	Repository Repository
	Providers  map[string]Provider
	Content    ContentPort
	Cipher     *fieldcrypto.Cipher
	Now        func() time.Time
	Logger     *slog.Logger
}

// Service implements payments.
type Service struct {
	repo        Repository
	providers   map[string]Provider
	content     ContentPort
	cipher      *fieldcrypto.Cipher
	now         func() time.Time
	logger      *slog.Logger
	oauthMu     sync.Mutex
	oauthStates map[string]wechatOAuthState
}

type wechatOAuthState struct {
	SiteID  string
	UserID  string
	Next    string
	Expires time.Time
}

// NewService validates the required dependencies.
func NewService(cfg ServiceConfig) (*Service, error) {
	if cfg.Repository == nil {
		return nil, errors.New("payments: repository is required")
	}
	if cfg.Providers == nil {
		cfg.Providers = NewProviderRegistry(nil)
	}
	if cfg.Now == nil {
		cfg.Now = func() time.Time { return time.Now().UTC() }
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	return &Service{
		repo:        cfg.Repository,
		providers:   cfg.Providers,
		content:     cfg.Content,
		cipher:      cfg.Cipher,
		now:         cfg.Now,
		logger:      cfg.Logger,
		oauthStates: map[string]wechatOAuthState{},
	}, nil
}

// Options is the visitor-facing catalogue. It never contains a credential.
type Options struct {
	Enabled               bool             `json:"enabled"`
	Currency              string           `json:"currency"`
	WalletEnabled         bool             `json:"wallet_enabled"`
	PointsEnabled         bool             `json:"points_enabled"`
	PointsPerUnit         int64            `json:"points_per_unit"`
	RechargeMinMinor      int64            `json:"recharge_min_minor"`
	RechargeMaxMinor      int64            `json:"recharge_max_minor"`
	DefaultPreviewPercent int              `json:"default_preview_percent"`
	AttachmentsLocked     bool             `json:"attachments_locked"`
	WeChatH5Enabled       bool             `json:"wechat_h5_enabled"`
	WeChatJSAPIEnabled    bool             `json:"wechat_jsapi_enabled"`
	Providers             []ProviderOption `json:"providers"`
	VIP                   PublicVIPPlan    `json:"vip"`
	VIPPlans              []PublicVIPPlan  `json:"vip_plans"`
}

// ProviderOption is one enabled checkout option.
type ProviderOption struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}

// PublicVIPPlan is the public projection of the membership product.
type PublicVIPPlan struct {
	ID           string            `json:"id"`
	Enabled      bool              `json:"enabled"`
	PriceMinor   int64             `json:"price_minor"`
	DurationDays int               `json:"duration_days"`
	Names        map[string]string `json:"names"`
	Icon         string            `json:"icon"`
	Color        string            `json:"color"`
}

func publicVIPPlan(plan VIPPlan) PublicVIPPlan {
	return PublicVIPPlan{
		ID:           plan.ID,
		Enabled:      plan.Enabled,
		PriceMinor:   plan.PriceMinor,
		DurationDays: plan.DurationDays,
		Names:        plan.Names,
		Icon:         plan.Icon,
		Color:        plan.Color,
	}
}

// AdminSettings is the administrator projection: no secret values, only which
// fields are configured.
type AdminSettings struct {
	Settings          Settings        `json:"settings"`
	Revision          int             `json:"revision"`
	SecretsConfigured map[string]bool `json:"secrets_configured"`
	UpdatedAt         time.Time       `json:"updated_at"`
}

// SettingsUpdate is one explicit save.
type SettingsUpdate struct {
	Settings         Settings          `json:"settings"`
	Secrets          map[string]string `json:"secrets"`
	ClearSecrets     []string          `json:"clear_secrets"`
	ExpectedRevision int               `json:"revision"`
}

// WalletSummary is the member-facing wallet card.
type WalletSummary struct {
	Currency      string    `json:"currency"`
	BalanceMinor  int64     `json:"balance_minor"`
	Points        int64     `json:"points"`
	WalletEnabled bool      `json:"wallet_enabled"`
	PointsEnabled bool      `json:"points_enabled"`
	PointsPerUnit int64     `json:"points_per_unit"`
	VIP           VIPStatus `json:"vip"`
}

// VIPStatus is the current membership of one user.
type VIPStatus struct {
	Active    bool          `json:"active"`
	ExpiresAt *time.Time    `json:"expires_at,omitempty"`
	Plan      PublicVIPPlan `json:"plan"`
}

// MembershipBadge is the public projection shown on a profile.
type MembershipBadge struct {
	Active bool              `json:"active"`
	Name   string            `json:"name,omitempty"`
	Names  map[string]string `json:"names,omitempty"`
	Icon   string            `json:"icon,omitempty"`
	Color  string            `json:"color,omitempty"`
}

// RechargeInput is one recharge attempt.
type RechargeInput struct {
	AmountMinor    int64  `json:"amount_minor"`
	Provider       string `json:"provider"`
	Scene          string `json:"scene"`
	PayerIP        string `json:"-"`
	IdempotencyKey string `json:"-"`
	RequestHash    string `json:"-"`
	BaseURL        string `json:"-"`
}

// PurchaseInput is one article or VIP purchase attempt.
type PurchaseInput struct {
	Purpose        string
	TargetID       string
	Provider       string
	Scene          string
	PayerIP        string
	IdempotencyKey string
	RequestHash    string
	BaseURL        string
}

// PurchaseResult is either an immediate settlement or an order awaiting payment.
type PurchaseResult struct {
	Settled      bool            `json:"settled"`
	AlreadyOwned bool            `json:"already_owned,omitempty"`
	Order        *Order          `json:"order,omitempty"`
	Payment      *PaymentPayload `json:"payment,omitempty"`
	Wallet       *Wallet         `json:"wallet,omitempty"`
	Entitlement  *Entitlement    `json:"entitlement,omitempty"`
	Membership   *Membership     `json:"membership,omitempty"`
	Access       PaidAccess      `json:"access"`
}

const (
	orderTTL         = 30 * time.Minute
	maxPurchaseMinor = 100_000_000
)

// Settings returns the normalized stored settings of a site.
func (s *Service) Settings(ctx context.Context, siteID string) (Settings, int, error) {
	settings, record, err := s.loadSettings(ctx, siteID)
	if err != nil {
		return Settings{}, 0, err
	}
	return settings, record.Revision, nil
}

func (s *Service) loadSettings(ctx context.Context, siteID string) (Settings, SettingRecord, error) {
	record, err := s.repo.Setting(ctx, siteID)
	if errors.Is(err, ErrNotFound) {
		return NormalizeSettings(DefaultSettings()), SettingRecord{SiteID: siteID}, nil
	}
	if err != nil {
		return Settings{}, SettingRecord{}, err
	}
	var settings Settings
	if len(strings.TrimSpace(string(record.Document))) == 0 {
		settings = DefaultSettings()
	} else if err := json.Unmarshal(record.Document, &settings); err != nil {
		return Settings{}, SettingRecord{}, fmt.Errorf("%w: stored payment settings are invalid", ErrInvalidInput)
	}
	return NormalizeSettings(settings), record, nil
}

func (s *Service) openSecrets(record SettingRecord) (map[string]string, error) {
	sealed := map[string]string{}
	if len(strings.TrimSpace(string(record.Secrets))) > 0 {
		if err := json.Unmarshal(record.Secrets, &sealed); err != nil {
			return nil, fmt.Errorf("%w: stored payment secrets are invalid", ErrInvalidInput)
		}
	}
	out := make(map[string]string, len(sealed))
	for key, envelope := range sealed {
		if envelope == "" {
			continue
		}
		if s.cipher == nil {
			return nil, fmt.Errorf("%w: field encryption is unavailable", ErrNotConfigured)
		}
		plain, err := s.cipher.Open(envelope, "payments."+key)
		if err != nil {
			return nil, fmt.Errorf("%w: payment secret %s cannot be opened", ErrNotConfigured, key)
		}
		out[key] = plain
	}
	return out, nil
}

// Options is the anonymous catalogue used by the recharge, VIP and article pages.
func (s *Service) Options(ctx context.Context, siteID string) (Options, error) {
	settings, record, err := s.loadSettings(ctx, siteID)
	if err != nil {
		return Options{}, err
	}
	secrets, err := s.openSecrets(record)
	if err != nil {
		return Options{}, err
	}
	out := Options{
		Enabled:               settings.Enabled,
		Currency:              settings.Currency,
		WalletEnabled:         settings.WalletEnabled,
		PointsEnabled:         settings.PointsEnabled,
		PointsPerUnit:         settings.PointsPerUnit,
		RechargeMinMinor:      settings.RechargeMinMinor,
		RechargeMaxMinor:      settings.RechargeMaxMinor,
		DefaultPreviewPercent: settings.DefaultPreviewPercent,
		AttachmentsLocked:     settings.AttachmentsLocked,
		WeChatH5Enabled:       settings.Providers[ProviderWeChat].Enabled && !settings.Providers[ProviderWeChat].WeChatH5Disabled,
		WeChatJSAPIEnabled: settings.Providers[ProviderWeChat].Enabled && !settings.Providers[ProviderWeChat].WeChatJSAPIDisabled &&
			strings.TrimSpace(secrets[ProviderWeChat+".app_secret"]) != "",
		Providers: []ProviderOption{},
		VIPPlans:  []PublicVIPPlan{},
	}
	if plan, ok := settings.FirstVIPPlan(); ok {
		out.VIP = publicVIPPlan(plan)
	}
	for _, plan := range settings.EnabledVIPPlans() {
		out.VIPPlans = append(out.VIPPlans, publicVIPPlan(plan))
	}
	if !settings.Enabled {
		out.VIP.Enabled = false
		out.VIPPlans = []PublicVIPPlan{}
		return out, nil
	}
	for _, id := range []string{ProviderStripe, ProviderEpayCard, ProviderPayPal, ProviderWeChat, ProviderAlipay, ProviderEpay} {
		if !ProviderSupportsCurrency(id, settings.Currency) {
			continue
		}
		if !providerConfigured(settings, secrets, id) {
			continue
		}
		out.Providers = append(out.Providers, ProviderOption{ID: id, Kind: ProviderKind(id)})
	}
	return out, nil
}

// AdminSettings returns the masked settings view.
func (s *Service) AdminSettings(ctx context.Context, actor Actor, siteID string) (AdminSettings, error) {
	if err := s.authorizeManage(actor, siteID); err != nil {
		return AdminSettings{}, err
	}
	settings, record, err := s.loadSettings(ctx, siteID)
	if err != nil {
		return AdminSettings{}, err
	}
	secrets, err := s.openSecrets(record)
	if err != nil {
		return AdminSettings{}, err
	}
	configured := make(map[string]bool, len(secrets))
	for key, value := range secrets {
		configured[key] = strings.TrimSpace(value) != ""
	}
	return AdminSettings{
		Settings:          settings,
		Revision:          record.Revision,
		SecretsConfigured: configured,
		UpdatedAt:         record.UpdatedAt,
	}, nil
}

// SaveSettings validates, seals and stores the settings with revision CAS.
func (s *Service) SaveSettings(ctx context.Context, actor Actor, siteID string, update SettingsUpdate, requestID string) (AdminSettings, error) {
	if err := s.authorizeManage(actor, siteID); err != nil {
		return AdminSettings{}, err
	}
	normalized := NormalizeSettings(update.Settings)
	if err := ValidateSettings(normalized); err != nil {
		return AdminSettings{}, err
	}

	record, err := s.repo.Setting(ctx, siteID)
	if errors.Is(err, ErrNotFound) {
		record = SettingRecord{SiteID: siteID}
	} else if err != nil {
		return AdminSettings{}, err
	}
	if record.SiteID != "" {
		var previous Settings
		_ = json.Unmarshal(record.Document, &previous)
		previous = NormalizeSettings(previous)
		if previous.Currency != "" && previous.Currency != normalized.Currency {
			allowed, err := s.repo.CurrencyChangeAllowed(ctx, siteID)
			if err != nil {
				return AdminSettings{}, err
			}
			if !allowed {
				return AdminSettings{}, ErrCurrencyLocked
			}
		}
	}
	existingSealed := map[string]string{}
	if len(strings.TrimSpace(string(record.Secrets))) > 0 {
		if err := json.Unmarshal(record.Secrets, &existingSealed); err != nil {
			return AdminSettings{}, fmt.Errorf("%w: stored payment secrets are invalid", ErrInvalidInput)
		}
	}
	for _, key := range update.ClearSecrets {
		delete(existingSealed, strings.TrimSpace(key))
	}
	for key, value := range update.Secrets {
		key = strings.TrimSpace(key)
		if key == "" || strings.TrimSpace(value) == "" {
			continue
		}
		if s.cipher == nil {
			return AdminSettings{}, fmt.Errorf("%w: field encryption is unavailable", ErrNotConfigured)
		}
		sealed, err := s.cipher.Seal(value, "payments."+key)
		if err != nil {
			return AdminSettings{}, err
		}
		existingSealed[key] = sealed
	}
	document, err := json.Marshal(normalized)
	if err != nil {
		return AdminSettings{}, err
	}
	secretsDocument, err := json.Marshal(existingSealed)
	if err != nil {
		return AdminSettings{}, err
	}
	saved, err := s.repo.SaveSetting(ctx, SettingInput{
		SiteID:           siteID,
		Document:         document,
		Secrets:          secretsDocument,
		ExpectedRevision: update.ExpectedRevision,
		Audit: Audit{
			SiteID:    siteID,
			ActorID:   actor.UserID,
			Action:    "payments.settings.updated",
			Target:    siteID,
			RequestID: requestID,
			Detail: map[string]any{
				"revision":  update.ExpectedRevision + 1,
				"currency":  normalized.Currency,
				"providers": providerEnabledIDs(normalized),
			},
			At: s.now(),
		},
	})
	if err != nil {
		return AdminSettings{}, err
	}
	secrets, err := s.openSecrets(saved)
	if err != nil {
		return AdminSettings{}, err
	}
	configured := make(map[string]bool, len(secrets))
	for key, value := range secrets {
		configured[key] = strings.TrimSpace(value) != ""
	}
	return AdminSettings{
		Settings:          normalized,
		Revision:          saved.Revision,
		SecretsConfigured: configured,
		UpdatedAt:         saved.UpdatedAt,
	}, nil
}

func providerEnabledIDs(settings Settings) []string {
	out := make([]string, 0, len(settings.Providers))
	for id, provider := range settings.Providers {
		if provider.Enabled {
			out = append(out, id)
		}
	}
	return SortProviderIDs(out)
}

// WalletSummary returns the caller's wallet plus the current VIP status.
func (s *Service) WalletSummary(ctx context.Context, actor Actor) (WalletSummary, error) {
	if actor.UserID == "" || actor.SiteID == "" {
		return WalletSummary{}, ErrPaymentRequired
	}
	settings, _, err := s.loadSettings(ctx, actor.SiteID)
	if err != nil {
		return WalletSummary{}, err
	}
	wallet, err := s.repo.Wallet(ctx, actor.SiteID, actor.UserID)
	if errors.Is(err, ErrNotFound) {
		wallet = Wallet{SiteID: actor.SiteID, UserID: actor.UserID, Currency: settings.Currency}
	} else if err != nil {
		return WalletSummary{}, err
	}
	status, err := s.vipStatus(ctx, actor.SiteID, actor.UserID, settings)
	if err != nil {
		return WalletSummary{}, err
	}
	return WalletSummary{
		Currency:      wallet.Currency,
		BalanceMinor:  wallet.BalanceMinor,
		Points:        wallet.Points,
		WalletEnabled: settings.WalletEnabled,
		PointsEnabled: settings.PointsEnabled,
		PointsPerUnit: settings.PointsPerUnit,
		VIP:           status,
	}, nil
}

func (s *Service) vipStatus(ctx context.Context, siteID, userID string, settings Settings) (VIPStatus, error) {
	plan := PublicVIPPlan{}
	if fallback, ok := settings.FirstVIPPlan(); ok {
		plan = publicVIPPlan(fallback)
	}
	if userID == "" {
		return VIPStatus{Plan: plan}, nil
	}
	membership, ok, err := s.repo.ActiveMembership(ctx, siteID, userID, s.now())
	if err != nil {
		return VIPStatus{}, err
	}
	if !ok {
		return VIPStatus{Plan: plan}, nil
	}
	if activePlan, found := s.membershipPlan(ctx, siteID, membership, settings); found {
		plan = publicVIPPlan(activePlan)
	}
	expires := membership.ExpiresAt
	return VIPStatus{Active: true, ExpiresAt: &expires, Plan: plan}, nil
}

// membershipPlan resolves the plan snapshot a membership was bought under. The
// order's target_id is the plan id; older memberships without one fall back to
// the first enabled plan.
func (s *Service) membershipPlan(ctx context.Context, siteID string, membership Membership, settings Settings) (VIPPlan, bool) {
	if membership.OrderID != "" {
		if order, err := s.repo.Order(ctx, siteID, membership.OrderID); err == nil {
			if plan, ok := settings.VIPPlanByID(order.TargetID); ok {
				return plan, true
			}
		}
	}
	return settings.FirstVIPPlan()
}

// Entries returns one page of the caller's ledger.
func (s *Service) Entries(ctx context.Context, actor Actor, limit int, after Cursor) ([]WalletEntry, string, error) {
	if actor.UserID == "" || actor.SiteID == "" {
		return nil, "", ErrPaymentRequired
	}
	return s.repo.Entries(ctx, actor.SiteID, actor.UserID, limit, after)
}

// CreateRecharge starts a recharge order.
func (s *Service) CreateRecharge(ctx context.Context, actor Actor, in RechargeInput) (Order, PaymentPayload, error) {
	if actor.UserID == "" || actor.SiteID == "" {
		return Order{}, PaymentPayload{}, ErrPaymentRequired
	}
	settings, record, err := s.loadSettings(ctx, actor.SiteID)
	if err != nil {
		return Order{}, PaymentPayload{}, err
	}
	if !settings.Enabled {
		return Order{}, PaymentPayload{}, ErrDisabled
	}
	if !settings.WalletEnabled {
		return Order{}, PaymentPayload{}, ErrWalletDisabled
	}
	if in.AmountMinor < settings.RechargeMinMinor || in.AmountMinor > settings.RechargeMaxMinor {
		return Order{}, PaymentPayload{}, fmt.Errorf("%w: recharge amount is outside the configured range", ErrInvalidInput)
	}
	if in.AmountMinor <= 0 || in.AmountMinor > maxPurchaseMinor {
		return Order{}, PaymentPayload{}, fmt.Errorf("%w: recharge amount is out of range", ErrInvalidInput)
	}
	return s.startExternalOrder(ctx, actor, settings, record, in.Provider, PurposeRecharge, "", in.AmountMinor, in.IdempotencyKey, in.RequestHash, in.BaseURL, in.Scene, in.PayerIP)
}

// ProviderID is a small alias that keeps call sites readable.
type ProviderID = string

func (s *Service) startExternalOrder(
	ctx context.Context,
	actor Actor,
	settings Settings,
	record SettingRecord,
	providerID string,
	purpose string,
	targetID string,
	amountMinor int64,
	idempotencyKey string,
	requestHash string,
	baseURL string,
	scene string,
	payerIP string,
) (Order, PaymentPayload, error) {
	if !ProviderSupportsCurrency(providerID, settings.Currency) {
		return Order{}, PaymentPayload{}, ErrCurrencyUnsupported
	}
	secrets, err := s.openSecrets(record)
	if err != nil {
		return Order{}, PaymentPayload{}, err
	}
	if !providerConfigured(settings, secrets, providerID) {
		return Order{}, PaymentPayload{}, ErrNotConfigured
	}
	payerOpenID, scene, err := s.resolvePayer(ctx, actor, settings, secrets, providerID, scene)
	if err != nil {
		return Order{}, PaymentPayload{}, err
	}
	provider, ok := s.providers[providerID]
	if !ok {
		return Order{}, PaymentPayload{}, ErrNotConfigured
	}
	if existing, ok, err := s.existingIdempotentOrder(ctx, actor, idempotencyKey, requestHash); err != nil {
		return Order{}, PaymentPayload{}, err
	} else if ok {
		payload := PaymentPayload{}
		if existing.PayPayload != "" {
			_ = json.Unmarshal([]byte(existing.PayPayload), &payload)
		}
		return existing, payload, nil
	}
	base := s.publicBase(settings, baseURL)
	if base == "" {
		return Order{}, PaymentPayload{}, fmt.Errorf("%w: a public base URL is required", ErrInvalidInput)
	}
	now := s.now()
	id := newID()
	order := Order{
		ID:             id,
		SiteID:         actor.SiteID,
		UserID:         actor.UserID,
		OutTradeNo:     compactID(id),
		Provider:       providerID,
		Purpose:        purpose,
		TargetID:       targetID,
		AmountMinor:    amountMinor,
		Currency:       settings.Currency,
		Status:         StatusPending,
		IdempotencyKey: strings.TrimSpace(idempotencyKey),
		RequestHash:    requestHash,
		ExpiresAt:      now.Add(orderTTL),
	}
	order, err = s.repo.CreateOrder(ctx, order)
	if err != nil {
		if errors.Is(err, ErrConflict) {
			if existing, ok, findErr := s.existingIdempotentOrder(ctx, actor, idempotencyKey, requestHash); findErr == nil && ok {
				return existing, PaymentPayload{}, nil
			}
		}
		return Order{}, PaymentPayload{}, err
	}
	cfg := ProviderConfig{
		Settings:    settings.Providers[providerID],
		Secrets:     providerSecretMap(secrets, providerID),
		Currency:    settings.Currency,
		NotifyURL:   providerOrderURL(base, "/api/v1/payments/callbacks/"+providerID+"/"+actor.SiteID),
		ReturnURL:   providerOrderURL(base, "/pay/return?order="+order.ID+"&provider="+providerID),
		PayerIP:     payerIP,
		PayerOpenID: payerOpenID,
		Scene:       scene,
		Client:      &http.Client{Timeout: 15 * time.Second},
	}
	payload, providerOrderID, err := provider.Create(ctx, order, cfg)
	if err != nil {
		_, _ = s.repo.SetOrderStatus(ctx, order.ID, []string{StatusPending}, StatusFailed, err.Error())
		return Order{}, PaymentPayload{}, err
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return Order{}, PaymentPayload{}, err
	}
	if err := s.repo.UpdateOrderPayload(ctx, order.ID, providerOrderID, string(encoded)); err != nil {
		return Order{}, PaymentPayload{}, err
	}
	order.ProviderOrderID = providerOrderID
	order.PayPayload = string(encoded)
	return order, payload, nil
}

func providerSecretMap(secrets map[string]string, provider string) map[string]string {
	prefix := provider + "."
	out := map[string]string{}
	for key, value := range secrets {
		if strings.HasPrefix(key, prefix) {
			out[strings.TrimPrefix(key, prefix)] = value
		}
	}
	return out
}

func (s *Service) existingIdempotentOrder(ctx context.Context, actor Actor, key, requestHash string) (Order, bool, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return Order{}, false, nil
	}
	existing, err := s.repo.OrderByIdempotency(ctx, actor.SiteID, actor.UserID, key)
	if errors.Is(err, ErrNotFound) {
		return Order{}, false, nil
	}
	if err != nil {
		return Order{}, false, err
	}
	if existing.RequestHash != "" && requestHash != "" && existing.RequestHash != requestHash {
		return Order{}, false, ErrConflict
	}
	return existing, true, nil
}

func (s *Service) publicBase(settings Settings, fallback string) string {
	base := strings.TrimRight(strings.TrimSpace(settings.NotifyBaseURL), "/")
	if base == "" {
		base = strings.TrimRight(strings.TrimSpace(fallback), "/")
	}
	return base
}

// Purchase buys an article or VIP with the wallet, or starts a direct gateway
// order when the wallet is disabled.
func (s *Service) Purchase(ctx context.Context, actor Actor, in PurchaseInput) (PurchaseResult, error) {
	if actor.UserID == "" || actor.SiteID == "" {
		return PurchaseResult{}, ErrPaymentRequired
	}
	settings, record, err := s.loadSettings(ctx, actor.SiteID)
	if err != nil {
		return PurchaseResult{}, err
	}
	if !settings.Enabled {
		return PurchaseResult{}, ErrDisabled
	}
	var amount int64
	var targetID string
	switch in.Purpose {
	case PurposeArticle:
		if s.content == nil {
			return PurchaseResult{}, ErrNotConfigured
		}
		target, err := s.content.PurchaseTarget(ctx, actor.SiteID, in.TargetID)
		if err != nil {
			return PurchaseResult{}, err
		}
		if !target.Published || !target.Paywalled || target.PriceMinor <= 0 {
			return PurchaseResult{}, fmt.Errorf("%w: content is not purchasable", ErrNotPayable)
		}
		amount = target.PriceMinor
		targetID = target.ContentID
		if entitled, err := s.repo.HasEntitlement(ctx, actor.SiteID, actor.UserID, targetID); err != nil {
			return PurchaseResult{}, err
		} else if entitled {
			access, _ := s.PaidAccess(ctx, actor.SiteID, actor.UserID, targetID)
			return PurchaseResult{Settled: true, AlreadyOwned: true, Access: access}, nil
		}
		if _, vip, err := s.repo.ActiveMembership(ctx, actor.SiteID, actor.UserID, s.now()); err != nil {
			return PurchaseResult{}, err
		} else if vip {
			access, _ := s.PaidAccess(ctx, actor.SiteID, actor.UserID, targetID)
			return PurchaseResult{Settled: true, AlreadyOwned: true, Access: access}, nil
		}
	case PurposeVIP:
		var plan VIPPlan
		var found bool
		if strings.TrimSpace(in.TargetID) != "" {
			plan, found = settings.VIPPlanByID(in.TargetID)
			if !found {
				return PurchaseResult{}, fmt.Errorf("%w: unknown VIP plan", ErrInvalidInput)
			}
		} else {
			plan, found = settings.FirstVIPPlan()
		}
		if !found || !plan.Enabled {
			return PurchaseResult{}, fmt.Errorf("%w: VIP is not available", ErrNotConfigured)
		}
		if plan.PriceMinor <= 0 {
			return PurchaseResult{}, fmt.Errorf("%w: VIP price is invalid", ErrInvalidInput)
		}
		amount = plan.PriceMinor
		targetID = plan.ID
	default:
		return PurchaseResult{}, fmt.Errorf("%w: unknown purchase purpose", ErrInvalidInput)
	}
	if amount <= 0 || amount > maxPurchaseMinor {
		return PurchaseResult{}, fmt.Errorf("%w: purchase amount is out of range", ErrInvalidInput)
	}
	if settings.WalletEnabled {
		return s.purchaseWithWallet(ctx, actor, settings, in, amount, targetID)
	}
	if strings.TrimSpace(in.Provider) == "" {
		return PurchaseResult{}, fmt.Errorf("%w: a payment provider is required when the wallet is disabled", ErrInvalidInput)
	}
	order, payload, err := s.startExternalOrder(ctx, actor, settings, record, in.Provider, in.Purpose, targetID, amount, in.IdempotencyKey, in.RequestHash, in.BaseURL, in.Scene, in.PayerIP)
	if err != nil {
		return PurchaseResult{}, err
	}
	return PurchaseResult{Settled: false, Order: &order, Payment: &payload}, nil
}

func (s *Service) purchaseWithWallet(ctx context.Context, actor Actor, settings Settings, in PurchaseInput, amount int64, targetID string) (PurchaseResult, error) {
	id := newID()
	order := Order{
		ID:             id,
		SiteID:         actor.SiteID,
		UserID:         actor.UserID,
		OutTradeNo:     compactID(id),
		Provider:       ProviderBalance,
		Purpose:        in.Purpose,
		TargetID:       targetID,
		AmountMinor:    amount,
		Currency:       settings.Currency,
		Status:         StatusPaid,
		IdempotencyKey: strings.TrimSpace(in.IdempotencyKey),
		RequestHash:    in.RequestHash,
		ExpiresAt:      s.now(),
	}
	vipDays := settings.VIP.DurationDays
	if in.Purpose == PurposeVIP {
		if plan, ok := settings.VIPPlanByID(targetID); ok {
			vipDays = plan.DurationDays
		}
	}
	settled, wallet, err := s.repo.BuyWithBalance(ctx, BalancePurchase{
		Order:           order,
		WalletSiteID:    actor.SiteID,
		WalletUserID:    actor.UserID,
		AmountMinor:     amount,
		Currency:        settings.Currency,
		Purpose:         in.Purpose,
		TargetID:        targetID,
		VIPDurationDays: vipDays,
		Audit: Audit{
			SiteID:  actor.SiteID,
			ActorID: actor.UserID,
			Action:  "payments.purchase." + in.Purpose,
			Target:  targetID,
			Detail:  map[string]any{"amount_minor": amount, "currency": settings.Currency},
			At:      s.now(),
		},
	})
	if err != nil {
		if errors.Is(err, ErrAlreadyOwned) {
			access, _ := s.PaidAccess(ctx, actor.SiteID, actor.UserID, targetID)
			return PurchaseResult{Settled: true, AlreadyOwned: true, Access: access}, nil
		}
		return PurchaseResult{}, err
	}
	result := PurchaseResult{Settled: true, Order: &settled, Wallet: &wallet}
	if in.Purpose == PurposeArticle && settled.TargetID != "" {
		entitlement, ok, err := s.repo.Entitlement(ctx, actor.SiteID, actor.UserID, settled.TargetID)
		if err == nil && ok {
			result.Entitlement = &entitlement
		}
	}
	if in.Purpose == PurposeVIP {
		if membership, ok, err := s.repo.ActiveMembership(ctx, actor.SiteID, actor.UserID, s.now()); err == nil && ok {
			result.Membership = &membership
		}
	}
	result.Access, _ = s.PaidAccess(ctx, actor.SiteID, actor.UserID, targetID)
	return result, nil
}

// Confirm actively asks the gateway about a pending order.
func (s *Service) Confirm(ctx context.Context, actor Actor, orderID string) (Order, error) {
	order, err := s.repo.Order(ctx, actor.SiteID, orderID)
	if err != nil {
		return Order{}, err
	}
	if order.UserID != actor.UserID {
		return Order{}, ErrNotFound
	}
	if order.Status == StatusPaid || order.Status == StatusRefunded ||
		order.Status == StatusPartiallyRefunded || order.Status == StatusDisputed {
		return order, nil
	}
	if order.Provider == ProviderBalance {
		return order, nil
	}
	settings, record, err := s.loadSettings(ctx, actor.SiteID)
	if err != nil {
		return Order{}, err
	}
	secrets, err := s.openSecrets(record)
	if err != nil {
		return Order{}, err
	}
	provider, ok := s.providers[order.Provider]
	if !ok || !providerConfigured(settings, secrets, order.Provider) {
		return Order{}, ErrNotConfigured
	}
	cfg := ProviderConfig{
		Settings:  settings.Providers[order.Provider],
		Secrets:   providerSecretMap(secrets, order.Provider),
		Currency:  order.Currency,
		NotifyURL: providerOrderURL(s.publicBase(settings, ""), "/api/v1/payments/callbacks/"+order.Provider+"/"+order.SiteID),
		ReturnURL: providerOrderURL(s.publicBase(settings, ""), "/pay/return?order="+order.ID+"&provider="+order.Provider),
		Client:    &http.Client{Timeout: 15 * time.Second},
	}
	result, err := provider.Query(ctx, order, cfg)
	if err != nil {
		return Order{}, err
	}
	if !result.Paid {
		return s.repo.Order(ctx, actor.SiteID, orderID)
	}
	if result.AmountMinor != order.AmountMinor || strings.ToUpper(result.Currency) != strings.ToUpper(order.Currency) {
		_, _ = s.repo.SetOrderStatus(ctx, order.ID, []string{StatusPending, StatusReview}, StatusReview, "amount_mismatch")
		return Order{}, fmt.Errorf("%w: amount mismatch", ErrConflict)
	}
	if _, err := s.settle(ctx, order, result, settings, "payments.confirm"); err != nil {
		return Order{}, err
	}
	return s.repo.Order(ctx, actor.SiteID, orderID)
}

// HandleCallback verifies and settles one provider notification.
func (s *Service) HandleCallback(ctx context.Context, providerID, siteID string, r *http.Request) error {
	settings, record, err := s.loadSettings(ctx, siteID)
	if err != nil {
		return err
	}
	secrets, err := s.openSecrets(record)
	if err != nil {
		return err
	}
	if !providerConfigured(settings, secrets, providerID) {
		return ErrNotConfigured
	}
	provider, ok := s.providers[providerID]
	if !ok {
		return ErrNotConfigured
	}
	cfg := ProviderConfig{
		Settings: settings.Providers[providerID],
		Secrets:  providerSecretMap(secrets, providerID),
		Currency: settings.Currency,
		Client:   &http.Client{Timeout: 15 * time.Second},
	}
	result, err := provider.VerifyCallback(ctx, r, cfg)
	if err != nil {
		return err
	}
	if result.Dispute != nil {
		var disputed Order
		if strings.TrimSpace(result.ProviderTradeNo) != "" {
			disputed, err = s.repo.OrderByProviderTradeNo(ctx, providerID, result.ProviderTradeNo)
		} else {
			disputed, err = s.repo.OrderByOutTradeNo(ctx, result.OutTradeNo)
		}
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if disputed.SiteID != siteID {
			return ErrNotFound
		}
		return s.handleDisputeCallback(ctx, providerID, siteID, result, disputed, result.Dispute)
	}
	order, err := s.repo.OrderByOutTradeNo(ctx, result.OutTradeNo)
	if err != nil {
		return err
	}
	if order.SiteID != siteID {
		return ErrNotFound
	}
	if order.Status == StatusPaid || order.Status == StatusRefunded ||
		order.Status == StatusPartiallyRefunded || order.Status == StatusDisputed {
		return nil
	}
	if strings.ToUpper(result.Currency) != "" && strings.ToUpper(result.Currency) != strings.ToUpper(order.Currency) {
		_, _ = s.repo.SetOrderStatus(ctx, order.ID, []string{StatusPending, StatusReview, StatusExpired}, StatusReview, "currency_mismatch")
		return nil
	}
	if result.AmountMinor != order.AmountMinor {
		_, _ = s.repo.SetOrderStatus(ctx, order.ID, []string{StatusPending, StatusReview, StatusExpired}, StatusReview, "amount_mismatch")
		return nil
	}
	if !result.Paid {
		return nil
	}
	_, err = s.settle(ctx, order, result, settings, "payments.callback")
	return err
}

func (s *Service) settle(ctx context.Context, order Order, result CallbackResult, settings Settings, action string) (Wallet, error) {
	points := int64(0)
	if settings.PointsEnabled {
		points = PointsFor(order.Currency, order.AmountMinor, settings.PointsPerUnit)
	}
	paidAt := s.now()
	wallet, err := s.repo.SettleOrder(ctx, Settlement{
		OrderID:         order.ID,
		ProviderOrderID: result.ProviderOrderID,
		ProviderTradeNo: result.ProviderTradeNo,
		ProviderEventID: result.ProviderEventID,
		AmountMinor:     order.AmountMinor,
		Currency:        order.Currency,
		PaidAt:          paidAt,
		Points:          points,
		VIPDurationDays: vipDurationDaysForOrder(settings, order),
		Audit: Audit{
			SiteID:  order.SiteID,
			ActorID: order.UserID,
			Action:  action,
			Target:  order.ID,
			Detail: map[string]any{
				"provider":     order.Provider,
				"purpose":      order.Purpose,
				"amount_minor": order.AmountMinor,
				"currency":     order.Currency,
				"points":       points,
			},
			At: paidAt,
		},
	})
	if err != nil {
		return Wallet{}, err
	}
	if _, err := s.repo.SetOrderStatus(ctx, order.ID, []string{StatusPending, StatusReview, StatusExpired}, StatusPaid, ""); err != nil {
		s.logger.Warn("payments: mark order paid after settlement", "order", order.ID, "error", err)
	}
	return wallet, nil
}

// PaidAccess answers the content projection question.
func (s *Service) PaidAccess(ctx context.Context, siteID, userID, contentID string) (PaidAccess, error) {
	settings, _, err := s.loadSettings(ctx, siteID)
	if err != nil {
		return PaidAccess{}, err
	}
	access := PaidAccess{Available: settings.Enabled, Currency: settings.Currency}
	if userID == "" {
		return access, nil
	}
	if entitled, err := s.repo.HasEntitlement(ctx, siteID, userID, contentID); err != nil {
		return access, err
	} else if entitled {
		access.Entitled = true
		return access, nil
	}
	if _, active, err := s.repo.ActiveMembership(ctx, siteID, userID, s.now()); err != nil {
		return access, err
	} else if active {
		access.VIP = true
	}
	return access, nil
}

// AttachmentsLocked reports the site-wide switch that can make every attachment
// free even when the article itself is paid.
func (s *Service) AttachmentsLocked(ctx context.Context, siteID string) (bool, error) {
	settings, _, err := s.loadSettings(ctx, siteID)
	if err != nil {
		return false, err
	}
	return settings.AttachmentsLocked, nil
}

// MembershipBadge is the public VIP badge of one user.
func (s *Service) MembershipBadge(ctx context.Context, siteID, userID string) (MembershipBadge, error) {
	settings, _, err := s.loadSettings(ctx, siteID)
	if err != nil {
		return MembershipBadge{}, err
	}
	if userID == "" {
		return MembershipBadge{}, nil
	}
	membership, active, err := s.repo.ActiveMembership(ctx, siteID, userID, s.now())
	if err != nil {
		return MembershipBadge{}, err
	}
	if !active {
		return MembershipBadge{}, nil
	}
	plan, ok := s.membershipPlan(ctx, siteID, membership, settings)
	if !ok {
		return MembershipBadge{}, nil
	}
	return MembershipBadge{
		Active: true,
		Name:   plan.Name("zh-CN"),
		Names:  plan.Names,
		Icon:   plan.Icon,
		Color:  plan.Color,
	}, nil
}

// ListOrders is the admin order page.
func (s *Service) ListOrders(ctx context.Context, actor Actor, filter OrderFilter) ([]Order, string, error) {
	if err := s.authorizeManage(actor, filter.SiteID); err != nil {
		return nil, "", err
	}
	return s.repo.ListOrders(ctx, filter)
}

// Summary is the admin dashboard headline.
func (s *Service) Summary(ctx context.Context, actor Actor, siteID string) (Summary, error) {
	if err := s.authorizeManage(actor, siteID); err != nil {
		return Summary{}, err
	}
	settings, _, err := s.loadSettings(ctx, siteID)
	if err != nil {
		return Summary{}, err
	}
	out, err := s.repo.Summary(ctx, siteID)
	if err != nil {
		return Summary{}, err
	}
	out.Currency = settings.Currency
	return out, nil
}

// Confirmable returns one order owned by the caller without contacting the
// gateway. It backs the polling endpoint.
func (s *Service) Confirmable(ctx context.Context, actor Actor, orderID string) (Order, error) {
	if actor.UserID == "" || actor.SiteID == "" {
		return Order{}, ErrPaymentRequired
	}
	order, err := s.repo.Order(ctx, actor.SiteID, orderID)
	if err != nil {
		return Order{}, err
	}
	if order.UserID != actor.UserID {
		return Order{}, ErrNotFound
	}
	return order, nil
}

// AdminOrder returns one order for the administrator.
func (s *Service) AdminOrder(ctx context.Context, actor Actor, siteID, orderID string) (Order, error) {
	if err := s.authorizeManage(actor, siteID); err != nil {
		return Order{}, err
	}
	return s.repo.Order(ctx, siteID, orderID)
}

// RecheckOrder asks the gateway about one order and settles it when paid.
func (s *Service) RecheckOrder(ctx context.Context, actor Actor, siteID, orderID string) error {
	if err := s.authorizeManage(actor, siteID); err != nil {
		return err
	}
	order, err := s.repo.Order(ctx, siteID, orderID)
	if err != nil {
		return err
	}
	if order.Status == StatusPaid || order.Provider == ProviderBalance || order.Provider == ProviderEpay || order.Provider == ProviderEpayCard {
		return nil
	}
	settings, record, err := s.loadSettings(ctx, siteID)
	if err != nil {
		return err
	}
	secrets, err := s.openSecrets(record)
	if err != nil {
		return err
	}
	provider, ok := s.providers[order.Provider]
	if !ok || !providerConfigured(settings, secrets, order.Provider) {
		return ErrNotConfigured
	}
	result, err := provider.Query(ctx, order, ProviderConfig{
		Settings: settings.Providers[order.Provider],
		Secrets:  providerSecretMap(secrets, order.Provider),
		Currency: order.Currency,
		Client:   &http.Client{Timeout: 15 * time.Second},
	})
	if err != nil {
		return err
	}
	if !result.Paid {
		return nil
	}
	if result.AmountMinor != order.AmountMinor {
		_, _ = s.repo.SetOrderStatus(ctx, order.ID, []string{StatusPending, StatusReview}, StatusReview, "amount_mismatch")
		return fmt.Errorf("%w: amount mismatch", ErrConflict)
	}
	_, err = s.settle(ctx, order, result, settings, "payments.recheck")
	return err
}

// MarkPaid manually confirms an order after offline reconciliation.
func (s *Service) MarkPaid(ctx context.Context, actor Actor, siteID, orderID, note, requestID string) (Order, error) {
	if err := s.authorizeManage(actor, siteID); err != nil {
		return Order{}, err
	}
	if strings.TrimSpace(note) == "" {
		return Order{}, fmt.Errorf("%w: a note is required for a manual confirmation", ErrInvalidInput)
	}
	order, err := s.repo.Order(ctx, siteID, orderID)
	if err != nil {
		return Order{}, err
	}
	if order.Status == StatusPaid {
		return order, nil
	}
	settings, _, err := s.loadSettings(ctx, siteID)
	if err != nil {
		return Order{}, err
	}
	if _, err := s.repo.SettleOrder(ctx, Settlement{
		OrderID:         order.ID,
		PaidAt:          s.now(),
		Points:          pointsForOrder(settings, order),
		VIPDurationDays: vipDurationDaysForOrder(settings, order),
		Audit: Audit{
			SiteID:    siteID,
			ActorID:   actor.UserID,
			Action:    "payments.order.manual_paid",
			Target:    order.ID,
			RequestID: requestID,
			Detail:    map[string]any{"note": note},
			At:        s.now(),
		},
	}); err != nil {
		return Order{}, err
	}
	if _, err := s.repo.SetOrderStatus(ctx, order.ID, []string{StatusPending, StatusReview, StatusExpired}, StatusPaid, note); err != nil {
		s.logger.Warn("payments: mark manual paid", "order", order.ID, "error", err)
	}
	return s.repo.Order(ctx, siteID, order.ID)
}

func pointsForOrder(settings Settings, order Order) int64 {
	if !settings.PointsEnabled {
		return 0
	}
	return PointsFor(order.Currency, order.AmountMinor, settings.PointsPerUnit)
}

// vipDurationDaysForOrder reads the purchased plan's duration from target_id,
// falling back to the legacy/first plan for orders created before multi-plan.
func vipDurationDaysForOrder(settings Settings, order Order) int {
	if order.Purpose == PurposeVIP {
		if plan, ok := settings.VIPPlanByID(order.TargetID); ok {
			return plan.DurationDays
		}
	}
	return settings.VIP.DurationDays
}

// BatchWallets enriches the member list with balance/points/VIP.
func (s *Service) BatchWallets(ctx context.Context, actor Actor, siteID string, userIDs []string) (map[string]MemberWallet, error) {
	if err := s.authorizeManage(actor, siteID); err != nil {
		return nil, err
	}
	if len(userIDs) > 200 {
		userIDs = userIDs[:200]
	}
	return s.repo.BatchWallets(ctx, siteID, userIDs)
}

// AdjustWallet applies an administrator correction.
func (s *Service) AdjustWallet(ctx context.Context, actor Actor, siteID, userID string, balanceDelta, pointsDelta int64, note, requestID string) (Wallet, error) {
	if err := s.authorizeManage(actor, siteID); err != nil {
		return Wallet{}, err
	}
	if strings.TrimSpace(note) == "" {
		return Wallet{}, fmt.Errorf("%w: a note is required", ErrInvalidInput)
	}
	if balanceDelta == 0 && pointsDelta == 0 {
		return Wallet{}, fmt.Errorf("%w: nothing to adjust", ErrInvalidInput)
	}
	settings, _, err := s.loadSettings(ctx, siteID)
	if err != nil {
		return Wallet{}, err
	}
	return s.repo.AdjustWallet(ctx, Adjustment{
		SiteID:            siteID,
		UserID:            userID,
		ActorID:           actor.UserID,
		Currency:          settings.Currency,
		BalanceDeltaMinor: balanceDelta,
		PointsDelta:       pointsDelta,
		Note:              note,
		Audit: Audit{
			SiteID:    siteID,
			ActorID:   actor.UserID,
			Action:    "payments.wallet.adjusted",
			Target:    userID,
			RequestID: requestID,
			Detail: map[string]any{
				"balance_delta_minor": balanceDelta,
				"points_delta":        pointsDelta,
				"note":                note,
			},
			At: s.now(),
		},
	})
}

// Reconcile actively confirms pending external orders. It returns how many were
// settled so the caller can log the pass.
func (s *Service) Reconcile(ctx context.Context, limit int) (int, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	orders, _, err := s.repo.ListOrders(ctx, OrderFilter{Status: StatusPending, Limit: limit})
	if err != nil {
		return 0, err
	}
	settled := 0
	for _, order := range orders {
		if order.Provider == ProviderBalance || order.Provider == ProviderEpay || order.Provider == ProviderEpayCard {
			continue
		}
		settings, record, err := s.loadSettings(ctx, order.SiteID)
		if err != nil {
			continue
		}
		secrets, err := s.openSecrets(record)
		if err != nil {
			continue
		}
		provider, ok := s.providers[order.Provider]
		if !ok || !providerConfigured(settings, secrets, order.Provider) {
			continue
		}
		cfg := ProviderConfig{
			Settings: settings.Providers[order.Provider],
			Secrets:  providerSecretMap(secrets, order.Provider),
			Currency: order.Currency,
			Client:   &http.Client{Timeout: 15 * time.Second},
		}
		result, err := provider.Query(ctx, order, cfg)
		if err != nil || !result.Paid {
			continue
		}
		if result.AmountMinor != order.AmountMinor {
			_, _ = s.repo.SetOrderStatus(ctx, order.ID, []string{StatusPending}, StatusReview, "amount_mismatch")
			continue
		}
		if _, err := s.settle(ctx, order, result, settings, "payments.reconciled"); err != nil {
			continue
		}
		settled++
	}
	return settled, nil
}

func (s *Service) authorizeManage(actor Actor, siteID string) error {
	if actor.UserID == "" || actor.SiteID == "" {
		return ErrPaymentRequired
	}
	if actor.SiteID != siteID || !actor.CanManage() {
		return ErrNotFound
	}
	return nil
}

func newID() string { return uuid.Must(uuid.NewV7()).String() }

func compactID(id string) string { return strings.ReplaceAll(id, "-", "") }
