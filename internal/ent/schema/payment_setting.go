package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// PaymentSetting stores one site's payment configuration.
//
// It is a dedicated table rather than a section of site_configs on purpose:
// the site configuration document is returned (masked) to every manage_site
// browser, while this row holds gateway credentials. Keeping the two in
// separate tables means a new payment secret can never leak through a config
// sanitizer that was written before the field existed.
//
// document is the non-secret JSON configuration and the public VIP plan.
// secrets is a JSON object of fieldcrypto envelopes, sealed per credential.
type PaymentSetting struct{ ent.Schema }

// Fields of PaymentSetting.
func (PaymentSetting) Fields() []ent.Field {
	return []ent.Field{
		idField(),
		siteIDField(),
		field.Text("document").Default("{}"),
		field.Text("secrets").Default("{}"),
		// revision mirrors site_configs.revision: a stale editor gets a conflict
		// instead of silently overwriting a change made in another tab.
		field.Int("revision").Default(1),
		createdField(),
		updatedField(),
	}
}

// Indexes of PaymentSetting.
func (PaymentSetting) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("site_id").Unique(),
	}
}
