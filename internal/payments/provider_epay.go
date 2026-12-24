package payments

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// epayProvider implements the two 彩虹易支付 protocols documented by ePayGo:
// v1 (MD5 merchant key) and v2 (SHA256WithRSA with merchant private key and
// platform public key). The selected algorithm is stored on the payment
// interface and mirrored to ProviderSettings.EpayAlgorithm for checkout.
type epayProvider struct {
	client *http.Client
}

func newEpayProvider(client *http.Client) Provider {
	return &epayProvider{client: client}
}

func (p *epayProvider) ID() string { return ProviderEpay }

func (p *epayProvider) SupportsCurrency(currency string) bool {
	return strings.EqualFold(currency, "CNY")
}

func (p *epayProvider) Create(_ context.Context, order Order, cfg ProviderConfig) (PaymentPayload, string, error) {
	base, err := epayBaseURL(cfg.Settings.GatewayURL)
	if err != nil {
		return PaymentPayload{}, "", err
	}
	pid := strings.TrimSpace(cfg.Settings.PID)
	if pid == "" {
		return PaymentPayload{}, "", ErrNotConfigured
	}
	form := map[string]string{
		"pid":          pid,
		"out_trade_no": order.OutTradeNo,
		"notify_url":   cfg.NotifyURL,
		"return_url":   cfg.ReturnURL,
		"name":         "Practacu Press " + order.Purpose,
		"money":        FormatMajorAmount(order.Currency, order.AmountMinor),
	}
	if kind := epayChannel(cfg.Settings); kind != "" {
		form["type"] = kind
	}
	if configuredEpayAlgorithm(cfg.Settings) == EpayAlgorithmV2 {
		form["timestamp"] = strconv.FormatInt(time.Now().Unix(), 10)
		sign, err := epaySignV2(form, cfg.Secrets["merchant_private_key"])
		if err != nil {
			return PaymentPayload{}, "", err
		}
		form["sign"] = sign
		form["sign_type"] = "RSA"
		return PaymentPayload{
			Kind:   PayloadForm,
			Action: base + "/api/pay/submit",
			Method: http.MethodPost,
			Fields: form,
		}, "", nil
	}
	key := strings.TrimSpace(cfg.Secrets["key"])
	if key == "" {
		return PaymentPayload{}, "", ErrNotConfigured
	}
	form["sign"] = epaySignature(form, key)
	form["sign_type"] = "MD5"
	return PaymentPayload{
		Kind:   PayloadForm,
		Action: base + "/submit.php",
		Method: http.MethodPost,
		Fields: form,
	}, "", nil
}

func (p *epayProvider) VerifyCallback(_ context.Context, r *http.Request, cfg ProviderConfig) (CallbackResult, error) {
	values, err := formValues(r)
	if err != nil {
		return CallbackResult{}, err
	}
	flat := map[string]string{}
	for name := range values {
		flat[name] = values.Get(name)
	}
	signType := strings.ToUpper(strings.TrimSpace(flat["sign_type"]))
	switch signType {
	case "", "MD5":
		key := strings.TrimSpace(cfg.Secrets["key"])
		if key == "" {
			return CallbackResult{}, ErrNotConfigured
		}
		if !strings.EqualFold(epaySignature(flat, key), strings.TrimSpace(flat["sign"])) {
			return CallbackResult{}, ErrSignature
		}
	case "RSA":
		if err := epayVerifyV2(flat, cfg, time.Now()); err != nil {
			return CallbackResult{}, err
		}
	default:
		return CallbackResult{}, ErrSignature
	}
	if pid := strings.TrimSpace(flat["pid"]); pid == "" || pid != strings.TrimSpace(cfg.Settings.PID) {
		return CallbackResult{}, ErrSignature
	}
	currency := firstNonEmpty(cfg.Currency, "CNY")
	amount, err := ParseMajorAmount(currency, flat["money"])
	if err != nil {
		return CallbackResult{}, err
	}
	state := strings.TrimSpace(flat["trade_status"])
	return CallbackResult{
		OutTradeNo:      strings.TrimSpace(flat["out_trade_no"]),
		ProviderTradeNo: strings.TrimSpace(flat["trade_no"]),
		AmountMinor:     amount,
		Currency:        currency,
		Paid:            state == "TRADE_SUCCESS",
		State:           state,
	}, nil
}

