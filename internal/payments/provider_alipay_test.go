package payments

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// alipayTestKeys returns a merchant key pair plus an "Alipay" key pair. The
// gateway side of every test signs with the second pair, so the adapter has to
// verify with it exactly like it does against the real open platform.
func alipayTestKeys(t *testing.T) (merchant *rsa.PrivateKey, merchantPEM, alipayPEM string, alipay *rsa.PrivateKey) {
	t.Helper()
	merchant, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	alipay, err = rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	merchantPEM = string(pem.EncodeToMemory(&pem.Block{
		Type:  "PRIVATE KEY",
		Bytes: mustPKCS8(t, merchant),
	}))
	public, err := x509.MarshalPKIXPublicKey(&alipay.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	alipayPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public}))
	return merchant, merchantPEM, alipayPEM, alipay
}

func mustPKCS8(t *testing.T, key *rsa.PrivateKey) []byte {
	t.Helper()
	encoded, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}

// alipaySignedBody builds the gateway answer: the response node plus Alipay's
// signature over that exact node text.
func alipaySignedBody(t *testing.T, node string, alipay *rsa.PrivateKey, nodeName string) []byte {
	t.Helper()
	signature, err := signRSA2(alipay, node)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{
		nodeName:    json.RawMessage(node),
		"sign":      signature,
		"sign_type": "RSA2",
	})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func alipayTestOrder() Order {
	return Order{
		OutTradeNo:  "2024010100001",
		AmountMinor: 1234,
		Currency:    "CNY",
		Purpose:     PurposeRecharge,
		ExpiresAt:   time.Now().Add(30 * time.Minute),
	}
}

