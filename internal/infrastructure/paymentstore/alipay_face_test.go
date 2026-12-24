package paymentstore_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/practacu/practacu-press/internal/payments"
)

func alipayFaceTestKeys(t *testing.T) (merchantPEM, alipayPEM string, alipayKey *rsa.PrivateKey) {
	t.Helper()
	merchant, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	alipayKey, err = rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	privateDER, err := x509.MarshalPKCS8PrivateKey(merchant)
	require.NoError(t, err)
	publicDER, err := x509.MarshalPKIXPublicKey(&alipayKey.PublicKey)
	require.NoError(t, err)
	merchantPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privateDER}))
	alipayPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: publicDER}))
	return merchantPEM, alipayPEM, alipayKey
}

func alipayFaceSignedBody(t *testing.T, key *rsa.PrivateKey, nodeName, node string) []byte {
	t.Helper()
	digest := sha256.Sum256([]byte(node))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	require.NoError(t, err)
	body, err := json.Marshal(map[string]any{
		nodeName:    json.RawMessage(node),
		"sign":      base64.StdEncoding.EncodeToString(signature),
		"sign_type": "RSA2",
	})
	require.NoError(t, err)
	return body
}

func TestAlipayFaceToFaceSubmitsPaymentCodeThenQueriesAndSettles(t *testing.T) {
	merchantPEM, alipayPEM, alipayKey := alipayFaceTestKeys(t)
	payCalls := 0
	queryCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
			return
		}
		method := r.PostForm.Get("method")
		var biz map[string]any
		if err := json.Unmarshal([]byte(r.PostForm.Get("biz_content")), &biz); err != nil {
			t.Errorf("biz_content: %v", err)
			return
		}
		switch method {
		case "alipay.trade.pay":
			payCalls++
			if biz["auth_code"] != "281234567890123456" || biz["scene"] != "bar_code" ||
				biz["product_code"] != "FACE_TO_FACE_PAYMENT" || biz["total_amount"] != "10.00" {
				t.Errorf("alipay.trade.pay biz = %#v", biz)
			}
			node := fmt.Sprintf(`{"code":"10000","msg":"Success","out_trade_no":%q,"trade_no":"2024010122001400001234567890"}`, biz["out_trade_no"])
			_, _ = w.Write(alipayFaceSignedBody(t, alipayKey, "alipay_trade_pay_response", node))
		case "alipay.trade.query":
			queryCalls++
			node := fmt.Sprintf(`{"code":"10000","msg":"Success","out_trade_no":%q,"trade_no":"2024010122001400001234567890","trade_status":"TRADE_SUCCESS","total_amount":"10.00"}`, biz["out_trade_no"])
			_, _ = w.Write(alipayFaceSignedBody(t, alipayKey, "alipay_trade_query_response", node))
		default:
			t.Errorf("unexpected Alipay method %q", method)
		}
	}))
	defer server.Close()

	ctx := context.Background()
	service, actor := newPaymentService(t)
	settings := payments.DefaultSettings()
	settings.NotifyBaseURL = "https://site.example.com"
	settings.Providers[payments.ProviderAlipay] = payments.ProviderSettings{
		Enabled: true, AppID: "2021000000000000", GatewayURL: server.URL,
		AlipayScene: payments.AlipaySceneFace, AlipayStoreID: "NJ_001", AlipayTerminalID: "NJ_T_001",
	}
	_, err := service.SaveSettings(ctx, actor, actor.SiteID, payments.SettingsUpdate{
		Settings: settings,
		Secrets: map[string]string{
			"alipay.private_key": merchantPEM,
			"alipay.public_key":  alipayPEM,
		},
	}, "")
	require.NoError(t, err)

	order, payload, err := service.CreateRecharge(ctx, actor, payments.RechargeInput{
		AmountMinor: 1000, Provider: payments.ProviderAlipay, Scene: payments.AlipaySceneFace,
		BaseURL: "https://site.example.com",
	})
	require.NoError(t, err)
	require.Equal(t, payments.PayloadAlipayFace, payload.Kind)
	require.Empty(t, order.ProviderOrderID)
	require.Zero(t, payCalls)

	paid, err := service.SubmitAlipayFacePayment(ctx, actor, order.ID, "281234567890123456")
	require.NoError(t, err)
	require.Equal(t, payments.StatusPaid, paid.Status)
	require.Equal(t, "2024010122001400001234567890", paid.ProviderTradeNo)
	require.Equal(t, 1, payCalls)
	require.GreaterOrEqual(t, queryCalls, 1)

	// Repeating the request after the order is paid must not reuse the one-time code.
	again, err := service.SubmitAlipayFacePayment(ctx, actor, order.ID, "281234567890123456")
	require.NoError(t, err)
	require.Equal(t, payments.StatusPaid, again.Status)
	require.Equal(t, 1, payCalls)
}

