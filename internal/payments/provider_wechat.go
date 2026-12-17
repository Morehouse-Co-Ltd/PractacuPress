package payments

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type wechatProvider struct {
	client *http.Client
	base   string
}

func newWeChatProvider(client *http.Client) Provider {
	return &wechatProvider{client: client, base: "https://api.mch.weixin.qq.com"}
}

func (p *wechatProvider) ID() string { return ProviderWeChat }

func (p *wechatProvider) SupportsCurrency(currency string) bool {
	return strings.EqualFold(currency, "CNY")
}

func (p *wechatProvider) Create(ctx context.Context, order Order, cfg ProviderConfig) (PaymentPayload, string, error) {
	privateKey, err := rsaPrivateKeyFromPEM(ensurePEM(cfg.Secrets["private_key"], "PRIVATE KEY"))
	if err != nil {
		return PaymentPayload{}, "", err
	}
	if cfg.Settings.AppID == "" || cfg.Settings.MchID == "" || cfg.Settings.SerialNo == "" {
		return PaymentPayload{}, "", ErrNotConfigured
	}
	scene := strings.ToLower(strings.TrimSpace(cfg.Scene))
	if scene == "" {
		scene = "native"
	}
	request := map[string]any{
		"appid":        cfg.Settings.AppID,
		"mchid":        cfg.Settings.MchID,
		"description":  "Practacu Press " + order.Purpose,
		"out_trade_no": order.OutTradeNo,
		"notify_url":   cfg.NotifyURL,
		"amount": map[string]any{
			"total":    order.AmountMinor,
			"currency": "CNY",
		},
	}
	path := "/v3/pay/transactions/native"
	switch scene {
	case "native":
	case "h5":
		if cfg.PayerIP == "" {
			cfg.PayerIP = "127.0.0.1"
		}
		request["scene_info"] = map[string]any{
			"payer_client_ip": cfg.PayerIP,
			"h5_info":         map[string]string{"type": "Wap"},
		}
		path = "/v3/pay/transactions/h5"
	case "jsapi":
		if cfg.PayerOpenID == "" {
			return PaymentPayload{}, "", ErrOpenIDRequired
		}
		request["payer"] = map[string]string{"openid": cfg.PayerOpenID}
		path = "/v3/pay/transactions/jsapi"
	default:
		return PaymentPayload{}, "", fmt.Errorf("%w: unknown WeChat payment scene", ErrInvalidInput)
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return PaymentPayload{}, "", err
	}
	headers, err := wechatAuthorization(http.MethodPost, path, payload, privateKey, cfg)
	if err != nil {
		return PaymentPayload{}, "", err
	}
	body, status, err := postJSON(ctx, p.client, p.base+path, payload, headers)
	if err != nil {
		return PaymentPayload{}, "", err
	}
	if status < 200 || status >= 300 {
		return PaymentPayload{}, "", fmt.Errorf("%w: wechat status %d", ErrProvider, status)
	}
	var response struct {
		CodeURL  string `json:"code_url"`
		H5URL    string `json:"h5_url"`
		PrepayID string `json:"prepay_id"`
	}
	if err := decodeJSON(body, &response); err != nil {
		return PaymentPayload{}, "", err
	}
	switch scene {
	case "native":
		if response.CodeURL == "" {
			return PaymentPayload{}, "", fmt.Errorf("%w: wechat returned no code_url", ErrProvider)
		}
		return PaymentPayload{Kind: PayloadQR, Value: response.CodeURL}, "", nil
	case "h5":
		if response.H5URL == "" {
			return PaymentPayload{}, "", fmt.Errorf("%w: wechat returned no h5_url", ErrProvider)
		}
		h5URL := response.H5URL
		if cfg.ReturnURL != "" {
			separator := "?"
			if strings.Contains(h5URL, "?") {
				separator = "&"
			}
			h5URL += separator + "redirect_url=" + url.QueryEscape(cfg.ReturnURL)
		}
		return PaymentPayload{Kind: PayloadRedirect, URL: h5URL}, "", nil
	case "jsapi":
		if response.PrepayID == "" {
			return PaymentPayload{}, "", fmt.Errorf("%w: wechat returned no prepay_id", ErrProvider)
		}
		timestamp := strconv.FormatInt(time.Now().Unix(), 10)
		nonceStr, err := nonce()
		if err != nil {
			return PaymentPayload{}, "", err
		}
		packageValue := "prepay_id=" + response.PrepayID
		paySign, err := signRSA2(privateKey, cfg.Settings.AppID+"\n"+timestamp+"\n"+nonceStr+"\n"+packageValue+"\n")
		if err != nil {
			return PaymentPayload{}, "", err
		}
		return PaymentPayload{
			Kind: PayloadWeChatJSAPI,
			Fields: map[string]string{
				"appId":     cfg.Settings.AppID,
				"timeStamp": timestamp,
				"nonceStr":  nonceStr,
				"package":   packageValue,
				"signType":  "RSA",
				"paySign":   paySign,
			},
		}, "", nil
	}
	return PaymentPayload{}, "", fmt.Errorf("%w: unknown WeChat payment scene", ErrInvalidInput)
}

