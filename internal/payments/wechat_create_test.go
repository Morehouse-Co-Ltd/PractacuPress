package payments

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

type wechatFixture struct {
	cfg         ProviderConfig
	merchantKey *rsa.PrivateKey
	wechatKey   *rsa.PrivateKey
}

type wechatTestCall struct {
	Method string
	Path   string
	Header http.Header
	Body   []byte
}

type wechatTestEnv struct {
	*wechatFixture
	provider *wechatProvider
	server   *httptest.Server
	calls    []wechatTestCall
}

func newWechatFixture(t *testing.T) *wechatFixture {
	t.Helper()
	merchantKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	wechatKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	privatePEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(merchantKey)})
	publicDER, err := x509.MarshalPKIXPublicKey(&wechatKey.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	publicPEM := pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER})
	cfg := ProviderConfig{
		Settings: ProviderSettings{
			AppID:             "wx_app",
			MchID:             "mch_1",
			SerialNo:          "merchant_serial_1",
			WeChatPublicKeyID: "PUB_KEY_ID_TEST",
		},
		Secrets: map[string]string{
			"private_key":         string(privatePEM),
			"api_v3_key":          "0123456789abcdef0123456789abcdef",
			"platform_public_key": string(publicPEM),
		},
		Currency:  "CNY",
		NotifyURL: "https://site.example/api/v1/payments/callbacks/wechat/site_1",
		ReturnURL: "https://site.example/pay/return?order=1&x=y",
		PayerIP:   "203.0.113.5",
	}
	return &wechatFixture{cfg: cfg, merchantKey: merchantKey, wechatKey: wechatKey}
}

func wechatSignedHeaders(t *testing.T, key *rsa.PrivateKey, body []byte, at time.Time) http.Header {
	t.Helper()
	headers := make(http.Header)
	timestamp := strconv.FormatInt(at.Unix(), 10)
	nonceValue := "response-nonce"
	signature, err := signRSA2(key, timestamp+"\n"+nonceValue+"\n"+string(body)+"\n")
	if err != nil {
		t.Fatal(err)
	}
	headers.Set("Wechatpay-Timestamp", timestamp)
	headers.Set("Wechatpay-Nonce", nonceValue)
	headers.Set("Wechatpay-Signature", signature)
	headers.Set("Wechatpay-Serial", "PUB_KEY_ID_TEST")
	headers.Set("Wechatpay-Signature-Type", wechatSignatureType)
	return headers
}

func newWechatTestEnv(t *testing.T, respond func(call wechatTestCall) (int, string)) *wechatTestEnv {
	t.Helper()
	fixture := newWechatFixture(t)
	env := &wechatTestEnv{wechatFixture: fixture}
	env.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		call := wechatTestCall{Method: r.Method, Path: r.URL.RequestURI(), Header: r.Header.Clone(), Body: body}
		env.calls = append(env.calls, call)
		if !strings.HasPrefix(r.Header.Get("Authorization"), wechatSignatureType+" ") {
			http.Error(w, "missing signature", http.StatusUnauthorized)
			return
		}
		status, responseBody := respond(call)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Request-ID", "test-request-id")
		for key, values := range wechatSignedHeaders(t, fixture.wechatKey, []byte(responseBody), time.Now()) {
			w.Header()[key] = values
		}
		w.WriteHeader(status)
		_, _ = io.WriteString(w, responseBody)
	}))
	t.Cleanup(env.server.Close)
	env.provider = newWeChatProvider(http.DefaultClient).(*wechatProvider)
	env.provider.base = env.server.URL
	return env
}

func wechatTestOrder() Order {
	return Order{
		OutTradeNo:  "out_trade_no_123",
		AmountMinor: 1000,
		Currency:    "CNY",
		Purpose:     PurposeRecharge,
		ExpiresAt:   time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC),
	}
}

