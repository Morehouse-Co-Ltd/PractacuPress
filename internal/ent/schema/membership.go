package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Membership is one VIP period a user bought.
//
// Rows are append-only: renewing while still active creates another row whose
// starts_at is the previous expiry. Active status is derived from expires_at,
// so no scheduler has to flip a flag at midnight.
type Membership struct{ ent.Schema }

// Fields of Membership.
func (Membership) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		siteIDField(),
		field.String("user_id").MaxLen(36).NotEmpty().Immutable(),
		field.Time("starts_at"),
		field.Time("expires_at"),
		field.String("order_id").MaxLen(36).Optional().Nillable(),
		createdField(),
		updatedField(),
	}
}

// Indexes of Membership.
func (Membership) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "user_id", "expires_at"),
	}
}
