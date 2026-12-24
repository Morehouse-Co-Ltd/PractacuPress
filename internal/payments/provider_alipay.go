package payments

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Alipay open-platform constants. Every value comes from the official product
// documentation: the four payment products differ only in the gateway method,
// the sales product code and the way the buyer is handed over to the cashier.
const (
	alipayGatewayProduction = "https://openapi.alipay.com/gateway.do"
	alipayGatewaySandbox    = "https://openapi-sandbox.dl.alipaydev.com/gateway.do"

	// 支付宝网页授权（获取买家 user_id，用于 JSAPI 支付）。
	alipayAuthorizeProduction = "https://openauth.alipay.com/oauth2/publicAppAuthorize.htm"
	alipayAuthorizeSandbox    = "https://openauth-sandbox.dl.alipaydev.com/oauth2/publicAppAuthorize.htm"

	// 电脑网站支付：统一收单下单并支付页面接口。
	alipayMethodPagePay = "alipay.trade.page.pay"
	// 手机网站支付：统一收单下单并支付页面接口（无线）。
	alipayMethodWAPPay = "alipay.trade.wap.pay"
	// 当面付 · 付款码支付：统一收单交易支付接口。
	alipayMethodPay = "alipay.trade.pay"
	// JSAPI 支付：统一收单交易创建接口。
	alipayMethodCreate = "alipay.trade.create"
	// 统一收单交易查询接口。
	alipayMethodQuery = "alipay.trade.query"
	// 统一收单交易退款接口。
	alipayMethodRefund = "alipay.trade.refund"
	// 退款查询接口：退款响应的 fund_change 不为 Y 时进一步确认资金变化。
	alipayMethodRefundQuery = "alipay.trade.fastpay.refund.query"
	// 未支付交易关闭 / 撤销接口：网站支付用 close，当面付预下单用 cancel。
	alipayMethodClose  = "alipay.trade.close"
	alipayMethodCancel = "alipay.trade.cancel"
	// 授权换取访问令牌接口。
	alipayMethodOAuthToken = "alipay.system.oauth.token"

	// 销售产品码。
	alipayProductPage      = "FAST_INSTANT_TRADE_PAY"
	alipayProductWAP       = "QUICK_WAP_WAY"
	alipayProductFace      = "FACE_TO_FACE_PAYMENT"
	alipayProductJSAPI     = "JSAPI_PAY"
	alipayFaceSceneBarCode = "bar_code"

	alipaySignTypeRSA2 = "RSA2"
	alipaySubjectLimit = 256
	alipaySubjectTitle = "Practacu Press"
)

type alipayProvider struct {
	client           *http.Client
	base             string
	sandboxBase      string
	authorizeBase    string
	authorizeSandbox string
}

func newAlipayProvider(client *http.Client) Provider {
	return &alipayProvider{
		client:           client,
		base:             alipayGatewayProduction,
		sandboxBase:      alipayGatewaySandbox,
		authorizeBase:    alipayAuthorizeProduction,
		authorizeSandbox: alipayAuthorizeSandbox,
	}
}

func (p *alipayProvider) ID() string { return ProviderAlipay }

func (p *alipayProvider) SupportsCurrency(currency string) bool {
	return strings.EqualFold(currency, "CNY")
}

// Create starts one of the four official Alipay products.
//
//   - 电脑网站支付 / 手机网站支付 are page-jump APIs: the merchant signs the
//     request and the browser POSTs it to the gateway, so the payload is a form.
//   - 当面付 · 付款码支付 is a two-step system-call flow: Create returns a form
//     prompt for the buyer's one-time payment code; PayFace then calls
//     alipay.trade.pay with that auth_code and scene=bar_code.
//   - JSAPI 支付 is a system-call API too: the server calls alipay.trade.create
//     with the authorized buyer and returns the trade_no the Alipay client needs
//     to open its own cashier.
func (p *alipayProvider) Create(ctx context.Context, order Order, cfg ProviderConfig) (PaymentPayload, string, error) {
	privateKey, err := rsaPrivateKeyFromPEM(ensurePEM(cfg.Secrets["private_key"], "PRIVATE KEY"))
	if err != nil {
		return PaymentPayload{}, "", err
	}
	appID := strings.TrimSpace(cfg.Settings.AppID)
	if appID == "" {
		return PaymentPayload{}, "", ErrNotConfigured
	}
	if order.AmountMinor <= 0 || strings.TrimSpace(order.OutTradeNo) == "" {
		return PaymentPayload{}, "", fmt.Errorf("%w: invalid Alipay order", ErrInvalidInput)
	}
	switch alipaySceneOf(cfg) {
	case AlipayScenePage:
		return p.createForm(order, cfg, privateKey, alipayMethodPagePay, alipayProductPage)
	case AlipaySceneWAP:
		return p.createForm(order, cfg, privateKey, alipayMethodWAPPay, alipayProductWAP)
	case AlipaySceneFace:
		return PaymentPayload{Kind: PayloadAlipayFace}, "", nil
	case AlipaySceneJSAPI:
		return p.createJSAPI(ctx, order, cfg, privateKey)
	default:
		return PaymentPayload{}, "", fmt.Errorf("%w: unknown Alipay payment scene", ErrInvalidInput)
	}
}

