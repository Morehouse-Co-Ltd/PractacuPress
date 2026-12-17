package paymentstore

import (
	"context"
	"fmt"
	"strings"
	"time"

	entgen "github.com/practacu/practacu-press/internal/ent"
	"github.com/practacu/practacu-press/internal/ent/contententitlement"
	"github.com/practacu/practacu-press/internal/ent/membership"
	"github.com/practacu/practacu-press/internal/ent/paymentdispute"
	"github.com/practacu/practacu-press/internal/ent/paymentidentity"
	"github.com/practacu/practacu-press/internal/ent/paymentorder"
	"github.com/practacu/practacu-press/internal/ent/paymentrefund"
	"github.com/practacu/practacu-press/internal/ent/walletentry"
	"github.com/practacu/practacu-press/internal/payments"
)

// OrderByProviderTradeNo finds the order to which a provider payment intent,
// capture or charge belongs. Dispute webhooks carry this identifier rather than
// our out_trade_no.
func (s *Store) OrderByProviderTradeNo(ctx context.Context, provider, providerTradeNo string) (payments.Order, error) {
	if strings.TrimSpace(providerTradeNo) == "" {
		return payments.Order{}, payments.ErrNotFound
	}
	row, err := s.client.PaymentOrder.Query().
		Where(
			paymentorder.ProviderEQ(provider),
			paymentorder.ProviderTradeNoEQ(providerTradeNo),
		).
		Only(ctx)
	if err != nil {
		return payments.Order{}, mapError(err)
	}
	return toOrder(row), nil
}

func toRefund(row *entgen.PaymentRefund) payments.Refund {
	return payments.Refund{
		ID:               row.ID,
		SiteID:           row.SiteID,
		OrderID:          row.OrderID,
		UserID:           row.UserID,
		Provider:         row.Provider,
		ProviderRefundID: deref(row.ProviderRefundID),
		AmountMinor:      row.AmountMinor,
		Currency:         row.Currency,
		Status:           row.Status,
		Reason:           row.Reason,
		Note:             row.Note,
		CreatedAt:        row.CreatedAt,
		UpdatedAt:        row.UpdatedAt,
	}
}

func toDispute(row *entgen.PaymentDispute) payments.Dispute {
	return payments.Dispute{
		ID:                row.ID,
		SiteID:            row.SiteID,
		OrderID:           row.OrderID,
		UserID:            row.UserID,
		Provider:          row.Provider,
		ProviderDisputeID: deref(row.ProviderDisputeID),
		Status:            row.Status,
		Reason:            row.Reason,
		AmountMinor:       row.AmountMinor,
		Currency:          row.Currency,
		Note:              row.Note,
		ResolvedAt:        row.ResolvedAt,
		CreatedAt:         row.CreatedAt,
	}
}

func (s *Store) CreateRefund(ctx context.Context, refund payments.Refund) (payments.Refund, error) {
	now := refund.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	builder := s.client.PaymentRefund.Create().
		SetID(refund.ID).
		SetSiteID(refund.SiteID).
		SetOrderID(refund.OrderID).
		SetUserID(refund.UserID).
		SetProvider(refund.Provider).
		SetAmountMinor(refund.AmountMinor).
		SetCurrency(refund.Currency).
		SetStatus(refund.Status).
		SetProviderRefundID(refund.ProviderRefundID).
		SetNillableIdempotencyKey(nilIfEmpty(refund.IdempotencyKey)).
		SetReason(refund.Reason).
		SetNote(refund.Note).
		SetCreatedAt(now).
		SetUpdatedAt(now)
	row, err := builder.Save(ctx)
	if err != nil {
		return payments.Refund{}, mapError(err)
	}
	return toRefund(row), nil
}

func (s *Store) Refund(ctx context.Context, siteID, refundID string) (payments.Refund, error) {
	row, err := s.client.PaymentRefund.Query().
		Where(paymentrefund.IDEQ(refundID), paymentrefund.SiteIDEQ(siteID)).
		Only(ctx)
	if err != nil {
		return payments.Refund{}, mapError(err)
	}
	return toRefund(row), nil
}

