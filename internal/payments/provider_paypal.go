package payments

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// payPalRequestIDLimit is the length PayPal recommends for the
// PayPal-Request-Id header (it uses UUID-sized request identifiers).
const payPalRequestIDLimit = 38

type paypalProvider struct {
	client  *http.Client
	live    string
	sandbox string

	mu     sync.Mutex
	tokens map[string]paypalAccessToken
}

type paypalAccessToken struct {
	value     string
	expiresAt time.Time
}

func newPayPalProvider(client *http.Client) Provider {
	return &paypalProvider{
		client:  client,
		live:    "https://api-m.paypal.com",
		sandbox: "https://api-m.sandbox.paypal.com",
		tokens:  make(map[string]paypalAccessToken),
	}
}

func (p *paypalProvider) ID() string { return ProviderPayPal }

func (p *paypalProvider) SupportsCurrency(currency string) bool { return SupportedCurrency(currency) }

// base returns the PayPal REST API origin. GatewayURL is an optional explicit
// endpoint override used by local protocol tests; production and sandbox use
// PayPal's official api-m hosts from the Orders v2 documentation.
func (p *paypalProvider) base(cfg ProviderConfig) string {
	if override := strings.TrimSpace(cfg.Settings.GatewayURL); override != "" {
		return strings.TrimRight(override, "/")
	}
	if cfg.Settings.Sandbox {
		return strings.TrimRight(p.sandbox, "/")
	}
	return strings.TrimRight(p.live, "/")
}

// paypalIdempotencyKey creates a request ID that is stable for retries of the
// same API call but different from the IDs used by other PayPal operations.
// PayPal recommends UUID-sized values (at most 38 single-byte characters).
func paypalIdempotencyKey(prefix, seed string) string {
	seed = strings.TrimSpace(seed)
	if seed == "" {
		return ""
	}
	if len(prefix)+len(seed) <= payPalRequestIDLimit {
		return prefix + seed
	}
	sum := sha256.Sum256([]byte(prefix + "\x00" + seed))
	remaining := payPalRequestIDLimit - len(prefix)
	if remaining <= 0 {
		return prefix[:payPalRequestIDLimit]
	}
	hash := hex.EncodeToString(sum[:])
	if len(hash) > remaining {
		hash = hash[:remaining]
	}
	return prefix + hash
}

func paypalCreateRequestID(order Order) string {
	if requestID := strings.TrimSpace(order.IdempotencyKey); requestID != "" {
		return requestID
	}
	return paypalIdempotencyKey("o", firstNonEmpty(order.ID, order.OutTradeNo))
}

// Create starts a PayPal Checkout order. It follows the Orders v2 flow: create
// the order with payment_source.paypal.experience_context, then redirect the
// payer to the response's payer-action HATEOAS link.
//
// References:
//   - https://developer.paypal.com/api/orders/v2/orders-create/
//   - https://developer.paypal.com/api/rest/integration/orders-api/api-use-cases/standard
func (p *paypalProvider) Create(ctx context.Context, order Order, cfg ProviderConfig) (PaymentPayload, string, error) {
	token, err := p.accessToken(ctx, cfg)
	if err != nil {
		return PaymentPayload{}, "", err
	}
	payload, err := json.Marshal(map[string]any{
		"intent": "CAPTURE",
		"purchase_units": []map[string]any{{
			"reference_id": order.ID,
			"custom_id":    order.OutTradeNo,
			"invoice_id":   order.OutTradeNo,
			"amount": map[string]string{
				"currency_code": order.Currency,
				"value":         FormatMajorAmount(order.Currency, order.AmountMinor),
			},
		}},
		"payment_source": map[string]any{
			"paypal": map[string]any{
				"experience_context": map[string]string{
					// The store sells digital goods and knows the final amount
					// before creating the order, so no shipping address should
					// be requested and the buyer can pay immediately.
					"return_url":                cfg.ReturnURL,
					"cancel_url":                cfg.ReturnURL,
					"user_action":               "PAY_NOW",
					"shipping_preference":       "NO_SHIPPING",
					"payment_method_preference": "IMMEDIATE_PAYMENT_REQUIRED",
				},
			},
		},
	})
	if err != nil {
		return PaymentPayload{}, "", err
	}
	headers := map[string]string{
		"Authorization": "Bearer " + token,
		"Prefer":        "return=representation",
	}
	if requestID := paypalCreateRequestID(order); requestID != "" {
		headers["PayPal-Request-Id"] = requestID
	}
	body, status, err := postJSON(ctx, p.client, p.base(cfg)+"/v2/checkout/orders", payload, headers)
	if err != nil {
		return PaymentPayload{}, "", err
	}
	if status < 200 || status >= 300 {
		return PaymentPayload{}, "", paypalHTTPError("create order", status, body)
	}
	var response struct {
		ID    string `json:"id"`
		Links []struct {
			Href string `json:"href"`
			Rel  string `json:"rel"`
		} `json:"links"`
	}
	if err := decodeJSON(body, &response); err != nil {
		return PaymentPayload{}, "", err
	}
	approve := ""
	// Current Orders v2 responses expose the checkout URL as payer-action.
	// approve is still seen in older integrations, so use it as a fallback.
	for _, rel := range []string{"payer-action", "approve"} {
		for _, link := range response.Links {
			if strings.EqualFold(link.Rel, rel) && strings.TrimSpace(link.Href) != "" {
				approve = link.Href
				break
			}
		}
		if approve != "" {
			break
		}
	}
	if strings.TrimSpace(response.ID) == "" || approve == "" {
		return PaymentPayload{}, "", fmt.Errorf("%w: paypal returned no approval link", ErrProvider)
	}
	return PaymentPayload{Kind: PayloadRedirect, URL: approve}, response.ID, nil
}