// createForm builds the signed page-jump request for 电脑网站支付 and 手机网站支付.
// The gateway answers with its own cashier page, so the payload only carries the
// form fields the browser has to POST.
func (p *alipayProvider) createForm(
	order Order,
	cfg ProviderConfig,
	privateKey *rsa.PrivateKey,
	method, productCode string,
) (PaymentPayload, string, error) {
	biz := alipayBaseBiz(order, productCode, true)
	if method == alipayMethodWAPPay && strings.TrimSpace(cfg.ReturnURL) != "" {
		// 用户付款中途退出返回商户网站的地址。
		biz["quit_url"] = cfg.ReturnURL
	}
	params, err := alipaySignedParams(
		privateKey,
		strings.TrimSpace(cfg.Settings.AppID),
		method, cfg.NotifyURL, cfg.ReturnURL, biz,
	)
	if err != nil {
		return PaymentPayload{}, "", err
	}
	return PaymentPayload{
		Kind:   PayloadForm,
		Action: p.gateway(cfg),
		Method: http.MethodPost,
		Fields: params,
	}, "", nil
}

// PayFace submits the buyer's one-time Alipay payment code for 当面付 · 付款码支付.
// The code is received from the cashier's scanner or manual entry and must never
// be logged or persisted. 10000 means the request succeeded but the final state
// still has to be checked with alipay.trade.query; 10003 means the buyer is
// being asked to enter a password, so the order stays pending for polling.
func (p *alipayProvider) PayFace(
	ctx context.Context,
	order Order,
	cfg ProviderConfig,
	authCode string,
) (string, error) {
	privateKey, err := rsaPrivateKeyFromPEM(ensurePEM(cfg.Secrets["private_key"], "PRIVATE KEY"))
	if err != nil {
		return "", err
	}
	authCode = strings.TrimSpace(authCode)
	if authCode == "" || len([]rune(authCode)) > 256 {
		return "", fmt.Errorf("%w: Alipay face-to-face payment requires a valid auth_code", ErrInvalidInput)
	}
	biz := alipayBaseBiz(order, alipayProductFace, false)
	biz["auth_code"] = authCode
	biz["scene"] = alipayFaceSceneBarCode
	if seller := strings.TrimSpace(cfg.Settings.AlipaySellerID); seller != "" {
		biz["seller_id"] = seller
	}
	if store := strings.TrimSpace(cfg.Settings.AlipayStoreID); store != "" {
		biz["store_id"] = store
	}
	if terminal := strings.TrimSpace(cfg.Settings.AlipayTerminalID); terminal != "" {
		biz["terminal_id"] = terminal
	}
	node, err := p.call(ctx, cfg, privateKey, alipayMethodPay, cfg.NotifyURL, biz)
	if err != nil {
		return "", err
	}
	var response struct {
		Code       string `json:"code"`
		Msg        string `json:"msg"`
		SubCode    string `json:"sub_code"`
		SubMsg     string `json:"sub_msg"`
		OutTradeNo string `json:"out_trade_no"`
		TradeNo    string `json:"trade_no"`
	}
	if err := decodeJSON(node, &response); err != nil {
		return "", err
	}
	if response.Code != "10000" && response.Code != "10003" {
		return "", fmt.Errorf("%w: alipay trade pay %s %s", ErrProvider, response.Code, alipayErrorText(response.Code, response.Msg, response.SubCode, response.SubMsg))
	}
	if response.OutTradeNo != "" && response.OutTradeNo != order.OutTradeNo {
		return "", fmt.Errorf("%w: alipay trade pay returned another order", ErrProvider)
	}
	return strings.TrimSpace(response.TradeNo), nil
}

