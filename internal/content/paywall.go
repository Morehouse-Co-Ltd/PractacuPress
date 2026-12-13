package content

import (
	"context"
	"fmt"
	"strings"
)

// PurchaseInfo is the server-side truth a payment purchase needs about one item.
// The payment module adapts this into its own port so neither package imports the
// other's domain types.
type PurchaseInfo struct {
	ContentID  string
	Title      string
	PriceMinor int64
	Paywalled  bool
	Published  bool
	Kind       Kind
}

// AttachmentContentInfo is the attachment metadata one article exposes to the
// payments attachment routes.
type AttachmentContentInfo struct {
	SiteID          string
	ContentID       string
	Kind            Kind
	AuthorID        string
	Published       bool
	Paywalled       bool
	LockAttachments bool
	AttachmentIDs   []string
}

// AttachmentContent loads one item for the attachment routes. It is a service
// question, not a reader projection: the payment handler decides whether the
// caller may download the bytes.
func (s *Service) AttachmentContent(ctx context.Context, siteID, contentID string) (AttachmentContentInfo, error) {
	item, err := s.repo.FindByID(ctx, siteID, contentID)
	if err != nil {
		return AttachmentContentInfo{}, err
	}
	return AttachmentContentInfo{
		SiteID:          item.SiteID,
		ContentID:       item.ID,
		Kind:            item.Kind,
		AuthorID:        item.AuthorID,
		Published:       item.Status == StatusPublished && !item.IsTrashed(),
		Paywalled:       item.PaywallEnabled,
		LockAttachments: item.LockAttachments,
		AttachmentIDs:   item.AttachmentIDs,
	}, nil
}

// PurchaseInfo loads the price/published state of one item for the payment
// service. It deliberately bypasses the reader projection: a purchase is a
// service-to-service question, not a read by the caller.
func (s *Service) PurchaseInfo(ctx context.Context, siteID, contentID string) (PurchaseInfo, error) {
	item, err := s.repo.FindByID(ctx, siteID, contentID)
	if err != nil {
		return PurchaseInfo{}, err
	}
	return PurchaseInfo{
		ContentID:  item.ID,
		Title:      item.Title,
		PriceMinor: item.PriceMinor,
		Paywalled:  item.PaywallEnabled,
		Published:  item.Status == StatusPublished && !item.IsTrashed(),
		Kind:       item.Kind,
	}, nil
}

// applyPaidFields validates and copies the paid reading overlay.
func (s *Service) applyPaidFields(ctx context.Context, actor Actor, item *Content, in DraftInput) error {
	ids := normalizeAttachmentIDs(in.AttachmentIDs)
	item.AttachmentIDs = ids
	item.LockAttachments = in.LockAttachments
	if len(ids) > 0 {
		if s.attachments == nil {
			return invalidField("attachment_ids", "not_allowed",
				"attachments are not available on this deployment")
		}
		for _, id := range ids {
			if err := s.attachments.ValidateAttachmentForContent(ctx, actor.SiteID, actor.UserID, actor.Role, id); err != nil {
				return invalidField("attachment_ids", "not_found",
					"an attachment does not exist or does not belong to you")
			}
		}
	}

	if !in.PaywallEnabled {
		item.PaywallEnabled = false
		item.PriceMinor = 0
		item.PreviewPercent = 0
		item.PreviewHTML = ""
		return nil
	}
	if item.AccessMode != AccessPublic {
		return invalidField("paywall_enabled", "not_allowed",
			"paid reading requires public access")
	}
	if in.PriceMinor <= 0 || in.PriceMinor > MaxPriceMinor {
		return invalidField("price_minor", "out_of_range", "price is out of range")
	}
	percent := in.PreviewPercent
	if percent < 0 || percent > MaxPreviewPercent {
		return invalidField("preview_percent", "out_of_range",
			"preview percent must be between 0 and 95")
	}
	item.PaywallEnabled = true
	item.PriceMinor = in.PriceMinor
	item.PreviewPercent = percent
	// The preview is rebuilt after sanitization; clearing it here means a failed
	// save can never leave a preview from an older body attached to a newer item.
	item.PreviewHTML = ""
	return nil
}

// finalizePreview recomputes the stored preview after the body was sanitized.
func finalizePreview(item *Content) {
	if !item.PaywallEnabled {
		item.PreviewHTML = ""
		return
	}
	item.PreviewHTML = BuildPreviewHTML(item.RenderedHTML, item.PreviewPercent)
}

func normalizeAttachmentIDs(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, id := range raw {
		id = strings.TrimSpace(id)
		if id == "" || len(id) > 36 {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
		if len(out) >= MaxAttachments {
			break
		}
	}
	return out
}

// EncodeAttachmentIDs stores the ordered id list in the same JSON form the tags
// column uses.
func EncodeAttachmentIDs(ids []string) string {
	if len(ids) == 0 {
		return "[]"
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, fmt.Sprintf("%q", id))
	}
	return "[" + strings.Join(parts, ",") + "]"
}

// DecodeAttachmentIDs parses the stored list. A malformed value yields an empty
// list rather than failing a read: the editor is the only writer and it validates
// before the write.
func DecodeAttachmentIDs(raw string) []string {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "[]" {
		return nil
	}
	raw = strings.TrimPrefix(raw, "[")
	raw = strings.TrimSuffix(raw, "]")
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.Trim(strings.TrimSpace(part), `"`)
		if len(part) == 36 {
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