func (s *Store) RefundByIdempotency(ctx context.Context, siteID, userID, key string) (payments.Refund, error) {
	if strings.TrimSpace(key) == "" {
		return payments.Refund{}, payments.ErrNotFound
	}
	row, err := s.client.PaymentRefund.Query().
		Where(
			paymentrefund.SiteIDEQ(siteID),
			paymentrefund.UserIDEQ(userID),
			paymentrefund.IdempotencyKeyEQ(key),
		).
		Only(ctx)
	if err != nil {
		return payments.Refund{}, mapError(err)
	}
	return toRefund(row), nil
}

func (s *Store) SetRefundStatus(ctx context.Context, refundID, status, providerRefundID, note string) error {
	update := s.client.PaymentRefund.UpdateOneID(refundID).SetStatus(status).SetUpdatedAt(time.Now().UTC())
	if providerRefundID != "" {
		update.SetProviderRefundID(providerRefundID)
	}
	if note != "" {
		update.SetNote(note)
	}
	_, err := update.Save(ctx)
	return mapError(err)
}

func (s *Store) ListRefunds(ctx context.Context, filter payments.RefundFilter) ([]payments.Refund, error) {
	q := s.client.PaymentRefund.Query()
	if filter.SiteID != "" {
		q.Where(paymentrefund.SiteIDEQ(filter.SiteID))
	}
	if filter.OrderID != "" {
		q.Where(paymentrefund.OrderIDEQ(filter.OrderID))
	}
	if filter.Status != "" {
		q.Where(paymentrefund.StatusEQ(filter.Status))
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := q.Order(entgen.Desc(paymentrefund.FieldCreatedAt)).Limit(limit).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]payments.Refund, 0, len(rows))
	for _, row := range rows {
		out = append(out, toRefund(row))
	}
	return out, nil
}

func (s *Store) CreateDispute(ctx context.Context, dispute payments.Dispute) (payments.Dispute, error) {
	now := dispute.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	builder := s.client.PaymentDispute.Create().
		SetID(dispute.ID).
		SetSiteID(dispute.SiteID).
		SetOrderID(dispute.OrderID).
		SetUserID(dispute.UserID).
		SetProvider(dispute.Provider).
		SetStatus(dispute.Status).
		SetReason(dispute.Reason).
		SetAmountMinor(dispute.AmountMinor).
		SetCurrency(dispute.Currency).
		SetNote(dispute.Note).
		SetCreatedAt(now).
		SetUpdatedAt(now)
	if dispute.ProviderDisputeID != "" {
		builder.SetProviderDisputeID(dispute.ProviderDisputeID)
	}
	if dispute.ResolvedAt != nil {
		builder.SetResolvedAt(*dispute.ResolvedAt)
	}
	row, err := builder.Save(ctx)
	if err != nil {
		return payments.Dispute{}, mapError(err)
	}
	return toDispute(row), nil
}

func (s *Store) Dispute(ctx context.Context, siteID, disputeID string) (payments.Dispute, error) {
	row, err := s.client.PaymentDispute.Query().
		Where(paymentdispute.IDEQ(disputeID), paymentdispute.SiteIDEQ(siteID)).
		Only(ctx)
	if err != nil {
		return payments.Dispute{}, mapError(err)
	}
	return toDispute(row), nil
}

func (s *Store) DisputeByProviderID(ctx context.Context, provider, providerDisputeID string) (payments.Dispute, error) {
	if strings.TrimSpace(providerDisputeID) == "" {
		return payments.Dispute{}, payments.ErrNotFound
	}
	row, err := s.client.PaymentDispute.Query().
		Where(
			paymentdispute.ProviderEQ(provider),
			paymentdispute.ProviderDisputeIDEQ(providerDisputeID),
		).
		Only(ctx)
	if err != nil {
		return payments.Dispute{}, mapError(err)
	}
	return toDispute(row), nil
}

func (s *Store) ListDisputes(ctx context.Context, filter payments.DisputeFilter) ([]payments.Dispute, error) {
	q := s.client.PaymentDispute.Query()
	if filter.SiteID != "" {
		q.Where(paymentdispute.SiteIDEQ(filter.SiteID))
	}
	if filter.OrderID != "" {
		q.Where(paymentdispute.OrderIDEQ(filter.OrderID))
	}
	if filter.Status != "" {
		q.Where(paymentdispute.StatusEQ(filter.Status))
	}
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := q.Order(entgen.Desc(paymentdispute.FieldCreatedAt)).Limit(limit).All(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]payments.Dispute, 0, len(rows))
	for _, row := range rows {
		out = append(out, toDispute(row))
	}
	return out, nil
}

