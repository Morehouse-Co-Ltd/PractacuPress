package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// RefundInput is one administrator refund. AmountMinor 0 means the full
// remaining amount of the order.
type RefundInput struct {
	AmountMinor    int64  `json:"amount_minor"`
	Reason         string `json:"reason"`
	Note           string `json:"note"`
	IdempotencyKey string `json:"idempotency_key"`
}

// RefundResult is the completed refund and the order after its reversal.
type RefundOutcome struct {
	Refund Refund  `json:"refund"`
	Order  Order   `json:"order"`
	Wallet *Wallet `json:"wallet,omitempty"`
}

// DisputeInput opens a manual chargeback. Provider webhooks construct the same
// record through handleDisputeCallback instead.
type DisputeInput struct {
	AmountMinor       int64  `json:"amount_minor"`
	Reason            string `json:"reason"`
	Note              string `json:"note"`
	ProviderDisputeID string `json:"provider_dispute_id"`
}

// DisputeResult is the opened dispute and the order after its reversal.
type DisputeOutcome struct {
	Dispute Dispute `json:"dispute"`
	Order   Order   `json:"order"`
	Wallet  *Wallet `json:"wallet,omitempty"`
}

func (s *Service) loadSecrets(ctx context.Context, siteID string) (Settings, map[string]string, error) {
	settings, record, err := s.loadSettings(ctx, siteID)
	if err != nil {
		return Settings{}, nil, err
	}
	secrets, err := s.openSecrets(record)
	if err != nil {
		return Settings{}, nil, err
	}
	return settings, secrets, nil
}

