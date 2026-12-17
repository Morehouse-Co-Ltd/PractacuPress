// Package paymentstore implements the payments repository on Ent.
package paymentstore

import (
	"context"
	"fmt"
	"time"

	entgen "github.com/practacu/practacu-press/internal/ent"
	"github.com/practacu/practacu-press/internal/ent/contententitlement"
	"github.com/practacu/practacu-press/internal/ent/membership"
	"github.com/practacu/practacu-press/internal/ent/paymentdispute"
	"github.com/practacu/practacu-press/internal/ent/paymentorder"
	"github.com/practacu/practacu-press/internal/ent/paymentsetting"
	"github.com/practacu/practacu-press/internal/ent/wallet"
	"github.com/practacu/practacu-press/internal/ent/walletentry"
	"github.com/practacu/practacu-press/internal/payments"
)

// Store implements payments.Repository.
type Store struct {
	client *entgen.Client
}

// New builds a store around a generated client.
func New(client *entgen.Client) *Store { return &Store{client: client} }

var _ payments.Repository = (*Store)(nil)

// Setting returns the raw stored configuration of a site.
func (s *Store) Setting(ctx context.Context, siteID string) (payments.SettingRecord, error) {
	row, err := s.client.PaymentSetting.Query().
		Where(paymentsetting.SiteIDEQ(siteID)).
		Only(ctx)
	if err != nil {
		return payments.SettingRecord{}, mapError(err)
	}
	return payments.SettingRecord{
		SiteID:    row.SiteID,
		Document:  []byte(row.Document),
		Secrets:   []byte(row.Secrets),
		Revision:  row.Revision,
		UpdatedAt: row.UpdatedAt,
	}, nil
}

// SaveSetting upserts the document with a revision CAS.
func (s *Store) SaveSetting(ctx context.Context, in payments.SettingInput) (payments.SettingRecord, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return payments.SettingRecord{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	existing, err := tx.PaymentSetting.Query().
		Where(paymentsetting.SiteIDEQ(in.SiteID)).
		Only(ctx)
	switch {
	case err == nil:
		if in.ExpectedRevision != existing.Revision {
			return payments.SettingRecord{}, payments.ErrConflict
		}
		updated, err := tx.PaymentSetting.UpdateOneID(existing.ID).
			SetDocument(string(in.Document)).
			SetSecrets(string(in.Secrets)).
			SetRevision(existing.Revision + 1).
			Save(ctx)
		if err != nil {
			return payments.SettingRecord{}, err
		}
		if err := insertAudit(ctx, tx.Client(), in.Audit); err != nil {
			return payments.SettingRecord{}, err
		}
		if err := tx.Commit(); err != nil {
			return payments.SettingRecord{}, err
		}
		committed = true
		return payments.SettingRecord{
			SiteID:    updated.SiteID,
			Document:  []byte(updated.Document),
			Secrets:   []byte(updated.Secrets),
			Revision:  updated.Revision,
			UpdatedAt: updated.UpdatedAt,
		}, nil
	case entgen.IsNotFound(err):
		if in.ExpectedRevision != 0 {
			return payments.SettingRecord{}, payments.ErrConflict
		}
		created, err := tx.PaymentSetting.Create().
			SetSiteID(in.SiteID).
			SetDocument(string(in.Document)).
			SetSecrets(string(in.Secrets)).
			SetRevision(1).
			Save(ctx)
		if err != nil {
			return payments.SettingRecord{}, err
		}
		if err := insertAudit(ctx, tx.Client(), in.Audit); err != nil {
			return payments.SettingRecord{}, err
		}
		if err := tx.Commit(); err != nil {
			return payments.SettingRecord{}, err
		}
		committed = true
		return payments.SettingRecord{
			SiteID:    created.SiteID,
			Document:  []byte(created.Document),
			Secrets:   []byte(created.Secrets),
			Revision:  created.Revision,
			UpdatedAt: created.UpdatedAt,
		}, nil
	default:
		return payments.SettingRecord{}, err
	}
}

// Wallet returns one member's wallet.
func (s *Store) Wallet(ctx context.Context, siteID, userID string) (payments.Wallet, error) {
	row, err := s.client.Wallet.Query().
		Where(wallet.SiteIDEQ(siteID), wallet.UserIDEQ(userID)).
		Only(ctx)
	if err != nil {
		return payments.Wallet{}, mapError(err)
	}
	return toWallet(row), nil
}

// Entries returns one page of the wallet ledger.
func (s *Store) Entries(ctx context.Context, siteID, userID string, limit int, after payments.Cursor) ([]payments.WalletEntry, string, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	query := s.client.WalletEntry.Query().
		Where(walletentry.SiteIDEQ(siteID), walletentry.UserIDEQ(userID)).
		Order(entgen.Desc(walletentry.FieldCreatedAt), entgen.Desc(walletentry.FieldID)).
		Limit(limit + 1)
	if !after.CreatedAt.IsZero() {
		query = query.Where(walletentry.Or(
			walletentry.CreatedAtLT(after.CreatedAt),
			walletentry.And(walletentry.CreatedAtEQ(after.CreatedAt), walletentry.IDLT(after.ID)),
		))
	}
	rows, err := query.All(ctx)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		next = last.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + last.ID
	}
	out := make([]payments.WalletEntry, 0, len(rows))
	for _, row := range rows {
		out = append(out, toEntry(row))
	}
	return out, next, nil
}

