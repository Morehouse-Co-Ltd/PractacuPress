package paymentstore_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/practacu/practacu-press/internal/payments"
)

func TestExportAndImportSitePayments(t *testing.T) {
	ctx := context.Background()
	store := newStore(t)
	recharge, _ := settledRecharge(t, store, "transfer_recharge", 800, 80)
	payload, err := store.ExportSitePayments(ctx, "site_1")
	require.NoError(t, err)
	require.Contains(t, string(payload), recharge.ID)

	result, err := store.ImportSitePayments(ctx, "site_2", payload, nil)
	require.NoError(t, err)
	require.True(t, result.Imported)
	require.Equal(t, 1, result.Orders)

	importedOrders, _, err := store.ListOrders(ctx, payments.OrderFilter{SiteID: "site_2"})
	require.NoError(t, err)
	require.Len(t, importedOrders, 1)
	require.Equal(t, payments.StatusPaid, importedOrders[0].Status)
	require.Equal(t, recharge.AmountMinor, importedOrders[0].AmountMinor)
	importedWallet, err := store.Wallet(ctx, "site_2", "user_1")
	require.NoError(t, err)
	require.EqualValues(t, 800, importedWallet.BalanceMinor)
	require.EqualValues(t, 80, importedWallet.Points)

	again, err := store.ImportSitePayments(ctx, "site_2", payload, nil)
	require.NoError(t, err)
	require.True(t, again.Skipped)
}

func TestExportSitePaymentsOmitsSecrets(t *testing.T) {
	ctx := context.Background()
	store := newStore(t)
	// Settings writes are normally encrypted by the service; only the document
	// (non-secret configuration) should ever appear in the export.
	_, err := store.SaveSetting(ctx, payments.SettingInput{
		SiteID: "site_1", Document: []byte(`{"enabled":true}`), Secrets: []byte(`{"stripe.secret_key":"sealed"}`),
		ExpectedRevision: 0, Audit: payments.Audit{SiteID: "site_1", Action: "test", At: time.Now().UTC()},
	})
	require.NoError(t, err)
	payload, err := store.ExportSitePayments(ctx, "site_1")
	require.NoError(t, err)
	require.Contains(t, string(payload), `"enabled"`)
	require.NotContains(t, string(payload), "sealed")
}
