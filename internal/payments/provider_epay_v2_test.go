package payments

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

type epayV2Fixture struct {
	cfg         ProviderConfig
	merchantKey *rsa.PrivateKey
	platformKey *rsa.PrivateKey
}

func newEpayV2Fixture(t *testing.T) *epayV2Fixture {
	t.Helper()
	merchantKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	platformKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privatePEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(merchantKey)})
	merchantPubDER, err := x509.MarshalPKIXPublicKey(&merchantKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	merchantPubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: merchantPubDER})
	platformPubDER, err := x509.MarshalPKIXPublicKey(&platformKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	platformPubPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: platformPubDER})
	cfg := ProviderConfig{
		Settings: ProviderSettings{
			Enabled:       true,
			GatewayURL:    "https://pay.example.com",
			PID:           "1001",
			CardType:      "wxpay",
			EpayAlgorithm: EpayAlgorithmV2,
		},
		Secrets: map[string]string{
			"merchant_private_key": string(privatePEM),
			"merchant_public_key":  string(merchantPubPEM),
			"platform_public_key":  string(platformPubPEM),
		},
		Currency:  "CNY",
		NotifyURL: "https://site.example/api/v1/payments/callbacks/epay/site_1",
		ReturnURL: "https://site.example/pay/return?order=1&provider=epay",
		PayerIP:   "203.0.113.5",
	}
	return &epayV2Fixture{cfg: cfg, merchantKey: merchantKey, platformKey: platformKey}
}