// CreateOrder stores a new order.
func (s *Store) CreateOrder(ctx context.Context, order payments.Order) (payments.Order, error) {
	builder := s.client.PaymentOrder.Create().
		SetSiteID(order.SiteID).
		SetUserID(order.UserID).
		SetOutTradeNo(order.OutTradeNo).
		SetProvider(order.Provider).
		SetPurpose(order.Purpose).
		SetAmountMinor(order.AmountMinor).
		SetCurrency(order.Currency).
		SetStatus(order.Status).
		SetRequestHash(order.RequestHash).
		SetExpiresAt(order.ExpiresAt)
	if order.ID != "" {
		builder.SetID(order.ID)
	}
	if order.TargetID != "" {
		builder.SetTargetID(order.TargetID)
	}
	if order.IdempotencyKey != "" {
		builder.SetIdempotencyKey(order.IdempotencyKey)
	}
	if order.PayPayload != "" {
		builder.SetPayPayload(order.PayPayload)
	}
	row, err := builder.Save(ctx)
	if err != nil {
		if entgen.IsConstraintError(err) {
			return payments.Order{}, payments.ErrConflict
		}
		return payments.Order{}, err
	}
	return toOrder(row), nil
}

// Order returns one order in a site scope.
func (s *Store) Order(ctx context.Context, siteID, orderID string) (payments.Order, error) {
	row, err := s.client.PaymentOrder.Query().
		Where(paymentorder.SiteIDEQ(siteID), paymentorder.IDEQ(orderID)).
		Only(ctx)
	if err != nil {
		return payments.Order{}, mapError(err)
	}
	return toOrder(row), nil
}

// OrderByOutTradeNo is the unauthenticated callback lookup.
func (s *Store) OrderByOutTradeNo(ctx context.Context, outTradeNo string) (payments.Order, error) {
	row, err := s.client.PaymentOrder.Query().
		Where(paymentorder.OutTradeNoEQ(outTradeNo)).
		Only(ctx)
	if err != nil {
		return payments.Order{}, mapError(err)
	}
	return toOrder(row), nil
}

// OrderByIdempotency finds a retried create.
func (s *Store) OrderByIdempotency(ctx context.Context, siteID, userID, key string) (payments.Order, error) {
	row, err := s.client.PaymentOrder.Query().
		Where(
			paymentorder.SiteIDEQ(siteID),
			paymentorder.UserIDEQ(userID),
			paymentorder.IdempotencyKeyEQ(key),
		).
		Only(ctx)
	if err != nil {
		return payments.Order{}, mapError(err)
	}
	return toOrder(row), nil
}

// UpdateOrderPayload stores the provider response needed to finish payment.
func (s *Store) UpdateOrderPayload(ctx context.Context, orderID, providerOrderID, payload string) error {
	builder := s.client.PaymentOrder.UpdateOneID(orderID).SetPayPayload(payload)
	if providerOrderID != "" {
		builder.SetProviderOrderID(providerOrderID)
	}
	return builder.Exec(ctx)
}

// SetOrderStatus is a conditional transition; a losing race reports false.
func (s *Store) SetOrderStatus(ctx context.Context, orderID string, from []string, to, note string) (bool, error) {
	builder := s.client.PaymentOrder.Update().
		Where(paymentorder.IDEQ(orderID), paymentorder.StatusIn(from...)).
		SetStatus(to)
	if note != "" {
		builder.SetNote(note)
	}
	changed, err := builder.Save(ctx)
	if err != nil {
		return false, err
	}
	return changed > 0, nil
}

// ActiveMembership returns the current VIP period.
func (s *Store) ActiveMembership(ctx context.Context, siteID, userID string, at time.Time) (payments.Membership, bool, error) {
	row, err := s.client.Membership.Query().
		Where(
			membership.SiteIDEQ(siteID),
			membership.UserIDEQ(userID),
			membership.ExpiresAtGT(at),
		).
		Order(entgen.Desc(membership.FieldExpiresAt)).
		First(ctx)
	if entgen.IsNotFound(err) {
		return payments.Membership{}, false, nil
	}
	if err != nil {
		return payments.Membership{}, false, err
	}
	return toMembership(row), true, nil
}

