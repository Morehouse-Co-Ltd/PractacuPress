package payments

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestStripeCreateUsesCardOnlyCheckoutWithoutRestrictingDebitCreditOrBrands(t *testing.T) {
	var form url.Values
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/checkout/sessions" || r.Method != http.MethodPost {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
			http.Error(w, "unexpected route", http.StatusNotFound)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer sk_test_mock" {
			t.Errorf("authorization = %q", got)
		}
		if got := r.Header.Get("Idempotency-Key"); got != "idem-stripe-1" {
			t.Errorf("idempotency key = %q", got)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		form = r.PostForm
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"cs_test_1","url":"https://checkout.stripe.com/c/pay/cs_test_1"}`))
	}))
	defer server.Close()

	provider := newStripeProvider(server.Client()).(*stripeProvider)
	cfg := ProviderConfig{
		Settings:  ProviderSettings{GatewayURL: server.URL},
		Secrets:   map[string]string{"secret_key": "sk_test_mock"},
		Currency:  "CNY",
		ReturnURL: "https://shop.example/pay/return?order=order-1&provider=stripe",
	}
	order := Order{
		ID:             "order-1",
		OutTradeNo:     "OUT-1",
		AmountMinor:    1234,
		Currency:       "CNY",
		Purpose:        PurposeRecharge,
		IdempotencyKey: "idem-stripe-1",
	}
	payload, providerOrderID, err := provider.Create(context.Background(), order, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if payload.Kind != PayloadRedirect || payload.URL != "https://checkout.stripe.com/c/pay/cs_test_1" || providerOrderID != "cs_test_1" {
		t.Fatalf("payload=%#v providerOrderID=%q", payload, providerOrderID)
	}
	if len(form) == 0 {
		t.Fatal("checkout session form was not submitted")
	}
	for key, want := range map[string]string{
		"mode":                                        "payment",
		"payment_method_types[0]":                     "card",
		"success_url":                                 "https://shop.example/pay/return?order=order-1&provider=stripe&session_id={CHECKOUT_SESSION_ID}",
		"cancel_url":                                  cfg.ReturnURL,
		"client_reference_id":                         "OUT-1",
		"line_items[0][quantity]":                     "1",
		"line_items[0][price_data][currency]":         "cny",
		"line_items[0][price_data][unit_amount]":      "1234",
		"metadata[order_id]":                          "order-1",
		"metadata[out_trade_no]":                      "OUT-1",
		"payment_intent_data[metadata][order_id]":     "order-1",
		"payment_intent_data[metadata][out_trade_no]": "OUT-1",
	} {
		if got := form.Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if _, exists := form["payment_method_types[1]"]; exists {
		t.Error("checkout session must only submit the card payment method")
	}
	for key := range form {
		lower := strings.ToLower(key)
		if strings.Contains(lower, "restrictions") || strings.Contains(lower, "allowed_brands") ||
			strings.Contains(lower, "funding") || strings.Contains(lower, "excluded_payment_method_types") {
			t.Errorf("unexpected card restriction field %q", key)
		}
	}
}

func TestStripeQueryAndRefundWorkWithCheckoutSessionAndPaymentIntent(t *testing.T) {
	var refundForm url.Values
	refundCalls := 0
	queryCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer sk_test_mock" {
			t.Errorf("authorization = %q", got)
		}
		switch r.URL.Path {
		case "/v1/checkout/sessions/cs_test_1":
			queryCalls++
			if r.Method != http.MethodGet {
				t.Errorf("session method = %s", r.Method)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"id":"cs_test_1","object":"checkout.session","status":"complete","payment_status":"paid",
				"amount_total":1234,"currency":"cny","client_reference_id":"OUT-1","payment_intent":"pi_1"
			}`))
		case "/v1/refunds":
			refundCalls++
			if r.Method != http.MethodPost {
				t.Errorf("refund method = %s", r.Method)
			}
			if got := r.Header.Get("Idempotency-Key"); got != "refund-idem-1" {
				t.Errorf("refund idempotency key = %q", got)
			}
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse refund form: %v", err)
			}
			refundForm = r.PostForm
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"re_test_1","status":"succeeded"}`))
		default:
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer server.Close()
	provider := newStripeProvider(server.Client()).(*stripeProvider)
	cfg := ProviderConfig{
		Settings: ProviderSettings{GatewayURL: server.URL},
		Secrets:  map[string]string{"secret_key": "sk_test_mock"},
		Currency: "CNY",
	}
	order := Order{
		ID: "order-1", OutTradeNo: "OUT-1", ProviderOrderID: "cs_test_1",
		ProviderTradeNo: "pi_1", AmountMinor: 1234, Currency: "CNY",
	}
	result, err := provider.Query(context.Background(), order, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Paid || result.ProviderOrderID != "cs_test_1" || result.ProviderTradeNo != "pi_1" ||
		result.OutTradeNo != "OUT-1" || result.AmountMinor != 1234 || result.Currency != "CNY" || result.State != "complete" {
		t.Fatalf("query result = %#v", result)
	}
	if queryCalls != 1 {
		t.Fatalf("query calls = %d", queryCalls)
	}
	refund, err := provider.Refund(context.Background(), order, cfg, 500, "refund-idem-1", "customer request")
	if err != nil {
		t.Fatal(err)
	}
	if refund.ProviderRefundID != "re_test_1" || refundCalls != 1 {
		t.Fatalf("refund=%#v calls=%d", refund, refundCalls)
	}
	if refundForm.Get("payment_intent") != "pi_1" || refundForm.Get("amount") != "500" ||
		refundForm.Get("metadata[reason]") != "customer request" {
		t.Fatalf("refund form = %#v", refundForm)
	}

	// If older orders saved before the PaymentIntent was recorded, resolve it
	// by reading the Checkout Session before calling the refunds endpoint.
	order.ProviderTradeNo = ""
	order.ProviderOrderID = "cs_test_1"
	if _, err := provider.Refund(context.Background(), order, cfg, 500, "refund-idem-1", "customer request"); err != nil {
		t.Fatal(err)
	}
	if queryCalls != 2 || refundCalls != 2 {
		t.Fatalf("fallback queryCalls=%d refundCalls=%d", queryCalls, refundCalls)
	}
}

func stripeSignedRequest(secret, body string) *http.Request {
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	signature := hmacHex(secret, timestamp+"."+body)
	request := httptest.NewRequest(http.MethodPost, "https://shop.example/api/v1/payments/callbacks/stripe/site-1", strings.NewReader(body))
	request.Header.Set("Stripe-Signature", "t="+timestamp+",v1="+signature)
	return request
}

func TestStripeCheckoutWebhookOnlySettlesPaidSessionEvents(t *testing.T) {
	provider := newStripeProvider(http.DefaultClient).(*stripeProvider)
	cfg := ProviderConfig{Secrets: map[string]string{"webhook_secret": "whsec_test"}}
	paid := `{"id":"evt_1","type":"checkout.session.completed","data":{"object":{"id":"cs_test_1","payment_status":"paid","amount_total":1234,"currency":"cny","client_reference_id":"OUT-1","payment_intent":"pi_1"}}}`
	result, err := provider.VerifyCallback(context.Background(), stripeSignedRequest("whsec_test", paid), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Paid || result.OutTradeNo != "OUT-1" || result.ProviderOrderID != "cs_test_1" ||
		result.ProviderTradeNo != "pi_1" || result.ProviderEventID != "evt_1" ||
		result.AmountMinor != 1234 || result.Currency != "CNY" || result.State != "checkout.session.completed" {
		t.Fatalf("paid callback result = %#v", result)
	}

	asyncPaid := strings.Replace(paid, "checkout.session.completed", "checkout.session.async_payment_succeeded", 1)
	result, err = provider.VerifyCallback(context.Background(), stripeSignedRequest("whsec_test", asyncPaid), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Paid || result.ProviderTradeNo != "pi_1" {
		t.Fatalf("async paid callback result = %#v", result)
	}

	unpaid := strings.Replace(paid, `"payment_status":"paid"`, `"payment_status":"unpaid"`, 1)
	result, err = provider.VerifyCallback(context.Background(), stripeSignedRequest("whsec_test", unpaid), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Ignored || result.Paid {
		t.Fatalf("unpaid completed event must be acknowledged without settlement: %#v", result)
	}

	unrelated := `{"id":"evt_2","type":"payment_intent.created","data":{"object":{"id":"pi_1"}}}`
	result, err = provider.VerifyCallback(context.Background(), stripeSignedRequest("whsec_test", unrelated), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Ignored || result.Paid || result.ProviderEventID != "evt_2" {
		t.Fatalf("unrelated event result = %#v", result)
	}

	badSignature := fmt.Sprintf("t=%d,v1=bad", time.Now().Unix())
	request := httptest.NewRequest(http.MethodPost, "https://shop.example/callback", strings.NewReader(paid))
	request.Header.Set("Stripe-Signature", badSignature)
	if _, err := provider.VerifyCallback(context.Background(), request, cfg); !errors.Is(err, ErrSignature) {
		t.Fatalf("bad signature error = %v", err)
	}
}