func decodeWechatBody(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var value map[string]any
	if err := json.Unmarshal(body, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func assertWechatAuthorization(t *testing.T, header string, call wechatTestCall, cfg ProviderConfig, merchantKey *rsa.PrivateKey) {
	t.Helper()
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || parts[0] != wechatSignatureType {
		t.Fatalf("unexpected Authorization: %q", header)
	}
	fields := map[string]string{}
	for _, piece := range strings.Split(parts[1], ",") {
		kv := strings.SplitN(piece, "=", 2)
		if len(kv) != 2 {
			t.Fatalf("malformed Authorization field: %q", piece)
		}
		fields[kv[0]] = strings.Trim(kv[1], `"`)
	}
	if fields["mchid"] != cfg.Settings.MchID || fields["serial_no"] != cfg.Settings.SerialNo {
		t.Fatalf("Authorization merchant fields: %#v", fields)
	}
	message := call.Method + "\n" + call.Path + "\n" + fields["timestamp"] + "\n" + fields["nonce_str"] + "\n" + string(call.Body) + "\n"
	if err := verifyRSA2(&merchantKey.PublicKey, message, fields["signature"]); err != nil {
		t.Fatalf("request signature invalid: %v", err)
	}
}

func TestWeChatH5CreateAndRedirect(t *testing.T) {
	env := newWechatTestEnv(t, func(call wechatTestCall) (int, string) {
		return http.StatusOK, `{"h5_url":"https://wx.example/h5?foo=bar"}`
	})
	cfg := env.cfg
	cfg.Scene = WeChatSceneH5
	order := wechatTestOrder()
	payload, _, err := env.provider.Create(context.Background(), order, cfg)
	if err != nil {
		t.Fatal(err)
	}
	wantURL := "https://wx.example/h5?foo=bar&redirect_url=" + url.QueryEscape(cfg.ReturnURL)
	if payload.Kind != PayloadRedirect || payload.URL != wantURL {
		t.Fatalf("payload = %#v", payload)
	}
	if len(env.calls) != 1 {
		t.Fatalf("requests = %d", len(env.calls))
	}
	call := env.calls[0]
	if call.Method != http.MethodPost || call.Path != "/v3/pay/transactions/h5" {
		t.Fatalf("request = %s %s", call.Method, call.Path)
	}
	if call.Header.Get("Wechatpay-Serial") != cfg.Settings.WeChatPublicKeyID {
		t.Fatalf("Wechatpay-Serial = %q", call.Header.Get("Wechatpay-Serial"))
	}
	assertWechatAuthorization(t, call.Header.Get("Authorization"), call, cfg, env.merchantKey)
	body := decodeWechatBody(t, call.Body)
	if body["appid"] != "wx_app" || body["mchid"] != "mch_1" || body["out_trade_no"] != order.OutTradeNo {
		t.Fatalf("body = %#v", body)
	}
	if body["time_expire"] != order.ExpiresAt.Format(time.RFC3339) {
		t.Fatalf("time_expire = %#v", body["time_expire"])
	}
	amount := body["amount"].(map[string]any)
	if amount["total"] != float64(1000) || amount["currency"] != "CNY" {
		t.Fatalf("amount = %#v", amount)
	}
	sceneInfo := body["scene_info"].(map[string]any)
	if sceneInfo["payer_client_ip"] != cfg.PayerIP {
		t.Fatalf("scene_info = %#v", sceneInfo)
	}
	if sceneInfo["h5_info"].(map[string]any)["type"] != "Wap" {
		t.Fatalf("h5_info = %#v", sceneInfo["h5_info"])
	}
}

func TestWeChatH5RequiresRealPayerIP(t *testing.T) {
	env := newWechatTestEnv(t, func(call wechatTestCall) (int, string) { return http.StatusOK, `{}` })
	cfg := env.cfg
	cfg.Scene = WeChatSceneH5
	for _, value := range []string{
		"", "127.0.0.1", "::1", "not-an-ip",
		"10.0.0.8", "172.16.1.2", "192.168.1.20", "fd00::10", "fe80::1",
	} {
		cfg.PayerIP = value
		if _, _, err := env.provider.Create(context.Background(), wechatTestOrder(), cfg); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("PayerIP %q error = %v", value, err)
		}
	}
	if len(env.calls) != 0 {
		t.Fatalf("H5 order without a valid payer IP sent %d request(s)", len(env.calls))
	}
}

func TestWeChatH5DomainMustBeBareHostname(t *testing.T) {
	for _, value := range []string{"", "pay.example.com", "sub.pay.example.com", "localhost"} {
		if err := validateProviderSettings(ProviderWeChat, ProviderSettings{WeChatH5Domain: value}); err != nil {
			t.Fatalf("domain %q rejected: %v", value, err)
		}
	}
	for _, value := range []string{
		"https://pay.example.com", "pay.example.com/path", "pay.example.com:443",
		"pay example.com", "pay..example.com", "-pay.example.com", "pay.example.com.",
		"pay_example.com", "支付.example.com",
	} {
		if err := validateProviderSettings(ProviderWeChat, ProviderSettings{WeChatH5Domain: value}); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("domain %q accepted or wrong error: %v", value, err)
		}
	}
}

