package payments

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type paypalProvider struct {
	client  *http.Client
	live    string
	sandbox string

	mu          sync.Mutex
	token       string
	tokenExpiry time.Time
}

func newPayPalProvider(client *http.Client) Provider {
	return &paypalProvider{
		client:  client,
		live:    "https://api-m.paypal.com",
		sandbox: "https://api-m.sandbox.paypal.com",
	}
}

func (p *paypalProvider) ID() string { return ProviderPayPal }

func (p *paypalProvider) SupportsCurrency(currency string) bool { return SupportedCurrency(currency) }

func (p *paypalProvider) base(cfg ProviderConfig) string {
	if cfg.Settings.Sandbox {
		return p.sandbox
	}
	return p.live
}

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
					"return_url":  cfg.ReturnURL,
					"cancel_url":  cfg.ReturnURL,
					"user_action": "PAY_NOW",
				},
			},
		},
	})
	if err != nil {
		return PaymentPayload{}, "", err
	}
	requestID := order.IdempotencyKey
	if requestID == "" {
		requestID = order.ID
	}
	body, status, err := postJSON(ctx, p.client, p.base(cfg)+"/v2/checkout/orders", payload, map[string]string{
		"Authorization":     "Bearer " + token,
		"PayPal-Request-Id": requestID,
	})
	if err != nil {
		return PaymentPayload{}, "", err
	}
	if status < 200 || status >= 300 {
		return PaymentPayload{}, "", fmt.Errorf("%w: paypal status %d", ErrProvider, status)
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
	for _, link := range response.Links {
		if link.Rel == "approve" || link.Rel == "payer-action" {
			approve = link.Href
			break
		}
	}
	if response.ID == "" || approve == "" {
		return PaymentPayload{}, "", fmt.Errorf("%w: paypal returned no approval link", ErrProvider)
	}
	return PaymentPayload{Kind: PayloadRedirect, URL: approve}, response.ID, nil
}

func (p *paypalProvider) VerifyCallback(ctx context.Context, r *http.Request, cfg ProviderConfig) (CallbackResult, error) {
	webhookID := strings.TrimSpace(cfg.Secrets["webhook_id"])
	if webhookID == "" {
		return CallbackResult{}, ErrNotConfigured
	}
	body, err := readLimited(r.Body)
	if err != nil {
		return CallbackResult{}, err
	}
	verifyPayload, _ := json.Marshal(map[string]string{
		"transmission_id":   r.Header.Get("PayPal-Transmission-Id"),
		"transmission_time": r.Header.Get("PayPal-Transmission-Time"),
		"cert_url":          r.Header.Get("PayPal-Cert-Url"),
		"auth_algo":         r.Header.Get("PayPal-Auth-Algo"),
		"transmission_sig":  r.Header.Get("PayPal-Transmission-Sig"),
		"webhook_id":        webhookID,
		"webhook_event":     string(body),
	})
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
			PurchaseUnit []struct {
				CustomID string `json:"custom_id"`
				Amount   struct {
					Value        string `json:"value"`
					CurrencyCode string `json:"currency_code"`
				} `json:"amount"`
			} `json:"purchase_units"`
			Amount struct {
				Value        string `json:"value"`
				CurrencyCode string `json:"currency_code"`
			} `json:"amount"`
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
	customID := event.Resource.CustomID
	amountValue := event.Resource.Amount.Value
	currency := event.Resource.Amount.CurrencyCode
	if len(event.Resource.PurchaseUnit) > 0 {
		if customID == "" {
			customID = event.Resource.PurchaseUnit[0].CustomID
		}
		if amountValue == "" {
			amountValue = event.Resource.PurchaseUnit[0].Amount.Value
			currency = event.Resource.PurchaseUnit[0].Amount.CurrencyCode
		}
	}
	if customID == "" {
		return CallbackResult{}, fmt.Errorf("%w: paypal event has no order reference", ErrProvider)
	}
	paid := event.Type == "PAYMENT.CAPTURE.COMPLETED"
	amount, err := ParseMajorAmount(firstNonEmpty(currency, "CNY"), amountValue)
	if err != nil && amountValue != "" {
		return CallbackResult{}, err
	}
	return CallbackResult{
		OutTradeNo:      customID,
		ProviderOrderID: event.Resource.ID,
		ProviderTradeNo: event.Resource.ID,
		ProviderEventID: event.ID,
		AmountMinor:     amount,
		Currency:        firstNonEmpty(currency, "CNY"),
		Paid:            paid,
		State:           event.Type,
	}, nil
}

func (p *paypalProvider) Query(ctx context.Context, order Order, cfg ProviderConfig) (QueryResult, error) {
	if order.ProviderOrderID == "" {
		return QueryResult{}, fmt.Errorf("%w: paypal order id is missing", ErrProvider)
	}
	token, err := p.accessToken(ctx, cfg)
	if err != nil {
		return QueryResult{}, err
	}
	headers := map[string]string{"Authorization": "Bearer " + token}
	body, status, err := getJSON(ctx, p.client, p.base(cfg)+"/v2/checkout/orders/"+url.PathEscape(order.ProviderOrderID), headers)
	if err != nil {
		return QueryResult{}, err
	}
	if status < 200 || status >= 300 {
		return QueryResult{}, fmt.Errorf("%w: paypal status %d", ErrProvider, status)
	}
	var view paypalOrderView
	if err := decodeJSON(body, &view); err != nil {
		return QueryResult{}, err
	}
	if view.Status == "APPROVED" {
		captureBody, captureStatus, err := postJSON(ctx, p.client, p.base(cfg)+"/v2/checkout/orders/"+url.PathEscape(order.ProviderOrderID)+"/capture", []byte("{}"), headers)
		if err == nil && captureStatus >= 200 && captureStatus < 300 {
			var captured paypalOrderView
			if decodeJSON(captureBody, &captured) == nil {
				view = captured
			}
		}
	}
	return view.result(order), nil
}