func (p *epayProvider) Query(ctx context.Context, order Order, cfg ProviderConfig) (QueryResult, error) {
	if configuredEpayAlgorithm(cfg.Settings) == EpayAlgorithmV2 {
		return p.queryV2(ctx, order, cfg)
	}
	return p.queryV1(ctx, order, cfg)
}

func (p *epayProvider) queryV1(ctx context.Context, order Order, cfg ProviderConfig) (QueryResult, error) {
	base, err := epayBaseURL(cfg.Settings.GatewayURL)
	if err != nil {
		return QueryResult{}, err
	}
	pid := strings.TrimSpace(cfg.Settings.PID)
	key := strings.TrimSpace(cfg.Secrets["key"])
	if pid == "" || key == "" {
		return QueryResult{}, ErrNotConfigured
	}
	query := url.Values{}
	query.Set("act", "order")
	query.Set("pid", pid)
	query.Set("key", key)
	query.Set("out_trade_no", order.OutTradeNo)
	body, status, err := getJSON(ctx, p.client, base+"/api.php?"+query.Encode(), nil)
	if err != nil {
		return QueryResult{}, err
	}
	if status < 200 || status >= 300 {
		return QueryResult{}, fmt.Errorf("%w: epay status %d", ErrProvider, status)
	}
	values, err := epayJSONStrings(body)
	if err != nil {
		return QueryResult{}, err
	}
	if values["code"] != "1" {
		return QueryResult{}, fmt.Errorf("%w: epay query rejected: %s", ErrProvider, strings.TrimSpace(values["msg"]))
	}
	if returnedPID := strings.TrimSpace(values["pid"]); returnedPID != "" && returnedPID != pid {
		return QueryResult{}, fmt.Errorf("%w: epay query pid mismatch", ErrProvider)
	}
	currency := firstNonEmpty(cfg.Currency, order.Currency, "CNY")
	out := QueryResult{
		OutTradeNo:      firstNonEmpty(values["out_trade_no"], order.OutTradeNo),
		ProviderTradeNo: strings.TrimSpace(values["trade_no"]),
		Currency:        currency,
		Paid:            strings.TrimSpace(values["status"]) == "1",
		State:           strings.TrimSpace(values["status"]),
	}
	if money := strings.TrimSpace(values["money"]); money != "" {
		amount, err := ParseMajorAmount(currency, money)
		if err != nil {
			return QueryResult{}, err
		}
		out.AmountMinor = amount
	}
	return out, nil
}

func (p *epayProvider) queryV2(ctx context.Context, order Order, cfg ProviderConfig) (QueryResult, error) {
	values, err := p.epayV2Call(ctx, cfg, "/api/pay/query", map[string]string{
		"out_trade_no": order.OutTradeNo,
	})
	if err != nil {
		return QueryResult{}, err
	}
	currency := firstNonEmpty(cfg.Currency, order.Currency, "CNY")
	status := strings.TrimSpace(values["status"])
	out := QueryResult{
		OutTradeNo:      firstNonEmpty(values["out_trade_no"], order.OutTradeNo),
		ProviderTradeNo: strings.TrimSpace(values["trade_no"]),
		Currency:        currency,
		Paid:            status == "1",
		State:           status,
	}
	if money := strings.TrimSpace(values["money"]); money != "" {
		amount, err := ParseMajorAmount(currency, money)
		if err != nil {
			return QueryResult{}, err
		}
		out.AmountMinor = amount
	}
	return out, nil
}

func (p *epayProvider) Refund(ctx context.Context, order Order, cfg ProviderConfig, amountMinor int64, refundID, reason string) (RefundResult, error) {
	if configuredEpayAlgorithm(cfg.Settings) == EpayAlgorithmV2 {
		return p.refundV2(ctx, order, cfg, amountMinor, refundID)
	}
	return p.refundV1(ctx, order, cfg, amountMinor, refundID)
}

