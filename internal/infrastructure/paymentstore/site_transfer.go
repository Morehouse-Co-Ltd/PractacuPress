package paymentstore

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	entgen "github.com/practacu/practacu-press/internal/ent"
	"github.com/practacu/practacu-press/internal/ent/contententitlement"
	"github.com/practacu/practacu-press/internal/ent/membership"
	"github.com/practacu/practacu-press/internal/ent/paymentdispute"
	"github.com/practacu/practacu-press/internal/ent/paymentidentity"
	"github.com/practacu/practacu-press/internal/ent/paymentorder"
	"github.com/practacu/practacu-press/internal/ent/paymentrefund"
	"github.com/practacu/practacu-press/internal/ent/paymentsetting"
	"github.com/practacu/practacu-press/internal/ent/wallet"
	"github.com/practacu/practacu-press/internal/ent/walletentry"
	"github.com/practacu/practacu-press/internal/payments"
)

// ExportSitePayments writes the non-secret payment state of a site as the
// payments.json entry of a portable site export. Gateway secrets are excluded
// on purpose; see payments.PaymentTransfer.
func (s *Store) ExportSitePayments(ctx context.Context, siteID string) ([]byte, error) {
	out := payments.PaymentTransfer{Version: 1}
	if setting, err := s.client.PaymentSetting.Query().
		Where(paymentsetting.SiteIDEQ(siteID)).Only(ctx); err == nil {
		if json.Valid([]byte(setting.Document)) {
			out.Settings = json.RawMessage(setting.Document)
		}
	} else if !entgen.IsNotFound(err) {
		return nil, err
	}
	wallets, err := s.client.Wallet.Query().Where(wallet.SiteIDEQ(siteID)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range wallets {
		out.Wallets = append(out.Wallets, payments.Wallet{
			SiteID: siteID, UserID: row.UserID, Currency: row.Currency,
			BalanceMinor: row.BalanceMinor, Points: row.Points, UpdatedAt: row.UpdatedAt,
		})
	}
	entries, err := s.client.WalletEntry.Query().
		Where(walletentry.SiteIDEQ(siteID)).
		Order(entgen.Asc(walletentry.FieldCreatedAt)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range entries {
		out.Entries = append(out.Entries, payments.PaymentTransferEntry{
			ID: row.ID, UserID: row.UserID, Kind: row.Kind,
			BalanceDeltaMinor: row.BalanceDeltaMinor, PointsDelta: row.PointsDelta,
			BalanceAfterMinor: row.BalanceAfterMinor, PointsAfter: row.PointsAfter,
			OrderID: deref(row.OrderID), ContentID: deref(row.ContentID), ActorID: deref(row.ActorID),
			Note: row.Note, CreatedAt: row.CreatedAt,
		})
	}
	orders, err := s.client.PaymentOrder.Query().
		Where(paymentorder.SiteIDEQ(siteID)).
		Order(entgen.Asc(paymentorder.FieldCreatedAt)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range orders {
		out.Orders = append(out.Orders, payments.PaymentTransferOrder{
			ID: row.ID, UserID: row.UserID, OutTradeNo: row.OutTradeNo,
			Provider: row.Provider, Purpose: row.Purpose, TargetID: deref(row.TargetID),
			AmountMinor: row.AmountMinor, Currency: row.Currency, Status: row.Status,
			ProviderOrderID: deref(row.ProviderOrderID), ProviderTradeNo: deref(row.ProviderTradeNo),
			ProviderEventID: deref(row.ProviderEventID), IdempotencyKey: deref(row.IdempotencyKey),
			RefundedMinor: row.RefundedMinor, Note: row.Note, ExpiresAt: row.ExpiresAt,
			PaidAt: row.PaidAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
		})
	}
	memberships, err := s.client.Membership.Query().Where(membership.SiteIDEQ(siteID)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range memberships {
		out.Memberships = append(out.Memberships, payments.Membership{
			ID: row.ID, SiteID: siteID, UserID: row.UserID, StartsAt: row.StartsAt,
			ExpiresAt: row.ExpiresAt, OrderID: deref(row.OrderID), CreatedAt: row.CreatedAt,
		})
	}
	entitlements, err := s.client.ContentEntitlement.Query().
		Where(contententitlement.SiteIDEQ(siteID)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range entitlements {
		out.Entitlements = append(out.Entitlements, payments.Entitlement{
			ID: row.ID, SiteID: siteID, UserID: row.UserID, ContentID: row.ContentID,
			OrderID: deref(row.OrderID), CreatedAt: row.CreatedAt,
		})
	}
	refunds, err := s.client.PaymentRefund.Query().Where(paymentrefund.SiteIDEQ(siteID)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range refunds {
		out.Refunds = append(out.Refunds, toRefund(row))
	}
	disputes, err := s.client.PaymentDispute.Query().Where(paymentdispute.SiteIDEQ(siteID)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range disputes {
		out.Disputes = append(out.Disputes, toDispute(row))
	}
	identities, err := s.client.PaymentIdentity.Query().Where(paymentidentity.SiteIDEQ(siteID)).All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range identities {
		out.Identities = append(out.Identities, toIdentity(row))
	}
	return json.MarshalIndent(out, "", "  ")
}

// ImportSitePayments writes payments.json into the target site only when the
// target still has no payment state. Merging two ledgers silently could double
// balances, so an existing payment store is a skip with an explanatory notice.
func (s *Store) ImportSitePayments(ctx context.Context, siteID string, data []byte, contentIDMap map[string]string) (payments.PaymentImportResult, error) {
	var source payments.PaymentTransfer
	if err := json.Unmarshal(data, &source); err != nil {
		return payments.PaymentImportResult{}, fmt.Errorf("payments.json: %w", err)
	}
	if source.Version != 1 {
		return payments.PaymentImportResult{}, fmt.Errorf("payments.json: unsupported version %d", source.Version)
	}
	hasData, err := s.siteHasPaymentData(ctx, siteID)
	if err != nil {
		return payments.PaymentImportResult{}, err
	}
	if hasData {
		return payments.PaymentImportResult{
			Skipped: true,
			Notice:  "目标站点已有支付数据，未覆盖；已保留原支付状态",
		}, nil
	}
	if len(source.Wallets) == 0 && len(source.Orders) == 0 && len(source.Entries) == 0 &&
		len(source.Memberships) == 0 && len(source.Entitlements) == 0 &&
		len(source.Refunds) == 0 && len(source.Disputes) == 0 && len(source.Identities) == 0 &&
		len(source.Settings) == 0 {
		return payments.PaymentImportResult{Notice: "导出包不包含支付数据"}, nil
	}
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return payments.PaymentImportResult{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	now := time.Now().UTC()
	if len(source.Settings) > 0 && string(source.Settings) != "null" {
		if err := tx.PaymentSetting.Create().
			SetSiteID(siteID).
			SetDocument(string(source.Settings)).
			SetSecrets("{}").
			SetRevision(1).
			SetCreatedAt(now).
			SetUpdatedAt(now).
			Exec(ctx); err != nil {
			return payments.PaymentImportResult{}, err
		}
	}
	result := payments.PaymentImportResult{Imported: true}
	orderIDMap := make(map[string]string, len(source.Orders))
	oldToNewContent := func(id string) string {
		if mapped, ok := contentIDMap[id]; ok && mapped != "" {
			return mapped
		}
		return id
	}
	for _, row := range source.Wallets {
		if err := tx.Wallet.Create().
			SetSiteID(siteID).SetUserID(row.UserID).SetCurrency(row.Currency).
			SetBalanceMinor(row.BalanceMinor).SetPoints(row.Points).SetVersion(1).
			SetCreatedAt(now).SetUpdatedAt(now).Exec(ctx); err != nil {
			return payments.PaymentImportResult{}, err
		}
		result.Wallets++
	}
	for _, row := range source.Orders {
		id := row.ID
		idExists, idErr := tx.PaymentOrder.Query().Where(paymentorder.IDEQ(id)).Exist(ctx)
		if idErr != nil {
			return payments.PaymentImportResult{}, idErr
		}
		if idExists {
			id = uuid.NewString()
		}
		orderIDMap[row.ID] = id
		outTradeNo := row.OutTradeNo
		outTradeExists, err := tx.PaymentOrder.Query().Where(paymentorder.OutTradeNoEQ(outTradeNo)).Exist(ctx)
		if err != nil {
			return payments.PaymentImportResult{}, err
		}
		if outTradeExists {
			// out_trade_no is globally unique in the database, while a site
			// package may be imported beside its source. Historical provider
			// identifiers stay on the row; only the local display identifier moves.
			outTradeNo = strings.ReplaceAll(uuid.NewString(), "-", "")
		}
		targetID := row.TargetID
		if row.Purpose == payments.PurposeArticle {
			targetID = oldToNewContent(targetID)
		}
		builder := tx.PaymentOrder.Create().
			SetID(id).
			SetSiteID(siteID).
			SetUserID(row.UserID).
			SetOutTradeNo(outTradeNo).
			SetProvider(row.Provider).
			SetPurpose(row.Purpose).
			SetAmountMinor(row.AmountMinor).
			SetCurrency(row.Currency).
			SetStatus(row.Status).
			SetRequestHash("").
			SetPayPayload("").
			SetNote(row.Note).
			SetRefundedMinor(row.RefundedMinor).
			SetExpiresAt(row.ExpiresAt).
			SetCreatedAt(row.CreatedAt).
			SetUpdatedAt(row.UpdatedAt)
		if targetID != "" {
			builder.SetTargetID(targetID)
		}
		if row.ProviderOrderID != "" {
			builder.SetProviderOrderID(row.ProviderOrderID)
		}
		if row.ProviderTradeNo != "" {
			builder.SetProviderTradeNo(row.ProviderTradeNo)
		}
		if row.ProviderEventID != "" {
			builder.SetProviderEventID(row.ProviderEventID)
		}
		if row.IdempotencyKey != "" {
			builder.SetIdempotencyKey(row.IdempotencyKey)
		}
		if row.PaidAt != nil {
			builder.SetPaidAt(*row.PaidAt)
		}
		if err := builder.Exec(ctx); err != nil {
			return payments.PaymentImportResult{}, err
		}
		result.Orders++
	}
	for _, row := range source.Entries {
		orderID := orderIDMap[row.OrderID]
		if orderID == "" {
			orderID = row.OrderID
		}
		contentID := oldToNewContent(row.ContentID)
		builder := tx.WalletEntry.Create().
			SetSiteID(siteID).SetUserID(row.UserID).SetKind(row.Kind).
			SetBalanceDeltaMinor(row.BalanceDeltaMinor).SetPointsDelta(row.PointsDelta).
			SetBalanceAfterMinor(row.BalanceAfterMinor).SetPointsAfter(row.PointsAfter).
			SetNote(row.Note).SetCreatedAt(row.CreatedAt)
		if orderID != "" {
			builder.SetOrderID(orderID)
		}
		if contentID != "" {
			builder.SetContentID(contentID)
		}
		if row.ActorID != "" {
			builder.SetActorID(row.ActorID)
		}
		if err := builder.Exec(ctx); err != nil {
			return payments.PaymentImportResult{}, err
		}
		result.Entries++
	}
	for _, row := range source.Memberships {
		orderID := orderIDMap[row.OrderID]
		if orderID == "" {
			orderID = row.OrderID
		}
		builder := tx.Membership.Create().
			SetSiteID(siteID).SetUserID(row.UserID).
			SetStartsAt(row.StartsAt).SetExpiresAt(row.ExpiresAt).SetCreatedAt(now)
		if orderID != "" {
			builder.SetOrderID(orderID)
		}
		if _, err := builder.Save(ctx); err != nil {
			return payments.PaymentImportResult{}, err
		}
	}
	for _, row := range source.Entitlements {
		orderID := orderIDMap[row.OrderID]
		if orderID == "" {
			orderID = row.OrderID
		}
		builder := tx.ContentEntitlement.Create().
			SetSiteID(siteID).SetUserID(row.UserID).
			SetContentID(oldToNewContent(row.ContentID)).SetCreatedAt(row.CreatedAt)
		if orderID != "" {
			builder.SetOrderID(orderID)
		}
		if _, err := builder.Save(ctx); err != nil {
			return payments.PaymentImportResult{}, err
		}
	}
	for _, row := range source.Refunds {
		orderID := orderIDMap[row.OrderID]
		if orderID == "" {
			orderID = row.OrderID
		}
		builder := tx.PaymentRefund.Create().
			SetSiteID(siteID).SetOrderID(orderID).SetUserID(row.UserID).
			SetProvider(row.Provider).SetAmountMinor(row.AmountMinor).SetCurrency(row.Currency).
			SetStatus(row.Status).SetReason(row.Reason).SetNote(row.Note).
			SetCreatedAt(row.CreatedAt).SetUpdatedAt(row.UpdatedAt)
		if row.ProviderRefundID != "" {
			builder.SetProviderRefundID(row.ProviderRefundID)
		}
		if row.IdempotencyKey != "" {
			builder.SetIdempotencyKey(row.IdempotencyKey)
		}
		if err := builder.Exec(ctx); err != nil {
			return payments.PaymentImportResult{}, err
		}
	}
	for _, row := range source.Disputes {
		orderID := orderIDMap[row.OrderID]
		if orderID == "" {
			orderID = row.OrderID
		}
		builder := tx.PaymentDispute.Create().
			SetSiteID(siteID).SetOrderID(orderID).SetUserID(row.UserID).
			SetProvider(row.Provider).SetStatus(row.Status).SetReason(row.Reason).
			SetAmountMinor(row.AmountMinor).SetCurrency(row.Currency).SetNote(row.Note).
			SetCreatedAt(row.CreatedAt).SetUpdatedAt(now)
		if row.ProviderDisputeID != "" {
			builder.SetProviderDisputeID(row.ProviderDisputeID)
		}
		if row.ResolvedAt != nil {
			builder.SetResolvedAt(*row.ResolvedAt)
		}
		if err := builder.Exec(ctx); err != nil {
			return payments.PaymentImportResult{}, err
		}
	}
	for _, row := range source.Identities {
		builder := tx.PaymentIdentity.Create().
			SetSiteID(siteID).SetUserID(row.UserID).SetProvider(row.Provider).
			SetOpenID(row.OpenID).SetCreatedAt(row.CreatedAt).SetUpdatedAt(now)
		if row.UnionID != "" {
			builder.SetUnionID(row.UnionID)
		}
		if err := builder.Exec(ctx); err != nil {
			return payments.PaymentImportResult{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return payments.PaymentImportResult{}, err
	}
	committed = true
	return result, nil
}

func (s *Store) siteHasPaymentData(ctx context.Context, siteID string) (bool, error) {
	checks := []func() (bool, error){
		func() (bool, error) {
			return s.client.PaymentSetting.Query().Where(paymentsetting.SiteIDEQ(siteID)).Exist(ctx)
		},
		func() (bool, error) { return s.client.Wallet.Query().Where(wallet.SiteIDEQ(siteID)).Exist(ctx) },
		func() (bool, error) {
			return s.client.PaymentOrder.Query().Where(paymentorder.SiteIDEQ(siteID)).Exist(ctx)
		},
		func() (bool, error) {
			return s.client.Membership.Query().Where(membership.SiteIDEQ(siteID)).Exist(ctx)
		},
		func() (bool, error) {
			return s.client.ContentEntitlement.Query().Where(contententitlement.SiteIDEQ(siteID)).Exist(ctx)
		},
		func() (bool, error) {
			return s.client.PaymentRefund.Query().Where(paymentrefund.SiteIDEQ(siteID)).Exist(ctx)
		},
		func() (bool, error) {
			return s.client.PaymentDispute.Query().Where(paymentdispute.SiteIDEQ(siteID)).Exist(ctx)
		},
		func() (bool, error) {
			return s.client.PaymentIdentity.Query().Where(paymentidentity.SiteIDEQ(siteID)).Exist(ctx)
		},
	}
	for _, check := range checks {
		exists, err := check()
		if err != nil {
			return false, err
		}
		if exists {
			return true, nil
		}
	}
	return false, nil
}