// HasEntitlement reports whether the user bought the article.
func (s *Store) HasEntitlement(ctx context.Context, siteID, userID, contentID string) (bool, error) {
	if contentID == "" {
		return false, nil
	}
	return s.client.ContentEntitlement.Query().
		Where(
			contententitlement.SiteIDEQ(siteID),
			contententitlement.UserIDEQ(userID),
			contententitlement.ContentIDEQ(contentID),
		).
		Exist(ctx)
}

// Entitlement loads one entitlement.
func (s *Store) Entitlement(ctx context.Context, siteID, userID, contentID string) (payments.Entitlement, bool, error) {
	if contentID == "" {
		return payments.Entitlement{}, false, nil
	}
	row, err := s.client.ContentEntitlement.Query().
		Where(
			contententitlement.SiteIDEQ(siteID),
			contententitlement.UserIDEQ(userID),
			contententitlement.ContentIDEQ(contentID),
		).
		Only(ctx)
	if entgen.IsNotFound(err) {
		return payments.Entitlement{}, false, nil
	}
	if err != nil {
		return payments.Entitlement{}, false, err
	}
	return payments.Entitlement{
		ID: row.ID, SiteID: row.SiteID, UserID: row.UserID,
		ContentID: row.ContentID, OrderID: deref(row.OrderID), CreatedAt: row.CreatedAt,
	}, true, nil
}

// LatestMembership returns the newest membership row even after it expired.
func (s *Store) LatestMembership(ctx context.Context, siteID, userID string) (payments.Membership, bool, error) {
	row, err := s.client.Membership.Query().
		Where(membership.SiteIDEQ(siteID), membership.UserIDEQ(userID)).
		Order(entgen.Desc(membership.FieldExpiresAt)).
		First(ctx)
	if entgen.IsNotFound(err) {
		return payments.Membership{}, false, nil
	}
	if err != nil {
		return payments.Membership{}, false, err
	}
	return toMembership(row), true, nil
}

