package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Wallet is one user's stored balance and points inside one site.
//
// Money is int64 minor units, never a decimal: every gateway boundary converts
// to or from its own representation, so the database and the arithmetic stay
// exact. version is the optimistic concurrency token for a debit: a concurrent
// purchase that read the same row loses the update and retries instead of
// spending the same balance twice.
type Wallet struct{ ent.Schema }

// Fields of Wallet.
func (Wallet) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		siteIDField(),
		field.String("user_id").MaxLen(36).NotEmpty().Immutable(),
		// currency is copied from the site setting when the row is created. The
		// site may not change currency while a non-zero balance exists, so the
		// two can never disagree about what the stored number means.
		field.String("currency").MaxLen(3).Default("CNY"),
		// A refund of a recharge that was already spent can leave a negative
		// balance: the member owes the site, and purchases stay blocked until the
		// debt is covered. Keeping the signed value is more honest than silently
		// clamping the refund to zero.
		field.Int64("balance_minor").Default(0),
		field.Int64("points").NonNegative().Default(0),
		field.Int("version").NonNegative().Default(0),
		createdField(),
		updatedField(),
	}
}

// Indexes of Wallet.
func (Wallet) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "user_id").Unique(),
	}
}