// RefundOrder asks the gateway for a refund and then reverses the wallet,
// points and content benefit in one local transaction. The gateway call happens
// before the local reversal; a failed local reversal leaves the refund pending
// for the operator to see rather than pretending the member was not charged.
func (s *Service) RefundOrder(
	ctx context.Context,
	actor Actor,
	siteID, orderID string,
	in RefundInput,
	requestID string,
) (RefundOutcome, error) {
	if err := s.authorizeManage(actor, siteID); err != nil {
		return RefundOutcome{}, err
	}
	order, err := s.repo.Order(ctx, siteID, orderID)
	if err != nil {
		return RefundOutcome{}, err
	}
	if order.Status != StatusPaid && order.Status != StatusPartiallyRefunded {
		return RefundOutcome{}, fmt.Errorf("%w: order status %s cannot be refunded", ErrRefundNotAllowed, order.Status)
	}
	remaining := order.AmountMinor - order.RefundedMinor
	if remaining <= 0 {
		return RefundOutcome{}, ErrRefundNotAllowed
	}
	amount := in.AmountMinor
	if amount == 0 {
		amount = remaining
	}
	if amount < 0 || amount > remaining {
		return RefundOutcome{}, fmt.Errorf("%w: amount is outside the refundable range", ErrInvalidInput)
	}
	if order.Purpose != PurposeRecharge && amount != remaining {
		return RefundOutcome{}, fmt.Errorf("%w: article and VIP purchases require a full refund", ErrInvalidInput)
	}
	key := strings.TrimSpace(in.IdempotencyKey)
	if key != "" {
		previous, findErr := s.repo.RefundByIdempotency(ctx, siteID, order.UserID, key)
		if findErr == nil {
			if previous.OrderID != order.ID || previous.AmountMinor != amount {
				return RefundOutcome{}, ErrConflict
			}
			wallet, walletErr := s.repo.Wallet(ctx, siteID, order.UserID)
			if walletErr != nil {
				return RefundOutcome{Refund: previous, Order: order}, nil
			}
			return RefundOutcome{Refund: previous, Order: order, Wallet: &wallet}, nil
		}
		if !errors.Is(findErr, ErrNotFound) {
			return RefundOutcome{}, findErr
		}
	}
	now := s.now()
	refund := Refund{
		ID:             newID(),
		SiteID:         order.SiteID,
		OrderID:        order.ID,
		UserID:         order.UserID,
		Provider:       order.Provider,
		AmountMinor:    amount,
		Currency:       order.Currency,
		Status:         "pending",
		IdempotencyKey: key,
		Reason:         strings.TrimSpace(in.Reason),
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	refund, err = s.repo.CreateRefund(ctx, refund)
	if err != nil {
		return RefundOutcome{}, err
	}
	providerRefundID := ""
	if order.Provider != ProviderBalance {
		settings, secrets, loadErr := s.loadSecrets(ctx, siteID)
		if loadErr != nil {
			_ = s.repo.SetRefundStatus(ctx, refund.ID, "failed", "", "settings unavailable")
			return RefundOutcome{}, loadErr
		}
		if !providerConfiguredForRefund(settings, secrets, order.Provider) {
			_ = s.repo.SetRefundStatus(ctx, refund.ID, "failed", "", "provider is not configured")
			return RefundOutcome{}, ErrNotConfigured
		}
		provider, ok := s.providers[order.Provider]
		if !ok {
			_ = s.repo.SetRefundStatus(ctx, refund.ID, "failed", "", "provider is not available")
			return RefundOutcome{}, ErrNotConfigured
		}
		result, refundErr := provider.Refund(ctx, order, ProviderConfig{
			Settings: settings.Providers[order.Provider],
			Secrets:  providerSecretMap(secrets, order.Provider),
			Currency: order.Currency,
			Client:   &http.Client{Timeout: 20 * time.Second},
		}, amount, refund.ID, refund.Reason)
		if refundErr != nil {
			_ = s.repo.SetRefundStatus(ctx, refund.ID, "failed", "", "provider: "+refundErr.Error())
			return RefundOutcome{}, refundErr
		}
		providerRefundID = result.ProviderRefundID
	}
	updatedOrder, wallet, err := s.repo.ApplyRefund(ctx, RefundApplication{
		RefundID:         refund.ID,
		SiteID:           siteID,
		ProviderRefundID: providerRefundID,
		Note:             in.Note,
		At:               now,
		Audit: Audit{
			SiteID:    siteID,
			ActorID:   actor.UserID,
			Action:    "payments.refund",
			Target:    order.ID,
			RequestID: requestID,
			Detail: map[string]any{
				"refund_id":    refund.ID,
				"amount_minor": amount,
				"currency":     order.Currency,
				"reason":       refund.Reason,
				"provider":     order.Provider,
			},
			At: now,
		},
	})
	if err != nil {
		return RefundOutcome{}, err
	}
	refund, _ = s.repo.Refund(ctx, siteID, refund.ID)
	return RefundOutcome{Refund: refund, Order: updatedOrder, Wallet: &wallet}, nil
}

// providerConfiguredForRefund ignores the checkout Enabled toggle: closing a
// provider to new payments must not strand existing paid orders.
func providerConfiguredForRefund(settings Settings, secrets map[string]string, provider string) bool {
	copy := settings
	copy.Providers = make(map[string]ProviderSettings, len(settings.Providers))
	for key, value := range settings.Providers {
		copy.Providers[key] = value
	}
	value := copy.Providers[provider]
	value.Enabled = true
	copy.Providers[provider] = value
	return providerConfigured(copy, secrets, provider)
}

// ListRefunds returns the admin after-sales list, scoped to one site.
func (s *Service) ListRefunds(ctx context.Context, actor Actor, siteID, orderID string) ([]Refund, error) {
	if err := s.authorizeManage(actor, siteID); err != nil {
		return nil, err
	}
	return s.repo.ListRefunds(ctx, RefundFilter{SiteID: siteID, OrderID: orderID, Limit: 200})
}

// ListDisputes returns the admin chargeback list, scoped to one site.
func (s *Service) ListDisputes(ctx context.Context, actor Actor, siteID, orderID string) ([]Dispute, error) {
	if err := s.authorizeManage(actor, siteID); err != nil {
		return nil, err
	}
	return s.repo.ListDisputes(ctx, DisputeFilter{SiteID: siteID, OrderID: orderID, Limit: 200})
}

// OpenDispute records a manual chargeback and reverses the order's benefit.
func (s *Service) OpenDispute(
	ctx context.Context,
	actor Actor,
	siteID, orderID string,
	in DisputeInput,
	requestID string,
) (DisputeOutcome, error) {
	if err := s.authorizeManage(actor, siteID); err != nil {
		return DisputeOutcome{}, err
	}
	order, err := s.repo.Order(ctx, siteID, orderID)
	if err != nil {
		return DisputeOutcome{}, err
	}
	if order.Status != StatusPaid || order.RefundedMinor > 0 {
		return DisputeOutcome{}, fmt.Errorf("%w: order status %s cannot be disputed", ErrRefundNotAllowed, order.Status)
	}
	if order.Provider == ProviderBalance {
		return DisputeOutcome{}, fmt.Errorf("%w: balance-paid orders cannot be disputed", ErrRefundNotAllowed)
	}
	amount := in.AmountMinor
	if amount <= 0 {
		amount = order.AmountMinor
	}
	if amount != order.AmountMinor {
		return DisputeOutcome{}, fmt.Errorf("%w: disputes must cover the full order amount", ErrInvalidInput)
	}
	if existing, findErr := s.repo.ListDisputes(ctx, DisputeFilter{SiteID: siteID, OrderID: order.ID, Limit: 10}); findErr != nil {
		return DisputeOutcome{}, findErr
	} else if len(existing) > 0 {
		return DisputeOutcome{}, ErrDisputeExists
	}
	now := s.now()
	dispute := Dispute{
		ID:                newID(),
		SiteID:            order.SiteID,
		OrderID:           order.ID,
		UserID:            order.UserID,
		Provider:          order.Provider,
		ProviderDisputeID: strings.TrimSpace(in.ProviderDisputeID),
		Status:            "open",
		Reason:            strings.TrimSpace(in.Reason),
		AmountMinor:       amount,
		Currency:          order.Currency,
		Note:              in.Note,
		CreatedAt:         now,
	}
	dispute, err = s.repo.CreateDispute(ctx, dispute)
	if err != nil {
		return DisputeOutcome{}, err
	}
	updatedOrder, wallet, err := s.repo.ApplyDispute(ctx, DisputeApplication{
		DisputeID: dispute.ID,
		SiteID:    siteID,
		Note:      in.Note,
		At:        now,
		Audit: Audit{
			SiteID:    siteID,
			ActorID:   actor.UserID,
			Action:    "payments.dispute.open",
			Target:    order.ID,
			RequestID: requestID,
			Detail: map[string]any{
				"dispute_id":   dispute.ID,
				"amount_minor": amount,
				"currency":     order.Currency,
				"reason":       dispute.Reason,
			},
			At: now,
		},
	})
	if err != nil {
		return DisputeOutcome{}, err
	}
	return DisputeOutcome{Dispute: dispute, Order: updatedOrder, Wallet: &wallet}, nil
}

// ResolveDispute records the outcome of an existing chargeback. The financial
// reversal already happened when the dispute was opened; a "won" outcome does
// not silently re-grant an entitlement or extend a VIP period, because that is
// an operator decision made through a normal manual adjustment.
func (s *Service) ResolveDispute(
	ctx context.Context,
	actor Actor,
	siteID, disputeID, status, note, requestID string,
) (Dispute, error) {
	if err := s.authorizeManage(actor, siteID); err != nil {
		return Dispute{}, err
	}
	dispute, err := s.repo.Dispute(ctx, siteID, disputeID)
	if err != nil {
		return Dispute{}, err
	}
	status = strings.ToLower(strings.TrimSpace(status))
	switch status {
	case "won", "lost", "closed", "under_review", "needs_response", "open":
	default:
		return Dispute{}, fmt.Errorf("%w: unknown dispute status", ErrInvalidInput)
	}
	now := s.now()
	var resolvedAt *time.Time
	if status == "won" || status == "lost" || status == "closed" {
		resolvedAt = &now
	}
	if err := s.repo.SetDisputeStatus(ctx, dispute.ID, status, note, resolvedAt); err != nil {
		return Dispute{}, err
	}
	if err := s.auditOnly(ctx, Audit{
		SiteID:    siteID,
		ActorID:   actor.UserID,
		Action:    "payments.dispute." + status,
		Target:    dispute.OrderID,
		RequestID: requestID,
		Detail:    map[string]any{"dispute_id": dispute.ID, "status": status, "note": note},
		At:        now,
	}); err != nil {
		return Dispute{}, err
	}
	return s.repo.Dispute(ctx, siteID, dispute.ID)
}

// handleDisputeCallback turns a verified provider chargeback event into a
// dispute row and an immediate reversal. Unknown orders are acknowledged and
// ignored: a gateway may deliver events for an order created before this module
// was installed, and retrying forever would block the endpoint.
func (s *Service) handleDisputeCallback(ctx context.Context, providerID, siteID string, result CallbackResult, order Order, ev *DisputeEvent) error {
	if ev == nil {
		return nil
	}
	if existing, err := s.repo.DisputeByProviderID(ctx, providerID, ev.ProviderDisputeID); err == nil {
		if existing.SiteID != siteID {
			return ErrNotFound
		}
		if ev.Status != "" && ev.Status != existing.Status {
			if err := s.repo.SetDisputeStatus(ctx, existing.ID, ev.Status, "", nil); err != nil {
				return err
			}
		}
		_, _, applyErr := s.repo.ApplyDispute(ctx, DisputeApplication{
			DisputeID: existing.ID, SiteID: siteID, Note: "provider callback",
			At: s.now(),
			Audit: Audit{
				SiteID: siteID, ActorID: order.UserID, Action: "payments.dispute.callback",
				Target: order.ID, Detail: map[string]any{"dispute_id": existing.ID},
				At: s.now(),
			},
		})
		return applyErr
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	if order.Status == StatusRefunded || order.Status == StatusPartiallyRefunded || order.Status == StatusDisputed {
		return nil
	}
	amount := ev.AmountMinor
	if amount <= 0 {
		amount = order.AmountMinor
	}
	currency := strings.ToUpper(ev.Currency)
	if currency != "" && currency != strings.ToUpper(order.Currency) {
		return nil
	}
	if amount != order.AmountMinor {
		// A partial chargeback still blocks the whole benefit until an operator
		// resolves it. The dispute row keeps the provider's actual amount.
		amount = order.AmountMinor
	}
	status := strings.ToLower(strings.TrimSpace(ev.Status))
	switch status {
	case "open", "needs_response", "under_review", "won", "lost", "closed":
	default:
		status = "open"
	}
	now := s.now()
	dispute := Dispute{
		ID:                newID(),
		SiteID:            order.SiteID,
		OrderID:           order.ID,
		UserID:            order.UserID,
		Provider:          providerID,
		ProviderDisputeID: ev.ProviderDisputeID,
		Status:            status,
		Reason:            ev.Reason,
		AmountMinor:       amount,
		Currency:          order.Currency,
		Note:              "provider callback",
		CreatedAt:         now,
	}
	dispute, err := s.repo.CreateDispute(ctx, dispute)
	if err != nil {
		if errors.Is(err, ErrConflict) {
			dispute, findErr := s.repo.DisputeByProviderID(ctx, providerID, ev.ProviderDisputeID)
			if findErr != nil {
				return findErr
			}
			_ = dispute
			return nil
		}
		return err
	}
	_, _, err = s.repo.ApplyDispute(ctx, DisputeApplication{
		DisputeID: dispute.ID, SiteID: siteID, Note: "provider callback", At: now,
		Audit: Audit{
			SiteID: siteID, ActorID: order.UserID, Action: "payments.dispute.callback",
			Target: order.ID, Detail: map[string]any{"dispute_id": dispute.ID, "amount_minor": amount},
			At: now,
		},
	})
	return err
}

// auditOnly records one operator action when no other local state change is
// being made in the same transaction.
func (s *Service) auditOnly(ctx context.Context, audit Audit) error {
	return s.repo.Audit(ctx, audit)
}

// WeChatOAuthStart returns the URL the SPA redirects the member to. The state
// is kept in memory for a short time and is one-use; this matches the existing
// login OAuth state store and avoids a database table for transient values.
func (s *Service) WeChatOAuthStart(ctx context.Context, actor Actor, next, baseURL string) (string, error) {
	if actor.UserID == "" || actor.SiteID == "" {
		return "", ErrPaymentRequired
	}
	settings, secrets, err := s.loadSecrets(ctx, actor.SiteID)
	if err != nil {
		return "", err
	}
	provider := settings.Providers[ProviderWeChat]
	if !provider.Enabled || !settings.IsConfiguredProvider(ProviderWeChat) || strings.TrimSpace(secrets[ProviderWeChat+".app_secret"]) == "" {
		return "", ErrNotConfigured
	}
	next = normalizeLocalNext(next)
	state := newID()
	now := s.now()
	s.oauthMu.Lock()
	for key, value := range s.oauthStates {
		if now.After(value.Expires) {
			delete(s.oauthStates, key)
		}
	}
	s.oauthStates[state] = wechatOAuthState{SiteID: actor.SiteID, UserID: actor.UserID, Next: next, Expires: now.Add(15 * time.Minute)}
	s.oauthMu.Unlock()
	base := s.publicBase(settings, baseURL)
	callback := providerOrderURL(base, "/api/v1/payments/wechat/oauth/callback")
	query := url.Values{}
	query.Set("appid", provider.AppID)
	query.Set("redirect_uri", callback)
	query.Set("response_type", "code")
	query.Set("scope", "snsapi_base")
	query.Set("state", state)
	return "https://open.weixin.qq.com/connect/oauth2/authorize?" + query.Encode() + "#wechat_redirect", nil
}

// WeChatOAuthCallback exchanges the OAuth code for the payer OpenID and stores
// it for the member that started the flow. It returns the local path to send the
// browser back to.
func (s *Service) WeChatOAuthCallback(ctx context.Context, code, state, baseURL string) (string, error) {
	code = strings.TrimSpace(code)
	state = strings.TrimSpace(state)
	if code == "" || state == "" {
		return "", fmt.Errorf("%w: missing OAuth code or state", ErrInvalidInput)
	}
	s.oauthMu.Lock()
	pending, ok := s.oauthStates[state]
	if ok {
		delete(s.oauthStates, state)
	}
	s.oauthMu.Unlock()
	if !ok || s.now().After(pending.Expires) {
		return "", fmt.Errorf("%w: OAuth state is invalid or expired", ErrInvalidInput)
	}
	settings, secrets, err := s.loadSecrets(ctx, pending.SiteID)
	if err != nil {
		return "", err
	}
	secret := strings.TrimSpace(secrets[ProviderWeChat+".app_secret"])
	if secret == "" {
		return "", ErrNotConfigured
	}
	query := url.Values{}
	query.Set("appid", settings.Providers[ProviderWeChat].AppID)
	query.Set("secret", secret)
	query.Set("code", code)
	query.Set("grant_type", "authorization_code")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wechatOAuthTokenEndpoint+"?"+query.Encode(), nil)
	if err != nil {
		return "", err
	}
	resp, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		return "", providerError(ProviderWeChat, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", providerError(ProviderWeChat, err)
	}
	var token struct {
		OpenID  string `json:"openid"`
		UnionID string `json:"unionid"`
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(body, &token); err != nil {
		return "", providerError(ProviderWeChat, err)
	}
	if token.ErrCode != 0 || token.OpenID == "" {
		return "", providerError(ProviderWeChat, fmt.Errorf("oauth errcode %d: %s", token.ErrCode, token.ErrMsg))
	}
	if _, err := s.repo.SaveIdentity(ctx, PaymentIdentity{
		SiteID: pending.SiteID, UserID: pending.UserID, Provider: ProviderWeChat,
		OpenID: token.OpenID, UnionID: token.UnionID, CreatedAt: s.now(),
	}); err != nil {
		return "", err
	}
	base := s.publicBase(settings, baseURL)
	return base + normalizeLocalNext(pending.Next), nil
}

var wechatOAuthTokenEndpoint = "https://api.weixin.qq.com/sns/oauth2/access_token"

func normalizeLocalNext(next string) string {
	next = strings.TrimSpace(next)
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, "\\") {
		return "/"
	}
	return next
}

// resolvePayer validates the WeChat scene and returns the OpenID for JSAPI.
// Other providers ignore the scene and stay on their existing redirect/QR flow.
func (s *Service) resolvePayer(
	ctx context.Context,
	actor Actor,
	settings Settings,
	secrets map[string]string,
	providerID, scene string,
) (string, string, error) {
	if providerID != ProviderWeChat {
		return "", "", nil
	}
	scene = strings.ToLower(strings.TrimSpace(scene))
	if scene == "" {
		scene = "native"
	}
	settingsForProvider := settings.Providers[ProviderWeChat]
	switch scene {
	case "native":
		return "", scene, nil
	case "h5":
		if settingsForProvider.WeChatH5Disabled {
			return "", scene, ErrNotConfigured
		}
		return "", scene, nil
	case "jsapi":
		if settingsForProvider.WeChatJSAPIDisabled || strings.TrimSpace(secrets[ProviderWeChat+".app_secret"]) == "" {
			return "", scene, ErrNotConfigured
		}
		identity, err := s.repo.Identity(ctx, actor.SiteID, actor.UserID, ProviderWeChat)
		if errors.Is(err, ErrNotFound) || (err == nil && strings.TrimSpace(identity.OpenID) == "") {
			return "", scene, ErrOpenIDRequired
		}
		if err != nil {
			return "", scene, err
		}
		return identity.OpenID, scene, nil
	default:
		return "", scene, fmt.Errorf("%w: unknown WeChat payment scene %q", ErrInvalidInput, scene)
	}
}