func TestAlipayPageAndWAPCreateSignedForms(t *testing.T) {
	merchant, merchantPEM, alipayPEM, _ := alipayTestKeys(t)
	provider := newAlipayProvider(http.DefaultClient)
	cfg := ProviderConfig{
		Settings:  ProviderSettings{AppID: "2021000000000000"},
		Secrets:   map[string]string{"private_key": merchantPEM, "public_key": alipayPEM},
		Currency:  "CNY",
		NotifyURL: "https://site.example.com/api/v1/payments/callbacks/alipay/site",
		ReturnURL: "https://site.example.com/pay/return?order=1",
	}
	// seller_id is optional only on alipay.trade.create / precreate. The page
	// jump products must not receive undocumented biz_content fields.
	cfg.Settings.AlipaySellerID = "2088102146225135"

	for _, tc := range []struct {
		scene   string
		method  string
		product string
	}{
		{AlipayScenePage, alipayMethodPagePay, alipayProductPage},
		{AlipaySceneWAP, alipayMethodWAPPay, alipayProductWAP},
	} {
		cfg.Scene = tc.scene
		payload, providerOrderID, err := provider.Create(context.Background(), alipayTestOrder(), cfg)
		if err != nil {
			t.Fatalf("%s create: %v", tc.scene, err)
		}
		if payload.Kind != PayloadForm || payload.Method != http.MethodPost {
			t.Fatalf("%s payload = %#v", tc.scene, payload)
		}
		if providerOrderID != "" {
			t.Fatalf("%s provider order id = %q, want empty", tc.scene, providerOrderID)
		}
		if payload.Fields["method"] != tc.method {
			t.Fatalf("%s method = %q, want %q", tc.scene, payload.Fields["method"], tc.method)
		}
		if payload.Fields["notify_url"] != cfg.NotifyURL || payload.Fields["return_url"] != cfg.ReturnURL {
			t.Fatalf("%s urls = %#v", tc.scene, payload.Fields)
		}
		var biz map[string]any
		if err := json.Unmarshal([]byte(payload.Fields["biz_content"]), &biz); err != nil {
			t.Fatalf("%s biz_content: %v", tc.scene, err)
		}
		if biz["product_code"] != tc.product || biz["total_amount"] != "12.34" || biz["out_trade_no"] != "2024010100001" {
			t.Fatalf("%s biz = %#v", tc.scene, biz)
		}
		if _, exists := biz["seller_id"]; exists {
			t.Fatalf("%s must not send seller_id: %#v", tc.scene, biz)
		}
		if _, ok := biz["time_expire"]; !ok {
			t.Fatalf("%s biz must carry time_expire: %#v", tc.scene, biz)
		}
		// The merchant signature has to verify over the canonical request, which
		// includes sign_type exactly like the official SDK.
		signed := map[string]string{}
		for key, value := range payload.Fields {
			if key != "sign" {
				signed[key] = value
			}
		}
		if err := verifyRSA2(&merchant.PublicKey, alipayCanonical(signed, true), payload.Fields["sign"]); err != nil {
			t.Fatalf("%s request signature: %v", tc.scene, err)
		}
	}

	// 手机网站支付 additionally returns the buyer to quit_url when they abort.
	cfg.Scene = AlipaySceneWAP
	payload, _, err := provider.Create(context.Background(), alipayTestOrder(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	var wapBiz map[string]any
	if err := json.Unmarshal([]byte(payload.Fields["biz_content"]), &wapBiz); err != nil {
		t.Fatal(err)
	}
	if wapBiz["quit_url"] != cfg.ReturnURL {
		t.Fatalf("wap quit_url = %v", wapBiz["quit_url"])
	}
}

func TestAlipayFaceToFacePromptsForCodeThenCallsTradePay(t *testing.T) {
	_, merchantPEM, alipayPEM, alipayKey := alipayTestKeys(t)
	code := "10000"
	calls := 0
	var lastBiz map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if r.PostForm.Get("method") != alipayMethodPay {
			t.Errorf("method = %q", r.PostForm.Get("method"))
		}
		var biz map[string]any
		if err := json.Unmarshal([]byte(r.PostForm.Get("biz_content")), &biz); err != nil {
			t.Errorf("biz_content: %v", err)
		}
		lastBiz = biz
		w.Header().Set("Content-Type", "application/json")
		node := fmt.Sprintf(`{"code":%q,"msg":"Success","out_trade_no":"2024010100001","trade_no":"2024010122001400001234567890"}`, code)
		_, _ = w.Write(alipaySignedBody(t, node, alipayKey, "alipay_trade_pay_response"))
	}))
	defer server.Close()

	provider := newAlipayProvider(server.Client())
	cfg := ProviderConfig{
		Settings: ProviderSettings{
			AppID:            "2021000000000000",
			GatewayURL:       server.URL,
			AlipaySellerID:   "2088102146225135",
			AlipayStoreID:    "NJ_001",
			AlipayTerminalID: "NJ_T_001",
		},
		Secrets:   map[string]string{"private_key": merchantPEM, "public_key": alipayPEM},
		Currency:  "CNY",
		NotifyURL: "https://site.example.com/api/v1/payments/callbacks/alipay/site",
		Scene:     AlipaySceneFace,
	}
	payload, providerOrderID, err := provider.Create(context.Background(), alipayTestOrder(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if payload.Kind != PayloadAlipayFace || providerOrderID != "" || calls != 0 {
		t.Fatalf("face create payload = %#v, order id = %q, gateway calls = %d", payload, providerOrderID, calls)
	}

	tradeNo, err := provider.(*alipayProvider).PayFace(context.Background(), alipayTestOrder(), cfg, "281234567890123456")
	if err != nil {
		t.Fatal(err)
	}
	if tradeNo != "2024010122001400001234567890" || calls != 1 {
		t.Fatalf("trade no = %q, gateway calls = %d", tradeNo, calls)
	}
	if lastBiz["product_code"] != alipayProductFace || lastBiz["auth_code"] != "281234567890123456" ||
		lastBiz["scene"] != "bar_code" || lastBiz["store_id"] != "NJ_001" ||
		lastBiz["terminal_id"] != "NJ_T_001" || lastBiz["seller_id"] != "2088102146225135" {
		t.Fatalf("face trade.pay biz = %#v", lastBiz)
	}
	if _, exists := lastBiz["time_expire"]; exists {
		t.Fatalf("alipay.trade.pay must not receive time_expire: %#v", lastBiz)
	}

	// 10003 means the buyer is being asked to enter a password. It is not an
	// error: the service must keep the order pending and poll trade.query.
	code = "10003"
	if _, err := provider.(*alipayProvider).PayFace(context.Background(), alipayTestOrder(), cfg, "281234567890123456"); err != nil {
		t.Fatalf("10003 err = %v", err)
	}
	code = "40004"
	if _, err := provider.(*alipayProvider).PayFace(context.Background(), alipayTestOrder(), cfg, "281234567890123456"); !errors.Is(err, ErrProvider) {
		t.Fatalf("40004 err = %v, want ErrProvider", err)
	}
	before := calls
	if _, err := provider.(*alipayProvider).PayFace(context.Background(), alipayTestOrder(), cfg, "  "); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty payment code err = %v", err)
	}
	if calls != before {
		t.Fatalf("empty payment code sent %d gateway request(s)", calls-before)
	}
}

