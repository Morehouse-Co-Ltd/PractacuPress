package paymentstore_test

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/practacu/practacu-press/internal/infrastructure/db"
	"github.com/practacu/practacu-press/internal/infrastructure/paymentstore"
	"github.com/practacu/practacu-press/internal/payments"
	"github.com/practacu/practacu-press/internal/platform/fieldcrypto"
	"github.com/practacu/practacu-press/internal/site"
)

func newPaymentService(t *testing.T) (*payments.Service, payments.Actor) {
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
		Cipher:     cipher,
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Now:        func() time.Time { return time.Unix(1700000000, 0).UTC() },
	})
	require.NoError(t, err)
	return service, payments.Actor{
		UserID: "user_1", SiteID: "site_1",
		Role: site.RoleSiteAdmin, CanManageSite: true,
	}
}

func TestSettingsMaskSecretsAndRechargeSettlesOnce(t *testing.T) {
	ctx := context.Background()
	service, actor := newPaymentService(t)

	settings := payments.DefaultSettings()
	settings.Providers[payments.ProviderEpay] = payments.ProviderSettings{
		Enabled: true, GatewayURL: "https://pay.example.com", PID: "1001",
	}
	saved, err := service.SaveSettings(ctx, actor, actor.SiteID, payments.SettingsUpdate{
		Settings: settings,
		Secrets:  map[string]string{"epay.key": "secret"},
	}, "")
	require.NoError(t, err)
	require.True(t, saved.SecretsConfigured["epay.key"])
	require.NotContains(t, saved.Settings.Providers[payments.ProviderEpay].GatewayURL, "secret")

	options, err := service.Options(ctx, actor.SiteID)
	require.NoError(t, err)
	require.Len(t, options.Providers, 1)
	require.Equal(t, payments.ProviderEpay, options.Providers[0].ID)

	order, payload, err := service.CreateRecharge(ctx, actor, payments.RechargeInput{
		AmountMinor: 1000, Provider: payments.ProviderEpay, BaseURL: "https://site.example.com",
	})
	require.NoError(t, err)
	require.Equal(t, payments.PayloadForm, payload.Kind)
	require.Equal(t, "10.00", payload.Fields["money"])

	values := map[string]string{
		"pid":          "1001",
		"trade_no":     "trade-1",
		"out_trade_no": order.OutTradeNo,
		"type":         "alipay",
		"name":         "order",
		"money":        "10.00",
		"trade_status": "TRADE_SUCCESS",
	}
	values["sign"] = testEpaySignature(values, "secret")
	values["sign_type"] = "MD5"
	form := url.Values{}
	for key, value := range values {
		form.Set(key, value)
	}
	request, err := http.NewRequest(http.MethodGet, "https://site.example.com/callback?"+form.Encode(), nil)
	require.NoError(t, err)
	require.NoError(t, service.HandleCallback(ctx, payments.ProviderEpay, actor.SiteID, request))

	wallet, err := service.WalletSummary(ctx, actor)
	require.NoError(t, err)
	require.EqualValues(t, 1000, wallet.BalanceMinor)

	request, err = http.NewRequest(http.MethodGet, "https://site.example.com/callback?"+form.Encode(), nil)
	require.NoError(t, err)
	require.NoError(t, service.HandleCallback(ctx, payments.ProviderEpay, actor.SiteID, request))
	wallet, err = service.WalletSummary(ctx, actor)
	require.NoError(t, err)
	require.EqualValues(t, 1000, wallet.BalanceMinor)
}

func TestCurrencyChangeIsLockedByOrderHistory(t *testing.T) {
	ctx := context.Background()
	service, actor := newPaymentService(t)
	settings := payments.DefaultSettings()
	settings.Providers[payments.ProviderEpay] = payments.ProviderSettings{
		Enabled: true, GatewayURL: "https://pay.example.com", PID: "1001",
	}
	_, err := service.SaveSettings(ctx, actor, actor.SiteID, payments.SettingsUpdate{
		Settings: settings,
		Secrets:  map[string]string{"epay.key": "secret"},
	}, "")
	require.NoError(t, err)
	_, _, err = service.CreateRecharge(ctx, actor, payments.RechargeInput{
		AmountMinor: 1000, Provider: payments.ProviderEpay, BaseURL: "https://site.example.com",
	})
	require.NoError(t, err)

	next := settings
	next.Currency = "USD"
	_, err = service.SaveSettings(ctx, actor, actor.SiteID, payments.SettingsUpdate{
		Settings: next, ExpectedRevision: 1,
	}, "")
	require.ErrorIs(t, err, payments.ErrCurrencyLocked)
}

