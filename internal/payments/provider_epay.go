package payments

import (
	"context"
	"net/http"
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