func epayTestSignedJSON(t *testing.T, key *rsa.PrivateKey, fields map[string]any) []byte {
	t.Helper()
	values := map[string]string{}
	for name, value := range fields {
		switch typed := value.(type) {
		case string:
			values[name] = typed
		case int:
			values[name] = strconv.Itoa(typed)
		case int64:
			values[name] = strconv.FormatInt(typed, 10)
		case json.Number:
			values[name] = typed.String()
		}
	}
	signature, err := signRSA2(key, epaySignContent(values))
	if err != nil {
		t.Fatal(err)
	}
	fields["sign"] = signature
	fields["sign_type"] = "RSA"
	body, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func epayTestSignedValues(t *testing.T, key *rsa.PrivateKey, values map[string]string) map[string]string {
	t.Helper()
	signed := map[string]string{}
	for name, value := range values {
		signed[name] = value
	}
	signature, err := signRSA2(key, epaySignContent(signed))
	if err != nil {
		t.Fatal(err)
	}
	signed["sign"] = signature
	signed["sign_type"] = "RSA"
	return signed
}

func epayTestVerifyClientRequest(form url.Values, publicKey *rsa.PublicKey) error {
	values := map[string]string{}
	for name := range form {
		values[name] = form.Get(name)
	}
	if values["sign_type"] != "RSA" {
		return errors.New("sign_type is not RSA")
	}
	timestamp, err := strconv.ParseInt(values["timestamp"], 10, 64)
	if err != nil || timestamp <= 0 {
		return errors.New("missing timestamp")
	}
	return verifyRSA2(publicKey, epaySignContent(values), values["sign"])
}

func TestEpayV2CreateSignsFormWithSHA256RSA(t *testing.T) {
	fixture := newEpayV2Fixture(t)
	cfg := fixture.cfg
	// A URL saved by the old v1 UI may still end with /submit.php.
	cfg.Settings.GatewayURL = "https://pay.example.com/submit.php"
	order := Order{OutTradeNo: "out_trade_no_123", AmountMinor: 1234, Currency: "CNY", Purpose: PurposeRecharge}
	payload, _, err := newEpayProvider(http.DefaultClient).Create(context.Background(), order, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if payload.Kind != PayloadForm || payload.Action != "https://pay.example.com/api/pay/submit" || payload.Method != http.MethodPost {
		t.Fatalf("payload = %#v", payload)
	}
	fields := payload.Fields
	if fields["pid"] != "1001" || fields["type"] != "wxpay" || fields["out_trade_no"] != order.OutTradeNo ||
		fields["money"] != "12.34" || fields["sign_type"] != "RSA" || fields["sign"] == "" {
		t.Fatalf("fields = %#v", fields)
	}
	timestamp, err := strconv.ParseInt(fields["timestamp"], 10, 64)
	if err != nil || timestamp <= 0 || time.Since(time.Unix(timestamp, 0)) > time.Minute {
		t.Fatalf("timestamp = %q", fields["timestamp"])
	}
	if err := verifyRSA2(&fixture.merchantKey.PublicKey, epaySignContent(fields), fields["sign"]); err != nil {
		t.Fatalf("v2 request signature invalid: %v", err)
	}
}

func TestEpayV2QueryAndRefundVerifySignedResponses(t *testing.T) {
	fixture := newEpayV2Fixture(t)
	var queryForm, refundForm url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if err := epayTestVerifyClientRequest(r.Form, &fixture.merchantKey.PublicKey); err != nil {
			t.Errorf("invalid client request on %s: %v", r.URL.Path, err)
			http.Error(w, "bad signature", http.StatusForbidden)
			return
		}
		now := strconv.FormatInt(time.Now().Unix(), 10)
		switch r.URL.Path {
		case "/api/pay/query":
			queryForm = r.Form
			body := epayTestSignedJSON(t, fixture.platformKey, map[string]any{
				"code": 0, "trade_no": "epay_trade_1", "out_trade_no": "order_query",
				"api_trade_no": "third_1", "type": "wxpay", "status": 1, "pid": 1001,
				"name": "Practacu Press recharge", "money": "12.34", "timestamp": now,
			})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
		case "/api/pay/refund":
			refundForm = r.Form
			body := epayTestSignedJSON(t, fixture.platformKey, map[string]any{
				"code": 0, "msg": "退款成功", "refund_no": "epay_refund_1", "out_refund_no": "refund_1",
				"trade_no": "epay_trade_1", "money": "5.00", "timestamp": now,
			})
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(body)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	cfg := fixture.cfg
	cfg.Settings.GatewayURL = server.URL
	provider := newEpayProvider(server.Client())
	order := Order{OutTradeNo: "order_query", AmountMinor: 1234, Currency: "CNY", Purpose: PurposeRecharge}
	result, err := provider.Query(context.Background(), order, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Paid || result.AmountMinor != 1234 || result.ProviderTradeNo != "epay_trade_1" || result.State != "1" {
		t.Fatalf("query result = %#v", result)
	}
	refund, err := provider.Refund(context.Background(), order, cfg, 500, "refund_1", "requested")
	if err != nil {
		t.Fatal(err)
	}
	if refund.ProviderRefundID != "epay_refund_1" || queryForm.Get("pid") != "1001" ||
		refundForm.Get("out_refund_no") != "refund_1" || refundForm.Get("money") != "5.00" ||
		refundForm.Get("out_trade_no") != order.OutTradeNo {
		t.Fatalf("refund = %#v queryForm=%v refundForm=%v", refund, queryForm, refundForm)
	}
}

func TestEpayV2CallbackVerifiesSignatureAndTimestamp(t *testing.T) {
	fixture := newEpayV2Fixture(t)
	provider := newEpayProvider(http.DefaultClient)
	values := map[string]string{
		"pid": "1001", "trade_no": "epay_trade_1", "out_trade_no": "out_trade_no_123",
		"api_trade_no": "third_1", "type": "wxpay", "trade_status": "TRADE_SUCCESS",
		"name": "Practacu Press recharge", "money": "12.34", "param": "",
		"timestamp": strconv.FormatInt(time.Now().Unix(), 10),
	}
	callback := func(values map[string]string) *http.Request {
		query := url.Values{}
		for name, value := range values {
			query.Set(name, value)
		}
		return httptest.NewRequest(http.MethodGet, "https://site.example/api/v1/payments/callbacks/epay/site?"+query.Encode(), nil)
	}
	result, err := provider.VerifyCallback(context.Background(), callback(epayTestSignedValues(t, fixture.platformKey, values)), fixture.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Paid || result.AmountMinor != 1234 || result.ProviderTradeNo != "epay_trade_1" || result.OutTradeNo != "out_trade_no_123" {
		t.Fatalf("callback result = %#v", result)
	}
	tampered := epayTestSignedValues(t, fixture.platformKey, values)
	tampered["money"] = "0.01"
	if _, err := provider.VerifyCallback(context.Background(), callback(tampered), fixture.cfg); !errors.Is(err, ErrSignature) {
		t.Fatalf("tampered callback error = %v", err)
	}
	stale := map[string]string{}
	for name, value := range values {
		stale[name] = value
	}
	stale["timestamp"] = strconv.FormatInt(time.Now().Add(-6*time.Minute).Unix(), 10)
	if _, err := provider.VerifyCallback(context.Background(), callback(epayTestSignedValues(t, fixture.platformKey, stale)), fixture.cfg); !errors.Is(err, ErrSignature) {
		t.Fatalf("stale callback error = %v", err)
	}
}

func TestEpayV2ConfiguredBranchesByAlgorithm(t *testing.T) {
	settings := DefaultSettings()
	settings.Providers[ProviderEpay] = ProviderSettings{
		Enabled: true, GatewayURL: "https://pay.example.com", PID: "1001", EpayAlgorithm: EpayAlgorithmV2,
	}
	v2Secrets := map[string]string{
		"epay.merchant_private_key": "private",
		"epay.merchant_public_key":  "merchant-public",
		"epay.platform_public_key":  "platform-public",
	}
	if !providerConfigured(settings, v2Secrets, ProviderEpay) {
		t.Fatal("v2 should be configured with merchant private key and platform public key")
	}
	delete(v2Secrets, "epay.platform_public_key")
	if providerConfigured(settings, v2Secrets, ProviderEpay) {
		t.Fatal("v2 must require the platform public key")
	}
	settings.Providers[ProviderEpay] = ProviderSettings{
		Enabled: true, GatewayURL: "https://pay.example.com", PID: "1001", EpayAlgorithm: EpayAlgorithmV1,
	}
	if !providerConfigured(settings, map[string]string{"epay.key": "merchant-key"}, ProviderEpay) {
		t.Fatal("v1 should be configured with the merchant MD5 key")
	}
	if providerConfigured(settings, map[string]string{"epay.merchant_private_key": "private"}, ProviderEpay) {
		t.Fatal("v1 must require its merchant key")
	}
}

func TestEpayV2RejectsTamperedResponseAndOldTimestamp(t *testing.T) {
	fixture := newEpayV2Fixture(t)
	values := map[string]string{
		"pid": "1001", "trade_no": "epay_trade_1", "out_trade_no": "order_query",
		"status": "1", "money": "12.34", "timestamp": strconv.FormatInt(time.Now().Unix(), 10),
	}
	signature, err := signRSA2(fixture.platformKey, epaySignContent(values))
	if err != nil {
		t.Fatal(err)
	}
	values["sign"] = signature
	if err := epayVerifyV2(values, fixture.cfg, time.Now()); err != nil {
		t.Fatalf("valid signed values rejected: %v", err)
	}
	tampered := map[string]string{"sign": signature}
	for name, value := range values {
		tampered[name] = value
	}
	tampered["money"] = "0.01"
	if err := epayVerifyV2(tampered, fixture.cfg, time.Now()); !errors.Is(err, ErrSignature) {
		t.Fatalf("tampered values error = %v", err)
	}
	old := map[string]string{"pid": "1001", "status": "1", "timestamp": strconv.FormatInt(time.Now().Add(-6*time.Minute).Unix(), 10)}
	oldSignature, err := signRSA2(fixture.platformKey, epaySignContent(old))
	if err != nil {
		t.Fatal(err)
	}
	old["sign"] = oldSignature
	if err := epayVerifyV2(old, fixture.cfg, time.Now()); !errors.Is(err, ErrSignature) {
		t.Fatalf("stale values error = %v", err)
	}
	if !strings.Contains(epaySignContent(map[string]string{"b": "2", "a": "1", "sign": "x", "empty": " "}), "a=1&b=2") {
		t.Fatal("canonical signing content is not sorted/pared correctly")
	}
}

func TestEpayV1QueryAndRefundUseDocumentedParameters(t *testing.T) {
	var query url.Values
	var refund url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api.php" {
			http.NotFound(w, r)
			return
		}
		if err := r.ParseForm(); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		act := r.Form.Get("act")
		w.Header().Set("Content-Type", "application/json")
		switch act {
		case "order":
			query = r.Form
			if r.Form.Get("key") != "merchant-key" || r.Form.Get("pid") != "1001" || r.Form.Get("out_trade_no") != "order-v1" {
				http.Error(w, "bad query", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"code":1,"trade_no":"v1-trade","out_trade_no":"order-v1","status":1,"money":"12.34","pid":1001}`))
		case "refund":
			refund = r.Form
			if r.Form.Get("key") != "merchant-key" || r.Form.Get("pid") != "1001" || r.Form.Get("out_trade_no") != "order-v1" ||
				r.Form.Get("money") != "5.00" {
				http.Error(w, "bad refund", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"code":1,"msg":"退款成功","refund_no":"v1-refund"}`))
		default:
			http.Error(w, "unknown action", http.StatusBadRequest)
		}
	}))
	defer server.Close()
	cfg := ProviderConfig{
		Settings: ProviderSettings{GatewayURL: server.URL + "/submit.php", PID: "1001", CardType: "alipay", EpayAlgorithm: EpayAlgorithmV1},
		Secrets:  map[string]string{"key": "merchant-key"},
		Currency: "CNY",
	}
	provider := newEpayProvider(server.Client())
	order := Order{OutTradeNo: "order-v1", AmountMinor: 1234, Currency: "CNY", Purpose: PurposeRecharge}
	result, err := provider.Query(context.Background(), order, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Paid || result.ProviderTradeNo != "v1-trade" || result.AmountMinor != 1234 || result.State != "1" {
		t.Fatalf("v1 query result = %#v", result)
	}
	refundResult, err := provider.Refund(context.Background(), order, cfg, 500, "refund-v1", "")
	if err != nil {
		t.Fatal(err)
	}
	if refundResult.ProviderRefundID != "v1-refund" || query.Get("act") != "order" || refund.Get("act") != "refund" {
		t.Fatalf("v1 refund = %#v query=%v refund=%v", refundResult, query, refund)
	}
}

func TestEpayAlgorithmSettingsValidation(t *testing.T) {
	settings := DefaultSettings()
	settings.Providers[ProviderEpay] = ProviderSettings{Enabled: true, GatewayURL: "https://pay.example.com", PID: "1001", EpayAlgorithm: " V2 "}
	settings.PaymentInterfaces = []PaymentInterface{{ID: "epay-1", Provider: ProviderEpay, Option: "alipay", Algorithm: " V2 "}}
	normalized := NormalizeSettings(settings)
	if normalized.Providers[ProviderEpay].EpayAlgorithm != EpayAlgorithmV2 || normalized.PaymentInterfaces[0].Algorithm != EpayAlgorithmV2 {
		t.Fatalf("normalized epay algorithm = %q / %q", normalized.Providers[ProviderEpay].EpayAlgorithm, normalized.PaymentInterfaces[0].Algorithm)
	}
	if err := ValidateSettings(normalized); err != nil {
		t.Fatalf("valid v2 algorithm rejected: %v", err)
	}
	invalidProvider := normalized
	invalidProvider.Providers = map[string]ProviderSettings{ProviderEpay: normalized.Providers[ProviderEpay]}
	invalidProvider.Providers[ProviderEpay] = ProviderSettings{Enabled: true, EpayAlgorithm: "v3"}
	if err := ValidateSettings(invalidProvider); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid provider algorithm error = %v", err)
	}
	invalidRecord := normalized
	invalidRecord.PaymentInterfaces = []PaymentInterface{{ID: "epay-1", Provider: ProviderEpay, Option: "alipay", Algorithm: "v3"}}
	if err := ValidateSettings(invalidRecord); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid interface algorithm error = %v", err)
	}
}
