package payments

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// alipayFacePayer is the extra provider operation required by 当面付 · 付款码支付.
// The buyer's payment code is supplied by the cashier after the local order is
// created, so it cannot be sent as part of Create.
type alipayFacePayer interface {
	PayFace(ctx context.Context, order Order, cfg ProviderConfig, authCode string) (string, error)
}

// SubmitAlipayFacePayment sends a cashier-collected, one-time Alipay payment code
// to alipay.trade.pay and then confirms the result with alipay.trade.query.
// A successful payment acceptance is recorded before querying so an ambiguous
// query result never causes the same one-time code to be submitted again.
func (s *Service) SubmitAlipayFacePayment(
	ctx context.Context,
	actor Actor,
	orderID, authCode string,
) (Order, error) {
	if actor.UserID == "" || actor.SiteID == "" {
		return Order{}, ErrPaymentRequired
	}
	authCode = strings.TrimSpace(authCode)
	if authCode == "" || len([]rune(authCode)) > 256 {
		return Order{}, fmt.Errorf("%w: Alipay payment code is required", ErrInvalidInput)
	}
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
	if order.Provider != ProviderAlipay || order.Status != StatusPending {
		return Order{}, ErrNotPayable
	}
	var payload PaymentPayload
	if err := json.Unmarshal([]byte(order.PayPayload), &payload); err != nil || payload.Kind != PayloadAlipayFace {
		return Order{}, ErrNotPayable
	}

	// A previously accepted payment code must never be sent again. Use the
	// normal confirmation path to poll the gateway instead.
	if strings.TrimSpace(payload.Value) != "" || strings.TrimSpace(order.ProviderOrderID) != "" ||
		strings.TrimSpace(order.ProviderTradeNo) != "" {
		return s.Confirm(ctx, actor, order.ID)
	}

	settings, record, err := s.loadSettings(ctx, actor.SiteID)
	if err != nil {
		return Order{}, err
	}
	secrets, err := s.openSecrets(record)
	if err != nil {
		return Order{}, err
	}
	provider, ok := s.providers[ProviderAlipay]
	if !ok || !providerConfigured(settings, secrets, ProviderAlipay) {
		return Order{}, ErrNotConfigured
	}
	facePayer, ok := provider.(alipayFacePayer)
	if !ok {
		return Order{}, ErrNotConfigured
	}
	cfg := ProviderConfig{
		Settings:  settings.Providers[ProviderAlipay],
		Secrets:   providerSecretMap(secrets, ProviderAlipay),
		Currency:  order.Currency,
		NotifyURL: providerOrderURL(s.publicBase(settings, ""), "/api/v1/payments/callbacks/"+ProviderAlipay+"/"+order.SiteID),
		ReturnURL: providerOrderURL(s.publicBase(settings, ""), "/pay/return?order="+order.ID+"&provider="+ProviderAlipay),
		Scene:     AlipaySceneFace,
		Client:    &http.Client{Timeout: 15 * time.Second},
	}
	tradeNo, payErr := facePayer.PayFace(ctx, order, cfg, authCode)
	if payErr != nil {
		// A timeout after the gateway accepted the code is possible. Query by
		// out_trade_no before reporting failure; if the buyer paid, settle it.
		if confirmed, confirmErr := s.Confirm(ctx, actor, order.ID); confirmErr == nil && confirmed.Status == StatusPaid {
			return confirmed, nil
		}
		return Order{}, payErr
	}
	// Mark the payload as submitted even when 10003 returned no trade_no yet.
	acceptedPayload := payload
	acceptedPayload.Value = tradeNo
	if acceptedPayload.Value == "" {
		acceptedPayload.Value = "accepted"
	}
	encoded, err := json.Marshal(acceptedPayload)
	if err != nil {
		return Order{}, err
	}
	if err := s.repo.UpdateOrderPayload(ctx, order.ID, tradeNo, string(encoded)); err != nil {
		return Order{}, err
	}

	confirmed, confirmErr := s.Confirm(ctx, actor, order.ID)
	if confirmErr != nil {
		// The code has already been accepted. Return the pending order so the
		// client starts polling instead of asking for another payment code.
		if current, readErr := s.repo.Order(ctx, actor.SiteID, order.ID); readErr == nil {
			return current, nil
		}
		return Order{}, confirmErr
	}
	return confirmed, nil
}

// CancelAlipayFacePayment revokes a pending face-to-face payment after the
// 30-second/polling timeout documented for payment-code payments. It queries
// first so a buyer who paid during the race is settled rather than cancelled.
func (s *Service) CancelAlipayFacePayment(ctx context.Context, actor Actor, orderID string) (Order, error) {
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
	if order.Status == StatusPaid || order.Status == StatusRefunded ||
		order.Status == StatusPartiallyRefunded || order.Status == StatusDisputed {
		return order, nil
	}
	if order.Status == StatusCancelled || order.Status == StatusExpired {
		return order, nil
	}
	if order.Provider != ProviderAlipay || order.Status != StatusPending {
		return Order{}, ErrNotPayable
	}
	var payload PaymentPayload
	if err := json.Unmarshal([]byte(order.PayPayload), &payload); err != nil || payload.Kind != PayloadAlipayFace {
		return Order{}, ErrNotPayable
	}
	if err := s.cancelGatewayOrder(ctx, order); err != nil {
		if current, readErr := s.repo.Order(ctx, actor.SiteID, order.ID); readErr == nil && current.Status == StatusPaid {
			return current, nil
		}
		return Order{}, err
	}
	changed, err := s.repo.SetOrderStatus(ctx, order.ID, []string{StatusPending}, StatusCancelled, "alipay_face_timeout")
	if err != nil {
		return Order{}, err
	}
	if !changed {
		current, readErr := s.repo.Order(ctx, actor.SiteID, order.ID)
		if readErr != nil {
			return Order{}, readErr
		}
		if current.Status == StatusCancelled || current.Status == StatusPaid {
			return current, nil
		}
		return Order{}, ErrConflict
	}
	return s.repo.Order(ctx, actor.SiteID, order.ID)
}
