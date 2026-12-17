package payments

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
)

// epayProvider implements the彩虹易支付 style submit.php protocol. The two
// provider ids share this adapter: epay leaves the cashier type empty, epay_card
// pins it to the configured card channel.
type epayProvider struct {
	client *http.Client
	id     string
}

func newEpayProvider(client *http.Client, id string) Provider {
	return &epayProvider{client: client, id: id}
}

func (p *epayProvider) ID() string { return p.id }

func (p *epayProvider) SupportsCurrency(currency string) bool {
	return strings.EqualFold(currency, "CNY")
}

func (p *epayProvider) Create(_ context.Context, order Order, cfg ProviderConfig) (PaymentPayload, string, error) {
	key := strings.TrimSpace(cfg.Secrets["key"])
	if key == "" {
		return PaymentPayload{}, "", ErrNotConfigured
	}
	gateway := strings.TrimRight(strings.TrimSpace(cfg.Settings.GatewayURL), "/")
	if gateway == "" {
		gateway = "https://pay.example.com"
	}
	if !strings.HasSuffix(gateway, "/submit.php") {
		gateway += "/submit.php"
	}
	form := map[string]string{
		"pid":          cfg.Settings.PID,
		"out_trade_no": order.OutTradeNo,
		"notify_url":   cfg.NotifyURL,
		"return_url":   cfg.ReturnURL,
		"name":         "Practacu Press " + order.Purpose,
		"money":        FormatMajorAmount(order.Currency, order.AmountMinor),
	}
	if p.id == ProviderEpayCard {
		kind := strings.TrimSpace(cfg.Settings.CardType)
		if kind == "" {
			kind = "bank"
		}
		form["type"] = kind
	}
	form["sign"] = epaySignature(form, key)
	form["sign_type"] = "MD5"
	return PaymentPayload{
		Kind:   PayloadForm,
		Action: gateway,
		Method: http.MethodPost,
		Fields: form,
	}, "", nil
}

func (p *epayProvider) VerifyCallback(_ context.Context, r *http.Request, cfg ProviderConfig) (CallbackResult, error) {
	values, err := formValues(r)
	if err != nil {
		return CallbackResult{}, err
	}
	key := strings.TrimSpace(cfg.Secrets["key"])
	if key == "" {
		return CallbackResult{}, ErrNotConfigured
	}
	provided := strings.TrimSpace(values.Get("sign"))
	if provided == "" {
		return CallbackResult{}, ErrSignature
	}
	flat := map[string]string{}
	for name := range values {
		if name == "sign" || name == "sign_type" {
			continue
		}
		flat[name] = values.Get(name)
	}
	if !strings.EqualFold(epaySignature(flat, key), provided) {
		return CallbackResult{}, ErrSignature
	}
	if pid := strings.TrimSpace(values.Get("pid")); pid != "" && cfg.Settings.PID != "" && pid != cfg.Settings.PID {
		return CallbackResult{}, ErrSignature
	}
	amount, err := ParseMajorAmount(cfg.Currency, values.Get("money"))
	if err != nil {
		return CallbackResult{}, err
	}
	state := strings.TrimSpace(values.Get("trade_status"))
	return CallbackResult{
		OutTradeNo:      strings.TrimSpace(values.Get("out_trade_no")),
		ProviderTradeNo: strings.TrimSpace(values.Get("trade_no")),
		AmountMinor:     amount,
		Currency:        cfg.Currency,
		Paid:            state == "TRADE_SUCCESS",
		State:           state,
	}, nil
}

func (p *epayProvider) Query(_ context.Context, order Order, _ ProviderConfig) (QueryResult, error) {
	// The public api.php lookup uses a plaintext key in the query string and is
	// not implemented by every aggregator. Pending Epay orders are reconciled by
	// the administrator instead.
	return QueryResult{OutTradeNo: order.OutTradeNo, AmountMinor: order.AmountMinor, Currency: order.Currency}, nil
}

// Refund uses the common 彩虹易支付 api.php act=refund endpoint. Aggregators
// differ in whether they expose it at all; when the endpoint answers with a
// non-success code the operator sees the failed refund and can settle it
// manually through a wallet adjustment.
func (p *epayProvider) Refund(ctx context.Context, order Order, cfg ProviderConfig, amountMinor int64, refundID, reason string) (RefundResult, error) {
	key := strings.TrimSpace(cfg.Secrets["key"])
	if key == "" {
		return RefundResult{}, ErrNotConfigured
	}
	gateway := strings.TrimRight(strings.TrimSpace(cfg.Settings.GatewayURL), "/")
	gateway = strings.TrimSuffix(gateway, "/submit.php")
	if gateway == "" {
		return RefundResult{}, ErrNotConfigured
	}
	form := url.Values{}
	form.Set("pid", cfg.Settings.PID)
	form.Set("key", key)
	form.Set("out_trade_no", order.OutTradeNo)
	form.Set("trade_no", order.ProviderTradeNo)
	form.Set("money", FormatMajorAmount(order.Currency, amountMinor))
	form.Set("refund_no", refundID)
	form.Set("reason", reason)
	body, status, err := postForm(ctx, p.client, gateway+"/api.php?act=refund", form, nil)
	if err != nil {
		return RefundResult{}, err
	}
	if status < 200 || status >= 300 {
		return RefundResult{}, fmt.Errorf("%w: epay refund status %d", ErrProvider, status)
	}
	var response struct {
		Code     int    `json:"code"`
		Msg      string `json:"msg"`
		RefundNo string `json:"refund_no"`
	}
	if err := json.Unmarshal(body, &response); err != nil || response.Code != 1 {
		return RefundResult{}, fmt.Errorf("%w: epay refund was rejected", ErrProvider)
	}
	return RefundResult{ProviderRefundID: firstNonEmpty(response.RefundNo, refundID)}, nil
}

// epaySignature is md5(sorted non-empty k=v pairs + key), without URL encoding.
func epaySignature(values map[string]string, key string) string {
	keys := make([]string, 0, len(values))
	for name, value := range values {
		if name == "sign" || name == "sign_type" || strings.TrimSpace(value) == "" {
			continue
		}
		keys = append(keys, name)
	}
	sort.Strings(keys)
	var builder strings.Builder
	for index, name := range keys {
		if index > 0 {
			builder.WriteByte('&')
		}
		builder.WriteString(name)
		builder.WriteByte('=')
		builder.WriteString(values[name])
	}
	return md5Hex(builder.String() + key)
}