// VerifyCallback verifies the webhook with PayPal's Verify Webhook Signature
// endpoint and then extracts the capture / dispute details.
//
// The webhook_event field of the verification request must be the original
// JSON object (not a JSON-encoded string). PayPal's schema types it as an
// event object and rejects a string with HTTP 400.
//
// Reference: https://developer.paypal.com/api/webhooks/v1/verify-webhook-signature/
func (p *paypalProvider) VerifyCallback(ctx context.Context, r *http.Request, cfg ProviderConfig) (CallbackResult, error) {
	webhookID := strings.TrimSpace(cfg.Secrets["webhook_id"])
	if webhookID == "" {
		return CallbackResult{}, ErrNotConfigured
	}
	body, err := readLimited(r.Body)
	if err != nil {
		return CallbackResult{}, err
	}
	if !json.Valid(body) {
		return CallbackResult{}, fmt.Errorf("%w: paypal webhook body is not valid JSON", ErrProvider)
	}
	transmissionID := r.Header.Get("PayPal-Transmission-Id")
	transmissionTime := r.Header.Get("PayPal-Transmission-Time")
	certURL := r.Header.Get("PayPal-Cert-Url")
	authAlgo := r.Header.Get("PayPal-Auth-Algo")
	transmissionSig := r.Header.Get("PayPal-Transmission-Sig")
	if strings.TrimSpace(transmissionID) == "" || strings.TrimSpace(transmissionTime) == "" ||
		strings.TrimSpace(certURL) == "" || strings.TrimSpace(authAlgo) == "" ||
		strings.TrimSpace(transmissionSig) == "" {
		return CallbackResult{}, ErrSignature
	}
	verifyPayload, err := json.Marshal(map[string]any{
		"transmission_id":   transmissionID,
		"transmission_time": transmissionTime,
		"cert_url":          certURL,
		"auth_algo":         authAlgo,
		"transmission_sig":  transmissionSig,
		"webhook_id":        webhookID,
		"webhook_event":     json.RawMessage(body),
	})
	if err != nil {
		return CallbackResult{}, fmt.Errorf("%w: paypal webhook could not be encoded: %v", ErrProvider, err)
	}
	token, err := p.accessToken(ctx, cfg)
	if err != nil {
		return CallbackResult{}, err
	}
	response, status, err := postJSON(ctx, p.client, p.base(cfg)+"/v1/notifications/verify-webhook-signature", verifyPayload, map[string]string{
		"Authorization": "Bearer " + token,
	})
	if err != nil {
		return CallbackResult{}, err
	}
	if status < 200 || status >= 300 {
		return CallbackResult{}, ErrSignature
	}
	var verified struct {
		Status string `json:"verification_status"`
	}
	if err := decodeJSON(response, &verified); err != nil {
		return CallbackResult{}, err
	}
	if verified.Status != "SUCCESS" {
		return CallbackResult{}, ErrSignature
	}

	var event struct {
		ID       string `json:"id"`
		Type     string `json:"event_type"`
		Resource struct {
			ID           string `json:"id"`
			Status       string `json:"status"`
			CustomID     string `json:"custom_id"`
			InvoiceID    string `json:"invoice_id"`
			PurchaseUnit []struct {
				CustomID  string `json:"custom_id"`
				InvoiceID string `json:"invoice_id"`
				Amount    struct {
					Value        string `json:"value"`
					CurrencyCode string `json:"currency_code"`
				} `json:"amount"`
			} `json:"purchase_units"`
			Amount struct {
				Value        string `json:"value"`
				CurrencyCode string `json:"currency_code"`
			} `json:"amount"`
			SupplementaryData struct {
				RelatedIDs struct {
					OrderID string `json:"order_id"`
				} `json:"related_ids"`
			} `json:"supplementary_data"`
			DisputeID     string `json:"dispute_id"`
			Reason        string `json:"reason"`
			DisputeAmount struct {
				Value        string `json:"value"`
				CurrencyCode string `json:"currency_code"`
			} `json:"dispute_amount"`
			DisputedTransactions []struct {
				SellerTransactionID string `json:"seller_transaction_id"`
				Amount              struct {
					Value        string `json:"value"`
					CurrencyCode string `json:"currency_code"`
				} `json:"amount"`
			} `json:"disputed_transactions"`
			DisputeOutcome struct {
				OutcomeCode string `json:"outcome_code"`
			} `json:"dispute_outcome"`
		} `json:"resource"`
	}
	if err := decodeJSON(body, &event); err != nil {
		return CallbackResult{}, err
	}
	if strings.HasPrefix(event.Type, "CUSTOMER.DISPUTE.") {
		resource := event.Resource
		amountValue := resource.DisputeAmount.Value
		currency := resource.DisputeAmount.CurrencyCode
		sellerTransaction := ""
		if len(resource.DisputedTransactions) > 0 {
			sellerTransaction = resource.DisputedTransactions[0].SellerTransactionID
			if amountValue == "" {
				amountValue = resource.DisputedTransactions[0].Amount.Value
				currency = resource.DisputedTransactions[0].Amount.CurrencyCode
			}
		}
		amount, _ := ParseMajorAmount(firstNonEmpty(currency, "CNY"), amountValue)
		status := "open"
		switch strings.ToUpper(resource.Status) {
		case "OPEN":
			status = "open"
		case "WAITING_FOR_BUYER_RESPONSE", "WAITING_FOR_SELLER_RESPONSE":
			status = "needs_response"
		case "UNDER_REVIEW":
			status = "under_review"
		case "RESOLVED":
			status = "closed"
			switch strings.ToUpper(resource.DisputeOutcome.OutcomeCode) {
			case "SELLER_FAVOR", "SELLER_FAVOR_WITH_REFUND":
				status = "won"
			case "BUYER_FAVOR", "BUYER_FAVOR_WITH_REFUND":
				status = "lost"
			}
		}
		return CallbackResult{
			ProviderTradeNo: sellerTransaction,
			ProviderEventID: event.ID,
			AmountMinor:     amount,
			Currency:        strings.ToUpper(firstNonEmpty(currency, "CNY")),
			Paid:            false,
			State:           event.Type,
			Dispute: &DisputeEvent{
				ProviderDisputeID: resource.DisputeID,
				Status:            status,
				Reason:            resource.Reason,
				AmountMinor:       amount,
				Currency:          strings.ToUpper(firstNonEmpty(currency, "CNY")),
			},
		}, nil
	}

	// Only PAYMENT.CAPTURE.COMPLETED is a payment success notification.
	// Check the capture status as required by the Orders v2 schema: a
	// COMPLETED order can also mean an authorization or a declined payment.
	if event.Type != "PAYMENT.CAPTURE.COMPLETED" {
		// The signature is valid, so acknowledge events we do not process.
		// Returning an error would make PayPal retry them for up to 3 days.
		return CallbackResult{
			ProviderEventID: event.ID,
			State:           event.Type,
			Ignored:         true,
		}, nil
	}
	resource := event.Resource
	if !strings.EqualFold(strings.TrimSpace(resource.Status), "COMPLETED") {
		return CallbackResult{ProviderOrderID: "", ProviderEventID: event.ID, State: event.Type, Ignored: true}, nil
	}
	customID := resource.CustomID
	amountValue := resource.Amount.Value
	currency := resource.Amount.CurrencyCode
	if len(resource.PurchaseUnit) > 0 {
		if customID == "" {
			customID = firstNonEmpty(resource.PurchaseUnit[0].CustomID, resource.PurchaseUnit[0].InvoiceID)
		}
		if amountValue == "" {
			amountValue = resource.PurchaseUnit[0].Amount.Value
			currency = resource.PurchaseUnit[0].Amount.CurrencyCode
		}
	}
	customID = firstNonEmpty(customID, resource.InvoiceID)
	if customID == "" {
		return CallbackResult{}, fmt.Errorf("%w: paypal event has no order reference", ErrProvider)
	}
	amount, err := ParseMajorAmount(firstNonEmpty(currency, "CNY"), amountValue)
	if err != nil && amountValue != "" {
		return CallbackResult{}, err
	}
	return CallbackResult{
		OutTradeNo:      customID,
		ProviderOrderID: resource.SupplementaryData.RelatedIDs.OrderID,
		ProviderTradeNo: resource.ID,
		ProviderEventID: event.ID,
		AmountMinor:     amount,
		Currency:        strings.ToUpper(firstNonEmpty(currency, "CNY")),
		Paid:            true,
		State:           event.Type,
	}, nil
}