// createJSAPI calls alipay.trade.create for a buyer that already authorized the
// merchant. The returned trade_no is what Alipay's my.tradePay JSAPI needs to
// open the cashier inside the Alipay mini program.
func (p *alipayProvider) createJSAPI(
	ctx context.Context,
	order Order,
	cfg ProviderConfig,
	privateKey *rsa.PrivateKey,
) (PaymentPayload, string, error) {
	buyerID := strings.TrimSpace(cfg.PayerOpenID)
	if buyerID == "" {
		return PaymentPayload{}, "", ErrAlipayUserIDRequired
	}
	biz := alipayBaseBiz(order, alipayProductJSAPI, true)
	// buyer_id 与 buyer_open_id 二选一；这里使用网页授权换到的 user_id。
	biz["buyer_id"] = buyerID
	// alipay.trade.create 将 op_app_id 列为必选。未单独填写的应用本身
	// 通常就是小程序应用（也是唤起收银台的小程序），因此以 app_id 兜底。
	opAppID := strings.TrimSpace(cfg.Settings.AlipayOpAppID)
	if opAppID == "" {
		opAppID = strings.TrimSpace(cfg.Settings.AppID)
	}
	biz["op_app_id"] = opAppID
	if seller := strings.TrimSpace(cfg.Settings.AlipaySellerID); seller != "" {
		biz["seller_id"] = seller
	}
	node, err := p.call(ctx, cfg, privateKey, alipayMethodCreate, cfg.NotifyURL, biz)
	if err != nil {
		return PaymentPayload{}, "", err
	}
	var response struct {
		Code       string `json:"code"`
		Msg        string `json:"msg"`
		SubCode    string `json:"sub_code"`
		SubMsg     string `json:"sub_msg"`
		OutTradeNo string `json:"out_trade_no"`
		TradeNo    string `json:"trade_no"`
	}
	if err := decodeJSON(node, &response); err != nil {
		return PaymentPayload{}, "", err
	}
	tradeNo := strings.TrimSpace(response.TradeNo)
	if response.Code != "10000" || tradeNo == "" {
		return PaymentPayload{}, "", fmt.Errorf("%w: alipay trade create %s %s", ErrProvider, response.Code, alipayErrorText(response.Code, response.Msg, response.SubCode, response.SubMsg))
	}
	return PaymentPayload{Kind: PayloadAlipayJSAPI, Value: tradeNo}, tradeNo, nil
}

// VerifyCallback validates an asynchronous notification. Alipay signs every
// notification with the merchant's Alipay public key over all parameters except
// sign and sign_type, sorted by key, so nothing in the body is trusted before
// that check passes.
func (p *alipayProvider) VerifyCallback(_ context.Context, r *http.Request, cfg ProviderConfig) (CallbackResult, error) {
	values, err := formValues(r)
	if err != nil {
		return CallbackResult{}, err
	}
	publicKey, err := rsaPublicKeyFromPEM(ensurePEM(cfg.Secrets["public_key"], "PUBLIC KEY"))
	if err != nil {
		return CallbackResult{}, err
	}
	flat := make(map[string]string, len(values))
	for name := range values {
		flat[name] = values.Get(name)
	}
	signature := strings.TrimSpace(flat["sign"])
	if signature == "" {
		return CallbackResult{}, ErrSignature
	}
	canonical := alipayCanonicalWithout(flat, "sign", "sign_type")
	// 异步通知携带 sign_type（RSA 或 RSA2）；缺失时按商户配置的算法验签。
	if signType := strings.ToUpper(strings.TrimSpace(flat["sign_type"])); signType != "" && signType != alipaySignTypeRSA2 {
		return CallbackResult{}, ErrSignature
	}
	if err := alipayVerifySignature(publicKey, canonical, signature); err != nil {
		return CallbackResult{}, err
	}
	// 验签通过后仍需核对通知属于本应用、收款账户正确。
	if appID := strings.TrimSpace(flat["app_id"]); appID == "" || appID != strings.TrimSpace(cfg.Settings.AppID) {
		return CallbackResult{}, ErrSignature
	}
	if seller := strings.TrimSpace(cfg.Settings.AlipaySellerID); seller != "" {
		if notified := strings.TrimSpace(flat["seller_id"]); notified != seller {
			return CallbackResult{}, ErrSignature
		}
	}
	outTradeNo := strings.TrimSpace(flat["out_trade_no"])
	if outTradeNo == "" {
		return CallbackResult{}, fmt.Errorf("%w: notification has no out_trade_no", ErrInvalidInput)
	}
	state := strings.TrimSpace(flat["trade_status"])
	result := CallbackResult{
		OutTradeNo:      outTradeNo,
		ProviderTradeNo: strings.TrimSpace(flat["trade_no"]),
		ProviderEventID: strings.TrimSpace(flat["notify_id"]),
		Currency:        "CNY",
		Paid:            state == "TRADE_SUCCESS" || state == "TRADE_FINISHED",
		State:           state,
	}
	// 交易未支付时通知里没有金额，此时按未支付处理即可。
	if strings.TrimSpace(flat["total_amount"]) == "" {
		return result, nil
	}
	amount, err := ParseMajorAmount("CNY", flat["total_amount"])
	if err != nil {
		return CallbackResult{}, err
	}
	result.AmountMinor = amount
	return result, nil
}