func TestAlipayJSAPICreatesTradeForAuthorizedBuyer(t *testing.T) {
	_, merchantPEM, alipayPEM, alipayKey := alipayTestKeys(t)
	node := `{"code":"10000","msg":"Success","out_trade_no":"2024010100001","trade_no":"2024010122001400001234567890"}`
	var lastBiz map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		var biz map[string]any
		if err := json.Unmarshal([]byte(r.PostForm.Get("biz_content")), &biz); err != nil {
			t.Errorf("biz_content: %v", err)
		}
		lastBiz = biz
		if biz["product_code"] != alipayProductJSAPI || biz["buyer_id"] != "2088102146225135" {
			t.Errorf("biz = %#v", biz)
		}
		_, _ = w.Write(alipaySignedBody(t, node, alipayKey, "alipay_trade_create_response"))
	}))
	defer server.Close()

	provider := newAlipayProvider(server.Client())
	payload, providerOrderID, err := provider.Create(context.Background(), alipayTestOrder(), ProviderConfig{
		Settings: ProviderSettings{AppID: "2021000000000000", GatewayURL: server.URL, AlipayOpAppID: "2021000123456789"},
		Secrets:  map[string]string{"private_key": merchantPEM, "public_key": alipayPEM},
		Currency: "CNY",
		Scene:    AlipaySceneJSAPI,

		PayerOpenID: "2088102146225135",
	})
	if err != nil {
		t.Fatal(err)
	}
	if payload.Kind != PayloadAlipayJSAPI || payload.Value != "2024010122001400001234567890" {
		t.Fatalf("payload = %#v", payload)
	}
	if providerOrderID != "2024010122001400001234567890" {
		t.Fatalf("provider order id = %q", providerOrderID)
	}
	if lastBiz["op_app_id"] != "2021000123456789" {
		t.Fatalf("configured mini program AppID was not sent: %#v", lastBiz)
	}

	// Without an authorized buyer the gateway call must not even be attempted.
	_, _, err = provider.Create(context.Background(), alipayTestOrder(), ProviderConfig{
		Settings: ProviderSettings{AppID: "2021000000000000", GatewayURL: server.URL},
		Secrets:  map[string]string{"private_key": merchantPEM, "public_key": alipayPEM},
		Currency: "CNY",
		Scene:    AlipaySceneJSAPI,
	})
	if !errors.Is(err, ErrAlipayUserIDRequired) {
		t.Fatalf("err = %v, want ErrAlipayUserIDRequired", err)
	}

	// alipay.trade.create documents op_app_id as required. When the payment
	// application itself is the mini program, its app_id is the same value.
	cfg := ProviderConfig{
		Settings:    ProviderSettings{AppID: "2021000000000000", GatewayURL: server.URL},
		Secrets:     map[string]string{"private_key": merchantPEM, "public_key": alipayPEM},
		Currency:    "CNY",
		Scene:       AlipaySceneJSAPI,
		PayerOpenID: "2088102146225135",
	}
	if _, _, err := provider.Create(context.Background(), alipayTestOrder(), cfg); err != nil {
		t.Fatalf("create with implicit mini program AppID: %v", err)
	}
	if lastBiz["op_app_id"] != "2021000000000000" {
		t.Fatalf("op_app_id fallback = %v, want the payment application app_id", lastBiz["op_app_id"])
	}
}

