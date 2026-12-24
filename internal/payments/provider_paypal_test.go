package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func paypalTestConfig(base string) ProviderConfig {
	return ProviderConfig{
		Settings: ProviderSettings{
			ClientID:   "client-a",
			Sandbox:    true,
			GatewayURL: base,
		},
		Secrets:   map[string]string{"client_secret": "secret-a"},
		Currency:  "USD",
		ReturnURL: "https://shop.example/pay/return?order=order-1&provider=paypal",
		NotifyURL: "https://shop.example/api/v1/payments/callbacks/paypal/site-1",
	}
}

func writePayPalTestJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func checkPayPalTestToken(t *testing.T, w http.ResponseWriter, r *http.Request) {
	t.Helper()
	if r.Method != http.MethodPost {
		t.Errorf("oauth method = %s, want POST", r.Method)
	}
	user, password, ok := r.BasicAuth()
	if !ok || user != "client-a" || password != "secret-a" {
		t.Errorf("oauth basic auth = (%q, %q, %v)", user, password, ok)
	}
	if err := r.ParseForm(); err != nil {
		t.Errorf("oauth form: %v", err)
	}
	if got := r.Form.Get("grant_type"); got != "client_credentials" {
		t.Errorf("oauth grant_type = %q", got)
	}
	writePayPalTestJSON(w, http.StatusOK, `{"access_token":"paypal-token-a","token_type":"Bearer","expires_in":3600}`)
}

