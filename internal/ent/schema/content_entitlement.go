package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ContentEntitlement records that one user may read one paid article.
//
// Attachments follow the article, so one row unlocks the body and every
// attachment listed by it. The unique key is what makes a concurrent double
// purchase charge at most once.
type ContentEntitlement struct{ ent.Schema }

// Fields of ContentEntitlement.
func (ContentEntitlement) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		siteIDField(),
		field.String("user_id").MaxLen(36).NotEmpty().Immutable(),
		field.String("content_id").MaxLen(36).NotEmpty().Immutable(),
		field.String("order_id").MaxLen(36).Optional().Nillable(),
		createdField(),
	}
}

// Indexes of ContentEntitlement.
func (ContentEntitlement) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "user_id", "content_id").Unique(),
		index.Fields("site_id", "content_id"),
	}
}