// SettleOrder marks an external order paid and applies its fulfilment in one
// transaction. Repeating an already paid order is a no-op.
func (s *Store) SettleOrder(ctx context.Context, in payments.Settlement) (payments.Wallet, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return payments.Wallet{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	order, err := tx.PaymentOrder.Get(ctx, in.OrderID)
	if err != nil {
		return payments.Wallet{}, mapError(err)
	}
	current, err := ensureWallet(ctx, tx.Client(), order.SiteID, order.UserID, order.Currency)
	if err != nil {
		return payments.Wallet{}, err
	}
	if order.Status == payments.StatusPaid {
		if err := tx.Commit(); err != nil {
			return payments.Wallet{}, err
		}
		committed = true
		return toWallet(current), nil
	}

	update := tx.PaymentOrder.Update().
		Where(
			paymentorder.IDEQ(order.ID),
			paymentorder.StatusIn(payments.StatusPending, payments.StatusReview, payments.StatusExpired),
		).
		SetStatus(payments.StatusPaid).
		SetPaidAt(in.PaidAt).
		SetPayPayload("")
	if in.ProviderOrderID != "" {
		update.SetProviderOrderID(in.ProviderOrderID)
	}
	if in.ProviderTradeNo != "" {
		update.SetProviderTradeNo(in.ProviderTradeNo)
	}
	if in.ProviderEventID != "" {
		update.SetProviderEventID(in.ProviderEventID)
	}
	changed, err := update.Save(ctx)
	if err != nil {
		return payments.Wallet{}, err
	}
	if changed == 0 {
		latest, getErr := tx.PaymentOrder.Get(ctx, order.ID)
		if getErr != nil {
			return payments.Wallet{}, mapError(getErr)
		}
		if latest.Status != payments.StatusPaid {
			return payments.Wallet{}, payments.ErrNotPayable
		}
		if err := tx.Commit(); err != nil {
			return payments.Wallet{}, err
		}
		committed = true
		return toWallet(current), nil
	}

	switch order.Purpose {
	case payments.PurposeRecharge:
		current, err = updateWalletBalances(ctx, tx.Client(), current, order.AmountMinor, 0)
		if err != nil {
			return payments.Wallet{}, err
		}
		if err := insertEntry(ctx, tx.Client(), payments.WalletEntry{
			SiteID: order.SiteID, UserID: order.UserID, Kind: payments.EntryRecharge,
			BalanceDeltaMinor: order.AmountMinor, BalanceAfterMinor: current.BalanceMinor,
			PointsAfter: current.Points, OrderID: order.ID,
			Note: "recharge " + order.Provider,
		}); err != nil {
			return payments.Wallet{}, err
		}
	case payments.PurposeArticle:
		targetID := deref(order.TargetID)
		if targetID == "" {
			return payments.Wallet{}, payments.ErrNotPayable
		}
		if err := ensureEntitlement(ctx, tx.Client(), order.SiteID, order.UserID, targetID, order.ID); err != nil {
			return payments.Wallet{}, err
		}
	case payments.PurposeVIP:
		if err := insertMembership(ctx, tx.Client(), order, in); err != nil {
			return payments.Wallet{}, err
		}
	default:
		return payments.Wallet{}, payments.ErrNotPayable
	}

	if in.Points > 0 {
		current, err = updateWalletBalances(ctx, tx.Client(), current, 0, in.Points)
		if err != nil {
			return payments.Wallet{}, err
		}
		if err := insertEntry(ctx, tx.Client(), payments.WalletEntry{
			SiteID: order.SiteID, UserID: order.UserID, Kind: payments.EntryPointsEarn,
			PointsDelta: in.Points, PointsAfter: current.Points,
			BalanceAfterMinor: current.BalanceMinor, OrderID: order.ID,
			Note: "points for " + order.Purpose,
		}); err != nil {
			return payments.Wallet{}, err
		}
	}

	if err := insertAudit(ctx, tx.Client(), in.Audit); err != nil {
		return payments.Wallet{}, err
	}
	if err := tx.Commit(); err != nil {
		return payments.Wallet{}, err
	}
	committed = true
	return toWallet(current), nil
}

// BuyWithBalance debits the wallet and fulfils an article or VIP purchase.
func (s *Store) BuyWithBalance(ctx context.Context, in payments.BalancePurchase) (payments.Order, payments.Wallet, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()

	if key := in.Order.IdempotencyKey; key != "" {
		existing, findErr := tx.PaymentOrder.Query().
			Where(
				paymentorder.SiteIDEQ(in.Order.SiteID),
				paymentorder.UserIDEQ(in.Order.UserID),
				paymentorder.IdempotencyKeyEQ(key),
			).
			Only(ctx)
		if findErr == nil {
			if existing.RequestHash != "" && in.Order.RequestHash != "" && existing.RequestHash != in.Order.RequestHash {
				return payments.Order{}, payments.Wallet{}, payments.ErrConflict
			}
			if existing.Status != payments.StatusPaid {
				return payments.Order{}, payments.Wallet{}, payments.ErrConflict
			}
			current, walletErr := ensureWallet(ctx, tx.Client(), existing.SiteID, existing.UserID, existing.Currency)
			if walletErr != nil {
				return payments.Order{}, payments.Wallet{}, walletErr
			}
			if err := tx.Commit(); err != nil {
				return payments.Order{}, payments.Wallet{}, err
			}
			committed = true
			return toOrder(existing), toWallet(current), nil
		}
		if !entgen.IsNotFound(findErr) {
			return payments.Order{}, payments.Wallet{}, findErr
		}
	}

	if in.Purpose == payments.PurposeArticle {
		owned, err := tx.ContentEntitlement.Query().
			Where(
				contententitlement.SiteIDEQ(in.WalletSiteID),
				contententitlement.UserIDEQ(in.WalletUserID),
				contententitlement.ContentIDEQ(in.TargetID),
			).
			Exist(ctx)
		if err != nil {
			return payments.Order{}, payments.Wallet{}, err
		}
		if owned {
			return payments.Order{}, payments.Wallet{}, payments.ErrAlreadyOwned
		}
	}

	current, err := ensureWallet(ctx, tx.Client(), in.WalletSiteID, in.WalletUserID, in.Currency)
	if err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	current, err = debitWallet(ctx, tx.Client(), current, in.AmountMinor)
	if err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}

	order := in.Order
	order.Status = payments.StatusPaid
	paidAt := in.Audit.At
	if paidAt.IsZero() {
		paidAt = time.Now().UTC()
	}
	order.PaidAt = &paidAt
	builder := tx.PaymentOrder.Create().
		SetSiteID(order.SiteID).
		SetUserID(order.UserID).
		SetOutTradeNo(order.OutTradeNo).
		SetProvider(order.Provider).
		SetPurpose(order.Purpose).
		SetAmountMinor(order.AmountMinor).
		SetCurrency(order.Currency).
		SetStatus(order.Status).
		SetPaidAt(*order.PaidAt).
		SetExpiresAt(order.ExpiresAt).
		SetRequestHash(order.RequestHash)
	if order.ID != "" {
		builder.SetID(order.ID)
	}
	if order.TargetID != "" {
		builder.SetTargetID(order.TargetID)
	}
	if order.IdempotencyKey != "" {
		builder.SetIdempotencyKey(order.IdempotencyKey)
	}
	created, err := builder.Save(ctx)
	if err != nil {
		if entgen.IsConstraintError(err) {
			return payments.Order{}, payments.Wallet{}, payments.ErrConflict
		}
		return payments.Order{}, payments.Wallet{}, err
	}
	switch in.Purpose {
	case payments.PurposeArticle:
		if err := ensureEntitlement(ctx, tx.Client(), in.WalletSiteID, in.WalletUserID, in.TargetID, created.ID); err != nil {
			return payments.Order{}, payments.Wallet{}, err
		}
		if err := insertEntry(ctx, tx.Client(), payments.WalletEntry{
			SiteID: in.WalletSiteID, UserID: in.WalletUserID, Kind: payments.EntryPurchaseArticle,
			BalanceDeltaMinor: -in.AmountMinor, BalanceAfterMinor: current.BalanceMinor,
			PointsAfter: current.Points, OrderID: created.ID, ContentID: in.TargetID,
			Note: "article unlock",
		}); err != nil {
			return payments.Order{}, payments.Wallet{}, err
		}
	case payments.PurposeVIP:
		if err := insertMembership(ctx, tx.Client(), created, payments.Settlement{
			VIPDurationDays: in.VIPDurationDays,
			PaidAt:          in.Audit.At,
		}); err != nil {
			return payments.Order{}, payments.Wallet{}, err
		}
		if err := insertEntry(ctx, tx.Client(), payments.WalletEntry{
			SiteID: in.WalletSiteID, UserID: in.WalletUserID, Kind: payments.EntryPurchaseVIP,
			BalanceDeltaMinor: -in.AmountMinor, BalanceAfterMinor: current.BalanceMinor,
			PointsAfter: current.Points, OrderID: created.ID,
			Note: "vip purchase",
		}); err != nil {
			return payments.Order{}, payments.Wallet{}, err
		}
	default:
		return payments.Order{}, payments.Wallet{}, payments.ErrNotPayable
	}
	if err := insertAudit(ctx, tx.Client(), in.Audit); err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	if err := tx.Commit(); err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	committed = true
	return toOrder(created), toWallet(current), nil
}