func (p *epayProvider) refundV1(ctx context.Context, order Order, cfg ProviderConfig, amountMinor int64, refundID string) (RefundResult, error) {
	base, err := epayBaseURL(cfg.Settings.GatewayURL)
	if err != nil {
		return RefundResult{}, err
	}
	pid := strings.TrimSpace(cfg.Settings.PID)
	key := strings.TrimSpace(cfg.Secrets["key"])
	if pid == "" || key == "" {
		return RefundResult{}, ErrNotConfigured
	}
	form := url.Values{}
	form.Set("pid", pid)
	form.Set("key", key)
	form.Set("out_trade_no", order.OutTradeNo)
	if tradeNo := strings.TrimSpace(order.ProviderTradeNo); tradeNo != "" {
		form.Set("trade_no", tradeNo)
	}
	form.Set("money", FormatMajorAmount(order.Currency, amountMinor))
	body, status, err := postForm(ctx, p.client, base+"/api.php?act=refund", form, nil)
	if err != nil {
		return RefundResult{}, err
	}
	if status < 200 || status >= 300 {
		return RefundResult{}, fmt.Errorf("%w: epay refund status %d", ErrProvider, status)
	}
	values, err := epayJSONStrings(body)
	if err != nil {
		return RefundResult{}, err
	}
	if values["code"] != "1" {
		return RefundResult{}, fmt.Errorf("%w: epay refund was rejected: %s", ErrProvider, strings.TrimSpace(values["msg"]))
	}
	return RefundResult{ProviderRefundID: firstNonEmpty(values["refund_no"], refundID)}, nil
}

func (p *epayProvider) refundV2(ctx context.Context, order Order, cfg ProviderConfig, amountMinor int64, refundID string) (RefundResult, error) {
	values, err := p.epayV2Call(ctx, cfg, "/api/pay/refund", map[string]string{
		"out_trade_no":  order.OutTradeNo,
		"out_refund_no": refundID,
		"money":         FormatMajorAmount(order.Currency, amountMinor),
	})
	if err != nil {
		return RefundResult{}, err
	}
	return RefundResult{ProviderRefundID: firstNonEmpty(values["refund_no"], refundID)}, nil
}

// epayV2Call builds a signed SHA256WithRSA POST, checks the transport status
// and verifies the signed JSON response before returning any fields.
func (p *epayProvider) epayV2Call(ctx context.Context, cfg ProviderConfig, path string, params map[string]string) (map[string]string, error) {
	base, err := epayBaseURL(cfg.Settings.GatewayURL)
	if err != nil {
		return nil, err
	}
	pid := strings.TrimSpace(cfg.Settings.PID)
	if pid == "" || strings.TrimSpace(cfg.Secrets["merchant_private_key"]) == "" {
		return nil, ErrNotConfigured
	}
	form := map[string]string{"pid": pid, "timestamp": strconv.FormatInt(time.Now().Unix(), 10)}
	for key, value := range params {
		if strings.TrimSpace(value) != "" {
			form[key] = value
		}
	}
	sign, err := epaySignV2(form, cfg.Secrets["merchant_private_key"])
	if err != nil {
		return nil, err
	}
	form["sign"] = sign
	form["sign_type"] = "RSA"
	post := url.Values{}
	for key, value := range form {
		post.Set(key, value)
	}
	body, status, err := postForm(ctx, p.client, base+path, post, map[string]string{"Accept": "application/json"})
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("%w: epay status %d", ErrProvider, status)
	}
	values, err := epayJSONStrings(body)
	if err != nil {
		return nil, err
	}
	if values["code"] != "0" {
		return nil, fmt.Errorf("%w: epay error %s: %s", ErrProvider, strings.TrimSpace(values["code"]), strings.TrimSpace(values["msg"]))
	}
	if err := epayVerifyV2(values, cfg, time.Now()); err != nil {
		return nil, err
	}
	return values, nil
}