// Query asks alipay.trade.query for the authoritative trade state. It is the
// fallback the documentation requires whenever an asynchronous notification was
// lost, and the source of truth behind the browser return page.
func (p *alipayProvider) Query(ctx context.Context, order Order, cfg ProviderConfig) (QueryResult, error) {
	privateKey, err := rsaPrivateKeyFromPEM(ensurePEM(cfg.Secrets["private_key"], "PRIVATE KEY"))
	if err != nil {
		return QueryResult{}, err
	}
	node, err := p.call(ctx, cfg, privateKey, alipayMethodQuery, "", map[string]any{
		"out_trade_no": order.OutTradeNo,
	})
	if err != nil {
		return QueryResult{}, err
	}
	var response struct {
		Code        string `json:"code"`
		Msg         string `json:"msg"`
		SubCode     string `json:"sub_code"`
		SubMsg      string `json:"sub_msg"`
		OutTradeNo  string `json:"out_trade_no"`
		TradeNo     string `json:"trade_no"`
		TradeStatus string `json:"trade_status"`
		TotalAmount string `json:"total_amount"`
	}
	if err := decodeJSON(node, &response); err != nil {
		return QueryResult{}, err
	}
	if response.Code != "10000" {
		// ACQ.TRADE_NOT_EXIST means the buyer never opened the cashier. The order
		// is simply unpaid; anything else is a gateway failure worth reporting.
		if response.SubCode == "ACQ.TRADE_NOT_EXIST" {
			return QueryResult{
				OutTradeNo:  order.OutTradeNo,
				AmountMinor: order.AmountMinor,
				Currency:    order.Currency,
				Paid:        false,
				State:       "NOTPAY",
			}, nil
		}
		return QueryResult{}, fmt.Errorf("%w: alipay query %s %s", ErrProvider, response.Code, alipayErrorText(response.Code, response.Msg, response.SubCode, response.SubMsg))
	}
	paid := response.TradeStatus == "TRADE_SUCCESS" || response.TradeStatus == "TRADE_FINISHED"
	amountMinor := order.AmountMinor
	if strings.TrimSpace(response.TotalAmount) != "" {
		parsed, err := ParseMajorAmount("CNY", response.TotalAmount)
		if err != nil {
			return QueryResult{}, err
		}
		amountMinor = parsed
	}
	return QueryResult{
		OutTradeNo:      firstNonEmpty(response.OutTradeNo, order.OutTradeNo),
		ProviderTradeNo: strings.TrimSpace(response.TradeNo),
		AmountMinor:     amountMinor,
		Currency:        "CNY",
		Paid:            paid,
		State:           response.TradeStatus,
	}, nil
}

// Refund calls alipay.trade.refund. out_request_no makes the call idempotent, so
// a retried refund never returns the money twice.
func (p *alipayProvider) Refund(
	ctx context.Context,
	order Order,
	cfg ProviderConfig,
	amountMinor int64,
	refundID, reason string,
) (RefundResult, error) {
	privateKey, err := rsaPrivateKeyFromPEM(ensurePEM(cfg.Secrets["private_key"], "PRIVATE KEY"))
	if err != nil {
		return RefundResult{}, err
	}
	biz := map[string]any{
		"out_trade_no":   order.OutTradeNo,
		"refund_amount":  FormatMajorAmount(order.Currency, amountMinor),
		"out_request_no": refundID,
	}
	if trimmed := strings.TrimSpace(reason); trimmed != "" {
		biz["refund_reason"] = trimmed
	}
	node, err := p.call(ctx, cfg, privateKey, alipayMethodRefund, "", biz)
	if err != nil {
		return RefundResult{}, err
	}
	var response struct {
		Code       string `json:"code"`
		Msg        string `json:"msg"`
		SubCode    string `json:"sub_code"`
		SubMsg     string `json:"sub_msg"`
		TradeNo    string `json:"trade_no"`
		RefundFee  string `json:"refund_fee"`
		FundChange string `json:"fund_change"`
	}
	if err := decodeJSON(node, &response); err != nil {
		return RefundResult{}, err
	}
	if response.Code != "10000" {
		return RefundResult{}, fmt.Errorf("%w: alipay refund %s %s", ErrProvider, response.Code, alipayErrorText(response.Code, response.Msg, response.SubCode, response.SubMsg))
	}
	// 官方退款文档特别提醒：code=10000 只表示请求被接受，只有 fund_change=Y
	// 才能确认本次退款资金发生变化；N 或缺失时必须查询退款状态后再认定成功。
	if !strings.EqualFold(strings.TrimSpace(response.FundChange), "Y") {
		confirmed, err := p.refundConfirmed(ctx, cfg, privateKey, order, refundID)
		if err != nil {
			return RefundResult{}, err
		}
		if !confirmed {
			return RefundResult{}, fmt.Errorf("%w: alipay refund %s is not confirmed (fund_change=%q)", ErrProvider, refundID, response.FundChange)
		}
	}
	return RefundResult{ProviderRefundID: firstNonEmpty(response.TradeNo, refundID)}, nil
}

