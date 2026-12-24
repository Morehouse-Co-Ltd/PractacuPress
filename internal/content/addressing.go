package content

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/practacu/practacu-press/internal/permalink"
)

// Stable content addressing (Beta 1.2 contract J) and the two structured lookups the
// redirect and newsletter modules consume.
//
// A content id is the storage address; a slug is the public address. The read and
// action endpoints accept either (contract J1), which means one place has to decide
// what "look it up" means: id first, then slug inside the route's kind. Keeping that
// rule here keeps the handler from reimplementing it per endpoint and keeps the slug
// query scoped to the kind of the route, so /articles/x can never serve a post.

// KindPathPrefix returns the site relative URL prefix of a content kind.
func KindPathPrefix(kind Kind) string {
	if kind == KindPost {
		return "/p/"
	}
	return "/a/"
}

// PathFor renders the public path of one item: the slug when it has one, the id as the
// documented fallback otherwise (contract J5).
func PathFor(kind Kind, slug, id string) string {
	key := strings.TrimSpace(slug)
	if key == "" {
		key = id
	}
	return KindPathPrefix(kind) + key
}

// ContentPath is PathFor applied to a loaded item.
func ContentPath(item Content) string {
	return ContentPathWithSettings(item, permalink.Defaults())
}

func ContentPathWithSettings(item Content, settings permalink.Settings) string {
	date := item.CreatedAt
	if item.PublishedAt != nil {
		date = *item.PublishedAt
	}
	return permalink.Path(settings, permalink.Item{
		Kind: string(item.Kind), ID: item.ID, Slug: item.Slug, Date: date,
		Category: item.CategoryID, Author: item.AuthorID,
		PublicID: item.PublicID, NumericID: item.NumericID,
	})
}

func (s *Service) contentPath(ctx context.Context, item Content) (string, error) {
	settings := permalink.Defaults()
	if s.permalinks != nil {
		resolved, err := s.permalinks(ctx, item.SiteID)
		if err != nil {
			return "", err
		}
		settings = resolved
	}
	return ContentPathWithSettings(item, settings), nil
}

// lookupByKey loads the item a URL key addresses.
//
// The contract order is explicit - id first, then slug - so a key that happens to be
// both (an id shaped slug) still resolves to the row, never to a different one. The
// slug query is scoped to the route's kind, which is the only disambiguation a URL
// offers when two kinds share a slug.
//
// includeTrashed is for the lifecycle actions (undelete, purge): they are the only
// callers whose key legitimately addresses a row in the recycle bin. The slug lookup
// stays live-only, so restoring a trashed item by id works and by slug it does not -
// the bin is an authoring surface reached from the id carrying listing.
func (s *Service) lookupByKey(
	ctx context.Context,
	siteID string,
	kind Kind,
	key string,
	includeTrashed bool,
) (Content, error) {
	key = strings.TrimSpace(key)
	if key == "" {
		return Content{}, ErrNotFound
	}

	find := s.repo.FindByID
	if includeTrashed {
		find = s.repo.FindByIDIncludingTrashed
	}
	item, err := find(ctx, siteID, key)
	if err == nil {
		if item.SiteID != siteID {
			return Content{}, ErrCrossSite
		}
		return item, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Content{}, err
	}

	// A repository without the slug capability keeps the pre Beta 1.2 behaviour: the
	// key was not an id, so it is not a resource.
	if s.slugs == nil || !kind.Valid() {
		return Content{}, ErrNotFound
	}
	item, err = s.slugs.FindBySlug(ctx, siteID, kind, key)
	if err == nil {
		if item.SiteID != siteID {
			return Content{}, ErrCrossSite
		}
		return item, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Content{}, err
	}

	// The plain /?p=<key> permalink carries a short random public id rather than the
	// storage id. Resolve that after the ordinary id and slug lookups so existing
	// routes and old ?p=<storage id> links keep working while new links never show it.
	item, err = s.slugs.FindByPublicID(ctx, siteID, kind, key)
	if err == nil {
		if item.SiteID != siteID {
			return Content{}, ErrCrossSite
		}
		return item, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Content{}, err
	}

	// The numeric /archives/<key> permalink likewise carries a random decimal id,
	// not the storage id.
	item, err = s.slugs.FindByNumericID(ctx, siteID, kind, key)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return Content{}, ErrNotFound
		}
		return Content{}, err
	}
	if item.SiteID != siteID {
		return Content{}, ErrCrossSite
	}
	return item, nil
}

// ResolveContentID maps a route key to the stored id of a live item.
//
// The mutating endpoints (PATCH, revisions, diff, preview) share the ordinary service
// methods, which take an id. The handler resolves the key through this method once and
// then behaves exactly as it did before slug addressing existed.
func (s *Service) ResolveContentID(
	ctx context.Context,
	siteID string,
	kind Kind,
	key string,
) (string, error) {
	item, err := s.lookupByKey(ctx, siteID, kind, key, false)
	if err != nil {
		return "", err
	}
	return item.ID, nil
}

