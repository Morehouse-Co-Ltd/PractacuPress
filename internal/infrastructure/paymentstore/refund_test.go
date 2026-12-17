package paymentstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/practacu/practacu-press/internal/payments"
)

func settledRecharge(t *testing.T, store interface {
	CreateOrder(context.Context, payments.Order) (payments.Order, error)
	SettleOrder(context.Context, payments.Settlement) (payments.Wallet, error)
}, outTradeNo string, amount, points int64) (payments.Order, payments.Wallet) {
	t.Helper()
	order, err := store.CreateOrder(context.Background(), payments.Order{
		SiteID: "site_1", UserID: "user_1", OutTradeNo: outTradeNo,
		Provider: payments.ProviderStripe, Purpose: payments.PurposeRecharge,
		AmountMinor: amount, Currency: "CNY", Status: payments.StatusPending,
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	})
	require.NoError(t, err)
	wallet, err := store.SettleOrder(context.Background(), payments.Settlement{
		OrderID: order.ID, AmountMinor: amount, Currency: "CNY",
		PaidAt: time.Now().UTC(), Points: points,
	})
	require.NoError(t, err)
	return order, wallet
}

func TestRefundRechargeReversesBalanceAndPoints(t *testing.T) {
	ctx := context.Background()
	store := newStore(t)
	recharge, wallet := settledRecharge(t, store, "refund_fund", 1000, 100)
	require.EqualValues(t, 1000, wallet.BalanceMinor)

	// Spend part of the credit before the top-up is refunded.
	_, wallet, err := store.BuyWithBalance(ctx, payments.BalancePurchase{
		Order: payments.Order{
			SiteID: "site_1", UserID: "user_1", OutTradeNo: "refund_article",
			Provider: payments.ProviderBalance, Purpose: payments.PurposeArticle,
			TargetID: "content_refund", AmountMinor: 300, Currency: "CNY", Status: payments.StatusPaid,
			ExpiresAt: time.Now().UTC(),
		},
		WalletSiteID: "site_1", WalletUserID: "user_1",
		AmountMinor: 300, Currency: "CNY", Purpose: payments.PurposeArticle,
		TargetID: "content_refund", Audit: payments.Audit{At: time.Now().UTC()},
	})
	require.NoError(t, err)
	require.EqualValues(t, 700, wallet.BalanceMinor)

	refund, err := store.CreateRefund(ctx, payments.Refund{
		ID: "refund_1", SiteID: "site_1", OrderID: recharge.ID, UserID: "user_1",
		Provider: payments.ProviderStripe, AmountMinor: 1000, Currency: "CNY",
		Status: "pending", IdempotencyKey: "refund-key-1", Reason: "requested_by_customer",
	})
	require.NoError(t, err)
	order, wallet, err := store.ApplyRefund(ctx, payments.RefundApplication{
		RefundID: refund.ID, SiteID: "site_1", ProviderRefundID: "re_1", At: time.Now().UTC(),
	})
	require.NoError(t, err)
	require.Equal(t, payments.StatusRefunded, order.Status)
	require.EqualValues(t, 1000, order.RefundedMinor)
	require.EqualValues(t, -300, wallet.BalanceMinor, "a spent top-up leaves an honest negative balance")
	require.EqualValues(t, 0, wallet.Points)

	// Replaying the same refund row must not reverse twice.
	_, wallet, err = store.ApplyRefund(ctx, payments.RefundApplication{RefundID: refund.ID, SiteID: "site_1"})
	require.NoError(t, err)
	require.EqualValues(t, -300, wallet.BalanceMinor)
	require.EqualValues(t, 0, wallet.Points)
}

