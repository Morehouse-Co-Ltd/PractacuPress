package paymentstore_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/practacu/practacu-press/internal/infrastructure/db"
	"github.com/practacu/practacu-press/internal/infrastructure/paymentstore"
	"github.com/practacu/practacu-press/internal/payments"
	"github.com/practacu/practacu-press/internal/platform/fieldcrypto"
	"github.com/practacu/practacu-press/internal/site"
)

// cancelTestProvider is a scripted WeChat provider: Query returns the queued
// results and Close returns the configured error. It lets the admin cancel
// flow be tested without a live WeChat Pay endpoint.
type cancelTestProvider struct {
	queryResults []payments.QueryResult
	closeErr     error
	queryCalls   int
	closeCalls   int
}

func (p *cancelTestProvider) ID() string { return payments.ProviderWeChat }

func (p *cancelTestProvider) SupportsCurrency(currency string) bool { return currency == "CNY" }

func (p *cancelTestProvider) Create(context.Context, payments.Order, payments.ProviderConfig) (payments.PaymentPayload, string, error) {
	return payments.PaymentPayload{Kind: payments.PayloadQR, Value: "weixin://wxpay/bizpayurl?pr=test"}, "", nil
}

func (p *cancelTestProvider) VerifyCallback(context.Context, *http.Request, payments.ProviderConfig) (payments.CallbackResult, error) {
	return payments.CallbackResult{}, nil
}

func (p *cancelTestProvider) Query(_ context.Context, order payments.Order, _ payments.ProviderConfig) (payments.QueryResult, error) {
	index := p.queryCalls
	p.queryCalls++
	if index < len(p.queryResults) {
		return p.queryResults[index], nil
	}
	return payments.QueryResult{OutTradeNo: order.OutTradeNo, AmountMinor: order.AmountMinor, Currency: "CNY", State: "NOTPAY"}, nil
}

func (p *cancelTestProvider) Refund(context.Context, payments.Order, payments.ProviderConfig, int64, string, string) (payments.RefundResult, error) {
	return payments.RefundResult{}, nil
}

func (p *cancelTestProvider) Close(context.Context, payments.Order, payments.ProviderConfig) error {
	p.closeCalls++
	return p.closeErr
}

func newCancelPaymentService(t *testing.T, provider payments.Provider) (*payments.Service, payments.Actor) {
	t.Helper()
	ctx := context.Background()
	handle, err := db.Open(ctx, "sqlite", db.SQLiteDSN(filepath.Join(t.TempDir(), "payments.db")))
	require.NoError(t, err)
	t.Cleanup(func() { _ = handle.Close() })
	require.NoError(t, handle.Client.Schema.Create(ctx))

	key := make([]byte, 32)
	for index := range key {
		key[index] = byte(index)
	}
	cipher, err := fieldcrypto.New(key)
	require.NoError(t, err)
	service, err := payments.NewService(payments.ServiceConfig{
		Repository: paymentstore.New(handle.Client),
		Providers:  map[string]payments.Provider{payments.ProviderWeChat: provider},
		Cipher:     cipher,
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:        func() time.Time { return time.Unix(1700000000, 0).UTC() },
	})
	require.NoError(t, err)
	actor := payments.Actor{
		UserID: "user_1", SiteID: "site_1",
		Role: site.RoleSiteAdmin, CanManageSite: true,
	}
	settings := payments.DefaultSettings()
	settings.Providers[payments.ProviderWeChat] = payments.ProviderSettings{
		Enabled: true, AppID: "wx_app", MchID: "mch_1", SerialNo: "serial_1",
		WeChatScene: payments.WeChatSceneNative,
	}
	_, err = service.SaveSettings(ctx, actor, actor.SiteID, payments.SettingsUpdate{
		Settings: settings,
		Secrets: map[string]string{
			"wechat.private_key":         "private-key",
			"wechat.api_v3_key":          "0123456789abcdef0123456789abcdef",
			"wechat.platform_public_key": "wechat-pay-public-key",
		},
	}, "")
	require.NoError(t, err)
	return service, actor
}

func createCancelTestOrder(t *testing.T, service *payments.Service, actor payments.Actor) payments.Order {
	t.Helper()
	order, _, err := service.CreateRecharge(context.Background(), actor, payments.RechargeInput{
		AmountMinor: 1000,
		Provider:    payments.ProviderWeChat,
		Scene:       payments.WeChatSceneNative,
		UserAgent:   "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/124.0.0.0 Safari/537.36",
		BaseURL:     "https://site.example.com",
	})
	require.NoError(t, err)
	require.Equal(t, payments.StatusPending, order.Status)
	return order
}

