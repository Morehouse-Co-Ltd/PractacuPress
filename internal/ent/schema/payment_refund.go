package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PaymentRefund records one gateway refund. A full recharge refund reverses the
// wallet credit and the points it earned; a balance-paid article or VIP refund
// credits the spent balance and revokes the benefit. The row is written before
// the gateway call and moved to succeeded in the same transaction as the wallet
// reversal, so a crash never loses the amount that was sent to the provider.
type PaymentRefund struct{ ent.Schema }

// Fields of PaymentRefund.
func (PaymentRefund) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		siteIDField(),
		field.String("order_id").MaxLen(36).NotEmpty().Immutable(),
		field.String("user_id").MaxLen(36).NotEmpty().Immutable(),
		field.String("provider").MaxLen(20).NotEmpty().Immutable(),
		field.Int64("amount_minor").NonNegative(),
		field.String("currency").MaxLen(3).NotEmpty(),
		field.String("status").
			Default("pending").
			Validate(oneOf("pending", "succeeded", "failed")),
		field.String("provider_refund_id").MaxLen(128).Optional().Nillable(),
		field.String("idempotency_key").MaxLen(100).Optional().Nillable(),
		field.String("reason").MaxLen(200).Default(""),
		field.String("note").MaxLen(500).Default(""),
		createdField(),
		updatedField(),
	}
}

// Indexes of PaymentRefund.
func (PaymentRefund) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "order_id"),
		index.Fields("site_id", "user_id", "idempotency_key").Unique(),
	}
}
