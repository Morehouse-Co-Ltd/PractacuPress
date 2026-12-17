package payments

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testWeChatProvider(t *testing.T, response string) (*wechatProvider, ProviderConfig) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.Header.Get("Authorization"), "WECHATPAY2-SHA256-RSA2048 ") {
			http.Error(w, "missing signature", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(response))
	}))
	t.Cleanup(server.Close)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der := x509.MarshalPKCS1PrivateKey(key)
	cfg := ProviderConfig{
		Settings: ProviderSettings{AppID: "wx_app", MchID: "mch_1", SerialNo: "serial_1"},
		Secrets: map[string]string{
			"private_key": string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: der})),
		},
		Currency:  "CNY",
		NotifyURL: "https://site.example/api/v1/payments/callbacks/wechat/site_1",
		ReturnURL: "https://site.example/pay/return?order=1",
		PayerIP:   "203.0.113.5",
	}
	p := newWeChatProvider(http.DefaultClient).(*wechatProvider)
	p.base = server.URL
	return p, cfg
}

func TestWeChatH5CreateAndRedirect(t *testing.T) {
	p, cfg := testWeChatProvider(t, `{"h5_url":"https://wx.example/h5?foo=bar"}`)
	cfg.Scene = "h5"
	payload, _, err := p.Create(context.Background(), Order{OutTradeNo: "out1", AmountMinor: 1000, Currency: "CNY", Purpose: PurposeRecharge}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if payload.Kind != PayloadRedirect || !strings.Contains(payload.URL, "redirect_url=") {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestWeChatJSAPICreateReturnsBridgeParameters(t *testing.T) {
	p, cfg := testWeChatProvider(t, `{"prepay_id":"wx_prepay_1"}`)
	cfg.Scene = "jsapi"
	cfg.PayerOpenID = "openid_1"
	payload, _, err := p.Create(context.Background(), Order{OutTradeNo: "out2", AmountMinor: 1000, Currency: "CNY", Purpose: PurposeRecharge}, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if payload.Kind != PayloadWeChatJSAPI || payload.Fields["package"] != "prepay_id=wx_prepay_1" || payload.Fields["paySign"] == "" {
		t.Fatalf("payload = %#v", payload)
	}
	cfg.PayerOpenID = ""
	if _, _, err := p.Create(context.Background(), Order{OutTradeNo: "out3", AmountMinor: 1000, Currency: "CNY"}, cfg); err == nil {
		t.Fatal("JSAPI without openid was accepted")
	}
}