func (s *Store) SetDisputeStatus(ctx context.Context, disputeID, status, note string, resolvedAt *time.Time) error {
	update := s.client.PaymentDispute.UpdateOneID(disputeID).SetStatus(status).SetUpdatedAt(time.Now().UTC())
	if note != "" {
		update.SetNote(note)
	}
	if resolvedAt != nil {
		update.SetResolvedAt(*resolvedAt)
	}
	_, err := update.Save(ctx)
	return mapError(err)
}

func (s *Store) ApplyRefund(ctx context.Context, in payments.RefundApplication) (payments.Order, payments.Wallet, error) {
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
	refund, err := tx.PaymentRefund.Query().
		Where(paymentrefund.IDEQ(in.RefundID), paymentrefund.SiteIDEQ(in.SiteID)).
		Only(ctx)
	if err != nil {
		return payments.Order{}, payments.Wallet{}, mapError(err)
	}
	order, err := tx.PaymentOrder.Get(ctx, refund.OrderID)
	if err != nil {
		return payments.Order{}, payments.Wallet{}, mapError(err)
	}
	wallet, err := ensureWallet(ctx, tx.Client(), order.SiteID, order.UserID, order.Currency)
	if err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	if refund.Status == "succeeded" {
		if err := tx.Commit(); err != nil {
			return payments.Order{}, payments.Wallet{}, err
		}
		committed = true
		return toOrder(order), toWallet(wallet), nil
	}
	if refund.Status != "pending" && refund.Status != "failed" {
		return payments.Order{}, payments.Wallet{}, payments.ErrRefundNotAllowed
	}
	if refund.AmountMinor <= 0 || order.RefundedMinor+refund.AmountMinor > order.AmountMinor {
		return payments.Order{}, payments.Wallet{}, fmt.Errorf("%w: invalid refund amount", payments.ErrInvalidInput)
	}
	if order.Status != payments.StatusPaid && order.Status != payments.StatusPartiallyRefunded {
		return payments.Order{}, payments.Wallet{}, payments.ErrRefundNotAllowed
	}
	if order.Purpose != payments.PurposeRecharge &&
		order.RefundedMinor+refund.AmountMinor != order.AmountMinor {
		return payments.Order{}, payments.Wallet{}, fmt.Errorf("%w: article and VIP purchases require a full refund", payments.ErrInvalidInput)
	}
	order, wallet, err = reverseOrderTx(ctx, tx.Client(), order, wallet, refund.AmountMinor, payments.EntryRefund, "refund: "+refund.Reason)
	if err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	update := tx.PaymentRefund.UpdateOneID(refund.ID).
		SetStatus("succeeded").
		SetUpdatedAt(time.Now().UTC())
	if in.ProviderRefundID != "" {
		update.SetProviderRefundID(in.ProviderRefundID)
	}
	if in.Note != "" {
		update.SetNote(in.Note)
	}
	if _, err := update.Save(ctx); err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	if err := insertAudit(ctx, tx.Client(), in.Audit); err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	if err := tx.Commit(); err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	committed = true
	return toOrder(order), toWallet(wallet), nil
}