func TestRefundBalanceArticleCreditsBalanceAndRevokesEntitlement(t *testing.T) {
	ctx := context.Background()
	store := newStore(t)
	_, wallet := settledRecharge(t, store, "article_fund", 500, 0)
	purchase, wallet, err := store.BuyWithBalance(ctx, payments.BalancePurchase{
		Order: payments.Order{
			SiteID: "site_1", UserID: "user_1", OutTradeNo: "article_buy",
			Provider: payments.ProviderBalance, Purpose: payments.PurposeArticle,
			TargetID: "content_article_refund", AmountMinor: 200, Currency: "CNY", Status: payments.StatusPaid,
			ExpiresAt: time.Now().UTC(),
		},
		WalletSiteID: "site_1", WalletUserID: "user_1",
		AmountMinor: 200, Currency: "CNY", Purpose: payments.PurposeArticle,
		TargetID: "content_article_refund", Audit: payments.Audit{At: time.Now().UTC()},
	})
	require.NoError(t, err)
	require.EqualValues(t, 300, wallet.BalanceMinor)

	refund, err := store.CreateRefund(ctx, payments.Refund{
		ID: "refund_article", SiteID: "site_1", OrderID: purchase.ID, UserID: "user_1",
		Provider: payments.ProviderBalance, AmountMinor: 200, Currency: "CNY",
		Status: "pending", Reason: "duplicate",
	})
	require.NoError(t, err)
	order, wallet, err := store.ApplyRefund(ctx, payments.RefundApplication{
		RefundID: refund.ID, SiteID: "site_1", At: time.Now().UTC(),
	})
	require.NoError(t, err)
	require.Equal(t, payments.StatusRefunded, order.Status)
	require.EqualValues(t, 500, wallet.BalanceMinor)
	owned, err := store.HasEntitlement(ctx, "site_1", "user_1", "content_article_refund")
	require.NoError(t, err)
	require.False(t, owned)
}

func TestDisputeRevokesArticleEntitlementIdempotently(t *testing.T) {
	ctx := context.Background()
	store := newStore(t)
	order, err := store.CreateOrder(ctx, payments.Order{
		SiteID: "site_1", UserID: "user_1", OutTradeNo: "dispute_order",
		Provider: payments.ProviderStripe, Purpose: payments.PurposeArticle, TargetID: "content_disputed",
		AmountMinor: 400, Currency: "CNY", Status: payments.StatusPending,
		ExpiresAt: time.Now().UTC().Add(time.Hour),
	})
	require.NoError(t, err)
	_, err = store.SettleOrder(ctx, payments.Settlement{
		OrderID: order.ID, AmountMinor: 400, Currency: "CNY",
		ProviderTradeNo: "pi_dispute", PaidAt: time.Now().UTC(), Points: 40,
	})
	require.NoError(t, err)
	owned, err := store.HasEntitlement(ctx, "site_1", "user_1", "content_disputed")
	require.NoError(t, err)
	require.True(t, owned)

	dispute, err := store.CreateDispute(ctx, payments.Dispute{
		ID: "dispute_1", SiteID: "site_1", OrderID: order.ID, UserID: "user_1",
		Provider: payments.ProviderStripe, ProviderDisputeID: "dp_1",
		Status: "open", Reason: "fraudulent", AmountMinor: 400, Currency: "CNY",
	})
	require.NoError(t, err)
	updated, wallet, err := store.ApplyDispute(ctx, payments.DisputeApplication{
		DisputeID: dispute.ID, SiteID: "site_1", At: time.Now().UTC(),
	})
	require.NoError(t, err)
	require.Equal(t, payments.StatusDisputed, updated.Status)
	require.EqualValues(t, 0, wallet.BalanceMinor)
	require.EqualValues(t, 0, wallet.Points)
	owned, err = store.HasEntitlement(ctx, "site_1", "user_1", "content_disputed")
	require.NoError(t, err)
	require.False(t, owned)

	// The provider repeats dispute notifications; the reversal must be stable.
	_, wallet, err = store.ApplyDispute(ctx, payments.DisputeApplication{DisputeID: dispute.ID, SiteID: "site_1"})
	require.NoError(t, err)
	require.EqualValues(t, 0, wallet.Points)
}
