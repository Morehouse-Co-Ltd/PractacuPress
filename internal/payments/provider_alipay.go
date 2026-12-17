package payments

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

type alipayProvider struct {
	client      *http.Client
	base        string
	sandboxBase string
}

func newAlipayProvider(client *http.Client) Provider {
	return &alipayProvider{
		client:      client,
		base:        "https://openapi.alipay.com/gateway.do",
		sandboxBase: "https://openapi-sandbox.dl.alipaydev.com/gateway.do",
	}
}

func (p *alipayProvider) ID() string { return ProviderAlipay }

func (p *alipayProvider) SupportsCurrency(currency string) bool {
	return strings.EqualFold(currency, "CNY")
}

func (p *alipayProvider) Create(_ context.Context, order Order, cfg ProviderConfig) (PaymentPayload, string, error) {
	privateKey, err := rsaPrivateKeyFromPEM(ensurePEM(cfg.Secrets["private_key"], "PRIVATE KEY"))
	if err != nil {
		return PaymentPayload{}, "", err
	}
	appID := strings.TrimSpace(cfg.Settings.AppID)
	if appID == "" {
		return PaymentPayload{}, "", ErrNotConfigured
	}
	gateway := p.gateway(cfg)
	biz, err := json.Marshal(map[string]any{
		"out_trade_no": order.OutTradeNo,
		"total_amount": FormatMajorAmount(order.Currency, order.AmountMinor),
		"subject":      "Practacu Press " + order.Purpose,
		"product_code": "FAST_INSTANT_TRADE_PAY",
	})
	if err != nil {
		return PaymentPayload{}, "", err
	}
	params := map[string]string{
		"app_id":      appID,
		"method":      "alipay.trade.page.pay",
		"format":      "JSON",
		"charset":     "utf-8",
		"sign_type":   "RSA2",
		"timestamp":   alipayTimestamp(),
		"version":     "1.0",
		"notify_url":  cfg.NotifyURL,
		"return_url":  cfg.ReturnURL,
		"biz_content": string(biz),
	}
	signature, err := signRSA2(privateKey, alipayCanonical(params, true))
	if err != nil {
		return PaymentPayload{}, "", err
	}
	params["sign"] = signature
	return PaymentPayload{Kind: PayloadForm, Action: gateway, Method: http.MethodPost, Fields: params}, "", nil
}

func (p *alipayProvider) VerifyCallback(_ context.Context, r *http.Request, cfg ProviderConfig) (CallbackResult, error) {
	values, err := formValues(r)
	if err != nil {
		return CallbackResult{}, err
	}
	publicKey, err := rsaPublicKeyFromPEM(ensurePEM(cfg.Secrets["public_key"], "PUBLIC KEY"))
	if err != nil {
		return CallbackResult{}, err
	}
	flat := map[string]string{}
	for name := range values {
		flat[name] = values.Get(name)
	}
	signature := flat["sign"]
	if signature == "" {
		return CallbackResult{}, ErrSignature
	}
	canonical := alipayCanonicalWithout(flat, "sign", "sign_type")
	if err := verifyRSA2(publicKey, canonical, signature); err != nil {
		return CallbackResult{}, err
	}
	if appID := strings.TrimSpace(flat["app_id"]); appID != "" && cfg.Settings.AppID != "" && appID != cfg.Settings.AppID {
		return CallbackResult{}, ErrSignature
	}
	amount, err := ParseMajorAmount("CNY", flat["total_amount"])
	if err != nil {
		return CallbackResult{}, err
	}
	state := strings.TrimSpace(flat["trade_status"])
	return CallbackResult{
		OutTradeNo:      strings.TrimSpace(flat["out_trade_no"]),
		ProviderTradeNo: strings.TrimSpace(flat["trade_no"]),
		AmountMinor:     amount,
		Currency:        "CNY",
		Paid:            state == "TRADE_SUCCESS" || state == "TRADE_FINISHED",
		State:           state,
	}, nil
}