// ListOrders returns one page of orders.
func (s *Store) ListOrders(ctx context.Context, filter payments.OrderFilter) ([]payments.Order, string, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	query := s.client.PaymentOrder.Query()
	if filter.SiteID != "" {
		query = query.Where(paymentorder.SiteIDEQ(filter.SiteID))
	}
	if filter.Status != "" {
		query = query.Where(paymentorder.StatusEQ(filter.Status))
	}
	if filter.Provider != "" {
		query = query.Where(paymentorder.ProviderEQ(filter.Provider))
	}
	if filter.Purpose != "" {
		query = query.Where(paymentorder.PurposeEQ(filter.Purpose))
	}
	if filter.UserID != "" {
		query = query.Where(paymentorder.UserIDEQ(filter.UserID))
	}
	if !filter.After.CreatedAt.IsZero() {
		query = query.Where(paymentorder.Or(
			paymentorder.CreatedAtLT(filter.After.CreatedAt),
			paymentorder.And(paymentorder.CreatedAtEQ(filter.After.CreatedAt), paymentorder.IDLT(filter.After.ID)),
		))
	}
	rows, err := query.
		Order(entgen.Desc(paymentorder.FieldCreatedAt), entgen.Desc(paymentorder.FieldID)).
		Limit(limit + 1).
		All(ctx)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		next = last.CreatedAt.UTC().Format(time.RFC3339Nano) + "|" + last.ID
	}
	out := make([]payments.Order, 0, len(rows))
	for _, row := range rows {
		out = append(out, toOrder(row))
	}
	return out, next, nil
}