type paypalOrderView struct {
	ID            string `json:"id"`
	Status        string `json:"status"`
	PurchaseUnits []struct {
		CustomID string `json:"custom_id"`
		Amount   struct {
			Value        string `json:"value"`
			CurrencyCode string `json:"currency_code"`
		} `json:"amount"`
		Payments struct {
			Captures []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
				Amount struct {
					Value        string `json:"value"`
					CurrencyCode string `json:"currency_code"`
				} `json:"amount"`
			} `json:"captures"`
		} `json:"payments"`
	} `json:"purchase_units"`
}

func (v paypalOrderView) result(order Order) QueryResult {
	out := QueryResult{ProviderOrderID: v.ID, Paid: v.Status == "COMPLETED", State: v.Status}
	if len(v.PurchaseUnits) > 0 {
		unit := v.PurchaseUnits[0]
		out.OutTradeNo = firstNonEmpty(unit.CustomID, order.OutTradeNo)
		out.Currency = firstNonEmpty(unit.Amount.CurrencyCode, order.Currency)
		amount, err := ParseMajorAmount(out.Currency, unit.Amount.Value)
		if err == nil {
			out.AmountMinor = amount
		}
		if len(unit.Payments.Captures) > 0 && unit.Payments.Captures[0].Status == "COMPLETED" {
			out.Paid = true
			out.ProviderTradeNo = unit.Payments.Captures[0].ID
		}
	}
	return out
}

func (p *paypalProvider) Refund(ctx context.Context, order Order, cfg ProviderConfig, amountMinor int64, refundID, reason string) (RefundResult, error) {
	token, err := p.accessToken(ctx, cfg)
	if err != nil {
		return RefundResult{}, err
	}
	headers := map[string]string{"Authorization": "Bearer " + token}
	captureID := order.ProviderTradeNo
	if captureID == "" {
		if order.ProviderOrderID == "" {
			return RefundResult{}, fmt.Errorf("%w: paypal order id is missing", ErrProvider)
		}
		body, status, err := getJSON(ctx, p.client, p.base(cfg)+"/v2/checkout/orders/"+url.PathEscape(order.ProviderOrderID), headers)
		if err != nil {
			return RefundResult{}, err
		}
		if status < 200 || status >= 300 {
			return RefundResult{}, fmt.Errorf("%w: paypal status %d", ErrProvider, status)
		}
		var view paypalOrderView
		if err := decodeJSON(body, &view); err != nil {
			return RefundResult{}, err
		}
		if len(view.PurchaseUnits) > 0 {
			for _, capture := range view.PurchaseUnits[0].Payments.Captures {
				if capture.Status == "COMPLETED" {
					captureID = capture.ID
					break
				}
			}
		}
	}
	if captureID == "" {
		return RefundResult{}, fmt.Errorf("%w: paypal capture id is missing", ErrProvider)
	}
	payload, err := json.Marshal(map[string]any{
		"amount": map[string]string{
			"value":         FormatMajorAmount(order.Currency, amountMinor),
			"currency_code": order.Currency,
		},
		"note_to_payer": reason,
	})
	if err != nil {
		return RefundResult{}, err
	}
	headers["PayPal-Request-Id"] = refundID
	headers["Content-Type"] = "application/json"
	body, status, err := postJSON(ctx, p.client, p.base(cfg)+"/v2/payments/captures/"+url.PathEscape(captureID)+"/refund", payload, headers)
	if err != nil {
		return RefundResult{}, err
	}
	if status < 200 || status >= 300 {
		return RefundResult{}, fmt.Errorf("%w: paypal refund status %d", ErrProvider, status)
	}
	var response struct {
		ID string `json:"id"`
	}
	if err := decodeJSON(body, &response); err != nil {
		return RefundResult{}, err
	}
	return RefundResult{ProviderRefundID: response.ID}, nil
}

func (p *paypalProvider) accessToken(ctx context.Context, cfg ProviderConfig) (string, error) {
	clientID := strings.TrimSpace(cfg.Settings.ClientID)
	secret := strings.TrimSpace(cfg.Secrets["client_secret"])
	if clientID == "" || secret == "" {
		return "", ErrNotConfigured
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && time.Now().Before(p.tokenExpiry.Add(-time.Minute)) {
		return p.token, nil
	}
	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	body, status, err := postForm(ctx, p.client, p.base(cfg)+"/v1/oauth2/token", form, map[string]string{
		"Authorization": "Basic " + basicAuth(clientID, secret),
	})
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("%w: paypal oauth status %d", ErrProvider, status)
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
	p.token = response.AccessToken
	if response.ExpiresIn <= 0 {
		response.ExpiresIn = 300
	}
	p.tokenExpiry = time.Now().Add(time.Duration(response.ExpiresIn) * time.Second)
	return p.token, nil
}

func basicAuth(clientID, secret string) string {
	return base64.StdEncoding.EncodeToString([]byte(clientID + ":" + secret))
}
