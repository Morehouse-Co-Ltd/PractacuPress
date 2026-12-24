package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type stripeProvider struct {
	client *http.Client
	base   string
}

func newStripeProvider(client *http.Client) Provider {
	return &stripeProvider{client: client, base: "https://api.stripe.com"}
}

func (p *stripeProvider) ID() string { return ProviderStripe }

func (p *stripeProvider) SupportsCurrency(currency string) bool { return SupportedCurrency(currency) }

// endpoint returns the Stripe API origin. GatewayURL is an optional explicit
// override used by local protocol tests; production uses api.stripe.com.
func (p *stripeProvider) endpoint(cfg ProviderConfig) string {
	if override := strings.TrimSpace(cfg.Settings.GatewayURL); override != "" {
		return strings.TrimRight(override, "/")
	}
	return strings.TrimRight(p.base, "/")
}

func stripeHTTPError(operation string, status int, body []byte) error {
	var envelope struct {
		Error struct {
			Message string `json:"message"`
			Code    string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal(body, &envelope)
	message := strings.TrimSpace(envelope.Error.Message)
	code := strings.TrimSpace(envelope.Error.Code)
	switch {
	case message != "" && code != "":
		return fmt.Errorf("%w: stripe %s status %d: %s (%s)", ErrProvider, operation, status, message, code)
	case message != "":
		return fmt.Errorf("%w: stripe %s status %d: %s", ErrProvider, operation, status, message)
	case code != "":
		return fmt.Errorf("%w: stripe %s status %d: %s", ErrProvider, operation, status, code)
	default:
		return fmt.Errorf("%w: stripe %s status %d", ErrProvider, operation, status)
	}
}

// Create starts a Stripe Checkout Session in payment mode. Cards are the only
// payment method for this interface; Stripe detects the card network from the
// number and accepts both debit and credit cards of every brand enabled for the
// merchant (including UnionPay, Visa, Mastercard, JCB and American Express).
// We deliberately do not restrict card funding or brands.
func (p *stripeProvider) Create(ctx context.Context, order Order, cfg ProviderConfig) (PaymentPayload, string, error) {
	secret := strings.TrimSpace(cfg.Secrets["secret_key"])
	if secret == "" {
		return PaymentPayload{}, "", ErrNotConfigured
	}
	form := url.Values{}
	form.Set("mode", "payment")
	// Restricting the session to the card payment method keeps this interface
	// as a bank-card payment. Both debit and credit cards, and every card brand
	// supported by the Stripe account, are accepted by the same method.
	form.Set("payment_method_types[0]", "card")
	form.Set("success_url", withQuery(cfg.ReturnURL, "session_id", "{CHECKOUT_SESSION_ID}"))
	form.Set("cancel_url", cfg.ReturnURL)
	form.Set("client_reference_id", order.OutTradeNo)
	form.Set("line_items[0][quantity]", "1")
	form.Set("line_items[0][price_data][currency]", strings.ToLower(order.Currency))
	form.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(order.AmountMinor, 10))
	form.Set("line_items[0][price_data][product_data][name]", "Practacu Press "+order.Purpose)
	form.Set("metadata[order_id]", order.ID)
	form.Set("metadata[out_trade_no]", order.OutTradeNo)
	// Stripe does not automatically copy Checkout Session metadata to the
	// PaymentIntent. Copying the identifiers there makes refunds and disputes
	// traceable on the payment object as well.
	form.Set("payment_intent_data[metadata][order_id]", order.ID)
	form.Set("payment_intent_data[metadata][out_trade_no]", order.OutTradeNo)
	key := order.IdempotencyKey
	if key == "" {
		key = order.ID
	}
	body, status, err := postForm(ctx, p.client, p.endpoint(cfg)+"/v1/checkout/sessions", form, map[string]string{
		"Authorization":   "Bearer " + secret,
		"Idempotency-Key": key,
	})
	if err != nil {
		return PaymentPayload{}, "", err
	}
	if status < 200 || status >= 300 {
		return PaymentPayload{}, "", stripeHTTPError("create checkout session", status, body)
	}
	var response struct {
		ID  string `json:"id"`
		URL string `json:"url"`
	}
	if err := decodeJSON(body, &response); err != nil {
		return PaymentPayload{}, "", err
	}
	if response.ID == "" || response.URL == "" {
		return PaymentPayload{}, "", fmt.Errorf("%w: stripe returned no checkout URL", ErrProvider)
	}
	return PaymentPayload{Kind: PayloadRedirect, URL: response.URL}, response.ID, nil
}

func (p *stripeProvider) VerifyCallback(_ context.Context, r *http.Request, cfg ProviderConfig) (CallbackResult, error) {
	secret := strings.TrimSpace(cfg.Secrets["webhook_secret"])
	if secret == "" {
		return CallbackResult{}, ErrNotConfigured
	}
	body, err := readLimited(r.Body)
	if err != nil {
		return CallbackResult{}, err
	}
	if err := verifyStripeSignature(r.Header.Get("Stripe-Signature"), body, secret, time.Now()); err != nil {
		return CallbackResult{}, err
	}
	var event struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Data struct {
			Object struct {
				ID                string `json:"id"`
				PaymentStatus     string `json:"payment_status"`
				AmountTotal       int64  `json:"amount_total"`
				Currency          string `json:"currency"`
				ClientReferenceID string `json:"client_reference_id"`
				PaymentIntent     string `json:"payment_intent"`
				Charge            string `json:"charge"`
				Amount            int64  `json:"amount"`
				Status            string `json:"status"`
				Reason            string `json:"reason"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := decodeJSON(body, &event); err != nil {
		return CallbackResult{}, err
	}
	object := event.Data.Object
	if strings.HasPrefix(event.Type, "charge.dispute.") {
		tradeNo := object.PaymentIntent
		if tradeNo == "" {
			tradeNo = object.Charge
		}
		return CallbackResult{
			ProviderTradeNo: tradeNo,
			ProviderEventID: event.ID,
			AmountMinor:     object.Amount,
			Currency:        strings.ToUpper(object.Currency),
			Paid:            false,
			State:           event.Type,
			Dispute: &DisputeEvent{
				ProviderDisputeID: object.ID,
				Status:            normalizeStripeDisputeStatus(object.Status),
				Reason:            object.Reason,
				AmountMinor:       object.Amount,
				Currency:          strings.ToUpper(object.Currency),
			},
		}, nil
	}
	// Only paid Checkout Session events settle an order. checkout.session.completed
	// can have payment_status=unpaid for delayed payment methods; in that case
	// wait for checkout.session.async_payment_succeeded instead.
	if event.Type != "checkout.session.completed" && event.Type != "checkout.session.async_payment_succeeded" {
		return CallbackResult{ProviderEventID: event.ID, State: event.Type, Ignored: true}, nil
	}
	if object.PaymentStatus != "paid" {
		return CallbackResult{ProviderEventID: event.ID, State: event.Type, Ignored: true}, nil
	}
	if object.ClientReferenceID == "" {
		return CallbackResult{}, fmt.Errorf("%w: stripe event has no order reference", ErrProvider)
	}
	return CallbackResult{
		OutTradeNo:      object.ClientReferenceID,
		ProviderOrderID: object.ID,
		ProviderTradeNo: object.PaymentIntent,
		ProviderEventID: event.ID,
		AmountMinor:     object.AmountTotal,
		Currency:        strings.ToUpper(object.Currency),
		Paid:            true,
		State:           event.Type,
	}, nil
}

func (p *stripeProvider) Query(ctx context.Context, order Order, cfg ProviderConfig) (QueryResult, error) {
	secret := strings.TrimSpace(cfg.Secrets["secret_key"])
	if secret == "" {
		return QueryResult{}, ErrNotConfigured
	}
	if order.ProviderOrderID == "" {
		return QueryResult{}, fmt.Errorf("%w: stripe session id is missing", ErrProvider)
	}
	body, status, err := getJSON(ctx, p.client, p.endpoint(cfg)+"/v1/checkout/sessions/"+url.PathEscape(order.ProviderOrderID), map[string]string{
		"Authorization": "Bearer " + secret,
	})
	if err != nil {
		return QueryResult{}, err
	}
	if status < 200 || status >= 300 {
		return QueryResult{}, stripeHTTPError("show checkout session", status, body)
	}
	var session struct {
		ID                string `json:"id"`
		Status            string `json:"status"`
		PaymentStatus     string `json:"payment_status"`
		AmountTotal       int64  `json:"amount_total"`
		Currency          string `json:"currency"`
		ClientReferenceID string `json:"client_reference_id"`
		PaymentIntent     string `json:"payment_intent"`
	}
	if err := decodeJSON(body, &session); err != nil {
		return QueryResult{}, err
	}
	return QueryResult{
		OutTradeNo:      session.ClientReferenceID,
		ProviderOrderID: firstNonEmpty(session.ID, order.ProviderOrderID),
		ProviderTradeNo: session.PaymentIntent,
		AmountMinor:     session.AmountTotal,
		Currency:        strings.ToUpper(session.Currency),
		Paid:            session.PaymentStatus == "paid",
		State:           session.Status,
	}, nil
}

func normalizeStripeDisputeStatus(status string) string {
	switch status {
	case "warning_needs_response":
		return "needs_response"
	case "warning_under_review":
		return "under_review"
	case "warning_closed":
		return "closed"
	default:
		return status
	}
}

func (p *stripeProvider) Refund(ctx context.Context, order Order, cfg ProviderConfig, amountMinor int64, refundID, reason string) (RefundResult, error) {
	secret := strings.TrimSpace(cfg.Secrets["secret_key"])
	if secret == "" {
		return RefundResult{}, ErrNotConfigured
	}
	paymentIntent := order.ProviderTradeNo
	if paymentIntent == "" {
		if order.ProviderOrderID == "" {
			return RefundResult{}, fmt.Errorf("%w: stripe session id is missing", ErrProvider)
		}
		body, status, err := getJSON(ctx, p.client, p.endpoint(cfg)+"/v1/checkout/sessions/"+url.PathEscape(order.ProviderOrderID), map[string]string{
			"Authorization": "Bearer " + secret,
		})
		if err != nil {
			return RefundResult{}, err
		}
		if status < 200 || status >= 300 {
			return RefundResult{}, stripeHTTPError("show checkout session", status, body)
		}
		var session struct {
			PaymentIntent string `json:"payment_intent"`
		}
		if err := decodeJSON(body, &session); err != nil {
			return RefundResult{}, err
		}
		paymentIntent = session.PaymentIntent
	}
	if paymentIntent == "" {
		return RefundResult{}, fmt.Errorf("%w: stripe payment intent is missing", ErrProvider)
	}
	form := url.Values{}
	form.Set("payment_intent", paymentIntent)
	form.Set("amount", strconv.FormatInt(amountMinor, 10))
	form.Set("metadata[reason]", reason)
	body, status, err := postForm(ctx, p.client, p.endpoint(cfg)+"/v1/refunds", form, map[string]string{
		"Authorization":   "Bearer " + secret,
		"Idempotency-Key": refundID,
	})
	if err != nil {
		return RefundResult{}, err
	}
	if status < 200 || status >= 300 {
		return RefundResult{}, stripeHTTPError("refund", status, body)
	}
	var response struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(body, &response); err != nil {
		return RefundResult{}, err
	}
	if response.ID == "" {
		return RefundResult{}, fmt.Errorf("%w: stripe refund returned no id", ErrProvider)
	}
	return RefundResult{ProviderRefundID: response.ID}, nil
}

func withQuery(raw, key, value string) string {
	separator := "?"
	if strings.Contains(raw, "?") {
		separator = "&"
	}
	return raw + separator + key + "=" + value
}

// verifyStripeSignature follows the documented v1 scheme: HMAC-SHA256 over
// "<timestamp>.<raw body>", compared with the v1 entries, with a five minute
// timestamp tolerance. The body must be the original bytes.
func verifyStripeSignature(header string, body []byte, secret string, now time.Time) error {
	var timestamp string
	signatures := []string{}
	for _, part := range strings.Split(header, ",") {
		key, value, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "t":
			timestamp = strings.TrimSpace(value)
		case "v1":
			signatures = append(signatures, strings.TrimSpace(value))
		}
	}
	if timestamp == "" || len(signatures) == 0 {
		return ErrSignature
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return ErrSignature
	}
	if delta := now.Unix() - seconds; delta > 300 || delta < -300 {
		return ErrSignature
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestamp))
	mac.Write([]byte("."))
	mac.Write(body)
	expected := hex.EncodeToString(mac.Sum(nil))
	for _, candidate := range signatures {
		if hmac.Equal([]byte(expected), []byte(candidate)) {
			return nil
		}
	}
	return ErrSignature
}
