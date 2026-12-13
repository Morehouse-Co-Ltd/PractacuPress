package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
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

func (p *stripeProvider) Create(ctx context.Context, order Order, cfg ProviderConfig) (PaymentPayload, string, error) {
	secret := strings.TrimSpace(cfg.Secrets["secret_key"])
	if secret == "" {
		return PaymentPayload{}, "", ErrNotConfigured
	}
	form := url.Values{}
	form.Set("mode", "payment")
	form.Set("success_url", withQuery(cfg.ReturnURL, "session_id", "{CHECKOUT_SESSION_ID}"))
	form.Set("cancel_url", cfg.ReturnURL)
	form.Set("client_reference_id", order.OutTradeNo)
	form.Set("line_items[0][quantity]", "1")
	form.Set("line_items[0][price_data][currency]", strings.ToLower(order.Currency))
	form.Set("line_items[0][price_data][unit_amount]", strconv.FormatInt(order.AmountMinor, 10))
	form.Set("line_items[0][price_data][product_data][name]", "Practacu Press "+order.Purpose)
	form.Set("metadata[order_id]", order.ID)
	key := order.IdempotencyKey
	if key == "" {
		key = order.ID
	}
	body, status, err := postForm(ctx, p.client, p.base+"/v1/checkout/sessions", form, map[string]string{
		"Authorization":   "Bearer " + secret,
		"Idempotency-Key": key,
	})
	if err != nil {
		return PaymentPayload{}, "", err
	}
	if status < 200 || status >= 300 {
		return PaymentPayload{}, "", fmt.Errorf("%w: stripe status %d", ErrProvider, status)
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
			} `json:"object"`
		} `json:"data"`
	}
	if err := decodeJSON(body, &event); err != nil {
		return CallbackResult{}, err
	}
	object := event.Data.Object
	if object.ClientReferenceID == "" {
		return CallbackResult{}, fmt.Errorf("%w: stripe event has no order reference", ErrProvider)
	}
	return CallbackResult{
		OutTradeNo:      object.ClientReferenceID,
		ProviderOrderID: object.ID,
		ProviderEventID: event.ID,
		AmountMinor:     object.AmountTotal,
		Currency:        strings.ToUpper(object.Currency),
		Paid:            object.PaymentStatus == "paid",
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
	body, status, err := getJSON(ctx, p.client, p.base+"/v1/checkout/sessions/"+url.PathEscape(order.ProviderOrderID), map[string]string{
		"Authorization": "Bearer " + secret,
	})
	if err != nil {
		return QueryResult{}, err
	}
	if status < 200 || status >= 300 {
		return QueryResult{}, fmt.Errorf("%w: stripe status %d", ErrProvider, status)
	}
	var session struct {
		ID                string `json:"id"`
		Status            string `json:"status"`
		PaymentStatus     string `json:"payment_status"`
		AmountTotal       int64  `json:"amount_total"`
		Currency          string `json:"currency"`
		ClientReferenceID string `json:"client_reference_id"`
	}
	if err := decodeJSON(body, &session); err != nil {
		return QueryResult{}, err
	}
	return QueryResult{
		OutTradeNo:      session.ClientReferenceID,
		ProviderOrderID: session.ID,
		AmountMinor:     session.AmountTotal,
		Currency:        strings.ToUpper(session.Currency),
		Paid:            session.PaymentStatus == "paid",
		State:           session.Status,
	}, nil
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