func (s *Store) ApplyDispute(ctx context.Context, in payments.DisputeApplication) (payments.Order, payments.Wallet, error) {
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
	dispute, err := tx.PaymentDispute.Query().
		Where(paymentdispute.IDEQ(in.DisputeID), paymentdispute.SiteIDEQ(in.SiteID)).
		Only(ctx)
	if err != nil {
		return payments.Order{}, payments.Wallet{}, mapError(err)
	}
	order, err := tx.PaymentOrder.Get(ctx, dispute.OrderID)
	if err != nil {
		return payments.Order{}, payments.Wallet{}, mapError(err)
	}
	wallet, err := ensureWallet(ctx, tx.Client(), order.SiteID, order.UserID, order.Currency)
	if err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	// A replay of the same dispute reaches this point again: the wallet entry
	// keyed by (order, kind) is the idempotency marker.
	exists, err := tx.WalletEntry.Query().
		Where(walletentry.OrderIDEQ(order.ID), walletentry.KindEQ(payments.EntryDispute)).
		Exist(ctx)
	if err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	if exists {
		if err := tx.Commit(); err != nil {
			return payments.Order{}, payments.Wallet{}, err
		}
		committed = true
		return toOrder(order), toWallet(wallet), nil
	}
	if order.Status != payments.StatusPaid {
		return payments.Order{}, payments.Wallet{}, payments.ErrRefundNotAllowed
	}
	if dispute.AmountMinor <= 0 || dispute.AmountMinor > order.AmountMinor || order.RefundedMinor > 0 {
		return payments.Order{}, payments.Wallet{}, payments.ErrRefundNotAllowed
	}
	order, wallet, err = reverseOrderTx(ctx, tx.Client(), order, wallet, dispute.AmountMinor, payments.EntryDispute, "dispute: "+dispute.Reason)
	if err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	update := tx.PaymentOrder.UpdateOneID(order.ID).SetStatus(payments.StatusDisputed)
	if _, err := update.Save(ctx); err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	if err := insertAudit(ctx, tx.Client(), in.Audit); err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	if err := tx.Commit(); err != nil {
		return payments.Order{}, payments.Wallet{}, err
	}
	committed = true
	order.Status = payments.StatusDisputed
	return toOrder(order), toWallet(wallet), nil
}

// reverseOrderTx applies the financial reversal shared by refunds and disputes.
// order is updated in the database and returned with the new refund/status
// fields so the caller's response is accurate.
func reverseOrderTx(
	ctx context.Context,
	client *entgen.Client,
	order *entgen.PaymentOrder,
	wallet *entgen.Wallet,
	amountMinor int64,
	kind, note string,
) (*entgen.PaymentOrder, *entgen.Wallet, error) {
	orderAmount := order.AmountMinor
	if amountMinor <= 0 || orderAmount <= 0 || amountMinor > orderAmount {
		return nil, nil, payments.ErrInvalidInput
	}
	// Reverse the points that this payment earned, proportionally for a partial
	// refund. Points are not spendable, so clamping at zero is the only sensible
	// treatment if an administrator already reduced them.
	earned := int64(0)
	pointsEntry, err := client.WalletEntry.Query().
		Where(walletentry.OrderIDEQ(order.ID), walletentry.KindEQ(payments.EntryPointsEarn)).
		Only(ctx)
	if err == nil {
		earned = pointsEntry.PointsDelta
	} else if !entgen.IsNotFound(err) {
		return nil, nil, err
	}
	pointsReverse := earned * amountMinor / orderAmount
	if pointsReverse > wallet.Points {
		pointsReverse = wallet.Points
	}
	balanceDelta := int64(0)
	if order.Provider == payments.ProviderBalance {
		// The member paid from the stored wallet: returning the purchase gives
		// that balance back (article and VIP are the only balance purposes).
		balanceDelta = amountMinor
	} else if order.Purpose == payments.PurposeRecharge {
		// The member received wallet credit for this external payment; taking
		// the refund back out can leave a negative balance, which is intentional.
		balanceDelta = -amountMinor
	}
	nextWallet, err := updateWalletBalances(ctx, client, wallet, balanceDelta, -pointsReverse)
	if err != nil {
		return nil, nil, err
	}
	if err := mergeReversalEntry(ctx, client, order, kind, balanceDelta, -pointsReverse, nextWallet, note); err != nil {
		return nil, nil, err
	}
	switch order.Purpose {
	case payments.PurposeArticle:
		if _, err := client.ContentEntitlement.Delete().
			Where(
				contententitlement.SiteIDEQ(order.SiteID),
				contententitlement.UserIDEQ(order.UserID),
				contententitlement.ContentIDEQ(deref(order.TargetID)),
			).
			Exec(ctx); err != nil {
			return nil, nil, err
		}
	case payments.PurposeVIP:
		if _, err := client.Membership.Delete().
			Where(
				membership.SiteIDEQ(order.SiteID),
				membership.UserIDEQ(order.UserID),
				membership.OrderIDEQ(order.ID),
			).
			Exec(ctx); err != nil {
			return nil, nil, err
		}
	}
	update := client.PaymentOrder.UpdateOneID(order.ID)
	if kind == payments.EntryDispute {
		update.SetStatus(payments.StatusDisputed)
	} else {
		refunded := order.RefundedMinor + amountMinor
		update.SetRefundedMinor(refunded)
		if refunded >= order.AmountMinor {
			update.SetStatus(payments.StatusRefunded)
		} else {
			update.SetStatus(payments.StatusPartiallyRefunded)
		}
	}
	updated, err := update.Save(ctx)
	if err != nil {
		return nil, nil, err
	}
	return updated, nextWallet, nil
}

