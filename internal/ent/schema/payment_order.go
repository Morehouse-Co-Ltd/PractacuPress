package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PaymentOrder is one purchase attempt through one provider.
//
// id is the application order id. out_trade_no is a separate 32 character
// identifier because WeChat Pay caps that field at 32 characters while a
// UUIDv7 string is 36 with hyphens.
type PaymentOrder struct{ ent.Schema }

// Payment status values.
const (
	PaymentStatusPending           = "pending"
	PaymentStatusPaid              = "paid"
	PaymentStatusFailed            = "failed"
	PaymentStatusExpired           = "expired"
	PaymentStatusReview            = "review"
	PaymentStatusCancelled         = "cancelled"
	PaymentStatusRefunded          = "refunded"
	PaymentStatusPartiallyRefunded = "partially_refunded"
	PaymentStatusDisputed          = "disputed"
)

// Payment purposes.
const (
	PaymentPurposeRecharge = "recharge"
	PaymentPurposeArticle  = "article"
	PaymentPurposeVIP      = "vip"
)

// Payment providers. balance is an internal provider used when a purchase is
// settled from the stored wallet, so every purchase has an order row.
const (
	PaymentProviderStripe   = "stripe"
	PaymentProviderPayPal   = "paypal"
	PaymentProviderWeChat   = "wechat"
	PaymentProviderAlipay   = "alipay"
	PaymentProviderEpay     = "epay"
	PaymentProviderEpayCard = "epay_card"
	PaymentProviderBalance  = "balance"
)

// Fields of PaymentOrder.
func (PaymentOrder) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		siteIDField(),
		field.String("user_id").MaxLen(36).NotEmpty().Immutable(),
		field.String("out_trade_no").MaxLen(32).NotEmpty().Unique().Immutable(),
		field.String("provider").
			MaxLen(20).
			Validate(oneOf(
				PaymentProviderStripe, PaymentProviderPayPal, PaymentProviderWeChat,
				PaymentProviderAlipay, PaymentProviderEpay, PaymentProviderEpayCard,
				PaymentProviderBalance,
			)).
			Immutable(),
		field.String("purpose").
			MaxLen(20).
			Validate(oneOf(PaymentPurposeRecharge, PaymentPurposeArticle, PaymentPurposeVIP)).
			Immutable(),
		field.String("target_id").MaxLen(36).Optional().Nillable(),
		field.Int64("amount_minor").NonNegative(),
		field.String("currency").MaxLen(3).NotEmpty(),
		field.String("status").
			Default(PaymentStatusPending).
			Validate(oneOf(
				PaymentStatusPending, PaymentStatusPaid, PaymentStatusFailed,
				PaymentStatusExpired, PaymentStatusReview, PaymentStatusCancelled,
				PaymentStatusRefunded, PaymentStatusPartiallyRefunded, PaymentStatusDisputed,
			)),
		field.String("provider_order_id").MaxLen(128).Optional().Nillable(),
		field.String("provider_trade_no").MaxLen(128).Optional().Nillable(),
		field.String("provider_event_id").MaxLen(128).Optional().Nillable(),
		// idempotency_key is supplied by the browser through Idempotency-Key.
		// It is optional: an API client that does not send one still gets the
		// database level guarantees (unique entitlements, wallet versioning).
		field.String("idempotency_key").MaxLen(100).Optional().Nillable(),
		field.String("request_hash").MaxLen(64).Default(""),
		// pay_payload is the provider response needed to finish the payment
		// (redirect URL, QR string, form fields). It never contains a secret.
		field.Text("pay_payload").Default(""),
		field.String("note").MaxLen(500).Default(""),
		field.Int64("refunded_minor").NonNegative().Default(0),
		field.Time("expires_at"),
		field.Time("paid_at").Optional().Nillable(),
		createdField(),
		updatedField(),
	}
}

// Indexes of PaymentOrder.
func (PaymentOrder) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "status", "created_at"),
		// A retried create with the same key must return the existing order,
		// not charge again. NULL keys are allowed and never collide.
		index.Fields("site_id", "user_id", "idempotency_key").Unique(),
		index.Fields("provider", "provider_trade_no"),
	}
}