func TestPayPalCreateUsesOrdersV2Request(t *testing.T) {
	var tokenCalls, createCalls int
	var request map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/oauth2/token":
			tokenCalls++
			checkPayPalTestToken(t, w, r)
		case "/v2/checkout/orders":
			createCalls++
			if r.Method != http.MethodPost {
				t.Errorf("create method = %s", r.Method)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer paypal-token-a" {
				t.Errorf("create authorization = %q", got)
			}
			if got := r.Header.Get("PayPal-Request-Id"); got != "idem-create-1" {
				t.Errorf("create PayPal-Request-Id = %q", got)
			}
			if got := r.Header.Get("Prefer"); got != "return=representation" {
				t.Errorf("create Prefer = %q", got)
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("create JSON: %v", err)
			}
			writePayPalTestJSON(w, http.StatusCreated, `{
				"id":"ORDER-123",
				"status":"PAYER_ACTION_REQUIRED",
				"links":[
					{"rel":"self","href":"https://api-m.sandbox.paypal.com/v2/checkout/orders/ORDER-123"},
					{"rel":"approve","href":"https://www.sandbox.paypal.com/checkoutnow?token=APPROVE-LINK"},
					{"rel":"payer-action","href":"https://www.sandbox.paypal.com/checkoutnow?token=ORDER-123"}
				]
			}`)
		default:
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer server.Close()

	provider := newPayPalProvider(server.Client()).(*paypalProvider)
	cfg := paypalTestConfig(server.URL)
	order := Order{
		ID:             "0190ff00-0000-7000-8000-000000000001",
		OutTradeNo:     "OUT-CREATE-1",
		AmountMinor:    1234,
		Currency:       "USD",
		Purpose:        PurposeRecharge,
		IdempotencyKey: "idem-create-1",
	}
	payload, providerOrderID, err := provider.Create(context.Background(), order, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if tokenCalls != 1 || createCalls != 1 {
		t.Fatalf("tokenCalls=%d createCalls=%d", tokenCalls, createCalls)
	}
	if payload.Kind != PayloadRedirect || payload.URL != "https://www.sandbox.paypal.com/checkoutnow?token=ORDER-123" {
		t.Fatalf("payload = %#v", payload)
	}
	if providerOrderID != "ORDER-123" {
		t.Fatalf("provider order id = %q", providerOrderID)
	}
	if got := request["intent"]; got != "CAPTURE" {
		t.Fatalf("intent = %v", got)
	}
	if _, exists := request["application_context"]; exists {
		t.Fatal("the legacy application_context must not be used")
	}
	units, _ := request["purchase_units"].([]any)
	if len(units) != 1 {
		t.Fatalf("purchase_units = %#v", request["purchase_units"])
	}
	unit, _ := units[0].(map[string]any)
	if unit["reference_id"] != order.ID || unit["custom_id"] != order.OutTradeNo || unit["invoice_id"] != order.OutTradeNo {
		t.Fatalf("purchase unit identifiers = %#v", unit)
	}
	amount, _ := unit["amount"].(map[string]any)
	if amount["currency_code"] != "USD" || amount["value"] != "12.34" {
		t.Fatalf("purchase unit amount = %#v", amount)
	}
	source, _ := request["payment_source"].(map[string]any)
	paypalSource, _ := source["paypal"].(map[string]any)
	experience, _ := paypalSource["experience_context"].(map[string]any)
	for key, want := range map[string]string{
		"return_url":                cfg.ReturnURL,
		"cancel_url":                cfg.ReturnURL,
		"user_action":               "PAY_NOW",
		"shipping_preference":       "NO_SHIPPING",
		"payment_method_preference": "IMMEDIATE_PAYMENT_REQUIRED",
	} {
		if experience[key] != want {
			t.Errorf("experience_context.%s = %v, want %q", key, experience[key], want)
		}
	}
}

func TestPayPalQueryCapturesApprovedOrderOnceAndRequiresCompletedCapture(t *testing.T) {
	const orderID = "ORDER-APPROVED"
	var mu sync.Mutex
	captureCalls := 0
	captured := false
	var captureRequestID string
	var captureBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1/oauth2/token":
			checkPayPalTestToken(t, w, r)
		case r.URL.Path == "/v2/checkout/orders/"+orderID && r.Method == http.MethodGet:
			mu.Lock()
			done := captured
			mu.Unlock()
			if done {
				writePayPalTestJSON(w, http.StatusOK, `{
					"id":"ORDER-APPROVED","status":"COMPLETED",
					"purchase_units":[{"custom_id":"OUT-QUERY-1","invoice_id":"OUT-QUERY-1","amount":{"currency_code":"USD","value":"12.34"},
					"payments":{"captures":[{"id":"CAPTURE-1","status":"COMPLETED","amount":{"currency_code":"USD","value":"12.34"}}]}}]
				}`)
				return
			}
			writePayPalTestJSON(w, http.StatusOK, `{
				"id":"ORDER-APPROVED","status":"APPROVED",
				"purchase_units":[{"custom_id":"OUT-QUERY-1","invoice_id":"OUT-QUERY-1","amount":{"currency_code":"USD","value":"12.34"}}]
			}`)
		case r.URL.Path == "/v2/checkout/orders/"+orderID+"/capture" && r.Method == http.MethodPost:
			mu.Lock()
			captureCalls++
			captureRequestID = r.Header.Get("PayPal-Request-Id")
			captureBody = r.Header.Get("Content-Type")
			captured = true
			mu.Unlock()
			if got := r.Header.Get("Authorization"); got != "Bearer paypal-token-a" {
				t.Errorf("capture authorization = %q", got)
			}
			writePayPalTestJSON(w, http.StatusCreated, `{
				"id":"ORDER-APPROVED","status":"COMPLETED",
				"purchase_units":[{"custom_id":"OUT-QUERY-1","invoice_id":"OUT-QUERY-1","amount":{"currency_code":"USD","value":"12.34"},
				"payments":{"captures":[{"id":"CAPTURE-1","status":"COMPLETED","amount":{"currency_code":"USD","value":"12.34"}}]}}]
			}`)
		default:
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer server.Close()

	provider := newPayPalProvider(server.Client()).(*paypalProvider)
	cfg := paypalTestConfig(server.URL)
	order := Order{
		ID:              "0190ff00-0000-7000-8000-000000000002",
		OutTradeNo:      "OUT-QUERY-1",
		ProviderOrderID: orderID,
		AmountMinor:     1234,
		Currency:        "USD",
	}
	result, err := provider.Query(context.Background(), order, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Paid || result.ProviderTradeNo != "CAPTURE-1" || result.ProviderOrderID != orderID ||
		result.AmountMinor != 1234 || result.Currency != "USD" || result.State != "COMPLETED" {
		t.Fatalf("query result = %#v", result)
	}
	if captureCalls != 1 {
		t.Fatalf("capture calls = %d, want 1", captureCalls)
	}
	if want := "c" + order.ID; captureRequestID != want {
		t.Fatalf("capture PayPal-Request-Id = %q, want %q", captureRequestID, want)
	}
	if captureBody != "application/json" {
		t.Fatalf("capture content-type = %q", captureBody)
	}

	result, err = provider.Query(context.Background(), order, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Paid || captureCalls != 1 {
		t.Fatalf("second query result=%#v captureCalls=%d", result, captureCalls)
	}
}

func TestPayPalOrderResultDoesNotTrustCompletedOrderStatusAlone(t *testing.T) {
	tests := []struct {
		name    string
		payload string
		paid    bool
	}{
		{
			name: "completed order with pending capture",
			payload: `{"id":"ORDER-X","status":"COMPLETED","purchase_units":[{"custom_id":"OUT-X","amount":{"currency_code":"USD","value":"12.34"},
				"payments":{"captures":[{"id":"CAPTURE-X","status":"PENDING","amount":{"currency_code":"USD","value":"12.34"}}]}}]}`,
		},
		{
			name: "completed order with declined capture",
			payload: `{"id":"ORDER-X","status":"COMPLETED","purchase_units":[{"custom_id":"OUT-X","amount":{"currency_code":"USD","value":"12.34"},
				"payments":{"captures":[{"id":"CAPTURE-X","status":"DECLINED","amount":{"currency_code":"USD","value":"12.34"}}]}}]}`,
		},
		{
			name: "completed order with completed capture",
			payload: `{"id":"ORDER-X","status":"COMPLETED","purchase_units":[{"custom_id":"OUT-X","amount":{"currency_code":"USD","value":"12.34"},
				"payments":{"captures":[{"id":"CAPTURE-X","status":"COMPLETED","amount":{"currency_code":"USD","value":"12.34"}}]}}]}`,
			paid: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var view paypalOrderView
			if err := json.Unmarshal([]byte(tt.payload), &view); err != nil {
				t.Fatal(err)
			}
			result := view.result(Order{OutTradeNo: "OUT-X", AmountMinor: 1234, Currency: "USD"})
			if result.Paid != tt.paid {
				t.Fatalf("paid = %v, want %v (result %#v)", result.Paid, tt.paid, result)
			}
			if tt.paid && result.ProviderTradeNo != "CAPTURE-X" {
				t.Fatalf("provider trade no = %q", result.ProviderTradeNo)
			}
			if !tt.paid && result.ProviderTradeNo != "" {
				t.Fatalf("unexpected provider trade no = %q", result.ProviderTradeNo)
			}
		})
	}
}

func paypalWebhookRequest(body string) *http.Request {
	request := httptest.NewRequest(http.MethodPost, "https://shop.example/api/v1/payments/callbacks/paypal/site-1", strings.NewReader(body))
	request.Header.Set("PayPal-Auth-Algo", "SHA256withRSA")
	request.Header.Set("PayPal-Cert-Url", "https://api-m.sandbox.paypal.com/v1/notifications/certs/CERT-1")
	request.Header.Set("PayPal-Transmission-Id", "TRANSMISSION-1")
	request.Header.Set("PayPal-Transmission-Time", "2026-12-24T05:00:00Z")
	request.Header.Set("PayPal-Transmission-Sig", "signature-value")
	return request
}

func TestPayPalVerifyCallbackSendsWebhookEventAsObjectAndExtractsCapture(t *testing.T) {
	const webhookBody = `{
		"id":"WH-1","event_version":"1.0","event_type":"PAYMENT.CAPTURE.COMPLETED",
		"resource_type":"capture","resource_version":"2.0",
		"resource":{
			"id":"CAPTURE-WEB","status":"COMPLETED",
			"amount":{"currency_code":"USD","value":"12.34"},
			"custom_id":"OUT-WEB","invoice_id":"OUT-WEB",
			"supplementary_data":{"related_ids":{"order_id":"ORDER-WEB"}}
		}
	}`
	var mu sync.Mutex
	verificationStatus := "SUCCESS"
	expectedEventType := "PAYMENT.CAPTURE.COMPLETED"
	verifyCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/oauth2/token":
			checkPayPalTestToken(t, w, r)
		case "/v1/notifications/verify-webhook-signature":
			if r.Method != http.MethodPost {
				t.Errorf("verify method = %s", r.Method)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer paypal-token-a" {
				t.Errorf("verify authorization = %q", got)
			}
			var payload map[string]json.RawMessage
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("verify body: %v", err)
				http.Error(w, "bad json", http.StatusBadRequest)
				return
			}
			var eventObject map[string]any
			if err := json.Unmarshal(payload["webhook_event"], &eventObject); err != nil {
				t.Errorf("webhook_event is not a JSON object (it must not be a JSON string): %s", payload["webhook_event"])
				http.Error(w, "wrong webhook_event type", http.StatusBadRequest)
				return
			}
			for field, want := range map[string]string{
				"transmission_id":   "TRANSMISSION-1",
				"transmission_time": "2026-12-24T05:00:00Z",
				"cert_url":          "https://api-m.sandbox.paypal.com/v1/notifications/certs/CERT-1",
				"auth_algo":         "SHA256withRSA",
				"transmission_sig":  "signature-value",
				"webhook_id":        "WEBHOOK-1",
			} {
				var got string
				if err := json.Unmarshal(payload[field], &got); err != nil || got != want {
					t.Errorf("verify %s = %q (err %v), want %q", field, got, err, want)
				}
			}
			mu.Lock()
			wantEventType := expectedEventType
			mu.Unlock()
			if eventObject["id"] != "WH-1" || eventObject["event_type"] != wantEventType {
				t.Errorf("webhook_event content = %#v", eventObject)
			}
			mu.Lock()
			verifyCalls++
			status := verificationStatus
			mu.Unlock()
			writePayPalTestJSON(w, http.StatusOK, fmt.Sprintf(`{"verification_status":%q}`, status))
		default:
			http.Error(w, "unexpected "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer server.Close()

	provider := newPayPalProvider(server.Client()).(*paypalProvider)
	cfg := paypalTestConfig(server.URL)
	cfg.Secrets["webhook_id"] = "WEBHOOK-1"
	result, err := provider.VerifyCallback(context.Background(), paypalWebhookRequest(webhookBody), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !result.Paid || result.OutTradeNo != "OUT-WEB" || result.ProviderOrderID != "ORDER-WEB" ||
		result.ProviderTradeNo != "CAPTURE-WEB" || result.ProviderEventID != "WH-1" ||
		result.AmountMinor != 1234 || result.Currency != "USD" || result.State != "PAYMENT.CAPTURE.COMPLETED" ||
		result.Ignored || result.Dispute != nil {
		t.Fatalf("callback result = %#v", result)
	}

	// A verified webhook we do not process (for example an approval event) is
	// acknowledged without touching an order so PayPal does not retry it.
	otherBody := strings.Replace(webhookBody, `"event_type":"PAYMENT.CAPTURE.COMPLETED"`, `"event_type":"CHECKOUT.ORDER.APPROVED"`, 1)
	mu.Lock()
	expectedEventType = "CHECKOUT.ORDER.APPROVED"
	mu.Unlock()
	other, err := provider.VerifyCallback(context.Background(), paypalWebhookRequest(otherBody), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !other.Ignored || other.Paid || other.ProviderEventID != "WH-1" {
		t.Fatalf("irrelevant event result = %#v", other)
	}

	mu.Lock()
	verificationStatus = "FAILURE"
	expectedEventType = "PAYMENT.CAPTURE.COMPLETED"
	mu.Unlock()
	if _, err := provider.VerifyCallback(context.Background(), paypalWebhookRequest(webhookBody), cfg); !errors.Is(err, ErrSignature) {
		t.Fatalf("failed verification error = %v", err)
	}
	if verifyCalls != 3 {
		t.Fatalf("verify calls = %d, want 3", verifyCalls)
	}
}

func TestPayPalRefundUsesFullAndPartialRequestRules(t *testing.T) {
	var mu sync.Mutex
	var bodies []map[string]any
	var requestIDs []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/oauth2/token":
			checkPayPalTestToken(t, w, r)
		case "/v2/payments/captures/CAP-1/refund":
			if r.Method != http.MethodPost {
				t.Errorf("refund method = %s", r.Method)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer paypal-token-a" {
				t.Errorf("refund authorization = %q", got)
			}
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("refund body: %v", err)
			}
			mu.Lock()
			bodies = append(bodies, body)
			requestIDs = append(requestIDs, r.Header.Get("PayPal-Request-Id"))
			index := len(bodies)
			mu.Unlock()
			writePayPalTestJSON(w, http.StatusCreated, fmt.Sprintf(`{"id":"REFUND-%d","status":"COMPLETED"}`, index))
		default:
			http.Error(w, "unexpected "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer server.Close()

	provider := newPayPalProvider(server.Client()).(*paypalProvider)
	cfg := paypalTestConfig(server.URL)
	order := Order{
		ID:              "0190ff00-0000-7000-8000-000000000003",
		OutTradeNo:      "OUT-REFUND-1",
		ProviderOrderID: "ORDER-REFUND",
		ProviderTradeNo: "CAP-1",
		AmountMinor:     1234,
		Currency:        "USD",
	}

	full, err := provider.Refund(context.Background(), order, cfg, 1234, "refund-full-key", "duplicate payment")
	if err != nil {
		t.Fatal(err)
	}
	if full.ProviderRefundID != "REFUND-1" {
		t.Fatalf("full refund id = %q", full.ProviderRefundID)
	}
	if len(bodies) != 1 {
		t.Fatalf("refund request count = %d", len(bodies))
	}
	if _, hasAmount := bodies[0]["amount"]; hasAmount {
		t.Fatalf("full refund must omit amount per PayPal docs: %#v", bodies[0])
	}
	if bodies[0]["note_to_payer"] != "duplicate payment" {
		t.Fatalf("full refund note = %#v", bodies[0]["note_to_payer"])
	}
	if requestIDs[0] != "refund-full-key" {
		t.Fatalf("full refund idempotency key = %q", requestIDs[0])
	}

	partial, err := provider.Refund(context.Background(), order, cfg, 500, "refund-partial-key", "partial refund")
	if err != nil {
		t.Fatal(err)
	}
	if partial.ProviderRefundID != "REFUND-2" || len(bodies) != 2 {
		t.Fatalf("partial result=%#v bodies=%d", partial, len(bodies))
	}
	amount, _ := bodies[1]["amount"].(map[string]any)
	if amount["value"] != "5.00" || amount["currency_code"] != "USD" {
		t.Fatalf("partial refund amount = %#v", bodies[1]["amount"])
	}
	if bodies[1]["note_to_payer"] != "partial refund" {
		t.Fatalf("partial refund note = %#v", bodies[1]["note_to_payer"])
	}
	if requestIDs[1] != "refund-partial-key" {
		t.Fatalf("partial refund idempotency key = %q", requestIDs[1])
	}

	// Once part of the capture has been refunded, even refunding the remaining
	// balance is not a full refund; the amount must be explicit.
	order.RefundedMinor = 500
	if _, err := provider.Refund(context.Background(), order, cfg, 734, "refund-rest-key", ""); err != nil {
		t.Fatal(err)
	}
	if len(bodies) != 3 {
		t.Fatalf("refund request count = %d", len(bodies))
	}
	remaining, _ := bodies[2]["amount"].(map[string]any)
	if remaining["value"] != "7.34" {
		t.Fatalf("remaining refund amount = %#v", bodies[2]["amount"])
	}
}

func TestPayPalRefundFetchesCaptureWhenTradeNoMissing(t *testing.T) {
	var refundCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/oauth2/token":
			checkPayPalTestToken(t, w, r)
		case "/v2/checkout/orders/ORDER-FALLBACK":
			writePayPalTestJSON(w, http.StatusOK, `{"id":"ORDER-FALLBACK","status":"COMPLETED","purchase_units":[{
				"custom_id":"OUT-FALLBACK","amount":{"currency_code":"USD","value":"12.34"},
				"payments":{"captures":[{"id":"CAP-FALLBACK","status":"COMPLETED","amount":{"currency_code":"USD","value":"12.34"}}]}
			}]}`)
		case "/v2/payments/captures/CAP-FALLBACK/refund":
			refundCalls++
			writePayPalTestJSON(w, http.StatusCreated, `{"id":"REFUND-FALLBACK","status":"COMPLETED"}`)
		default:
			http.Error(w, "unexpected "+r.URL.Path, http.StatusNotFound)
		}
	}))
	defer server.Close()
	provider := newPayPalProvider(server.Client()).(*paypalProvider)
	cfg := paypalTestConfig(server.URL)
	result, err := provider.Refund(context.Background(), Order{
		ID: "order-fallback", OutTradeNo: "OUT-FALLBACK", ProviderOrderID: "ORDER-FALLBACK",
		AmountMinor: 1234, Currency: "USD",
	}, cfg, 1234, "refund-fallback-key", "")
	if err != nil {
		t.Fatal(err)
	}
	if result.ProviderRefundID != "REFUND-FALLBACK" || refundCalls != 1 {
		t.Fatalf("result=%#v refundCalls=%d", result, refundCalls)
	}
}