// refundConfirmed calls alipay.trade.fastpay.refund.query when the synchronous
// refund response does not prove that funds moved. The query is idempotent and
// keyed by the same out_request_no that was used for the refund itself.
func (p *alipayProvider) refundConfirmed(
	ctx context.Context,
	cfg ProviderConfig,
	privateKey *rsa.PrivateKey,
	order Order,
	refundID string,
) (bool, error) {
	node, err := p.call(ctx, cfg, privateKey, alipayMethodRefundQuery, "", map[string]any{
		"out_trade_no":   order.OutTradeNo,
		"out_request_no": refundID,
	})
	if err != nil {
		return false, err
	}
	var response struct {
		Code         string `json:"code"`
		Msg          string `json:"msg"`
		SubCode      string `json:"sub_code"`
		SubMsg       string `json:"sub_msg"`
		RefundStatus string `json:"refund_status"`
	}
	if err := decodeJSON(node, &response); err != nil {
		return false, err
	}
	if response.Code != "10000" {
		return false, fmt.Errorf("%w: alipay refund query %s %s", ErrProvider, response.Code, alipayErrorText(response.Code, response.Msg, response.SubCode, response.SubMsg))
	}
	return strings.EqualFold(strings.TrimSpace(response.RefundStatus), "REFUND_SUCCESS"), nil
}

// Close closes an unpaid Alipay trade. The official guides distinguish the two
// endpoints: web / JSAPI orders use alipay.trade.close, while a face-to-face
// pre-created order must be revoked with alipay.trade.cancel before expiry.
func (p *alipayProvider) Close(ctx context.Context, order Order, cfg ProviderConfig) error {
	privateKey, err := rsaPrivateKeyFromPEM(ensurePEM(cfg.Secrets["private_key"], "PRIVATE KEY"))
	if err != nil {
		return err
	}
	if strings.TrimSpace(order.OutTradeNo) == "" {
		return fmt.Errorf("%w: incomplete Alipay close request", ErrInvalidInput)
	}
	method := alipayMethodClose
	if alipayOrderScene(order, cfg) == AlipaySceneFace {
		method = alipayMethodCancel
	}
	biz := map[string]any{"out_trade_no": order.OutTradeNo}
	if tradeNo := strings.TrimSpace(order.ProviderTradeNo); tradeNo != "" {
		biz["trade_no"] = tradeNo
	}
	node, err := p.call(ctx, cfg, privateKey, method, "", biz)
	if err != nil {
		return err
	}
	var response struct {
		Code    string `json:"code"`
		Msg     string `json:"msg"`
		SubCode string `json:"sub_code"`
		SubMsg  string `json:"sub_msg"`
		Action  string `json:"action"`
	}
	if err := decodeJSON(node, &response); err != nil {
		return err
	}
	if response.Code != "10000" {
		// ACQ.TRADE_NOT_EXIST means the buyer never opened the cashier and
		// Alipay has no trade to close; the local order can be cancelled.
		if response.SubCode == "ACQ.TRADE_NOT_EXIST" {
			return nil
		}
		return fmt.Errorf("%w: alipay %s %s %s", ErrProvider, method, response.Code, alipayErrorText(response.Code, response.Msg, response.SubCode, response.SubMsg))
	}
	if method == alipayMethodCancel && strings.EqualFold(strings.TrimSpace(response.Action), "refund") {
		// The buyer paid between the last query and cancel. Leave the order
		// pending so the next query / notification can settle the payment.
		return fmt.Errorf("%w: alipay cancel found a paid trade", ErrProvider)
	}
	return nil
}

