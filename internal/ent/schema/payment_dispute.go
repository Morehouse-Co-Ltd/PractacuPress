package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PaymentDispute records a chargeback or provider dispute. Creating a dispute
// reverses the order's benefit immediately (the money is at risk); a later
// "won" resolution only records the outcome, because restoring a revoked VIP
// period or entitlement automatically would guess at a business decision the
// administrator can make through an adjustment.
type PaymentDispute struct{ ent.Schema }

// Fields of PaymentDispute.
func (PaymentDispute) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		siteIDField(),
		field.String("order_id").MaxLen(36).NotEmpty().Immutable(),
		field.String("user_id").MaxLen(36).NotEmpty().Immutable(),
		field.String("provider").MaxLen(20).NotEmpty().Immutable(),
		field.String("provider_dispute_id").MaxLen(128).Optional().Nillable(),
		field.String("status").
			Default("open").
			Validate(oneOf("open", "needs_response", "under_review", "won", "lost", "closed")),
		field.String("reason").MaxLen(200).Default(""),
		field.Int64("amount_minor").NonNegative(),
		field.String("currency").MaxLen(3).NotEmpty(),
		field.String("note").MaxLen(500).Default(""),
		field.Time("resolved_at").Optional().Nillable(),
		createdField(),
		updatedField(),
	}
}

// Indexes of PaymentDispute.
func (PaymentDispute) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "order_id"),
		index.Fields("provider", "provider_dispute_id").Unique(),
	}
}