func TestWeChatSceneUserAgentCompatibility(t *testing.T) {
	const mobile = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 Mobile/15E148 Safari/604.1"
	const android = "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Mobile Safari/537.36"
	const wechat = mobile + " MicroMessenger/8.0.50 NetType/WIFI"
	const androidWebView = "Mozilla/5.0 (Linux; Android 14; Pixel 8; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/124.0.0.0 Mobile Safari/537.36"
	const desktop = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/124.0.0.0 Safari/537.36"
	for _, test := range []struct {
		name  string
		scene string
		ua    string
		bad   bool
	}{
		{name: "H5 on mobile Safari", scene: WeChatSceneH5, ua: mobile},
		{name: "H5 on mobile Chrome", scene: WeChatSceneH5, ua: android},
		{name: "H5 inside WeChat", scene: WeChatSceneH5, ua: wechat, bad: true},
		{name: "H5 on desktop browser", scene: WeChatSceneH5, ua: desktop, bad: true},
		{name: "H5 inside Android WebView", scene: WeChatSceneH5, ua: androidWebView, bad: true},
		{name: "JSAPI inside WeChat", scene: WeChatSceneJSAPI, ua: wechat},
		{name: "JSAPI on mobile Safari", scene: WeChatSceneJSAPI, ua: mobile, bad: true},
		{name: "JSAPI from a non-browser API client", scene: WeChatSceneJSAPI, ua: ""},
		{name: "Native on desktop", scene: WeChatSceneNative, ua: desktop},
		{name: "Native on mobile Safari", scene: WeChatSceneNative, ua: mobile, bad: true},
		{name: "Native on Android Chrome", scene: WeChatSceneNative, ua: android, bad: true},
		{name: "Native inside WeChat", scene: WeChatSceneNative, ua: wechat, bad: true},
		{name: "Native on desktop inside WeChat", scene: WeChatSceneNative, ua: desktop + " MicroMessenger/8.0.50", bad: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := validateWeChatSceneUserAgent(test.scene, test.ua)
			if test.bad {
				if !errors.Is(err, ErrWeChatSceneUnsupported) {
					t.Fatalf("error = %v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestWeChatJSAPICreateReturnsBridgeParameters(t *testing.T) {
	env := newWechatTestEnv(t, func(call wechatTestCall) (int, string) {
		return http.StatusOK, `{"prepay_id":"wx_prepay_1"}`
	})
	cfg := env.cfg
	cfg.Scene = WeChatSceneJSAPI
	cfg.PayerOpenID = "openid_1"
	payload, _, err := env.provider.Create(context.Background(), wechatTestOrder(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if payload.Kind != PayloadWeChatJSAPI || payload.Fields["package"] != "prepay_id=wx_prepay_1" ||
		payload.Fields["signType"] != "RSA" || payload.Fields["appId"] != "wx_app" || payload.Fields["paySign"] == "" {
		t.Fatalf("payload = %#v", payload)
	}
	if cast, err := strconv.ParseInt(payload.Fields["timeStamp"], 10, 64); err != nil || len(payload.Fields["timeStamp"]) >= 13 || cast <= 0 {
		t.Fatalf("timeStamp = %q", payload.Fields["timeStamp"])
	}
	if len(payload.Fields["nonceStr"]) == 0 || len(payload.Fields["nonceStr"]) > 32 {
		t.Fatalf("nonceStr = %q", payload.Fields["nonceStr"])
	}
	canonical := payload.Fields["appId"] + "\n" + payload.Fields["timeStamp"] + "\n" +
		payload.Fields["nonceStr"] + "\n" + payload.Fields["package"] + "\n"
	if err := verifyRSA2(&env.merchantKey.PublicKey, canonical, payload.Fields["paySign"]); err != nil {
		t.Fatalf("paySign invalid: %v", err)
	}
	call := env.calls[0]
	if call.Path != "/v3/pay/transactions/jsapi" {
		t.Fatalf("path = %s", call.Path)
	}
	body := decodeWechatBody(t, call.Body)
	if body["payer"].(map[string]any)["openid"] != "openid_1" {
		t.Fatalf("body = %#v", body)
	}
	if body["time_expire"] != wechatTestOrder().ExpiresAt.Format(time.RFC3339) {
		t.Fatalf("time_expire = %#v", body["time_expire"])
	}
	cfg.PayerOpenID = ""
	if _, _, err := env.provider.Create(context.Background(), wechatTestOrder(), cfg); !errors.Is(err, ErrOpenIDRequired) {
		t.Fatalf("JSAPI without openid error = %v", err)
	}
}

func TestWeChatJSAPIRequiresTimeExpire(t *testing.T) {
	env := newWechatTestEnv(t, func(call wechatTestCall) (int, string) {
		return http.StatusOK, `{"prepay_id":"wx_prepay_1"}`
	})
	cfg := env.cfg
	cfg.Scene = WeChatSceneJSAPI
	cfg.PayerOpenID = "openid_1"
	order := wechatTestOrder()
	order.ExpiresAt = time.Time{}
	if _, _, err := env.provider.Create(context.Background(), order, cfg); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("JSAPI without time_expire error = %v", err)
	}
	if len(env.calls) != 0 {
		t.Fatalf("JSAPI order without time_expire sent %d request(s)", len(env.calls))
	}
}

func TestWeChatCheckoutScenesRequireAppSecretForJSAPI(t *testing.T) {
	settings := DefaultSettings()
	settings.Providers[ProviderWeChat] = ProviderSettings{
		Enabled: true, AppID: "wx_app", MchID: "mch_1", SerialNo: "merchant_serial_1",
		WeChatH5Domain: "pay.example.com",
	}
	settings.PaymentInterfaces = []PaymentInterface{
		{ID: "wechat-jsapi", Provider: ProviderWeChat, Option: WeChatSceneJSAPI},
		{ID: "wechat-h5", Provider: ProviderWeChat, Option: WeChatSceneH5},
	}
	secrets := map[string]string{
		"wechat.private_key":         "private-key",
		"wechat.api_v3_key":          "0123456789abcdef0123456789abcdef",
		"wechat.platform_public_key": "wechat-pay-public-key",
	}

	// JSAPI needs the Official Account AppSecret as well as the merchant
	// credentials. Other configured products stay available.
	scenes := wechatCheckoutScenes(settings, secrets)
	if len(scenes) != 1 || scenes[0] != WeChatSceneH5 {
		t.Fatalf("scenes without app_secret = %#v", scenes)
	}
	secrets["wechat.app_secret"] = "official-account-secret"
	scenes = wechatCheckoutScenes(settings, secrets)
	if len(scenes) != 2 || scenes[0] != WeChatSceneJSAPI || scenes[1] != WeChatSceneH5 {
		t.Fatalf("scenes with app_secret = %#v", scenes)
	}
	settings.Enabled = false
	if got := wechatCheckoutScenes(settings, secrets); len(got) != 0 {
		t.Fatalf("scenes while payments disabled = %#v", got)
	}
	settings.Enabled = true
	settings.Providers[ProviderWeChat] = ProviderSettings{
		Enabled: true, AppID: "wx_app", MchID: "mch_1", SerialNo: "merchant_serial_1",
	}
	if got := wechatCheckoutScenes(settings, secrets); len(got) != 1 || got[0] != WeChatSceneJSAPI {
		t.Fatalf("scenes without H5 domain = %#v", got)
	}
	delete(secrets, "wechat.platform_public_key")
	if got := wechatCheckoutScenes(settings, secrets); len(got) != 0 {
		t.Fatalf("scenes with missing merchant verifier = %#v", got)
	}
}

func TestWeChatOpenIDStorageIsScopedToAppID(t *testing.T) {
	stored := wechatScopedOpenID("wx_app", "openid_1")
	openID, ok := wechatOpenIDForAppID("wx_app", stored)
	if !ok || openID != "openid_1" {
		t.Fatalf("openid for same appid = %q, %v", openID, ok)
	}
	if _, ok := wechatOpenIDForAppID("wx_other", stored); ok {
		t.Fatal("OpenID issued for another AppID was accepted")
	}
	// Existing unprefixed values predate the appid binding and must trigger a
	// fresh OAuth flow instead of being submitted to WeChat with a new AppID.
	if _, ok := wechatOpenIDForAppID("wx_app", "openid_1"); ok {
		t.Fatal("legacy unscoped OpenID was accepted")
	}
	if stored := wechatScopedOpenID("", "openid_1"); stored != "" {
		t.Fatalf("scoped OpenID without appid = %q", stored)
	}
}

func TestWeChatNativeCreateReturnsOnlyCodeURL(t *testing.T) {
	env := newWechatTestEnv(t, func(call wechatTestCall) (int, string) {
		return http.StatusOK, `{"code_url":"weixin://wxpay/bizpayurl?pr=test"}`
	})
	cfg := env.cfg
	cfg.Scene = WeChatSceneNative
	payload, _, err := env.provider.Create(context.Background(), wechatTestOrder(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if payload.Kind != PayloadQR || payload.Value != "weixin://wxpay/bizpayurl?pr=test" || payload.URL != "" {
		t.Fatalf("payload = %#v", payload)
	}
	call := env.calls[0]
	if call.Path != "/v3/pay/transactions/native" {
		t.Fatalf("path = %s", call.Path)
	}
	if call.Header.Get("Accept") != "application/json" ||
		call.Header.Get("Content-Type") != "application/json" ||
		call.Header.Get("Accept-Language") != "zh-CN" ||
		call.Header.Get("User-Agent") != wechatUserAgent {
		t.Fatalf("APIv3 headers = %#v", call.Header)
	}
	body := decodeWechatBody(t, call.Body)
	if _, ok := body["payer"]; ok {
		t.Fatalf("Native must not send payer: %#v", body)
	}
	if _, ok := body["scene_info"]; ok {
		t.Fatalf("Native without scene_info must not send payer_client_ip: %#v", body)
	}
	if body["time_expire"] != wechatTestOrder().ExpiresAt.Format(time.RFC3339) {
		t.Fatalf("time_expire = %#v", body["time_expire"])
	}
	if body["notify_url"] != cfg.NotifyURL || body["description"] == "" {
		t.Fatalf("body = %#v", body)
	}
}

func TestWeChatNativeRequiresCodeURL(t *testing.T) {
	env := newWechatTestEnv(t, func(call wechatTestCall) (int, string) {
		return http.StatusOK, `{}`
	})
	cfg := env.cfg
	cfg.Scene = WeChatSceneNative
	if _, _, err := env.provider.Create(context.Background(), wechatTestOrder(), cfg); !errors.Is(err, ErrProvider) {
		t.Fatalf("missing code_url error = %v", err)
	}
}

func TestWeChatErrorResponseIncludesRequestID(t *testing.T) {
	env := newWechatTestEnv(t, func(call wechatTestCall) (int, string) {
		return http.StatusBadRequest, `{"code":"PARAM_ERROR","message":"参数错误"}`
	})
	cfg := env.cfg
	cfg.Scene = WeChatSceneNative
	_, _, err := env.provider.Create(context.Background(), wechatTestOrder(), cfg)
	if !errors.Is(err, ErrProvider) || err == nil ||
		!strings.Contains(err.Error(), "PARAM_ERROR") ||
		!strings.Contains(err.Error(), "test-request-id") {
		t.Fatalf("error = %v", err)
	}
}

func TestWeChatErrorDetailIsReported(t *testing.T) {
	env := newWechatTestEnv(t, func(call wechatTestCall) (int, string) {
		return http.StatusBadRequest, `{"code":"PARAM_ERROR","message":"参数错误","detail":{"field":"/amount/currency","value":"XYZ","issue":"Currency code is invalid","location":"body"}}`
	})
	cfg := env.cfg
	cfg.Scene = WeChatSceneNative
	_, _, err := env.provider.Create(context.Background(), wechatTestOrder(), cfg)
	if err == nil ||
		!strings.Contains(err.Error(), "field=/amount/currency") ||
		!strings.Contains(err.Error(), "value=XYZ") ||
		!strings.Contains(err.Error(), "issue=Currency code is invalid") ||
		!strings.Contains(err.Error(), "location=body") {
		t.Fatalf("error = %v", err)
	}
}

func TestWeChatAcceptedResponseIsRetriedWithSameRequest(t *testing.T) {
	attempts := 0
	env := newWechatTestEnv(t, func(call wechatTestCall) (int, string) {
		attempts++
		if attempts == 1 {
			return http.StatusAccepted, `{}`
		}
		return http.StatusOK, `{"code_url":"weixin://wxpay/bizpayurl?pr=after202"}`
	})
	cfg := env.cfg
	cfg.Scene = WeChatSceneNative
	payload, _, err := env.provider.Create(context.Background(), wechatTestOrder(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if payload.Kind != PayloadQR || payload.Value != "weixin://wxpay/bizpayurl?pr=after202" {
		t.Fatalf("payload = %#v", payload)
	}
	if len(env.calls) != 2 {
		t.Fatalf("requests = %d", len(env.calls))
	}
	if env.calls[0].Method != env.calls[1].Method ||
		env.calls[0].Path != env.calls[1].Path ||
		string(env.calls[0].Body) != string(env.calls[1].Body) {
		t.Fatal("202 retry did not repeat the original request")
	}
	if env.calls[0].Header.Get("Authorization") == env.calls[1].Header.Get("Authorization") {
		t.Fatal("202 retry reused the previous Authorization signature")
	}
}

func wechatTestCertificatePEM(t *testing.T, key *rsa.PrivateKey, serial int64) string {
	t.Helper()
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(serial),
		Subject:               pkix.Name{CommonName: "WeChat Pay Platform Certificate"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestWeChatVerifySignatureSupportsPlatformCertificate(t *testing.T) {
	fixture := newWechatFixture(t)
	cfg := fixture.cfg
	cfg.Settings.WeChatPublicKeyID = ""
	cfg.Secrets["platform_public_key"] = wechatTestCertificatePEM(t, fixture.wechatKey, 0x1234ABCD)

	body := []byte(`{"trade_state":"SUCCESS"}`)
	headers := wechatSignedHeaders(t, fixture.wechatKey, body, time.Now())
	headers.Set("Wechatpay-Serial", "1234ABCD")
	if err := wechatVerifySignature(headers, body, cfg, time.Now()); err != nil {
		t.Fatalf("platform certificate signature rejected: %v", err)
	}
	headers.Set("Wechatpay-Serial", "PUB_KEY_ID_TEST")
	if err := wechatVerifySignature(headers, body, cfg, time.Now()); !errors.Is(err, ErrSignature) {
		t.Fatalf("certificate serial mismatch error = %v", err)
	}
	wrongKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	wrongHeaders := wechatSignedHeaders(t, wrongKey, body, time.Now())
	wrongHeaders.Set("Wechatpay-Serial", "1234ABCD")
	if err := wechatVerifySignature(wrongHeaders, body, cfg, time.Now()); !errors.Is(err, ErrSignature) {
		t.Fatalf("wrong certificate signature error = %v", err)
	}
}

func TestWeChatSceneSettingControlsScene(t *testing.T) {
	env := newWechatTestEnv(t, func(call wechatTestCall) (int, string) {
		return http.StatusOK, `{"code_url":"weixin://wxpay/bizpayurl?pr=test"}`
	})
	cfg := env.cfg
	cfg.Settings.WeChatScene = WeChatSceneNative
	cfg.Scene = WeChatSceneH5
	if _, _, err := env.provider.Create(context.Background(), wechatTestOrder(), cfg); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("mismatched configured scene error = %v", err)
	}
	// No explicit checkout scene uses the saved selection.
	cfg.Scene = ""
	payload, _, err := env.provider.Create(context.Background(), wechatTestOrder(), cfg)
	if err != nil || payload.Kind != PayloadQR {
		t.Fatalf("saved scene payload = %#v, err = %v", payload, err)
	}
	if len(env.calls) != 1 {
		t.Fatalf("requests = %d", len(env.calls))
	}
}

func wechatCallbackRequest(t *testing.T, platformKey *rsa.PrivateKey, cfg ProviderConfig, payment map[string]any) *http.Request {
	t.Helper()
	plain, err := json.Marshal(payment)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher([]byte(cfg.Secrets["api_v3_key"]))
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := []byte("123456789012")
	associated := []byte("transaction")
	ciphertext := base64.StdEncoding.EncodeToString(aead.Seal(nil, nonce, plain, associated))
	body, err := json.Marshal(map[string]any{
		"id":            "EV-1",
		"create_time":   "2026-12-24T01:00:00+08:00",
		"event_type":    "TRANSACTION.SUCCESS",
		"resource_type": "encrypt-resource",
		"summary":       "支付成功",
		"resource": map[string]any{
			"algorithm":       "AEAD_AES_256_GCM",
			"ciphertext":      ciphertext,
			"nonce":           string(nonce),
			"associated_data": string(associated),
			"original_type":   "transaction",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "https://site.example/api/v1/payments/callbacks/wechat/site_1", bytes.NewReader(body))
	for key, values := range wechatSignedHeaders(t, platformKey, body, time.Now()) {
		request.Header[key] = values
	}
	return request
}

func TestWeChatCallbackVerifiesDecryptsAndChecksIdentity(t *testing.T) {
	fixture := newWechatFixture(t)
	cfg := fixture.cfg
	cfg.Settings.WeChatScene = WeChatSceneNative
	payment := map[string]any{
		"appid":          "wx_app",
		"mchid":          "mch_1",
		"out_trade_no":   "out_trade_no_123",
		"transaction_id": "4200000001",
		"trade_type":     "NATIVE",
		"trade_state":    "SUCCESS",
		"amount":         map[string]any{"total": 1000, "currency": "CNY"},
	}
	request := wechatCallbackRequest(t, fixture.wechatKey, cfg, payment)
	result, err := newWeChatProvider(http.DefaultClient).VerifyCallback(context.Background(), request, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Paid || result.AmountMinor != 1000 || result.OutTradeNo != "out_trade_no_123" ||
		result.ProviderTradeNo != "4200000001" || result.ProviderEventID != "EV-1" {
		t.Fatalf("result = %#v", result)
	}

	// The exact raw body participates in the signature.
	tampered := wechatCallbackRequest(t, fixture.wechatKey, cfg, payment)
	raw, _ := io.ReadAll(tampered.Body)
	tampered.Body = io.NopCloser(bytes.NewReader(append(raw, ' ')))
	if _, err := newWeChatProvider(http.DefaultClient).VerifyCallback(context.Background(), tampered, cfg); !errors.Is(err, ErrSignature) {
		t.Fatalf("tampered callback error = %v", err)
	}

	// A callback from a different appid must never settle an order.
	payment["appid"] = "wx_other"
	if _, err := newWeChatProvider(http.DefaultClient).VerifyCallback(
		context.Background(), wechatCallbackRequest(t, fixture.wechatKey, cfg, payment), cfg,
	); err == nil {
		t.Fatal("callback with another appid was accepted")
	}

	// A callback signed by a different platform key must fail.
	wrongKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	payment["appid"] = "wx_app"
	if _, err := newWeChatProvider(http.DefaultClient).VerifyCallback(
		context.Background(), wechatCallbackRequest(t, wrongKey, cfg, payment), cfg,
	); !errors.Is(err, ErrSignature) {
		t.Fatalf("wrong callback signature error = %v", err)
	}
}

func TestWeChatSignedResponsesRejectTamperAndStaleTimestamp(t *testing.T) {
	fixture := newWechatFixture(t)
	body := []byte(`{"prepay_id":"wx_prepay_1"}`)
	headers := wechatSignedHeaders(t, fixture.wechatKey, body, time.Now())
	if err := wechatVerifySignature(headers, body, fixture.cfg, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := wechatVerifySignature(headers, append(body, ' '), fixture.cfg, time.Now()); !errors.Is(err, ErrSignature) {
		t.Fatalf("tampered response error = %v", err)
	}
	headers.Set("Wechatpay-Signature", "WECHATPAY/SIGNTEST/invalid")
	if err := wechatVerifySignature(headers, body, fixture.cfg, time.Now()); !errors.Is(err, ErrSignature) {
		t.Fatalf("probe signature error = %v", err)
	}
	old := wechatSignedHeaders(t, fixture.wechatKey, body, time.Now().Add(-6*time.Minute))
	if err := wechatVerifySignature(old, body, fixture.cfg, time.Now()); !errors.Is(err, ErrSignature) {
		t.Fatalf("stale response error = %v", err)
	}
	wrongSerial := wechatSignedHeaders(t, fixture.wechatKey, body, time.Now())
	wrongSerial.Set("Wechatpay-Serial", "PUB_KEY_ID_OTHER")
	if err := wechatVerifySignature(wrongSerial, body, fixture.cfg, time.Now()); !errors.Is(err, ErrSignature) {
		t.Fatalf("wrong serial error = %v", err)
	}
}

func TestWeChatQueryRefundAndCloseUseSignedAPIv3Paths(t *testing.T) {
	env := newWechatTestEnv(t, func(call wechatTestCall) (int, string) {
		switch {
		case call.Method == http.MethodGet && strings.HasPrefix(call.Path, "/v3/pay/transactions/out-trade-no/out_trade_no_123?mchid=mch_1"):
			return http.StatusOK, `{"appid":"wx_app","mchid":"mch_1","out_trade_no":"out_trade_no_123","transaction_id":"4200000001","trade_type":"NATIVE","trade_state":"SUCCESS","amount":{"total":1000,"currency":"CNY"}}`
		case call.Path == "/v3/refund/domestic/refunds":
			return http.StatusOK, `{"refund_id":"5000000001","status":"PROCESSING"}`
		case call.Path == "/v3/pay/transactions/out-trade-no/out_trade_no_123/close":
			return http.StatusNoContent, ""
		default:
			return http.StatusNotFound, `{"code":"RESOURCE_NOT_EXISTS","message":"not found"}`
		}
	})
	cfg := env.cfg
	cfg.Settings.WeChatScene = WeChatSceneNative
	order := wechatTestOrder()
	queried, err := env.provider.Query(context.Background(), order, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !queried.Paid || queried.AmountMinor != 1000 || queried.ProviderTradeNo != "4200000001" {
		t.Fatalf("query = %#v", queried)
	}
	refund, err := env.provider.Refund(context.Background(), order, cfg, 500, "refund_1", "customer request")
	if err != nil {
		t.Fatal(err)
	}
	if refund.ProviderRefundID != "5000000001" {
		t.Fatalf("refund = %#v", refund)
	}
	if err := env.provider.Close(context.Background(), order, cfg); err != nil {
		t.Fatal(err)
	}
	if len(env.calls) != 3 {
		t.Fatalf("requests = %d", len(env.calls))
	}
	refundBody := decodeWechatBody(t, env.calls[1].Body)
	amount := refundBody["amount"].(map[string]any)
	if refundBody["out_refund_no"] != "refund_1" || amount["refund"] != float64(500) ||
		amount["total"] != float64(1000) || amount["currency"] != "CNY" {
		t.Fatalf("refund body = %#v", refundBody)
	}
	closeBody := decodeWechatBody(t, env.calls[2].Body)
	if closeBody["mchid"] != "mch_1" {
		t.Fatalf("close body = %#v", closeBody)
	}
}