func (p *wechatProvider) VerifyCallback(_ context.Context, r *http.Request, cfg ProviderConfig) (CallbackResult, error) {
	body, err := readLimited(r.Body)
	if err != nil {
		return CallbackResult{}, err
	}
	publicKey, err := rsaPublicKeyFromPEM(ensurePEM(cfg.Secrets["platform_public_key"], "PUBLIC KEY"))
	if err != nil {
		return CallbackResult{}, err
	}
	timestamp := strings.TrimSpace(r.Header.Get("Wechatpay-Timestamp"))
	nonce := strings.TrimSpace(r.Header.Get("Wechatpay-Nonce"))
	signature := strings.TrimSpace(r.Header.Get("Wechatpay-Signature"))
	if timestamp == "" || nonce == "" || signature == "" {
		return CallbackResult{}, ErrSignature
	}
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil {
		return CallbackResult{}, ErrSignature
	}
	if delta := time.Now().Unix() - seconds; delta > 300 || delta < -300 {
		return CallbackResult{}, ErrSignature
	}
	if err := verifyRSA2(publicKey, timestamp+"\n"+nonce+"\n"+string(body)+"\n", signature); err != nil {
		return CallbackResult{}, err
	}
	var event struct {
		ID           string `json:"id"`
		EventType    string `json:"event_type"`
		ResourceType string `json:"resource_type"`
		Resource     struct {
			Algorithm      string `json:"algorithm"`
			Ciphertext     string `json:"ciphertext"`
			Nonce          string `json:"nonce"`
			AssociatedData string `json:"associated_data"`
		} `json:"resource"`
	}
	if err := decodeJSON(body, &event); err != nil {
		return CallbackResult{}, err
	}
	if event.Resource.Ciphertext == "" {
		return CallbackResult{}, fmt.Errorf("%w: wechat notification has no resource", ErrProvider)
	}
	plain, err := wechatDecrypt(event.Resource.Ciphertext, event.Resource.Nonce, event.Resource.AssociatedData, cfg.Secrets["api_v3_key"])
	if err != nil {
		return CallbackResult{}, err
	}
	var payment struct {
		AppID       string `json:"appid"`
		MchID       string `json:"mchid"`
		OutTradeNo  string `json:"out_trade_no"`
		Transaction string `json:"transaction_id"`
		TradeState  string `json:"trade_state"`
		Amount      struct {
			Total    int64  `json:"total"`
			Currency string `json:"currency"`
		} `json:"amount"`
	}
	if err := json.Unmarshal(plain, &payment); err != nil {
		return CallbackResult{}, fmt.Errorf("%w: wechat resource is not JSON", ErrProvider)
	}
	if cfg.Settings.AppID != "" && payment.AppID != "" && payment.AppID != cfg.Settings.AppID {
		return CallbackResult{}, ErrSignature
	}
	if cfg.Settings.MchID != "" && payment.MchID != "" && payment.MchID != cfg.Settings.MchID {
		return CallbackResult{}, ErrSignature
	}
	return CallbackResult{
		OutTradeNo:      payment.OutTradeNo,
		ProviderTradeNo: payment.Transaction,
		ProviderEventID: event.ID,
		AmountMinor:     payment.Amount.Total,
		Currency:        firstNonEmpty(payment.Amount.Currency, "CNY"),
		Paid:            payment.TradeState == "SUCCESS",
		State:           payment.TradeState,
	}, nil
}

