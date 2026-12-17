package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PaymentIdentity binds one site account to a provider-side payer identity.
// WeChat JSAPI needs the OpenID of the payer under the same AppID, and the OAuth
// callback is the only place that value comes from a trusted source.
type PaymentIdentity struct{ ent.Schema }

// Fields of PaymentIdentity.
func (PaymentIdentity) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		siteIDField(),
		field.String("user_id").MaxLen(36).NotEmpty().Immutable(),
		field.String("provider").MaxLen(20).NotEmpty().Immutable(),
		field.String("open_id").MaxLen(128).NotEmpty(),
		field.String("union_id").MaxLen(128).Optional().Nillable(),
		createdField(),
		updatedField(),
	}
}

// Indexes of PaymentIdentity.
func (PaymentIdentity) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "user_id", "provider").Unique(),
		index.Fields("site_id", "provider", "open_id").Unique(),
	}
}
