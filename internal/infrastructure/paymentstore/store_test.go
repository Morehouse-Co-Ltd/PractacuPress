package paymentstore_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/practacu/practacu-press/internal/infrastructure/db"
	"github.com/practacu/practacu-press/internal/infrastructure/paymentstore"
	"github.com/practacu/practacu-press/internal/payments"
)

func newStore(t *testing.T) *paymentstore.Store {
	t.Helper()
	ctx := context.Background()
	handle, err := db.Open(ctx, "sqlite", db.SQLiteDSN(filepath.Join(t.TempDir(), "payments.db")))
	require.NoError(t, err)
	t.Cleanup(func() { _ = handle.Close() })
	require.NoError(t, handle.Client.Schema.Create(ctx))
	return paymentstore.New(handle.Client)
}

func TestSettleRechargeCreditsAndAwardsOnce(t *testing.T) {
	context := context.Background()
	store := newStore(t)
	order, err := store.CreateOrder(context, payments.Order{
		SiteID: "site_1", UserID: "user_1", OutTradeNo: "abc123",
		Provider: payments.ProviderStripe, Purpose: payments.PurposeRecharge,
		AmountMinor: 1000, Currency: "CNY", Status: payments.StatusPending,
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute),
	})
	require.NoError(t, err)
	require.NotEmpty(t, order.ID)

	wallet, err := store.SettleOrder(context, payments.Settlement{
		OrderID: order.ID, AmountMinor: 1000, Currency: "CNY",
		PaidAt: time.Now().UTC(), Points: 10,
	})
	require.NoError(t, err)
	require.EqualValues(t, 1000, wallet.BalanceMinor)
	require.EqualValues(t, 10, wallet.Points)

	// A replayed callback must not credit twice.
	wallet, err = store.SettleOrder(context, payments.Settlement{
		OrderID: order.ID, AmountMinor: 1000, Currency: "CNY",
		PaidAt: time.Now().UTC(), Points: 10,
	})
	require.NoError(t, err)
	require.EqualValues(t, 1000, wallet.BalanceMinor)
	require.EqualValues(t, 10, wallet.Points)

	entries, _, err := store.Entries(context, "site_1", "user_1", 20, payments.Cursor{})
	require.NoError(t, err)
	require.Len(t, entries, 2)
}

func TestBuyWithBalanceDebitsAndGrantsEntitlement(t *testing.T) {
	context := context.Background()
	store := newStore(t)
	// Fund the wallet through a normal recharge settlement.
	order, err := store.CreateOrder(context, payments.Order{
		SiteID: "site_1", UserID: "user_1", OutTradeNo: "fund1",
		Provider: payments.ProviderStripe, Purpose: payments.PurposeRecharge,
		AmountMinor: 500, Currency: "CNY", Status: payments.StatusPending,
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute),
	})
	require.NoError(t, err)
	_, err = store.SettleOrder(context, payments.Settlement{OrderID: order.ID, AmountMinor: 500, Currency: "CNY", PaidAt: time.Now().UTC()})
	require.NoError(t, err)

	purchase := payments.BalancePurchase{
		Order: payments.Order{
			SiteID: "site_1", UserID: "user_1", OutTradeNo: "buy1",
			Provider: payments.ProviderBalance, Purpose: payments.PurposeArticle,
			AmountMinor: 300, Currency: "CNY", Status: payments.StatusPaid,
			ExpiresAt: time.Now().UTC(),
		},
		WalletSiteID: "site_1", WalletUserID: "user_1",
		AmountMinor: 300, Currency: "CNY", Purpose: payments.PurposeArticle,
		TargetID: "content_1", Audit: payments.Audit{At: time.Now().UTC()},
	}
	_, wallet, err := store.BuyWithBalance(context, purchase)
	require.NoError(t, err)
	require.EqualValues(t, 200, wallet.BalanceMinor)
	entitled, err := store.HasEntitlement(context, "site_1", "user_1", "content_1")
	require.NoError(t, err)
	require.True(t, entitled)

	// The same article cannot be charged twice.
	_, _, err = store.BuyWithBalance(context, purchase)
	require.ErrorIs(t, err, payments.ErrAlreadyOwned)
}

func TestBuyWithBalanceRejectsInsufficientFunds(t *testing.T) {
	context := context.Background()
	store := newStore(t)
	_, _, err := store.BuyWithBalance(context, payments.BalancePurchase{
		Order: payments.Order{
			SiteID: "site_1", UserID: "user_1", OutTradeNo: "buy2",
			Provider: payments.ProviderBalance, Purpose: payments.PurposeArticle,
			AmountMinor: 300, Currency: "CNY", Status: payments.StatusPaid,
			ExpiresAt: time.Now().UTC(),
		},
		WalletSiteID: "site_1", WalletUserID: "user_1",
		AmountMinor: 300, Currency: "CNY", Purpose: payments.PurposeArticle,
		TargetID: "content_2", Audit: payments.Audit{At: time.Now().UTC()},
	})
	require.True(t, errors.Is(err, payments.ErrInsufficientBalance))
}