func TestAlipayRejectsUnsignedGatewayResponse(t *testing.T) {
	_, merchantPEM, alipayPEM, _ := alipayTestKeys(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"alipay_trade_pay_response":{"code":"10000","trade_no":"x"},"sign":"ZmFrZQ==","sign_type":"RSA2"}`))
	}))
	defer server.Close()

	provider := newAlipayProvider(server.Client())
	_, err := provider.(*alipayProvider).PayFace(context.Background(), alipayTestOrder(), ProviderConfig{
		Settings: ProviderSettings{AppID: "2021000000000000", GatewayURL: server.URL},
		Secrets:  map[string]string{"private_key": merchantPEM, "public_key": alipayPEM},
		Currency: "CNY",
		Scene:    AlipaySceneFace,
	}, "281234567890123456")
	if !errors.Is(err, ErrSignature) {
		t.Fatalf("err = %v, want ErrSignature", err)
	}
}

func TestAlipayCallbackVerifiesAndSettles(t *testing.T) {
	_, _, alipayPEM, alipayKey := alipayTestKeys(t)
	provider := newAlipayProvider(http.DefaultClient)
	cfg := ProviderConfig{
		Settings: ProviderSettings{AppID: "2021000000000000"},
		Secrets:  map[string]string{"public_key": alipayPEM},
		Currency: "CNY",
	}
	values := url.Values{}
	values.Set("app_id", "2021000000000000")
	values.Set("out_trade_no", "2024010100001")
	values.Set("trade_no", "2024010122001400001234567890")
	values.Set("notify_id", "notify-1")
	values.Set("total_amount", "12.34")
	values.Set("trade_status", "TRADE_SUCCESS")
	values.Set("sign_type", "RSA2")

	flat := map[string]string{}
	for name := range values {
		flat[name] = values.Get(name)
	}
	signature, err := signRSA2(alipayKey, alipayCanonicalWithout(flat, "sign", "sign_type"))
	if err != nil {
		t.Fatal(err)
	}
	values.Set("sign", signature)

	request := httptest.NewRequest(http.MethodPost, "/api/v1/payments/callbacks/alipay/site", strings.NewReader(values.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	result, err := provider.VerifyCallback(context.Background(), request, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Paid || result.AmountMinor != 1234 || result.OutTradeNo != "2024010100001" ||
		result.ProviderTradeNo != "2024010122001400001234567890" || result.ProviderEventID != "notify-1" {
		t.Fatalf("result = %#v", result)
	}

	// A tampered amount must not settle.
	tampered := url.Values{}
	for name := range values {
		tampered.Set(name, values.Get(name))
	}
	tampered.Set("total_amount", "1.00")
	tamperedRequest := httptest.NewRequest(http.MethodPost, "/api/v1/payments/callbacks/alipay/site", strings.NewReader(tampered.Encode()))
	tamperedRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if _, err := provider.VerifyCallback(context.Background(), tamperedRequest, cfg); !errors.Is(err, ErrSignature) {
		t.Fatalf("tampered err = %v, want ErrSignature", err)
	}
}

func TestAlipayQueryReportsPaidAndMissingTrade(t *testing.T) {
	_, merchantPEM, alipayPEM, alipayKey := alipayTestKeys(t)
	paid := `{"code":"10000","msg":"Success","out_trade_no":"2024010100001","trade_no":"2024010122001400001234567890","trade_status":"TRADE_SUCCESS","total_amount":"12.34"}`
	missing := `{"code":"40004","msg":"Business Failed","sub_code":"ACQ.TRADE_NOT_EXIST","sub_msg":"交易不存在"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if r.PostForm.Get("method") != alipayMethodQuery {
			t.Errorf("method = %q", r.PostForm.Get("method"))
		}
		node, name := paid, "alipay_trade_query_response"
		if r.PostForm.Get("biz_content") == "" {
			t.Errorf("biz_content is empty")
		}
		_, _ = w.Write(alipaySignedBody(t, node, alipayKey, name))
	}))
	defer server.Close()

	provider := newAlipayProvider(server.Client())
	cfg := ProviderConfig{
		Settings: ProviderSettings{AppID: "2021000000000000", GatewayURL: server.URL},
		Secrets:  map[string]string{"private_key": merchantPEM, "public_key": alipayPEM},
		Currency: "CNY",
	}
	result, err := provider.Query(context.Background(), alipayTestOrder(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Paid || result.AmountMinor != 1234 || result.ProviderTradeNo == "" {
		t.Fatalf("result = %#v", result)
	}

	missingServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(alipaySignedBody(t, missing, alipayKey, "alipay_trade_query_response"))
	}))
	defer missingServer.Close()
	cfg.Settings.GatewayURL = missingServer.URL
	pending, err := provider.Query(context.Background(), alipayTestOrder(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if pending.Paid || pending.AmountMinor != 1234 {
		t.Fatalf("pending = %#v", pending)
	}
}

func TestAlipaySubjectStaysGatewaySafe(t *testing.T) {
	order := alipayTestOrder()
	order.Purpose = "a/b=c&d"
	subject := alipaySubject(order)
	if strings.ContainsAny(subject, "/=&") {
		t.Fatalf("subject = %q", subject)
	}
	if !strings.HasPrefix(subject, alipaySubjectTitle) {
		t.Fatalf("subject = %q", subject)
	}
	long := alipayTestOrder()
	long.Purpose = strings.Repeat("x", 400)
	if runes := []rune(alipaySubject(long)); len(runes) > alipaySubjectLimit {
		t.Fatalf("subject length = %d", len(runes))
	}
}

func TestAlipayUsesRSA2Only(t *testing.T) {
	merchant, merchantPEM, alipayPEM, alipayKey := alipayTestKeys(t)
	provider := newAlipayProvider(http.DefaultClient)
	cfg := ProviderConfig{
		Settings: ProviderSettings{AppID: "2021000000000000"},
		Secrets:  map[string]string{"private_key": merchantPEM, "public_key": alipayPEM},
		Currency: "CNY",
		Scene:    AlipayScenePage,
	}
	payload, _, err := provider.Create(context.Background(), alipayTestOrder(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if payload.Fields["sign_type"] != alipaySignTypeRSA2 {
		t.Fatalf("sign_type = %q, want RSA2", payload.Fields["sign_type"])
	}
	// RSA2 is SHA256WithRSA over the canonical request.
	signed := map[string]string{}
	for key, value := range payload.Fields {
		if key != "sign" {
			signed[key] = value
		}
	}
	digest := sha256.Sum256([]byte(alipayCanonical(signed, true)))
	decoded, err := base64.StdEncoding.DecodeString(payload.Fields["sign"])
	if err != nil {
		t.Fatal(err)
	}
	if err := rsa.VerifyPKCS1v15(&merchant.PublicKey, crypto.SHA256, digest[:], decoded); err != nil {
		t.Fatalf("RSA2 request signature: %v", err)
	}

	// A legacy SHA1WithRSA notification (sign_type=RSA) is no longer accepted.
	values := url.Values{}
	values.Set("app_id", "2021000000000000")
	values.Set("out_trade_no", "2024010100001")
	values.Set("trade_no", "2024010122001400001234567890")
	values.Set("total_amount", "12.34")
	values.Set("trade_status", "TRADE_SUCCESS")
	flat := map[string]string{}
	for name := range values {
		flat[name] = values.Get(name)
	}
	legacyDigest := sha1.Sum([]byte(alipayCanonicalWithout(flat, "sign", "sign_type")))
	legacySignature, err := rsa.SignPKCS1v15(rand.Reader, alipayKey, crypto.SHA1, legacyDigest[:])
	if err != nil {
		t.Fatal(err)
	}
	values.Set("sign_type", "RSA")
	values.Set("sign", base64.StdEncoding.EncodeToString(legacySignature))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/payments/callbacks/alipay/site", strings.NewReader(values.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if _, err := provider.VerifyCallback(context.Background(), request, ProviderConfig{
		Settings: ProviderSettings{AppID: "2021000000000000"},
		Secrets:  map[string]string{"public_key": alipayPEM},
		Currency: "CNY",
	}); !errors.Is(err, ErrSignature) {
		t.Fatalf("legacy RSA notification error = %v, want ErrSignature", err)
	}
}

func TestAlipayRefundConfirmsFundChangeAndQueriesWhenNeeded(t *testing.T) {
	_, merchantPEM, alipayPEM, alipayKey := alipayTestKeys(t)
	fundChange := "Y"
	refundStatus := "REFUND_SUCCESS"
	refundCalls := 0
	queryCalls := 0
	var lastRefundBiz map[string]any
	var lastQueryBiz map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
			return
		}
		method := r.PostForm.Get("method")
		var biz map[string]any
		if err := json.Unmarshal([]byte(r.PostForm.Get("biz_content")), &biz); err != nil {
			t.Errorf("biz_content: %v", err)
			return
		}
		switch method {
		case alipayMethodRefund:
			refundCalls++
			lastRefundBiz = biz
			node := fmt.Sprintf(`{"code":"10000","msg":"Success","trade_no":"2024010122001400001234567890","out_trade_no":"2024010100001","refund_fee":"12.34","fund_change":%q}`, fundChange)
			_, _ = w.Write(alipaySignedBody(t, node, alipayKey, "alipay_trade_refund_response"))
		case alipayMethodRefundQuery:
			queryCalls++
			lastQueryBiz = biz
			node := fmt.Sprintf(`{"code":"10000","msg":"Success","trade_no":"2024010122001400001234567890","out_trade_no":"2024010100001","out_request_no":"refund-1","refund_amount":"12.34","refund_status":%q}`, refundStatus)
			_, _ = w.Write(alipaySignedBody(t, node, alipayKey, "alipay_trade_fastpay_refund_query_response"))
		default:
			t.Errorf("unexpected Alipay method %q", method)
		}
	}))
	defer server.Close()
	provider := newAlipayProvider(server.Client())
	cfg := ProviderConfig{
		Settings: ProviderSettings{AppID: "2021000000000000", GatewayURL: server.URL},
		Secrets:  map[string]string{"private_key": merchantPEM, "public_key": alipayPEM},
		Currency: "CNY",
	}
	result, err := provider.Refund(context.Background(), alipayTestOrder(), cfg, 1234, "refund-1", "requested by buyer")
	if err != nil {
		t.Fatal(err)
	}
	if result.ProviderRefundID == "" || refundCalls != 1 || queryCalls != 0 {
		t.Fatalf("fund_change=Y result=%#v refundCalls=%d queryCalls=%d", result, refundCalls, queryCalls)
	}
	if lastRefundBiz["refund_amount"] != "12.34" || lastRefundBiz["out_request_no"] != "refund-1" ||
		lastRefundBiz["out_trade_no"] != "2024010100001" || lastRefundBiz["refund_reason"] != "requested by buyer" {
		t.Fatalf("refund request biz = %#v", lastRefundBiz)
	}

	fundChange = "N"
	if _, err := provider.Refund(context.Background(), alipayTestOrder(), cfg, 1234, "refund-1", "requested by buyer"); err != nil {
		t.Fatalf("fund_change=N with confirmed refund: %v", err)
	}
	if refundCalls != 2 || queryCalls != 1 || lastQueryBiz["out_request_no"] != "refund-1" ||
		lastQueryBiz["out_trade_no"] != "2024010100001" {
		t.Fatalf("refund query was not made as documented: calls=%d/%d biz=%#v", refundCalls, queryCalls, lastQueryBiz)
	}

	refundStatus = ""
	if _, err := provider.Refund(context.Background(), alipayTestOrder(), cfg, 1234, "refund-1", ""); !errors.Is(err, ErrProvider) {
		t.Fatalf("unconfirmed refund error = %v, want ErrProvider", err)
	}
	if refundCalls != 3 || queryCalls != 2 {
		t.Fatalf("unconfirmed refund calls = %d/%d", refundCalls, queryCalls)
	}
}