type paypalAmount struct {
	Value        string `json:"value"`
	CurrencyCode string `json:"currency_code"`
}

type paypalCapture struct {
	ID     string       `json:"id"`
	Status string       `json:"status"`
	Amount paypalAmount `json:"amount"`
}

type paypalPurchaseUnit struct {
	ReferenceID string       `json:"reference_id"`
	CustomID    string       `json:"custom_id"`
	InvoiceID   string       `json:"invoice_id"`
	Amount      paypalAmount `json:"amount"`
	Payments    struct {
		Captures []paypalCapture `json:"captures"`
	} `json:"payments"`
}

type paypalOrderView struct {
	ID            string               `json:"id"`
	Status        string               `json:"status"`
	PurchaseUnits []paypalPurchaseUnit `json:"purchase_units"`
}

// captured returns the first completed capture. The top-level order status
// alone is not proof of payment: Orders v2 explicitly requires checking
// purchase_units[].payments.captures[].status.
func (v paypalOrderView) captured() (paypalCapture, bool) {
	for _, unit := range v.PurchaseUnits {
		for _, capture := range unit.Payments.Captures {
			if strings.EqualFold(strings.TrimSpace(capture.Status), "COMPLETED") {
				return capture, true
			}
		}
	}
	return paypalCapture{}, false
}