func mergeReversalEntry(
	ctx context.Context,
	client *entgen.Client,
	order *entgen.PaymentOrder,
	kind string,
	balanceDelta, pointsDelta int64,
	wallet *entgen.Wallet,
	note string,
) error {
	existing, err := client.WalletEntry.Query().
		Where(walletentry.OrderIDEQ(order.ID), walletentry.KindEQ(kind)).
		Only(ctx)
	if err == nil {
		_, err = existing.Update().
			AddBalanceDeltaMinor(balanceDelta).
			AddPointsDelta(pointsDelta).
			SetBalanceAfterMinor(wallet.BalanceMinor).
			SetPointsAfter(wallet.Points).
			SetNote(note).
			Save(ctx)
		return err
	}
	if !entgen.IsNotFound(err) {
		return err
	}
	_, err = client.WalletEntry.Create().
		SetSiteID(order.SiteID).
		SetUserID(order.UserID).
		SetKind(kind).
		SetBalanceDeltaMinor(balanceDelta).
		SetPointsDelta(pointsDelta).
		SetBalanceAfterMinor(wallet.BalanceMinor).
		SetPointsAfter(wallet.Points).
		SetOrderID(order.ID).
		SetNote(note).
		Save(ctx)
	return err
}

func (s *Store) Identity(ctx context.Context, siteID, userID, provider string) (payments.PaymentIdentity, error) {
	row, err := s.client.PaymentIdentity.Query().
		Where(
			paymentidentity.SiteIDEQ(siteID),
			paymentidentity.UserIDEQ(userID),
			paymentidentity.ProviderEQ(provider),
		).
		Only(ctx)
	if err != nil {
		return payments.PaymentIdentity{}, mapError(err)
	}
	return toIdentity(row), nil
}

func (s *Store) SaveIdentity(ctx context.Context, identity payments.PaymentIdentity) (payments.PaymentIdentity, error) {
	now := identity.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}
	builder := s.client.PaymentIdentity.Create().
		SetSiteID(identity.SiteID).
		SetUserID(identity.UserID).
		SetProvider(identity.Provider).
		SetOpenID(identity.OpenID).
		SetCreatedAt(now).
		SetUpdatedAt(now).
		OnConflictColumns(
			paymentidentity.FieldSiteID,
			paymentidentity.FieldUserID,
			paymentidentity.FieldProvider,
		).
		UpdateNewValues()
	if identity.UnionID != "" {
		builder.SetUnionID(identity.UnionID)
	}
	if err := builder.Exec(ctx); err != nil {
		return payments.PaymentIdentity{}, mapError(err)
	}
	row, err := s.client.PaymentIdentity.Query().
		Where(
			paymentidentity.SiteIDEQ(identity.SiteID),
			paymentidentity.UserIDEQ(identity.UserID),
			paymentidentity.ProviderEQ(identity.Provider),
		).
		Only(ctx)
	if err != nil {
		return payments.PaymentIdentity{}, mapError(err)
	}
	return toIdentity(row), nil
}

func toIdentity(row *entgen.PaymentIdentity) payments.PaymentIdentity {
	return payments.PaymentIdentity{
		ID:        row.ID,
		SiteID:    row.SiteID,
		UserID:    row.UserID,
		Provider:  row.Provider,
		OpenID:    row.OpenID,
		UnionID:   deref(row.UnionID),
		CreatedAt: row.CreatedAt,
	}
}