func TestAlipayCloseUsesCloseOrCancelByProduct(t *testing.T) {
	_, merchantPEM, alipayPEM, alipayKey := alipayTestKeys(t)
	var methods []string
	cancelAction := "close"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
			return
		}
		method := r.PostForm.Get("method")
		methods = append(methods, method)
		nodeName := strings.ReplaceAll(method, ".", "_") + "_response"
		if method == alipayMethodCancel {
			node := fmt.Sprintf(`{"code":"10000","msg":"Success","trade_no":"2024010122001400001234567890","out_trade_no":"2024010100001","action":%q}`, cancelAction)
			_, _ = w.Write(alipaySignedBody(t, node, alipayKey, nodeName))
			return
		}
		if method != alipayMethodClose {
			t.Errorf("unexpected Alipay close method %q", method)
			return
		}
		_, _ = w.Write(alipaySignedBody(t, `{"code":"10000","msg":"Success","trade_no":"2024010122001400001234567890","out_trade_no":"2024010100001"}`, alipayKey, nodeName))
	}))
	defer server.Close()
	provider := newAlipayProvider(server.Client())
	cfg := ProviderConfig{
		Settings: ProviderSettings{AppID: "2021000000000000", GatewayURL: server.URL},
		Secrets:  map[string]string{"private_key": merchantPEM, "public_key": alipayPEM},
		Currency: "CNY",
	}
	closer := provider.(*alipayProvider)
	pageOrder := alipayTestOrder()
	payload, err := json.Marshal(PaymentPayload{Kind: PayloadForm, Fields: map[string]string{"method": alipayMethodPagePay}})
	if err != nil {
		t.Fatal(err)
	}
	pageOrder.PayPayload = string(payload)
	if err := closer.Close(context.Background(), pageOrder, cfg); err != nil {
		t.Fatalf("close page order: %v", err)
	}
	faceOrder := alipayTestOrder()
	faceOrder.PayPayload = `{"kind":"alipay_face"}`
	if err := closer.Close(context.Background(), faceOrder, cfg); err != nil {
		t.Fatalf("cancel face order: %v", err)
	}
	if len(methods) != 2 || methods[0] != alipayMethodClose || methods[1] != alipayMethodCancel {
		t.Fatalf("close/cancel methods = %v", methods)
	}

	// A cancel result of "refund" means the buyer paid during the close race.
	// The order must stay pending so the next query/callback can settle it.
	cancelAction = "refund"
	if err := closer.Close(context.Background(), faceOrder, cfg); !errors.Is(err, ErrProvider) {
		t.Fatalf("cancel-refund result error = %v, want ErrProvider", err)
	}
}