// Summary computes the dashboard headline numbers.
func (s *Store) Summary(ctx context.Context, siteID string) (payments.Summary, error) {
	out := payments.Summary{}
	paid, err := s.client.PaymentOrder.Query().
		Where(paymentorder.SiteIDEQ(siteID), paymentorder.StatusEQ(payments.StatusPaid)).
		Select(paymentorder.FieldAmountMinor).
		All(ctx)
	if err != nil {
		return out, err
	}
	for _, row := range paid {
		out.PaidOrders++
		out.RevenueMinor += row.AmountMinor
	}
	pending, err := s.client.PaymentOrder.Query().
		Where(paymentorder.SiteIDEQ(siteID), paymentorder.StatusEQ(payments.StatusPending)).
		Count(ctx)
	if err != nil {
		return out, err
	}
	out.PendingOrders = pending
	review, err := s.client.PaymentOrder.Query().
		Where(paymentorder.SiteIDEQ(siteID), paymentorder.StatusEQ(payments.StatusReview)).
		Count(ctx)
	if err != nil {
		return out, err
	}
	out.ReviewOrders = review
	activeMembers, err := s.client.Membership.Query().
		Where(membership.SiteIDEQ(siteID), membership.ExpiresAtGT(time.Now().UTC())).
		Select(membership.FieldUserID).
		All(ctx)
	if err != nil {
		return out, err
	}
	seen := make(map[string]struct{}, len(activeMembers))
	for _, row := range activeMembers {
		seen[row.UserID] = struct{}{}
	}
	out.ActiveVIPs = len(seen)
	wallets, err := s.client.Wallet.Query().
		Where(wallet.SiteIDEQ(siteID)).
		Select(wallet.FieldBalanceMinor, wallet.FieldPoints).
		All(ctx)
	if err != nil {
		return out, err
	}
	for _, row := range wallets {
		out.WalletBalanceMinor += row.BalanceMinor
		out.PointsOutstanding += row.Points
	}
	refunds, err := s.client.PaymentOrder.Query().
		Where(paymentorder.SiteIDEQ(siteID)).
		Select(paymentorder.FieldRefundedMinor).
		All(ctx)
	if err != nil {
		return out, err
	}
	for _, row := range refunds {
		out.RefundedMinor += row.RefundedMinor
	}
	openDisputes, err := s.client.PaymentDispute.Query().
		Where(
			paymentdispute.SiteIDEQ(siteID),
			paymentdispute.StatusIn("open", "needs_response", "under_review"),
		).
		Count(ctx)
	if err != nil {
		return out, err
	}
	out.OpenDisputes = openDisputes
	return out, nil
}

// BatchWallets enriches the member list.
func (s *Store) BatchWallets(ctx context.Context, siteID string, userIDs []string) (map[string]payments.MemberWallet, error) {
	out := make(map[string]payments.MemberWallet, len(userIDs))
	for _, id := range userIDs {
		out[id] = payments.MemberWallet{UserID: id}
	}
	if len(userIDs) == 0 {
		return out, nil
	}
	wallets, err := s.client.Wallet.Query().
		Where(wallet.SiteIDEQ(siteID), wallet.UserIDIn(userIDs...)).
		All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range wallets {
		item := out[row.UserID]
		item.BalanceMinor = row.BalanceMinor
		item.Points = row.Points
		out[row.UserID] = item
	}
	memberships, err := s.client.Membership.Query().
		Where(
			membership.SiteIDEQ(siteID),
			membership.UserIDIn(userIDs...),
			membership.ExpiresAtGT(time.Now().UTC()),
		).
		All(ctx)
	if err != nil {
		return nil, err
	}
	for _, row := range memberships {
		item := out[row.UserID]
		if item.VIPExpiresAt == nil || row.ExpiresAt.After(*item.VIPExpiresAt) {
			expires := row.ExpiresAt
			item.VIPActive = true
			item.VIPExpiresAt = &expires
		}
		out[row.UserID] = item
	}
	return out, nil
}

// AdjustWallet applies an administrator correction.
func (s *Store) AdjustWallet(ctx context.Context, in payments.Adjustment) (payments.Wallet, error) {
	tx, err := s.client.Tx(ctx)
	if err != nil {
		return payments.Wallet{}, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback()
		}
	}()
	current, err := ensureWallet(ctx, tx.Client(), in.SiteID, in.UserID, in.Currency)
	if err != nil {
		return payments.Wallet{}, err
	}
	if current.BalanceMinor+in.BalanceDeltaMinor < 0 || current.Points+in.PointsDelta < 0 {
		return payments.Wallet{}, fmt.Errorf("%w: adjustment would make a balance negative", payments.ErrInvalidInput)
	}
	updated, err := updateWalletBalances(ctx, tx.Client(), current, in.BalanceDeltaMinor, in.PointsDelta)
	if err != nil {
		return payments.Wallet{}, err
	}
	if err := insertEntry(ctx, tx.Client(), payments.WalletEntry{
		SiteID: in.SiteID, UserID: in.UserID, Kind: payments.EntryAdjustment,
		BalanceDeltaMinor: in.BalanceDeltaMinor, PointsDelta: in.PointsDelta,
		BalanceAfterMinor: updated.BalanceMinor, PointsAfter: updated.Points,
		ActorID: in.ActorID, Note: in.Note,
	}); err != nil {
		return payments.Wallet{}, err
	}
	if err := insertAudit(ctx, tx.Client(), in.Audit); err != nil {
		return payments.Wallet{}, err
	}
	if err := tx.Commit(); err != nil {
		return payments.Wallet{}, err
	}
	committed = true
	return toWallet(updated), nil
}

