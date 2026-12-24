package payments

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	wechatAPIBase            = "https://api.mch.weixin.qq.com"
	wechatMaxDescriptionRune = 127

	wechatNativeOrderPath = "/v3/pay/transactions/native"
	wechatH5OrderPath     = "/v3/pay/transactions/h5"
	wechatJSAPIOrderPath  = "/v3/pay/transactions/jsapi"
	wechatQueryOrderPath  = "/v3/pay/transactions/out-trade-no/"
	wechatRefundPath      = "/v3/refund/domestic/refunds"
)

type wechatProvider struct {
	client *http.Client
	base   string
	logger *slog.Logger
}

func newWeChatProvider(client *http.Client) Provider {
	return &wechatProvider{client: client, base: wechatAPIBase}
}

// setLogger lets the service attach its structured logger so every APIv3
// response records WeChat's Request-ID for troubleshooting.
func (p *wechatProvider) setLogger(logger *slog.Logger) {
	p.logger = logger
}

func (p *wechatProvider) ID() string { return ProviderWeChat }

func (p *wechatProvider) SupportsCurrency(currency string) bool {
	return strings.EqualFold(currency, "CNY")
}

// wechatTransaction is the order payload returned by the APIv3 query endpoint
// and decrypted from a payment notification.
type wechatTransaction struct {
	AppID         string `json:"appid"`
	MchID         string `json:"mchid"`
	OutTradeNo    string `json:"out_trade_no"`
	TransactionID string `json:"transaction_id"`
	TradeType     string `json:"trade_type"`
	TradeState    string `json:"trade_state"`
	Amount        struct {
		Total    int64  `json:"total"`
		Currency string `json:"currency"`
	} `json:"amount"`
}