func (v paypalOrderView) result(order Order) QueryResult {
	out := QueryResult{
		ProviderOrderID: firstNonEmpty(v.ID, order.ProviderOrderID),
		State:           v.Status,
	}
	if len(v.PurchaseUnits) == 0 {
		return out
	}
	unit := v.PurchaseUnits[0]
	out.OutTradeNo = firstNonEmpty(unit.CustomID, unit.InvoiceID, order.OutTradeNo)
	out.Currency = strings.ToUpper(firstNonEmpty(unit.Amount.CurrencyCode, order.Currency))
	if amount, err := ParseMajorAmount(out.Currency, unit.Amount.Value); err == nil {
		out.AmountMinor = amount
	}
	if capture, ok := v.captured(); ok {
		// Money actually captured is the authoritative amount. Fall back to
		// the purchase-unit amount only when PayPal omits the capture amount.
		if capture.Amount.Value != "" {
			captureCurrency := strings.ToUpper(firstNonEmpty(capture.Amount.CurrencyCode, out.Currency))
			if amount, err := ParseMajorAmount(captureCurrency, capture.Amount.Value); err == nil {
				out.Currency = captureCurrency
				out.AmountMinor = amount
			}
		}
		out.Paid = true
		out.ProviderTradeNo = capture.ID
		out.State = "COMPLETED"
	}
	return out
}

func (p *paypalProvider) getOrder(ctx context.Context, cfg ProviderConfig, token, orderID string) (paypalOrderView, error) {
	body, status, err := getJSON(ctx, p.client, p.base(cfg)+"/v2/checkout/orders/"+url.PathEscape(orderID), map[string]string{
		"Authorization": "Bearer " + token,
	})
	if err != nil {
		return paypalOrderView{}, err
	}
	if status < 200 || status >= 300 {
		return paypalOrderView{}, paypalHTTPError("show order", status, body)
	}
	var view paypalOrderView
	if err := decodeJSON(body, &view); err != nil {
		return paypalOrderView{}, err
	}
	return view, nil
}