func TestPayPalAccessTokenCacheIsPerCredentials(t *testing.T) {
	var mu sync.Mutex
	calls := map[string]int{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/oauth2/token" {
			http.Error(w, "unexpected path", http.StatusNotFound)
			return
		}
		user, password, ok := r.BasicAuth()
		if !ok || password != "secret-a" && password != "secret-b" {
			http.Error(w, "bad credentials", http.StatusUnauthorized)
			return
		}
		mu.Lock()
		calls[user]++
		mu.Unlock()
		writePayPalTestJSON(w, http.StatusOK, fmt.Sprintf(`{"access_token":"token-%s-%s","expires_in":3600}`, user, password))
	}))
	defer server.Close()
	provider := newPayPalProvider(server.Client()).(*paypalProvider)
	cfgA := paypalTestConfig(server.URL)
	cfgB := cfgA
	cfgB.Settings.ClientID = "client-b"
	cfgB.Secrets = map[string]string{"client_secret": "secret-b"}

	tokenA, err := provider.accessToken(context.Background(), cfgA)
	if err != nil {
		t.Fatal(err)
	}
	tokenAAgain, err := provider.accessToken(context.Background(), cfgA)
	if err != nil {
		t.Fatal(err)
	}
	tokenB, err := provider.accessToken(context.Background(), cfgB)
	if err != nil {
		t.Fatal(err)
	}
	if tokenA != "token-client-a-secret-a" || tokenAAgain != tokenA {
		t.Fatalf("client A tokens = %q, %q", tokenA, tokenAAgain)
	}
	if tokenB != "token-client-b-secret-b" {
		t.Fatalf("client B token = %q", tokenB)
	}
	mu.Lock()
	defer mu.Unlock()
	if calls["client-a"] != 1 || calls["client-b"] != 1 {
		t.Fatalf("token calls = %#v", calls)
	}
}