func (p *alipayProvider) Query(ctx context.Context, order Order, cfg ProviderConfig) (QueryResult, error) {
	privateKey, err := rsaPrivateKeyFromPEM(ensurePEM(cfg.Secrets["private_key"], "PRIVATE KEY"))
	if err != nil {
		return QueryResult{}, err
	}
	biz, _ := json.Marshal(map[string]string{"out_trade_no": order.OutTradeNo})
	params := map[string]string{
		"app_id":      cfg.Settings.AppID,
		"method":      "alipay.trade.query",
		"format":      "JSON",
		"charset":     "utf-8",
		"sign_type":   "RSA2",
		"timestamp":   alipayTimestamp(),
		"version":     "1.0",
		"biz_content": string(biz),
	}
	signature, err := signRSA2(privateKey, alipayCanonical(params, true))
	if err != nil {
		return QueryResult{}, err
	}
	params["sign"] = signature
	form := url.Values{}
	for key, value := range params {
		form.Set(key, value)
	}
	body, status, err := postForm(ctx, p.client, p.gateway(cfg), form, nil)
	if err != nil {
		return QueryResult{}, err
	}
	if status < 200 || status >= 300 {
		return QueryResult{}, fmt.Errorf("%w: alipay status %d", ErrProvider, status)
	}
	var response struct {
		Query struct {
			Code        string `json:"code"`
			OutTradeNo  string `json:"out_trade_no"`
			TradeNo     string `json:"trade_no"`
			TradeStatus string `json:"trade_status"`
			TotalAmount string `json:"total_amount"`
		} `json:"alipay_trade_query_response"`
	}
	if err := decodeJSON(body, &response); err != nil {
		return QueryResult{}, err
	}
	if response.Query.Code != "10000" {
		return QueryResult{OutTradeNo: order.OutTradeNo, AmountMinor: order.AmountMinor, Currency: order.Currency}, nil
	}
	amount, err := ParseMajorAmount("CNY", response.Query.TotalAmount)
	if err != nil {
		return QueryResult{}, err
	}
	return QueryResult{
		OutTradeNo:      firstNonEmpty(response.Query.OutTradeNo, order.OutTradeNo),
		ProviderTradeNo: response.Query.TradeNo,
		AmountMinor:     amount,
		Currency:        "CNY",
		Paid:            response.Query.TradeStatus == "TRADE_SUCCESS" || response.Query.TradeStatus == "TRADE_FINISHED",
		State:           response.Query.TradeStatus,
	}, nil
}

func (p *alipayProvider) Refund(ctx context.Context, order Order, cfg ProviderConfig, amountMinor int64, refundID, reason string) (RefundResult, error) {
	privateKey, err := rsaPrivateKeyFromPEM(ensurePEM(cfg.Secrets["private_key"], "PRIVATE KEY"))
	if err != nil {
		return RefundResult{}, err
	}
	biz, _ := json.Marshal(map[string]string{
		"out_trade_no":   order.OutTradeNo,
		"refund_amount":  FormatMajorAmount(order.Currency, amountMinor),
		"refund_reason":  reason,
		"out_request_no": refundID,
	})
	params := map[string]string{
		"app_id":      cfg.Settings.AppID,
		"method":      "alipay.trade.refund",
		"format":      "JSON",
		"charset":     "utf-8",
		"sign_type":   "RSA2",
		"timestamp":   alipayTimestamp(),
		"version":     "1.0",
		"biz_content": string(biz),
	}
	signature, err := signRSA2(privateKey, alipayCanonical(params, true))
	if err != nil {
		return RefundResult{}, err
	}
	params["sign"] = signature
	form := url.Values{}
	for key, value := range params {
		form.Set(key, value)
	}
	body, status, err := postForm(ctx, p.client, p.gateway(cfg), form, nil)
	if err != nil {
		return RefundResult{}, err
	}
	if status < 200 || status >= 300 {
		return RefundResult{}, fmt.Errorf("%w: alipay refund status %d", ErrProvider, status)
	}
	var response struct {
		Refund struct {
			Code       string `json:"code"`
			Msg        string `json:"msg"`
			SubCode    string `json:"sub_code"`
			SubMsg     string `json:"sub_msg"`
			TradeNo    string `json:"trade_no"`
			RefundFee  string `json:"refund_fee"`
			FundChange string `json:"fund_change"`
		} `json:"alipay_trade_refund_response"`
	}
	if err := decodeJSON(body, &response); err != nil {
		return RefundResult{}, err
	}
	if response.Refund.Code != "10000" {
		return RefundResult{}, fmt.Errorf("%w: alipay refund code %s %s", ErrProvider, response.Refund.Code, firstNonEmpty(response.Refund.SubMsg, response.Refund.Msg))
	}
	return RefundResult{ProviderRefundID: firstNonEmpty(response.Refund.TradeNo, refundID)}, nil
}

func (p *alipayProvider) gateway(cfg ProviderConfig) string {
	if configured := strings.TrimSpace(cfg.Settings.GatewayURL); configured != "" {
		return configured
	}
	if cfg.Settings.Sandbox && p.sandboxBase != "" {
		return p.sandboxBase
	}
	return p.base
}

func alipayTimestamp() string {
	return time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05")
}

func alipayCanonical(values map[string]string, includeSignType bool) string {
	keys := make([]string, 0, len(values))
	for key, value := range values {
		if key == "sign" || strings.TrimSpace(value) == "" {
			continue
		}
		if key == "sign_type" && !includeSignType {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+values[key])
	}
	return strings.Join(parts, "&")
}

func alipayCanonicalWithout(values map[string]string, skip ...string) string {
	ignored := make(map[string]struct{}, len(skip))
	for _, key := range skip {
		ignored[key] = struct{}{}
	}
	out := map[string]string{}
	for key, value := range values {
		if _, ok := ignored[key]; ok {
			continue
		}
		out[key] = value
	}
	return alipayCanonical(out, false)
}

// ensurePEM accepts either a PEM block or the bare base64 body a gateway console
// commonly prints.
func ensurePEM(value, kind string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.Contains(value, "-----BEGIN") {
		return value
	}
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return value
	}
	block := pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: raw})
	if block == nil {
		return value
	}
	return string(block)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