func TestAlipayOAuthTokenAndAuthorizeURL(t *testing.T) {
	_, merchantPEM, alipayPEM, alipayKey := alipayTestKeys(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if r.PostForm.Get("method") != alipayMethodOAuthToken {
			t.Errorf("method = %q", r.PostForm.Get("method"))
		}
		var biz map[string]any
		if err := json.Unmarshal([]byte(r.PostForm.Get("biz_content")), &biz); err != nil {
			t.Errorf("biz_content: %v", err)
		}
		if biz["grant_type"] != "authorization_code" || biz["code"] != "auth-code-1" {
			t.Errorf("oauth biz = %#v", biz)
		}
		node := `{"code":"10000","msg":"Success","user_id":"2088102146225135","open_id":"074a1CcTG1LelxKe4xQC0zgNdId0nxi95b5lsNpazWYoCo5","access_token":"token-1","expires_in":"3600"}`
		_, _ = w.Write(alipaySignedBody(t, node, alipayKey, "alipay_system_oauth_token_response"))
	}))
	defer server.Close()
	provider := newAlipayProvider(server.Client())
	cfg := ProviderConfig{
		Settings: ProviderSettings{AppID: "2021000000000000", GatewayURL: server.URL},
		Secrets:  map[string]string{"private_key": merchantPEM, "public_key": alipayPEM},
		Currency: "CNY",
	}
	identity, err := provider.(*alipayProvider).OAuthToken(context.Background(), cfg, "auth-code-1")
	if err != nil {
		t.Fatal(err)
	}
	if identity.OpenID != "2088102146225135" || identity.UnionID != "074a1CcTG1LelxKe4xQC0zgNdId0nxi95b5lsNpazWYoCo5" {
		t.Fatalf("identity = %#v", identity)
	}
	authURL := provider.(*alipayProvider).AuthorizeURL(cfg, "https://site.example.com/api/v1/payments/alipay/oauth/callback", "state-1")
	parsed, err := url.Parse(authURL)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Host != "openauth.alipay.com" || parsed.Query().Get("app_id") != "2021000000000000" ||
		parsed.Query().Get("scope") != "auth_user" ||
		parsed.Query().Get("redirect_uri") != "https://site.example.com/api/v1/payments/alipay/oauth/callback" ||
		parsed.Query().Get("state") != "state-1" {
		t.Fatalf("authorize URL = %s", authURL)
	}
}