// alipayOrderScene recovers the product a pending order was created with.
// PaymentPayload is persisted with every order; configuration is a fallback for
// callers that close an order without one.
func alipayOrderScene(order Order, cfg ProviderConfig) string {
	if raw := strings.TrimSpace(order.PayPayload); raw != "" {
		var payload PaymentPayload
		if json.Unmarshal([]byte(raw), &payload) == nil {
			switch payload.Kind {
			case PayloadAlipayFace:
				return AlipaySceneFace
			case PayloadQR:
				// Pending orders created before the face-to-face flow was
				// corrected still need alipay.trade.cancel when they expire.
				return AlipaySceneFace
			case PayloadAlipayJSAPI:
				return AlipaySceneJSAPI
			case PayloadForm:
				switch strings.TrimSpace(payload.Fields["method"]) {
				case alipayMethodWAPPay:
					return AlipaySceneWAP
				case alipayMethodPagePay:
					return AlipayScenePage
				}
			}
		}
	}
	if scene := strings.ToLower(strings.TrimSpace(cfg.Scene)); scene != "" {
		switch scene {
		case AlipaySceneJSAPI, AlipaySceneWAP, AlipayScenePage, AlipaySceneFace:
			return scene
		}
	}
	return configuredAlipayScene(cfg.Settings)
}

// OAuthToken exchanges a 支付宝网页授权 auth_code for the buyer's identity. The
// returned user_id is the buyer_id JSAPI 支付 requires.
func (p *alipayProvider) OAuthToken(ctx context.Context, cfg ProviderConfig, authCode string) (PaymentIdentity, error) {
	privateKey, err := rsaPrivateKeyFromPEM(ensurePEM(cfg.Secrets["private_key"], "PRIVATE KEY"))
	if err != nil {
		return PaymentIdentity{}, err
	}
	node, err := p.call(ctx, cfg, privateKey, alipayMethodOAuthToken, "", map[string]any{
		"grant_type": "authorization_code",
		"code":       strings.TrimSpace(authCode),
	})
	if err != nil {
		return PaymentIdentity{}, err
	}
	var response struct {
		Code        string `json:"code"`
		Msg         string `json:"msg"`
		SubCode     string `json:"sub_code"`
		SubMsg      string `json:"sub_msg"`
		UserID      string `json:"user_id"`
		OpenID      string `json:"open_id"`
		AccessToken string `json:"access_token"`
	}
	if err := decodeJSON(node, &response); err != nil {
		return PaymentIdentity{}, err
	}
	userID := strings.TrimSpace(response.UserID)
	if response.Code != "10000" || userID == "" {
		return PaymentIdentity{}, fmt.Errorf("%w: alipay oauth %s %s", ErrProvider, response.Code, alipayErrorText(response.Code, response.Msg, response.SubCode, response.SubMsg))
	}
	return PaymentIdentity{OpenID: userID, UnionID: strings.TrimSpace(response.OpenID)}, nil
}

// AuthorizeURL builds the 支付宝网页授权 address that returns an auth_code to the
// local callback. scope=auth_user is the scope that yields the buyer's user_id.
func (p *alipayProvider) AuthorizeURL(cfg ProviderConfig, redirectURI, state string) string {
	endpoint := p.authorizeBase
	if cfg.Settings.Sandbox && p.authorizeSandbox != "" {
		endpoint = p.authorizeSandbox
	}
	query := url.Values{}
	query.Set("app_id", strings.TrimSpace(cfg.Settings.AppID))
	query.Set("scope", "auth_user")
	query.Set("redirect_uri", redirectURI)
	query.Set("state", state)
	return endpoint + "?" + query.Encode()
}

// call performs one signed system-call request and returns the verified response
// node. The response signature is checked with the Alipay public key before the
// body is decoded, exactly like the official SDK does.
func (p *alipayProvider) call(
	ctx context.Context,
	cfg ProviderConfig,
	privateKey *rsa.PrivateKey,
	method, notifyURL string,
	biz map[string]any,
) ([]byte, error) {
	appID := strings.TrimSpace(cfg.Settings.AppID)
	if appID == "" {
		return nil, ErrNotConfigured
	}
	params, err := alipaySignedParams(privateKey, appID, method, notifyURL, "", biz)
	if err != nil {
		return nil, err
	}
	form := url.Values{}
	for key, value := range params {
		form.Set(key, value)
	}
	body, status, err := postForm(ctx, p.client, p.gateway(cfg), form, nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("%w: alipay %s status %d", ErrProvider, method, status)
	}
	return alipayVerifiedNode(cfg, body, method)
}