// Query shows the PayPal order. If the buyer approved it but it has not been
// captured yet, it calls Capture payment for order as the next step of the
// documented Orders v2 flow. Capture is sent with a stable Paypal-Request-Id so
// a timeout/retry cannot charge the buyer twice.
func (p *paypalProvider) Query(ctx context.Context, order Order, cfg ProviderConfig) (QueryResult, error) {
	orderID := strings.TrimSpace(order.ProviderOrderID)
	if orderID == "" {
		return QueryResult{}, fmt.Errorf("%w: paypal order id is missing", ErrProvider)
	}
	token, err := p.accessToken(ctx, cfg)
	if err != nil {
		return QueryResult{}, err
	}
	view, err := p.getOrder(ctx, cfg, token, orderID)
	if err != nil {
		return QueryResult{}, err
	}
	if strings.EqualFold(view.Status, "APPROVED") {
		captureID := paypalIdempotencyKey("c", firstNonEmpty(order.ID, orderID))
		headers := map[string]string{
			"Authorization": "Bearer " + token,
			"Prefer":        "return=representation",
		}
		if captureID != "" {
			headers["PayPal-Request-Id"] = captureID
		}
		captureBody, captureStatus, captureErr := postJSON(
			ctx,
			p.client,
			p.base(cfg)+"/v2/checkout/orders/"+url.PathEscape(orderID)+"/capture",
			[]byte("{}"),
			headers,
		)
		if captureErr != nil {
			return QueryResult{}, captureErr
		}
		if captureStatus >= 200 && captureStatus < 300 {
			var captured paypalOrderView
			if err := decodeJSON(captureBody, &captured); err != nil {
				return QueryResult{}, err
			}
			if captured.ID == "" {
				captured.ID = view.ID
			}
			view = captured
		} else {
			// A retried capture can be rejected because the first request
			// succeeded but its response was lost. Re-read the order before
			// reporting an error; a COMPLETED order is the source of truth.
			refreshed, refreshErr := p.getOrder(ctx, cfg, token, orderID)
			if refreshErr == nil && strings.EqualFold(refreshed.Status, "COMPLETED") {
				view = refreshed
			} else {
				return QueryResult{}, paypalHTTPError("capture order", captureStatus, captureBody)
			}
		}
	}
	return view.result(order), nil
}

// Refund refunds a captured payment via Payments v2. A full refund omits the
// amount (the server refunds captured amount minus previous refunds); a partial
// refund includes an amount object. A caller-provided idempotency key is used
// so retrying the same refund cannot issue a second refund.
//
// Reference: https://developer.paypal.com/api/payments/v2/captures-refund/
func (p *paypalProvider) Refund(ctx context.Context, order Order, cfg ProviderConfig, amountMinor int64, refundID, reason string) (RefundResult, error) {
	token, err := p.accessToken(ctx, cfg)
	if err != nil {
		return RefundResult{}, err
	}
	captureID := strings.TrimSpace(order.ProviderTradeNo)
	if captureID == "" {
		if strings.TrimSpace(order.ProviderOrderID) == "" {
			return RefundResult{}, fmt.Errorf("%w: paypal order id is missing", ErrProvider)
		}
		view, err := p.getOrder(ctx, cfg, token, order.ProviderOrderID)
		if err != nil {
			return RefundResult{}, err
		}
		if capture, ok := view.captured(); ok {
			captureID = capture.ID
		}
	}
	if captureID == "" {
		return RefundResult{}, fmt.Errorf("%w: paypal capture id is missing", ErrProvider)
	}

	request := map[string]any{}
	// For a full refund, send an empty amount so PayPal refunds the entire
	// remaining captured amount. After any partial refund, or when refunding
	// less than the original captured amount, include the amount explicitly.
	fullRefund := amountMinor == order.AmountMinor && order.RefundedMinor == 0
	if !fullRefund {
		request["amount"] = map[string]string{
			"value":         FormatMajorAmount(order.Currency, amountMinor),
			"currency_code": order.Currency,
		}
	}
	if note := paypalTruncateRunes(strings.TrimSpace(reason), 255); note != "" {
		request["note_to_payer"] = note
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return RefundResult{}, err
	}
	headers := map[string]string{"Authorization": "Bearer " + token}
	if key := strings.TrimSpace(refundID); key != "" {
		headers["PayPal-Request-Id"] = key
	}
	body, status, err := postJSON(ctx, p.client, p.base(cfg)+"/v2/payments/captures/"+url.PathEscape(captureID)+"/refund", payload, headers)
	if err != nil {
		return RefundResult{}, err
	}
	if status < 200 || status >= 300 {
		return RefundResult{}, paypalHTTPError("refund", status, body)
	}
	var response struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	if err := decodeJSON(body, &response); err != nil {
		return RefundResult{}, err
	}
	if strings.TrimSpace(response.ID) == "" {
		return RefundResult{}, fmt.Errorf("%w: paypal refund returned no id", ErrProvider)
	}
	return RefundResult{ProviderRefundID: response.ID}, nil
}