// CurrencyChangeAllowed reports whether the settlement currency may change.
func (s *Store) CurrencyChangeAllowed(ctx context.Context, siteID string) (bool, error) {
	orders, err := s.client.PaymentOrder.Query().Where(paymentorder.SiteIDEQ(siteID)).Exist(ctx)
	if err != nil || orders {
		return false, err
	}
	walletExists, err := s.client.Wallet.Query().
		Where(wallet.SiteIDEQ(siteID)).
		Exist(ctx)
	if err != nil {
		return false, err
	}
	return !walletExists, nil
}

func ensureWallet(ctx context.Context, client *entgen.Client, siteID, userID, currency string) (*entgen.Wallet, error) {
	if currency == "" {
		currency = "CNY"
	}
	err := client.Wallet.Create().
		SetSiteID(siteID).
		SetUserID(userID).
		SetCurrency(currency).
		OnConflictColumns(wallet.FieldSiteID, wallet.FieldUserID).
		Ignore().
		Exec(ctx)
	if err != nil && !entgen.IsConstraintError(err) {
		return nil, err
	}
	row, err := client.Wallet.Query().
		Where(wallet.SiteIDEQ(siteID), wallet.UserIDEQ(userID)).
		Only(ctx)
	if err != nil {
		return nil, mapError(err)
	}
	return row, nil
}

func updateWalletBalances(ctx context.Context, client *entgen.Client, current *entgen.Wallet, balanceDelta, pointsDelta int64) (*entgen.Wallet, error) {
	for attempt := 0; attempt < 3; attempt++ {
		nextBalance := current.BalanceMinor + balanceDelta
		nextPoints := current.Points + pointsDelta
		if nextPoints < 0 {
			return nil, payments.ErrInsufficientBalance
		}
		changed, err := client.Wallet.Update().
			Where(wallet.IDEQ(current.ID), wallet.VersionEQ(current.Version)).
			SetBalanceMinor(nextBalance).
			SetPoints(nextPoints).
			SetVersion(current.Version + 1).
			Save(ctx)
		if err != nil {
			return nil, err
		}
		if changed > 0 {
			return client.Wallet.Get(ctx, current.ID)
		}
		current, err = client.Wallet.Get(ctx, current.ID)
		if err != nil {
			return nil, err
		}
	}
	return nil, payments.ErrConflict
}

func debitWallet(ctx context.Context, client *entgen.Client, current *entgen.Wallet, amount int64) (*entgen.Wallet, error) {
	if amount <= 0 {
		return current, payments.ErrInvalidInput
	}
	for attempt := 0; attempt < 3; attempt++ {
		if current.BalanceMinor < amount {
			return nil, payments.ErrInsufficientBalance
		}
		changed, err := client.Wallet.Update().
			Where(
				wallet.IDEQ(current.ID),
				wallet.VersionEQ(current.Version),
				wallet.BalanceMinorGTE(amount),
			).
			SetBalanceMinor(current.BalanceMinor - amount).
			SetVersion(current.Version + 1).
			Save(ctx)
		if err != nil {
			return nil, err
		}
		if changed > 0 {
			return client.Wallet.Get(ctx, current.ID)
		}
		current, err = client.Wallet.Get(ctx, current.ID)
		if err != nil {
			return nil, err
		}
	}
	return nil, payments.ErrConflict
}

func insertEntry(ctx context.Context, client *entgen.Client, entry payments.WalletEntry) error {
	if entry.OrderID != "" {
		exists, err := client.WalletEntry.Query().
			Where(walletentry.OrderIDEQ(entry.OrderID), walletentry.KindEQ(entry.Kind)).
			Exist(ctx)
		if err != nil {
			return err
		}
		if exists {
			return nil
		}
	}
	at := entry.CreatedAt
	if at.IsZero() {
		at = time.Now().UTC()
	}
	builder := client.WalletEntry.Create().
		SetSiteID(entry.SiteID).
		SetUserID(entry.UserID).
		SetKind(entry.Kind).
		SetBalanceDeltaMinor(entry.BalanceDeltaMinor).
		SetPointsDelta(entry.PointsDelta).
		SetBalanceAfterMinor(entry.BalanceAfterMinor).
		SetPointsAfter(entry.PointsAfter).
		SetNote(entry.Note).
		SetCreatedAt(at)
	if entry.OrderID != "" {
		builder.SetOrderID(entry.OrderID)
	}
	if entry.ContentID != "" {
		builder.SetContentID(entry.ContentID)
	}
	if entry.ActorID != "" {
		builder.SetActorID(entry.ActorID)
	}
	_, err := builder.Save(ctx)
	if err != nil && entgen.IsConstraintError(err) {
		return nil
	}
	return err
}