func (p *wechatProvider) Query(ctx context.Context, order Order, cfg ProviderConfig) (QueryResult, error) {
	privateKey, err := rsaPrivateKeyFromPEM(ensurePEM(cfg.Secrets["private_key"], "PRIVATE KEY"))
	if err != nil {
		return QueryResult{}, err
	}
	path := "/v3/pay/transactions/out-trade-no/" + order.OutTradeNo + "?mchid=" + cfg.Settings.MchID
	headers, err := wechatAuthorization(http.MethodGet, path, nil, privateKey, cfg)
	if err != nil {
		return QueryResult{}, err
	}
	body, status, err := getJSON(ctx, p.client, p.base+path, headers)
	if err != nil {
		return QueryResult{}, err
	}
	if status < 200 || status >= 300 {
		return QueryResult{}, fmt.Errorf("%w: wechat status %d", ErrProvider, status)
	}
	var payment struct {
		OutTradeNo  string `json:"out_trade_no"`
		Transaction string `json:"transaction_id"`
		TradeState  string `json:"trade_state"`
		Amount      struct {
			Total    int64  `json:"total"`
			Currency string `json:"currency"`
		} `json:"amount"`
	}
	if err := decodeJSON(body, &payment); err != nil {
		return QueryResult{}, err
	}
	return QueryResult{
		OutTradeNo:      payment.OutTradeNo,
		ProviderTradeNo: payment.Transaction,
		AmountMinor:     payment.Amount.Total,
		Currency:        firstNonEmpty(payment.Amount.Currency, "CNY"),
		Paid:            payment.TradeState == "SUCCESS",
		State:           payment.TradeState,
	}, nil
}

func (p *wechatProvider) Refund(ctx context.Context, order Order, cfg ProviderConfig, amountMinor int64, refundID, reason string) (RefundResult, error) {
	privateKey, err := rsaPrivateKeyFromPEM(ensurePEM(cfg.Secrets["private_key"], "PRIVATE KEY"))
	if err != nil {
		return RefundResult{}, err
	}
	body, err := json.Marshal(map[string]any{
		"out_trade_no":  order.OutTradeNo,
		"out_refund_no": refundID,
		"reason":        reason,
		"amount": map[string]any{
			"refund":   amountMinor,
			"total":    order.AmountMinor,
			"currency": "CNY",
		},
	})
	if err != nil {
		return RefundResult{}, err
	}
	path := "/v3/refund/domestic/refunds"
	headers, err := wechatAuthorization(http.MethodPost, path, body, privateKey, cfg)
	if err != nil {
		return RefundResult{}, err
	}
	responseBody, status, err := postJSON(ctx, p.client, p.base+path, body, headers)
	if err != nil {
		return RefundResult{}, err
	}
	if status < 200 || status >= 300 {
		return RefundResult{}, fmt.Errorf("%w: wechat refund status %d", ErrProvider, status)
	}
	var response struct {
		RefundID string `json:"refund_id"`
		Status   string `json:"status"`
	}
	if err := decodeJSON(responseBody, &response); err != nil {
		return RefundResult{}, err
	}
	return RefundResult{ProviderRefundID: response.RefundID}, nil
}

func wechatAuthorization(method, pathWithQuery string, body []byte, key *rsa.PrivateKey, cfg ProviderConfig) (map[string]string, error) {
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	nonce, err := nonce()
	if err != nil {
		return nil, err
	}
	canonical := method + "\n" + pathWithQuery + "\n" + timestamp + "\n" + nonce + "\n" + string(body) + "\n"
	signature, err := signRSA2(key, canonical)
	if err != nil {
		return nil, err
	}
	authorization := fmt.Sprintf(
		`WECHATPAY2-SHA256-RSA2048 mchid="%s",nonce_str="%s",signature="%s",timestamp="%s",serial_no="%s"`,
		cfg.Settings.MchID, nonce, signature, timestamp, cfg.Settings.SerialNo,
	)
	return map[string]string{"Authorization": authorization}, nil
}

func wechatDecrypt(ciphertext, nonce, associatedData, apiV3Key string) ([]byte, error) {
	key := []byte(strings.TrimSpace(apiV3Key))
	if len(key) != 32 {
		return nil, fmt.Errorf("%w: wechat api_v3_key must be 32 bytes", ErrNotConfigured)
	}
	raw, err := base64.StdEncoding.DecodeString(ciphertext)
	if err != nil {
		return nil, fmt.Errorf("%w: wechat resource ciphertext is not base64", ErrProvider)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, []byte(nonce), raw, []byte(associatedData))
	if err != nil {
		return nil, ErrSignature
	}
	return plain, nil
}