func paypalTruncateRunes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}

// accessToken exchanges the REST app's Client ID and Client Secret for an
// OAuth 2.0 access token. The cache is keyed by endpoint and credentials
// because one payment provider instance is shared by all sites; a token issued
// for one REST app must never be reused for another app or for sandbox vs live.
//
// Reference: https://developer.paypal.com/api/rest/authentication/
func (p *paypalProvider) accessToken(ctx context.Context, cfg ProviderConfig) (string, error) {
	clientID := strings.TrimSpace(cfg.Settings.ClientID)
	secret := strings.TrimSpace(cfg.Secrets["client_secret"])
	if clientID == "" || secret == "" {
		return "", ErrNotConfigured
	}
	cacheKey := p.base(cfg) + "\x00" + clientID + "\x00" + secret
	p.mu.Lock()
	if cached, ok := p.tokens[cacheKey]; ok && time.Now().Before(cached.expiresAt) {
		token := cached.value
		p.mu.Unlock()
		return token, nil
	}
	p.mu.Unlock()

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	body, status, err := postForm(ctx, p.client, p.base(cfg)+"/v1/oauth2/token", form, map[string]string{
		"Authorization": "Basic " + basicAuth(clientID, secret),
	})
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", paypalHTTPError("oauth token", status, body)
	}
	var response struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := decodeJSON(body, &response); err != nil {
		return "", err
	}
	if response.AccessToken == "" {
		return "", fmt.Errorf("%w: paypal returned no access token", ErrProvider)
	}
	ttl := time.Duration(response.ExpiresIn) * time.Second
	if response.ExpiresIn <= 0 {
		ttl = 5 * time.Minute
	}
	// Refresh a little early so a request does not start with a token that
	// expires while PayPal is processing it.
	if ttl > time.Minute {
		ttl -= time.Minute
	}
	p.mu.Lock()
	if p.tokens == nil {
		p.tokens = make(map[string]paypalAccessToken)
	}
	p.tokens[cacheKey] = paypalAccessToken{value: response.AccessToken, expiresAt: time.Now().Add(ttl)}
	p.mu.Unlock()
	return response.AccessToken, nil
}

func basicAuth(clientID, secret string) string {
	return base64.StdEncoding.EncodeToString([]byte(clientID + ":" + secret))
}

func paypalHTTPError(operation string, status int, body []byte) error {
	var detail struct {
		Name             string `json:"name"`
		Message          string `json:"message"`
		DebugID          string `json:"debug_id"`
		Error            string `json:"error"`
		ErrorDescription string `json:"error_description"`
	}
	_ = json.Unmarshal(body, &detail)
	message := firstNonEmpty(strings.TrimSpace(detail.Message), strings.TrimSpace(detail.ErrorDescription), strings.TrimSpace(detail.Error))
	if detail.Name != "" && !strings.Contains(message, detail.Name) {
		message = strings.TrimSpace(detail.Name + ": " + message)
	}
	if message == "" {
		return fmt.Errorf("%w: paypal %s status %d", ErrProvider, operation, status)
	}
	if detail.DebugID != "" {
		return fmt.Errorf("%w: paypal %s status %d: %s (debug_id %s)", ErrProvider, operation, status, message, detail.DebugID)
	}
	return fmt.Errorf("%w: paypal %s status %d: %s", ErrProvider, operation, status, message)
}