func ensureEntitlement(ctx context.Context, client *entgen.Client, siteID, userID, contentID, orderID string) error {
	builder := client.ContentEntitlement.Create().
		SetSiteID(siteID).
		SetUserID(userID).
		SetContentID(contentID)
	if orderID != "" {
		builder.SetOrderID(orderID)
	}
	return builder.OnConflictColumns(
		contententitlement.FieldSiteID,
		contententitlement.FieldUserID,
		contententitlement.FieldContentID,
	).
		Ignore().Exec(ctx)
}

func insertMembership(ctx context.Context, client *entgen.Client, order *entgen.PaymentOrder, in payments.Settlement) error {
	days := in.VIPDurationDays
	if days <= 0 {
		days = 30
	}
	now := in.PaidAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	start := now
	latest, err := client.Membership.Query().
		Where(membership.SiteIDEQ(order.SiteID), membership.UserIDEQ(order.UserID)).
		Order(entgen.Desc(membership.FieldExpiresAt)).
		First(ctx)
	if err == nil && latest.ExpiresAt.After(start) {
		start = latest.ExpiresAt
	} else if err != nil && !entgen.IsNotFound(err) {
		return err
	}
	_, err = client.Membership.Create().
		SetSiteID(order.SiteID).
		SetUserID(order.UserID).
		SetStartsAt(now).
		SetExpiresAt(start.AddDate(0, 0, days)).
		SetNillableOrderID(nilIfEmpty(order.ID)).
		Save(ctx)
	return err
}

func insertAudit(ctx context.Context, client *entgen.Client, audit payments.Audit) error {
	if audit.Action == "" {
		return nil
	}
	at := audit.At
	if at.IsZero() {
		at = time.Now().UTC()
	}
	builder := client.AuditLog.Create().
		SetAction(audit.Action).
		SetTargetType("payments").
		SetTargetID(audit.Target).
		SetCreatedAt(at)
	if audit.SiteID != "" {
		builder.SetSiteID(audit.SiteID)
	}
	if audit.ActorID != "" {
		builder.SetActorID(audit.ActorID)
	}
	if audit.RequestID != "" {
		builder.SetRequestID(audit.RequestID)
	}
	if audit.Detail != nil {
		builder.SetDetail(audit.Detail)
	}
	_, err := builder.Save(ctx)
	return err
}

// Audit writes a standalone operator audit row when a service action has no
// other local mutation to share its transaction with.
func (s *Store) Audit(ctx context.Context, audit payments.Audit) error {
	return insertAudit(ctx, s.client, audit)
}

func mapError(err error) error {
	switch {
	case err == nil:
		return nil
	case entgen.IsNotFound(err):
		return payments.ErrNotFound
	case entgen.IsConstraintError(err):
		return payments.ErrConflict
	default:
		return err
	}
}

func toWallet(row *entgen.Wallet) payments.Wallet {
	return payments.Wallet{
		SiteID: row.SiteID, UserID: row.UserID, Currency: row.Currency,
		BalanceMinor: row.BalanceMinor, Points: row.Points,
		Version: row.Version, UpdatedAt: row.UpdatedAt,
	}
}

func toEntry(row *entgen.WalletEntry) payments.WalletEntry {
	return payments.WalletEntry{
		ID: row.ID, SiteID: row.SiteID, UserID: row.UserID, Kind: row.Kind,
		BalanceDeltaMinor: row.BalanceDeltaMinor, PointsDelta: row.PointsDelta,
		BalanceAfterMinor: row.BalanceAfterMinor, PointsAfter: row.PointsAfter,
		OrderID: deref(row.OrderID), ContentID: deref(row.ContentID),
		ActorID: deref(row.ActorID), Note: row.Note, CreatedAt: row.CreatedAt,
	}
}

func toOrder(row *entgen.PaymentOrder) payments.Order {
	out := payments.Order{
		ID: row.ID, SiteID: row.SiteID, UserID: row.UserID,
		OutTradeNo: row.OutTradeNo, Provider: row.Provider, Purpose: row.Purpose,
		TargetID: deref(row.TargetID), AmountMinor: row.AmountMinor, Currency: row.Currency,
		Status: row.Status, ProviderOrderID: deref(row.ProviderOrderID),
		ProviderTradeNo: deref(row.ProviderTradeNo), ProviderEventID: deref(row.ProviderEventID),
		IdempotencyKey: deref(row.IdempotencyKey), RequestHash: row.RequestHash,
		PayPayload: row.PayPayload, Note: row.Note, RefundedMinor: row.RefundedMinor, ExpiresAt: row.ExpiresAt,
		PaidAt: row.PaidAt, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	return out
}

func toMembership(row *entgen.Membership) payments.Membership {
	return payments.Membership{
		ID: row.ID, SiteID: row.SiteID, UserID: row.UserID,
		StartsAt: row.StartsAt, ExpiresAt: row.ExpiresAt,
		OrderID: deref(row.OrderID), CreatedAt: row.CreatedAt,
	}
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func nilIfEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}