// epayBaseURL removes old endpoint suffixes so a configured submit URL keeps
// working when the algorithm changes between v1 and v2.
func epayBaseURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ErrNotConfigured
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return "", fmt.Errorf("%w: invalid Epay gateway URL", ErrNotConfigured)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	lowerPath := strings.ToLower(parsed.Path)
	for _, suffix := range []string{
		"/api/pay/refundquery", "/api/pay/submit", "/api/pay/create", "/api/pay/query",
		"/api/pay/refund", "/submit.php", "/mapi.php", "/api.php",
	} {
		if strings.HasSuffix(lowerPath, suffix) {
			parsed.Path = parsed.Path[:len(parsed.Path)-len(suffix)]
			break
		}
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return strings.TrimRight(parsed.String(), "/"), nil
}

func epayChannel(settings ProviderSettings) string {
	kind := strings.ToLower(strings.TrimSpace(settings.CardType))
	switch kind {
	case "wxpay", "alipay", "qqpay":
		return kind
	default:
		return ""
	}
}

// epaySignContent builds the sorted non-empty k=v canonical string required by
// both Epay protocols. sign and sign_type never participate.
func epaySignContent(values map[string]string) string {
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
	return builder.String()
}

// epaySignature is the v1 MD5 signature: md5(canonical + merchant key).
func epaySignature(values map[string]string, key string) string {
	return md5Hex(epaySignContent(values) + key)
}

// epaySignV2 implements v2 SHA256WithRSA / PKCS#1 v1.5 using the merchant
// private key, with standard Base64 output.
func epaySignV2(values map[string]string, privateKey string) (string, error) {
	key := strings.TrimSpace(privateKey)
	if key == "" {
		return "", ErrNotConfigured
	}
	parsed, err := rsaPrivateKeyFromPEM(ensurePEM(key, "PRIVATE KEY"))
	if err != nil {
		return "", fmt.Errorf("%w: invalid Epay merchant private key", ErrNotConfigured)
	}
	signature, err := signRSA2(parsed, epaySignContent(values))
	if err != nil {
		return "", fmt.Errorf("%w: Epay RSA signing failed", ErrProvider)
	}
	return signature, nil
}

// epayVerifyV2 verifies a signed v2 response or callback using the platform
// public key and rejects messages outside the documented 5-minute window.
func epayVerifyV2(values map[string]string, cfg ProviderConfig, now time.Time) error {
	signature := strings.TrimSpace(values["sign"])
	if signature == "" {
		return ErrSignature
	}
	if signType := strings.TrimSpace(values["sign_type"]); signType != "" && !strings.EqualFold(signType, "RSA") {
		return ErrSignature
	}
	timestamp := strings.TrimSpace(values["timestamp"])
	if timestamp == "" {
		return ErrSignature
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return ErrSignature
	}
	delta := now.Unix() - seconds
	if delta > 300 || delta < -300 {
		return ErrSignature
	}
	publicKey := strings.TrimSpace(cfg.Secrets["platform_public_key"])
	if publicKey == "" {
		return ErrNotConfigured
	}
	parsed, err := rsaPublicKeyFromPEM(ensurePEM(publicKey, "PUBLIC KEY"))
	if err != nil {
		return fmt.Errorf("%w: invalid Epay platform public key", ErrNotConfigured)
	}
	if err := verifyRSA2(parsed, epaySignContent(values), signature); err != nil {
		return ErrSignature
	}
	return nil
}

// epayJSONStrings converts the top-level scalar JSON response into the exact
// strings used by the signature. Arrays/objects are not signed per the docs.
func epayJSONStrings(body []byte) (map[string]string, error) {
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var raw map[string]any
	if err := decoder.Decode(&raw); err != nil {
		return nil, fmt.Errorf("%w: epay response is not JSON", ErrProvider)
	}
	out := map[string]string{}
	for key, value := range raw {
		switch typed := value.(type) {
		case string:
			out[key] = typed
		case json.Number:
			out[key] = typed.String()
		case bool:
			out[key] = strconv.FormatBool(typed)
		}
	}
	return out, nil
}
