package payments

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestEpayCreateSignsAndCallbackVerifies(t *testing.T) {
	provider := newEpayProvider(http.DefaultClient)
	cfg := ProviderConfig{
		Settings:  ProviderSettings{GatewayURL: "https://pay.example.com", PID: "1001"},
		Secrets:   map[string]string{"key": "secret"},
		Currency:  "CNY",
		NotifyURL: "https://site.example.com/api/v1/payments/callbacks/epay/site",
		ReturnURL: "https://site.example.com/pay/return?order=1",
	}
	order := Order{OutTradeNo: "abc", AmountMinor: 1234, Currency: "CNY", Purpose: PurposeRecharge}
	payload, _, err := provider.Create(context.Background(), order, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if payload.Kind != PayloadForm || payload.Fields["sign"] == "" || payload.Fields["money"] != "12.34" {
		t.Fatalf("payload = %#v", payload)
	}
	for _, kind := range []string{"wxpay", "alipay", "qqpay"} {
		cfg.Settings.CardType = kind
		channel, _, err := provider.Create(context.Background(), order, cfg)
		if err != nil {
			t.Fatal(err)
		}
		if channel.Fields["type"] != kind {
			t.Fatalf("epay channel type = %q, want %q", channel.Fields["type"], kind)
		}
	}
	cfg.Settings.CardType = "bank"
	legacy, _, err := provider.Create(context.Background(), order, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := legacy.Fields["type"]; ok {
		t.Fatal("legacy epay bank config must keep the cashier default type empty")
	}
	cfg.Settings.CardType = ""

	values := map[string]string{
		"pid":          "1001",
		"trade_no":     "trade-1",
		"out_trade_no": "abc",
		"type":         "alipay",
		"name":         "order",
		"money":        "12.34",
		"trade_status": "TRADE_SUCCESS",
	}
	values["sign"] = epaySignature(values, "secret")
	values["sign_type"] = "MD5"
	form := url.Values{}
	for key, value := range values {
		form.Set(key, value)
	}
	request, _ := http.NewRequest(http.MethodGet, "https://site.example.com/callback?"+form.Encode(), nil)
	result, err := provider.VerifyCallback(context.Background(), request, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Paid || result.AmountMinor != 1234 || result.OutTradeNo != "abc" {
		t.Fatalf("result = %#v", result)
	}

	values["money"] = "1.00"
	values["sign"] = epaySignature(values, "secret")
	form = url.Values{}
	for key, value := range values {
		form.Set(key, value)
	}
	request, _ = http.NewRequest(http.MethodGet, "https://site.example.com/callback?"+form.Encode(), nil)
	result, err = provider.VerifyCallback(context.Background(), request, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if result.AmountMinor == 1234 {
		t.Fatal("amount mismatch was not observed")
	}
}

func TestStripeSignatureVerification(t *testing.T) {
	secret := "whsec_test"
	body := []byte(`{"id":"evt_1","type":"checkout.session.completed","data":{"object":{"id":"cs_1","payment_status":"paid","amount_total":1000,"currency":"cny","client_reference_id":"abc"}}}`)
	now := time.Unix(1700000000, 0)
	timestamp := "1700000000"
	macInput := timestamp + "." + string(body)
	signature := hmacHex(secret, macInput)
	if err := verifyStripeSignature("t="+timestamp+",v1="+signature, body, secret, now); err != nil {
		t.Fatalf("valid signature rejected: %v", err)
	}
	if err := verifyStripeSignature("t="+timestamp+",v1=bad", body, secret, now); err != ErrSignature {
		t.Fatalf("bad signature error = %v", err)
	}
	if err := verifyStripeSignature("t="+timestamp+",v1="+signature, body, secret, now.Add(10*time.Minute)); err != ErrSignature {
		t.Fatalf("stale signature error = %v", err)
	}
}

func TestWeChatDecrypt(t *testing.T) {
	key := "0123456789abcdef0123456789abcdef"
	plain := []byte(`{"out_trade_no":"abc","trade_state":"SUCCESS","amount":{"total":100,"currency":"CNY"}}`)
	block, _ := aes.NewCipher([]byte(key))
	aead, _ := cipher.NewGCM(block)
	nonce := []byte("123456789012")
	encrypted := aead.Seal(nil, nonce, plain, []byte("assoc"))
	got, err := wechatDecrypt(base64.StdEncoding.EncodeToString(encrypted), string(nonce), "assoc", key)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "SUCCESS") {
		t.Fatalf("decrypted = %s", got)
	}
	if _, err := wechatDecrypt("not-base64", "123456789012", "assoc", key); err == nil {
		t.Fatal("invalid ciphertext was accepted")
	}
}

func hmacHex(secret, value string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(value))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestStripeDisputeWebhookLooksUpPaymentIntent(t *testing.T) {
	secret := "whsec_test"
	body := `{"id":"evt_dispute","type":"charge.dispute.created","data":{"object":{"id":"dp_1","payment_intent":"pi_1","charge":"ch_1","amount":1000,"currency":"cny","status":"needs_response","reason":"fraudulent"}}}`
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	signature := hmacHex(secret, timestamp+"."+body)
	request := httptest.NewRequest(http.MethodPost, "https://site.example/callback", strings.NewReader(body))
	request.Header.Set("Stripe-Signature", "t="+timestamp+",v1="+signature)
	provider := newStripeProvider(http.DefaultClient).(*stripeProvider)
	result, err := provider.VerifyCallback(context.Background(), request, ProviderConfig{
		Secrets: map[string]string{"webhook_secret": secret},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Paid || result.Dispute == nil || result.Dispute.ProviderDisputeID != "dp_1" || result.ProviderTradeNo != "pi_1" {
		t.Fatalf("result = %#v", result)
	}
}
