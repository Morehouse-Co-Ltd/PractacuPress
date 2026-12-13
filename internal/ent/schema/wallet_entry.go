package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// WalletEntry is the append-only ledger behind a wallet.
//
// The wallet row holds the current balances; this table explains how they got
// there. Every mutation writes exactly one entry in the same transaction as the
// wallet update, so a support question can always be answered without guessing.
type WalletEntry struct{ ent.Schema }

// Fields of WalletEntry.
func (WalletEntry) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		siteIDField(),
		field.String("user_id").MaxLen(36).NotEmpty().Immutable(),
		field.String("kind").MaxLen(30).NotEmpty(),
		// Deltas are signed; after amounts are the resulting totals, so the
		// ledger stays readable even if a later balance is adjusted again.
		field.Int64("balance_delta_minor").Default(0),
		field.Int64("points_delta").Default(0),
		field.Int64("balance_after_minor").NonNegative().Default(0),
		field.Int64("points_after").NonNegative().Default(0),
		field.String("order_id").MaxLen(36).Optional().Nillable(),
		field.String("content_id").MaxLen(36).Optional().Nillable(),
		field.String("actor_id").MaxLen(36).Optional().Nillable(),
		field.String("note").MaxLen(200).Default(""),
		createdField(),
	}
}

// Indexes of WalletEntry.
func (WalletEntry) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id", "user_id", "created_at"),
		// One balance movement and one points movement per order. This is the
		// last line of defence against double fulfilment after a replayed
		// callback; the service still checks the order state first.
		index.Fields("order_id", "kind").Unique(),
	}
}