// gateway resolves the endpoint. An explicitly configured gateway wins, which
// keeps a private deployment or a proxy usable.
func (p *alipayProvider) gateway(cfg ProviderConfig) string {
	if configured := strings.TrimSpace(cfg.Settings.GatewayURL); configured != "" {
		return configured
	}
	if cfg.Settings.Sandbox && p.sandboxBase != "" {
		return p.sandboxBase
	}
	return p.base
}

// alipaySceneOf resolves the product for one order. The service already
// validated the caller's choice, so an unknown value here is a programming
// error rather than a user input problem.
func alipaySceneOf(cfg ProviderConfig) string {
	if scene := strings.ToLower(strings.TrimSpace(cfg.Scene)); scene != "" {
		return scene
	}
	if scene := configuredAlipayScene(cfg.Settings); scene != "" {
		return scene
	}
	return AlipayScenePage
}

// alipayBaseBiz builds the business parameters every product shares.
func alipayBaseBiz(order Order, productCode string, includeTimeExpire bool) map[string]any {
	biz := map[string]any{
		"out_trade_no": order.OutTradeNo,
		"total_amount": FormatMajorAmount(order.Currency, order.AmountMinor),
		"subject":      alipaySubject(order),
		"product_code": productCode,
	}
	if expire := alipayTimeExpire(order.ExpiresAt); includeTimeExpire && expire != "" {
		// 绝对超时时间，格式 yyyy-MM-dd HH:mm:ss；超时后支付宝自动关闭交易。
		biz["time_expire"] = expire
	}
	return biz
}

// alipaySignedParams assembles the public parameters and signs them with the
// merchant private key using RSA2 (SHA256WithRSA). sign_type takes part in the
// signature, as the official SDK does, and the signature never covers sign.
func alipaySignedParams(
	privateKey *rsa.PrivateKey,
	appID, method, notifyURL, returnURL string,
	biz map[string]any,
) (map[string]string, error) {
	encoded, err := json.Marshal(biz)
	if err != nil {
		return nil, err
	}
	params := map[string]string{
		"app_id":      appID,
		"method":      method,
		"format":      "JSON",
		"charset":     "utf-8",
		"sign_type":   alipaySignTypeRSA2,
		"timestamp":   alipayTimestamp(),
		"version":     "1.0",
		"biz_content": string(encoded),
	}
	if trimmed := strings.TrimSpace(notifyURL); trimmed != "" {
		params["notify_url"] = trimmed
	}
	if trimmed := strings.TrimSpace(returnURL); trimmed != "" {
		params["return_url"] = trimmed
	}
	signature, err := alipaySign(privateKey, alipayCanonical(params, true))
	if err != nil {
		return nil, err
	}
	params["sign"] = signature
	return params, nil
}