// ResolveActionContentID maps a route key to the stored id, including the recycle bin.
//
// It backs the workflow action route and the DELETE endpoint: trashing is idempotent
// and undelete/purge address an item that is, by definition, trashed, so those keys
// must resolve through the bin lookup rather than the ordinary read.
func (s *Service) ResolveActionContentID(
	ctx context.Context,
	siteID string,
	kind Kind,
	key string,
) (string, error) {
	item, err := s.lookupByKey(ctx, siteID, kind, key, true)
	if err != nil {
		return "", err
	}
	return item.ID, nil
}

// Locate resolves a public content path key for the redirect module (contract J2).
//
// It answers only for a live published item: the public path resolver exists to tell a
// static server where a page lives, and a draft or archived row has no public address.
// Reporting it as missing is also the non disclosure rule - guessing a draft's slug
// must produce the same answer as guessing an unused one.
//
// The signature matches redirect.ContentLocator; this package does not import it.
func (s *Service) Locate(
	ctx context.Context,
	siteID, kind, key string,
) (contentID, slug, title string, ok bool, err error) {
	contentID, slug, title, _, _, _, _, _, _, ok, err = s.LocateAddress(ctx, siteID, kind, key)
	return
}

func (s *Service) LocateAddress(
	ctx context.Context,
	siteID, kind, key string,
) (contentID, slug, title, categoryID, authorID, publicID, numericID string, publishedAt, createdAt time.Time, ok bool, err error) {
	siteID = strings.TrimSpace(siteID)
	contentKind := Kind(strings.TrimSpace(kind))
	if siteID == "" || strings.TrimSpace(key) == "" || !contentKind.Valid() {
		return "", "", "", "", "", "", "", time.Time{}, time.Time{}, false, nil
	}

	item, err := s.lookupByKey(ctx, siteID, contentKind, key, false)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", "", "", "", "", "", "", time.Time{}, time.Time{}, false, nil
		}
		return "", "", "", "", "", "", "", time.Time{}, time.Time{}, false, err
	}
	if item.Kind != contentKind || item.Status != StatusPublished {
		return "", "", "", "", "", "", "", time.Time{}, time.Time{}, false, nil
	}
	publishedAt = time.Time{}
	if item.PublishedAt != nil {
		publishedAt = *item.PublishedAt
	}
	return item.ID, item.Slug, item.Title, item.CategoryID, item.AuthorID, item.PublicID, item.NumericID, publishedAt, item.CreatedAt, true, nil
}

// Digest renders the three fields a newsletter needs (contract N6).
//
// The signature matches newsletter.ContentDigest. A trashed item is reported as
// missing; any other state is returned because choosing what to send is the
// administrator's decision and hiding a draft from them would only move the failure to
// a later step. The caller links to the public path, where an unpublished item answers
// 404 like any other missing page.
func (s *Service) Digest(
	ctx context.Context,
	siteID, contentID string,
) (title, summary, url string, ok bool, err error) {
	siteID = strings.TrimSpace(siteID)
	contentID = strings.TrimSpace(contentID)
	if siteID == "" || contentID == "" {
		return "", "", "", false, nil
	}

	item, err := s.repo.FindByID(ctx, siteID, contentID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", "", "", false, nil
		}
		return "", "", "", false, err
	}
	path, err := s.contentPath(ctx, item)
	if err != nil {
		return "", "", "", false, err
	}
	return item.Title, item.Summary, path, true, nil
}

// SetRedirectRecorder wires the slug change recorder after construction.
//
// The redirect module needs the content locator, so the composition root usually builds
// it after the content service and attaches it here. Called once at startup.
func (s *Service) SetRedirectRecorder(recorder RedirectRecorder) { s.redirects = recorder }

// recordSlugChange forwards a published item's old and new public path to the optional
// redirect recorder (contract J4).
//
// It is best effort by design: the save is already committed, and a redirect module
// that is down must not turn a successful edit into an API error. An unchanged or
// empty slug records nothing, because there is no old address to keep alive.
func (s *Service) recordSlugChange(ctx context.Context, previous, next Content) {
	if s.redirects == nil {
		return
	}
	if strings.TrimSpace(previous.Slug) == "" || strings.TrimSpace(next.Slug) == "" || previous.Slug == next.Slug {
		return
	}
	settings := permalink.Defaults()
	if s.permalinks != nil {
		resolved, err := s.permalinks(ctx, next.SiteID)
		if err == nil {
			settings = resolved
		}
	}
	_ = s.redirects.RecordSlugChange(
		ctx,
		next.SiteID,
		ContentPathWithSettings(previous, settings),
		ContentPathWithSettings(next, settings),
	)
}