func TestCancelOrderClosesUnpaidGatewayOrder(t *testing.T) {
	ctx := context.Background()
	provider := &cancelTestProvider{
		queryResults: []payments.QueryResult{{State: "NOTPAY", AmountMinor: 1000, Currency: "CNY"}},
	}
	service, actor := newCancelPaymentService(t, provider)
	order := createCancelTestOrder(t, service, actor)

	cancelled, err := service.CancelOrder(ctx, actor, actor.SiteID, order.ID, "", "req-1")
	require.NoError(t, err)
	require.Equal(t, payments.StatusCancelled, cancelled.Status)
	require.Equal(t, 1, provider.queryCalls)
	require.Equal(t, 1, provider.closeCalls)
}

func TestCancelOrderSettlesOrderPaidAtGateway(t *testing.T) {
	ctx := context.Background()
	provider := &cancelTestProvider{
		queryResults: []payments.QueryResult{{
			OutTradeNo: "ignored", AmountMinor: 1000, Currency: "CNY",
			Paid: true, State: "SUCCESS", ProviderTradeNo: "4200000001",
		}},
	}
	service, actor := newCancelPaymentService(t, provider)
	order := createCancelTestOrder(t, service, actor)

	_, err := service.CancelOrder(ctx, actor, actor.SiteID, order.ID, "", "req-2")
	require.ErrorIs(t, err, payments.ErrConflict)
	require.Equal(t, 0, provider.closeCalls)

	current, err := service.AdminOrder(ctx, actor, actor.SiteID, order.ID)
	require.NoError(t, err)
	require.Equal(t, payments.StatusPaid, current.Status)
	wallet, err := service.WalletSummary(ctx, actor)
	require.NoError(t, err)
	require.EqualValues(t, 1000, wallet.BalanceMinor)
}

func TestCancelOrderKeepsPendingWhenGatewayCloseFails(t *testing.T) {
	ctx := context.Background()
	provider := &cancelTestProvider{
		queryResults: []payments.QueryResult{
			{State: "NOTPAY", AmountMinor: 1000, Currency: "CNY"},
			{State: "NOTPAY", AmountMinor: 1000, Currency: "CNY"},
		},
		closeErr: errors.New("wechat close rejected"),
	}
	service, actor := newCancelPaymentService(t, provider)
	order := createCancelTestOrder(t, service, actor)

	_, err := service.CancelOrder(ctx, actor, actor.SiteID, order.ID, "", "req-3")
	require.Error(t, err)
	require.Equal(t, 1, provider.closeCalls)
	require.Equal(t, 2, provider.queryCalls)

	current, err := service.AdminOrder(ctx, actor, actor.SiteID, order.ID)
	require.NoError(t, err)
	require.Equal(t, payments.StatusPending, current.Status)
}

func TestCancelOrderAcceptsOrderClosedAtGateway(t *testing.T) {
	ctx := context.Background()
	provider := &cancelTestProvider{
		queryResults: []payments.QueryResult{
			{State: "NOTPAY", AmountMinor: 1000, Currency: "CNY"},
			{State: "CLOSED", AmountMinor: 1000, Currency: "CNY"},
		},
		closeErr: errors.New("ORDER_CLOSED"),
	}
	service, actor := newCancelPaymentService(t, provider)
	order := createCancelTestOrder(t, service, actor)

	cancelled, err := service.CancelOrder(ctx, actor, actor.SiteID, order.ID, "", "req-5")
	require.NoError(t, err)
	require.Equal(t, payments.StatusCancelled, cancelled.Status)
	require.Equal(t, 1, provider.closeCalls)
	require.Equal(t, 2, provider.queryCalls)
}

func TestCancelOrderSettlesWhenPaymentRacesWithClose(t *testing.T) {
	ctx := context.Background()
	provider := &cancelTestProvider{
		queryResults: []payments.QueryResult{
			{State: "NOTPAY", AmountMinor: 1000, Currency: "CNY"},
			{State: "SUCCESS", AmountMinor: 1000, Currency: "CNY", Paid: true, ProviderTradeNo: "4200000002"},
		},
		closeErr: errors.New("ORDERPAID"),
	}
	service, actor := newCancelPaymentService(t, provider)
	order := createCancelTestOrder(t, service, actor)

	_, err := service.CancelOrder(ctx, actor, actor.SiteID, order.ID, "", "req-4")
	require.ErrorIs(t, err, payments.ErrConflict)

	current, err := service.AdminOrder(ctx, actor, actor.SiteID, order.ID)
	require.NoError(t, err)
	require.Equal(t, payments.StatusPaid, current.Status)
	wallet, err := service.WalletSummary(ctx, actor)
	require.NoError(t, err)
	require.EqualValues(t, 1000, wallet.BalanceMinor)
}