// alipaySign signs the canonical request using RSA2 (SHA256WithRSA).
func alipaySign(privateKey *rsa.PrivateKey, content string) (string, error) {
	digest := sha256.Sum256([]byte(content))
	signature, err := rsa.SignPKCS1v15(rand.Reader, privateKey, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(signature), nil
}

// alipayVerifiedNode extracts the response node of one gateway call and verifies
// Alipay's signature over the raw node text.
func alipayVerifiedNode(cfg ProviderConfig, body []byte, method string) ([]byte, error) {
	nodeName := strings.ReplaceAll(method, ".", "_") + "_response"
	node, ok := alipayRawNode(body, nodeName)
	if !ok {
		if failure, found := alipayRawNode(body, "error_response"); found {
			var response struct {
				Code    string `json:"code"`
				Msg     string `json:"msg"`
				SubCode string `json:"sub_code"`
				SubMsg  string `json:"sub_msg"`
			}
			_ = json.Unmarshal(failure, &response)
			return nil, fmt.Errorf("%w: alipay %s rejected: %s", ErrProvider, method, alipayErrorText(response.Code, response.Msg, response.SubCode, response.SubMsg))
		}
		return nil, fmt.Errorf("%w: alipay %s response is missing %s", ErrProvider, method, nodeName)
	}
	publicKey, err := rsaPublicKeyFromPEM(ensurePEM(cfg.Secrets["public_key"], "PUBLIC KEY"))
	if err != nil {
		return nil, err
	}
	var envelope struct {
		Sign string `json:"sign"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		return nil, fmt.Errorf("%w: alipay %s response is not JSON", ErrProvider, method)
	}
	// 应答验签固定使用 RSA2（SHA256WithRSA），与官方 SDK 一致；
	// 应答体里的 sign_type 不参与验签，不能作为可信依据。
	if err := alipayVerifySignature(publicKey, string(node), envelope.Sign); err != nil {
		return nil, err
	}
	return node, nil
}

// alipayRawNode returns the exact bytes of one top-level object value. The
// signature covers that raw text, so it must not be re-encoded.
func alipayRawNode(body []byte, name string) ([]byte, bool) {
	index := bytes.Index(body, []byte(`"`+name+`"`))
	if index < 0 {
		return nil, false
	}
	rest := body[index+len(name)+2:]
	start := bytes.IndexByte(rest, '{')
	if start < 0 {
		return nil, false
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(rest); i++ {
		char := rest[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case char == '\\':
				escaped = true
			case char == '"':
				inString = false
			}
			continue
		}
		switch char {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return rest[start : i+1], true
			}
		}
	}
	return nil, false
}

// alipayVerifySignature verifies RSA2 (SHA256WithRSA) signatures only.
func alipayVerifySignature(publicKey *rsa.PublicKey, content, signature string) error {
	signature = strings.TrimSpace(signature)
	if signature == "" {
		return ErrSignature
	}
	decoded, err := base64.StdEncoding.DecodeString(signature)
	if err != nil {
		return ErrSignature
	}
	digest := sha256.Sum256([]byte(content))
	if err := rsa.VerifyPKCS1v15(publicKey, crypto.SHA256, digest[:], decoded); err != nil {
		return ErrSignature
	}
	return nil
}

// alipayErrorText renders a gateway failure for the operator-facing message.
func alipayErrorText(code, msg, subCode, subMsg string) string {
	parts := make([]string, 0, 4)
	for _, value := range []string{code, subCode, firstNonEmpty(subMsg, msg)} {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, " ")
}

// alipaySubject keeps the order title inside what the gateway accepts: at most
// 256 characters and no special characters such as / = &.
func alipaySubject(order Order) string {
	replaced := strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', '=', '&', '%', '<', '>', '"', '\'', '`', '\r', '\n', '\t':
			return ' '
		}
		if r < 0x20 {
			return ' '
		}
		return r
	}, alipaySubjectTitle+" "+strings.TrimSpace(order.Purpose))
	subject := strings.Join(strings.Fields(replaced), " ")
	if subject == "" {
		subject = alipaySubjectTitle
	}
	runes := []rune(subject)
	if len(runes) > alipaySubjectLimit {
		return string(runes[:alipaySubjectLimit])
	}
	return subject
}

// alipayTimeExpire formats the order deadline in Alipay's timezone. The gateway
// only accepts a window between one minute and fifteen days, so a shorter or
// already elapsed deadline is left out and the order TTL stays local.
func alipayTimeExpire(expiresAt time.Time) string {
	if expiresAt.IsZero() {
		return ""
	}
	local := expiresAt.In(alipayLocation())
	if time.Until(expiresAt) < time.Minute {
		return ""
	}
	if time.Until(expiresAt) > 15*24*time.Hour {
		return ""
	}
	return local.Format("2006-01-02 15:04:05")
}

func alipayLocation() *time.Location {
	return time.FixedZone("CST", 8*3600)
}

func alipayTimestamp() string {
	return time.Now().In(alipayLocation()).Format("2006-01-02 15:04:05")
}

func alipayCanonical(values map[string]string, includeSignType bool) string {
	keys := make([]string, 0, len(values))
	for key, value := range values {
		if key == "sign" || strings.TrimSpace(value) == "" {
			continue
		}
		if key == "sign_type" && !includeSignType {
			continue
		}
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, key+"="+values[key])
	}
	return strings.Join(parts, "&")
}

func alipayCanonicalWithout(values map[string]string, skip ...string) string {
	ignored := make(map[string]struct{}, len(skip))
	for _, key := range skip {
		ignored[key] = struct{}{}
	}
	out := map[string]string{}
	for key, value := range values {
		if _, ok := ignored[key]; ok {
			continue
		}
		out[key] = value
	}
	return alipayCanonical(out, false)
}

// ensurePEM accepts either a PEM block or the bare base64 body a gateway console
// commonly prints.
func ensurePEM(value, kind string) string {
	value = strings.TrimSpace(value)
	if value == "" || strings.Contains(value, "-----BEGIN") {
		return value
	}
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return value
	}
	block := pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: raw})
	if block == nil {
		return value
	}
	return string(block)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