func TestAlipayFaceTimeoutQueriesThenCancelsUnpaidTrade(t *testing.T) {
	merchantPEM, alipayPEM, alipayKey := alipayFaceTestKeys(t)
	var methods []string
	payCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
			return
		}
		method := r.PostForm.Get("method")
		methods = append(methods, method)
		var biz map[string]any
		if err := json.Unmarshal([]byte(r.PostForm.Get("biz_content")), &biz); err != nil {
			t.Errorf("biz_content: %v", err)
			return
		}
		switch method {
		case "alipay.trade.pay":
			payCalls++
			// Simulate 10003 without trade_no: the accepted-code marker must still
			// prevent another payment code from being submitted.
			node := fmt.Sprintf(`{"code":"10003","msg":"等待用户付款","out_trade_no":%q}`, biz["out_trade_no"])
			_, _ = w.Write(alipayFaceSignedBody(t, alipayKey, "alipay_trade_pay_response", node))
		case "alipay.trade.query":
			node := fmt.Sprintf(`{"code":"10000","msg":"Success","out_trade_no":%q,"trade_status":"WAIT_BUYER_PAY","total_amount":"10.00"}`, biz["out_trade_no"])
			_, _ = w.Write(alipayFaceSignedBody(t, alipayKey, "alipay_trade_query_response", node))
		case "alipay.trade.cancel":
			node := fmt.Sprintf(`{"code":"10000","msg":"Success","out_trade_no":%q,"action":"close"}`, biz["out_trade_no"])
			_, _ = w.Write(alipayFaceSignedBody(t, alipayKey, "alipay_trade_cancel_response", node))
		default:
			t.Errorf("unexpected Alipay method %q", method)
		}
	}))
	defer server.Close()

	ctx := context.Background()
	service, actor := newPaymentService(t)
	settings := payments.DefaultSettings()
	settings.NotifyBaseURL = "https://site.example.com"
	settings.Providers[payments.ProviderAlipay] = payments.ProviderSettings{
		Enabled: true, AppID: "2021000000000000", GatewayURL: server.URL, AlipayScene: payments.AlipaySceneFace,
	}
	_, err := service.SaveSettings(ctx, actor, actor.SiteID, payments.SettingsUpdate{
		Settings: settings,
		Secrets: map[string]string{
			"alipay.private_key": merchantPEM,
			"alipay.public_key":  alipayPEM,
		},
	}, "")
	require.NoError(t, err)
	order, _, err := service.CreateRecharge(ctx, actor, payments.RechargeInput{
		AmountMinor: 1000, Provider: payments.ProviderAlipay, Scene: payments.AlipaySceneFace,
		BaseURL: "https://site.example.com",
	})
	require.NoError(t, err)

	pending, err := service.SubmitAlipayFacePayment(ctx, actor, order.ID, "281234567890123456")
	require.NoError(t, err)
	require.Equal(t, payments.StatusPending, pending.Status)
	var payload payments.PaymentPayload
	require.NoError(t, json.Unmarshal([]byte(pending.PayPayload), &payload))
	require.Equal(t, payments.PayloadAlipayFace, payload.Kind)
	require.Equal(t, "accepted", payload.Value)
	require.Equal(t, 1, payCalls)

	cancelled, err := service.CancelAlipayFacePayment(ctx, actor, order.ID)
	require.NoError(t, err)
	require.Equal(t, payments.StatusCancelled, cancelled.Status)
	require.Equal(t, 1, payCalls, "the one-time payment code must not be resubmitted")
	require.Contains(t, methods, "alipay.trade.query")
	require.Contains(t, methods, "alipay.trade.cancel")

	_, err = service.SubmitAlipayFacePayment(ctx, actor, order.ID, "281234567890999999")
	require.ErrorIs(t, err, payments.ErrNotPayable)
	require.Equal(t, 1, payCalls)
}