// Create implements the three direct-merchant APIv3 order products.
func (p *wechatProvider) Create(ctx context.Context, order Order, cfg ProviderConfig) (PaymentPayload, string, error) {
	privateKey, err := wechatPrivateKey(cfg)
	if err != nil {
		return PaymentPayload{}, "", err
	}
	if cfg.Settings.AppID == "" || cfg.Settings.MchID == "" || cfg.Settings.SerialNo == "" {
		return PaymentPayload{}, "", ErrNotConfigured
	}
	if order.AmountMinor <= 0 || strings.TrimSpace(order.OutTradeNo) == "" {
		return PaymentPayload{}, "", fmt.Errorf("%w: invalid WeChat order", ErrInvalidInput)
	}
	scene := strings.ToLower(strings.TrimSpace(cfg.Scene))
	if scene == "" {
		scene = configuredWeChatScene(cfg.Settings)
	}
	if scene == "" {
		scene = WeChatSceneNative
	}
	if scene != WeChatSceneNative && scene != WeChatSceneH5 && scene != WeChatSceneJSAPI {
		return PaymentPayload{}, "", fmt.Errorf("%w: unknown WeChat payment scene %q", ErrInvalidInput, scene)
	}
	if scene == WeChatSceneJSAPI && order.ExpiresAt.IsZero() {
		return PaymentPayload{}, "", fmt.Errorf("%w: WeChat JSAPI requires time_expire", ErrInvalidInput)
	}
	if selected := configuredWeChatScene(cfg.Settings); selected != "" && selected != scene {
		return PaymentPayload{}, "", ErrNotConfigured
	}

	amountCurrency := strings.ToUpper(strings.TrimSpace(order.Currency))
	if amountCurrency == "" {
		amountCurrency = "CNY"
	}
	request := map[string]any{
		"appid":        cfg.Settings.AppID,
		"mchid":        cfg.Settings.MchID,
		"description":  wechatDescription(order),
		"out_trade_no": order.OutTradeNo,
		"notify_url":   cfg.NotifyURL,
		"amount": map[string]any{
			"total":    order.AmountMinor,
			"currency": amountCurrency,
		},
	}
	// The JSAPI guide requires time_expire. Sending it for all three products
	// also keeps the browser's payment window in sync with the local order TTL.
	if !order.ExpiresAt.IsZero() {
		request["time_expire"] = order.ExpiresAt.UTC().Format(time.RFC3339)
	}

	path := ""
	switch scene {
	case WeChatSceneNative:
		path = wechatNativeOrderPath
	case WeChatSceneH5:
		payerIP := strings.TrimSpace(cfg.PayerIP)
		ip := net.ParseIP(payerIP)
		if !isUsableWeChatPayerIP(ip) {
			return PaymentPayload{}, "", fmt.Errorf("%w: WeChat H5 requires the payer's real client IP", ErrInvalidInput)
		}
		request["scene_info"] = map[string]any{
			"payer_client_ip": payerIP,
			"h5_info":         map[string]string{"type": "Wap"},
		}
		path = wechatH5OrderPath
	case WeChatSceneJSAPI:
		if strings.TrimSpace(cfg.PayerOpenID) == "" {
			return PaymentPayload{}, "", ErrOpenIDRequired
		}
		request["payer"] = map[string]string{"openid": strings.TrimSpace(cfg.PayerOpenID)}
		path = wechatJSAPIOrderPath
	}

	payload, err := json.Marshal(request)
	if err != nil {
		return PaymentPayload{}, "", err
	}
	body, status, requestID, err := p.request(ctx, http.MethodPost, path, payload, privateKey, cfg)
	if err != nil {
		return PaymentPayload{}, "", err
	}
	if err := wechatAcceptResponse(status, body, requestID); err != nil {
		return PaymentPayload{}, "", err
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
	case WeChatSceneNative:
		if response.CodeURL == "" {
			return PaymentPayload{}, "", fmt.Errorf("%w: wechat returned no code_url", ErrProvider)
		}
		return PaymentPayload{Kind: PayloadQR, Value: response.CodeURL}, "", nil
	case WeChatSceneH5:
		if response.H5URL == "" {
			return PaymentPayload{}, "", fmt.Errorf("%w: wechat returned no h5_url", ErrProvider)
		}
		h5URL := response.H5URL
		if cfg.ReturnURL != "" {
			separator := "?"
			if strings.Contains(h5URL, "?") {
				separator = "&"
			}
			// Only append redirect_url to the untouched h5_url. Its complete
			// value is URL encoded, as required by the H5 invocation guide.
			h5URL += separator + "redirect_url=" + url.QueryEscape(cfg.ReturnURL)
		}
		return PaymentPayload{Kind: PayloadRedirect, URL: h5URL}, "", nil
	case WeChatSceneJSAPI:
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

func wechatDescription(order Order) string {
	description := strings.TrimSpace("Practacu Press " + order.Purpose)
	runes := []rune(description)
	if len(runes) > wechatMaxDescriptionRune {
		description = string(runes[:wechatMaxDescriptionRune])
	}
	return description
}

// VerifyCallback validates the WeChat signature over the exact request body,
// checks the merchant/app identity and decrypts only an AES-256-GCM encrypted
// transaction notification with the APIv3 key.
func (p *wechatProvider) VerifyCallback(_ context.Context, r *http.Request, cfg ProviderConfig) (CallbackResult, error) {
	body, err := readLimited(r.Body)
	if err != nil {
		return CallbackResult{}, err
	}
	if err := wechatVerifySignature(r.Header, body, cfg, time.Now()); err != nil {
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
			OriginalType   string `json:"original_type"`
		} `json:"resource"`
	}
	if err := decodeJSON(body, &event); err != nil {
		return CallbackResult{}, err
	}
	if event.EventType != "TRANSACTION.SUCCESS" || event.ResourceType != "encrypt-resource" ||
		event.Resource.OriginalType != "transaction" || event.Resource.Algorithm != "AEAD_AES_256_GCM" {
		return CallbackResult{}, fmt.Errorf("%w: unsupported WeChat payment notification", ErrProvider)
	}
	if event.Resource.Ciphertext == "" || event.Resource.Nonce == "" {
		return CallbackResult{}, fmt.Errorf("%w: wechat notification has no encrypted resource", ErrProvider)
	}
	plain, err := wechatDecrypt(event.Resource.Ciphertext, event.Resource.Nonce, event.Resource.AssociatedData, cfg.Secrets["api_v3_key"])
	if err != nil {
		return CallbackResult{}, err
	}
	var payment wechatTransaction
	if err := json.Unmarshal(plain, &payment); err != nil {
		return CallbackResult{}, fmt.Errorf("%w: wechat resource is not JSON", ErrProvider)
	}
	if payment.AppID == "" || payment.AppID != cfg.Settings.AppID {
		return CallbackResult{}, fmt.Errorf("%w: wechat notification appid does not match", ErrProvider)
	}
	if payment.MchID == "" || payment.MchID != cfg.Settings.MchID {
		return CallbackResult{}, fmt.Errorf("%w: wechat notification mchid does not match", ErrProvider)
	}
	if strings.TrimSpace(payment.OutTradeNo) == "" || strings.TrimSpace(payment.TransactionID) == "" || payment.Amount.Total <= 0 {
		return CallbackResult{}, fmt.Errorf("%w: incomplete WeChat transaction notification", ErrProvider)
	}
	return CallbackResult{
		OutTradeNo:      payment.OutTradeNo,
		ProviderTradeNo: payment.TransactionID,
		ProviderEventID: event.ID,
		AmountMinor:     payment.Amount.Total,
		Currency:        firstNonEmpty(payment.Amount.Currency, "CNY"),
		Paid:            payment.TradeState == "SUCCESS",
		State:           payment.TradeState,
	}, nil
}

// Query asks WeChat for the order status. Only a verified
// trade_state=SUCCESS response can settle an order.
func (p *wechatProvider) Query(ctx context.Context, order Order, cfg ProviderConfig) (QueryResult, error) {
	privateKey, err := wechatPrivateKey(cfg)
	if err != nil {
		return QueryResult{}, err
	}
	if strings.TrimSpace(order.OutTradeNo) == "" || cfg.Settings.MchID == "" {
		return QueryResult{}, fmt.Errorf("%w: incomplete WeChat query", ErrInvalidInput)
	}
	query := url.Values{}
	query.Set("mchid", cfg.Settings.MchID)
	path := wechatQueryOrderPath + url.PathEscape(order.OutTradeNo) + "?" + query.Encode()
	body, status, requestID, err := p.request(ctx, http.MethodGet, path, nil, privateKey, cfg)
	if err != nil {
		return QueryResult{}, err
	}
	if err := wechatAcceptResponse(status, body, requestID); err != nil {
		return QueryResult{}, err
	}
	var payment wechatTransaction
	if err := decodeJSON(body, &payment); err != nil {
		return QueryResult{}, err
	}
	if payment.AppID != cfg.Settings.AppID || payment.MchID != cfg.Settings.MchID ||
		payment.OutTradeNo != order.OutTradeNo {
		return QueryResult{}, fmt.Errorf("%w: wechat query identity does not match the local order", ErrProvider)
	}
	return QueryResult{
		OutTradeNo:      payment.OutTradeNo,
		ProviderOrderID: payment.TransactionID,
		ProviderTradeNo: payment.TransactionID,
		AmountMinor:     payment.Amount.Total,
		Currency:        firstNonEmpty(payment.Amount.Currency, "CNY"),
		Paid:            payment.TradeState == "SUCCESS",
		State:           payment.TradeState,
	}, nil
}

func (p *wechatProvider) Refund(ctx context.Context, order Order, cfg ProviderConfig, amountMinor int64, refundID, reason string) (RefundResult, error) {
	privateKey, err := wechatPrivateKey(cfg)
	if err != nil {
		return RefundResult{}, err
	}
	if amountMinor <= 0 || amountMinor > order.AmountMinor || strings.TrimSpace(order.OutTradeNo) == "" || strings.TrimSpace(refundID) == "" {
		return RefundResult{}, fmt.Errorf("%w: invalid WeChat refund", ErrInvalidInput)
	}
	currency := strings.ToUpper(strings.TrimSpace(order.Currency))
	if currency == "" {
		currency = "CNY"
	}
	if currency != "CNY" {
		return RefundResult{}, ErrCurrencyUnsupported
	}
	request := map[string]any{
		"out_trade_no":  order.OutTradeNo,
		"out_refund_no": refundID,
		"amount": map[string]any{
			"refund":   amountMinor,
			"total":    order.AmountMinor,
			"currency": currency,
		},
	}
	if value := strings.TrimSpace(reason); value != "" {
		request["reason"] = value
	}
	body, err := json.Marshal(request)
	if err != nil {
		return RefundResult{}, err
	}
	responseBody, status, requestID, err := p.request(ctx, http.MethodPost, wechatRefundPath, body, privateKey, cfg)
	if err != nil {
		return RefundResult{}, err
	}
	if err := wechatAcceptResponse(status, responseBody, requestID); err != nil {
		return RefundResult{}, err
	}
	var response struct {
		RefundID string `json:"refund_id"`
		Status   string `json:"status"`
	}
	if err := decodeJSON(responseBody, &response); err != nil {
		return RefundResult{}, err
	}
	if response.RefundID == "" {
		return RefundResult{}, fmt.Errorf("%w: wechat refund returned no refund_id", ErrProvider)
	}
	return RefundResult{ProviderRefundID: response.RefundID}, nil
}

// Close closes an unpaid order. It is intentionally optional in the Provider
// interface so providers without a close-order API keep their existing shape.
func (p *wechatProvider) Close(ctx context.Context, order Order, cfg ProviderConfig) error {
	privateKey, err := wechatPrivateKey(cfg)
	if err != nil {
		return err
	}
	if strings.TrimSpace(order.OutTradeNo) == "" || cfg.Settings.MchID == "" {
		return fmt.Errorf("%w: incomplete WeChat close request", ErrInvalidInput)
	}
	body, err := json.Marshal(map[string]string{"mchid": cfg.Settings.MchID})
	if err != nil {
		return err
	}
	path := wechatQueryOrderPath + url.PathEscape(order.OutTradeNo) + "/close"
	responseBody, status, requestID, err := p.request(ctx, http.MethodPost, path, body, privateKey, cfg)
	if err != nil {
		return err
	}
	return wechatAcceptResponse(status, responseBody, requestID)
}

// H5下单的 scene_info.payer_client_ip 必须是用户真实公网客户端 IP。
// Loopback, private/LAN, link-local, multicast and unspecified addresses cannot
// be used: WeChat rejects them or they make the transaction's IP appear as the
// merchant server.
func isUsableWeChatPayerIP(ip net.IP) bool {
	return ip != nil && ip.IsGlobalUnicast() && !ip.IsPrivate() && !ip.IsLoopback() &&
		!ip.IsUnspecified() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() &&
		!ip.IsInterfaceLocalMulticast() && !ip.IsMulticast()
}