func TestRefundWalletPaidVIPRestoresBalanceAndRevokesMembership(t *testing.T) {
	ctx := context.Background()
	service, actor := newPaymentService(t)
	settings := payments.DefaultSettings()
	settings.VIP.Enabled = true
	settings.VIP.PriceMinor = 300
	settings.VIP.DurationDays = 30
	_, err := service.SaveSettings(ctx, actor, actor.SiteID, payments.SettingsUpdate{Settings: settings}, "")
	require.NoError(t, err)
	_, err = service.AdjustWallet(ctx, actor, actor.SiteID, actor.UserID, 500, 0, "seed", "")
	require.NoError(t, err)

	purchased, err := service.Purchase(ctx, actor, payments.PurchaseInput{Purpose: payments.PurposeVIP})
	require.NoError(t, err)
	require.True(t, purchased.Settled)
	require.NotNil(t, purchased.Order)
	wallet, err := service.WalletSummary(ctx, actor)
	require.NoError(t, err)
	require.EqualValues(t, 200, wallet.BalanceMinor)
	require.True(t, wallet.VIP.Active)

	outcome, err := service.RefundOrder(ctx, actor, actor.SiteID, purchased.Order.ID, payments.RefundInput{
		Reason: "requested_by_customer",
	}, "")
	require.NoError(t, err)
	require.Equal(t, "succeeded", outcome.Refund.Status)
	require.Equal(t, payments.StatusRefunded, outcome.Order.Status)
	require.EqualValues(t, 500, outcome.Wallet.BalanceMinor)
	wallet, err = service.WalletSummary(ctx, actor)
	require.NoError(t, err)
	require.False(t, wallet.VIP.Active)
}

func TestPurchaseChosenVIPPlanAndReportItsDuration(t *testing.T) {
	ctx := context.Background()
	service, actor := newPaymentService(t)
	settings := payments.DefaultSettings()
	settings.VIPPlans = []payments.VIPPlan{
		{ID: "month", Enabled: true, PriceMinor: 300, DurationDays: 30,
			Names: map[string]string{"zh-CN": "月卡"}, Icon: "sparkle", Color: "#8b5cf6"},
		{ID: "year", Enabled: true, PriceMinor: 2000, DurationDays: 365,
			Names: map[string]string{"zh-CN": "年卡"}, Icon: "credit-card", Color: "#0ea5e9"},
	}
	_, err := service.SaveSettings(ctx, actor, actor.SiteID, payments.SettingsUpdate{Settings: settings}, "")
	require.NoError(t, err)
	options, err := service.Options(ctx, actor.SiteID)
	require.NoError(t, err)
	require.Len(t, options.VIPPlans, 2)
	require.Equal(t, "year", options.VIPPlans[1].ID)

	_, err = service.AdjustWallet(ctx, actor, actor.SiteID, actor.UserID, 5000, 0, "seed", "")
	require.NoError(t, err)
	purchased, err := service.Purchase(ctx, actor, payments.PurchaseInput{
		Purpose: payments.PurposeVIP, TargetID: "year",
	})
	require.NoError(t, err)
	require.True(t, purchased.Settled)
	require.NotNil(t, purchased.Order)
	require.Equal(t, "year", purchased.Order.TargetID)
	wallet, err := service.WalletSummary(ctx, actor)
	require.NoError(t, err)
	require.True(t, wallet.VIP.Active)
	require.Equal(t, "year", wallet.VIP.Plan.ID)
	require.Equal(t, "年卡", wallet.VIP.Plan.Names["zh-CN"])
	require.EqualValues(t, 3000, wallet.BalanceMinor)
}

func TestCancelOrderOnlyCancelsUnpaidOrders(t *testing.T) {
	ctx := context.Background()
	service, actor := newPaymentService(t)
	settings := payments.DefaultSettings()
	settings.Providers[payments.ProviderEpay] = payments.ProviderSettings{
		Enabled: true, GatewayURL: "https://pay.example.com", PID: "1001",
	}
	_, err := service.SaveSettings(ctx, actor, actor.SiteID, payments.SettingsUpdate{
		Settings: settings,
		Secrets:  map[string]string{"epay.key": "secret"},
	}, "")
	require.NoError(t, err)

	order, _, err := service.CreateRecharge(ctx, actor, payments.RechargeInput{
		AmountMinor: 1000, Provider: payments.ProviderEpay, BaseURL: "https://site.example.com",
	})
	require.NoError(t, err)
	require.Equal(t, payments.StatusPending, order.Status)

	cancelled, err := service.CancelOrder(ctx, actor, actor.SiteID, order.ID, "", "req-1")
	require.NoError(t, err)
	require.Equal(t, payments.StatusCancelled, cancelled.Status)

	// 重复取消保持幂等，不会报冲突。
	again, err := service.CancelOrder(ctx, actor, actor.SiteID, order.ID, "", "req-2")
	require.NoError(t, err)
	require.Equal(t, payments.StatusCancelled, again.Status)

	// 已支付的订单不能再取消。
	paidOrder, _, err := service.CreateRecharge(ctx, actor, payments.RechargeInput{
		AmountMinor: 1000, Provider: payments.ProviderEpay, BaseURL: "https://site.example.com",
	})
	require.NoError(t, err)
	_, err = service.MarkPaid(ctx, actor, actor.SiteID, paidOrder.ID, "offline", "req-3")
	require.NoError(t, err)
	_, err = service.CancelOrder(ctx, actor, actor.SiteID, paidOrder.ID, "", "req-4")
	require.ErrorIs(t, err, payments.ErrConflict)
}

func testEpaySignature(values map[string]string, key string) string {
	keys := make([]string, 0, len(values))
	for name, value := range values {
		if name == "sign" || name == "sign_type" || strings.TrimSpace(value) == "" {
			continue
		}
		keys = append(keys, name)
	}
	sort.Strings(keys)
	var builder strings.Builder
	for index, name := range keys {
		if index > 0 {
			builder.WriteByte('&')
		}
		builder.WriteString(name)
		builder.WriteByte('=')
		builder.WriteString(values[name])
	}
	sum := md5.Sum([]byte(builder.String() + key))
	return hex.EncodeToString(sum[:])
}
