package ginrouter

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/practacu/practacu-press/internal/content"
	"github.com/practacu/practacu-press/internal/permalink"
	apperr "github.com/practacu/practacu-press/internal/platform/errors"
	"github.com/practacu/practacu-press/internal/site"
	"github.com/practacu/practacu-press/internal/themes"
	"github.com/practacu/practacu-press/internal/transport/http/gin/middleware"
)

// ThemeStore is the theme package read side the page server needs.
type ThemeStore interface {
	Get(id string) (themes.InstalledTheme, bool)
	ReadFile(id, relative string) ([]byte, error)
	Resolve(id, relative string) (string, error)
}

// ThemeContentReader resolves and reads the article a public path addresses.
type ThemeContentReader interface {
	LocateAddress(
		ctx context.Context,
		siteID, kind, key string,
	) (contentID, slug, title, categoryID, authorID, publicID, numericID string, publishedAt, createdAt time.Time, ok bool, err error)
	Get(ctx context.Context, actor content.Actor, contentID string) (content.Content, error)
}

// ThemeMemberLookup resolves an author's display name for the article meta zone.
type ThemeMemberLookup interface {
	Membership(ctx context.Context, siteID, userID string) (site.Member, error)
}

// ThemePagesDependencies is what the theme page server needs.
type ThemePagesDependencies struct {
	Themes        ThemeStore
	SiteResolver  middleware.SiteResolver
	Customization SiteCustomizationReader
	Content       ThemeContentReader
	Authors       ThemeMemberLookup
	IPPolicy      middleware.IPPolicyChecker
}

// themePageHandler serves a public content page from the active HTML theme.
//
// It runs in front of the embedded SPA fallback and answers only paths the theme
// actually registered. Every failure — unknown theme, missing file, parse error,
// unreadable design — falls through to the SPA instead of failing the request: a
// broken theme must degrade to the default site, never to a blank page.
type themePageHandler struct {
	deps    ThemePagesDependencies
	trusted middleware.TrustedProxies
}

func newThemePageHandler(deps ThemePagesDependencies, trusted middleware.TrustedProxies) *themePageHandler {
	return &themePageHandler{deps: deps, trusted: trusted}
}

// Middleware is the gin entry point. It calls c.Next() when the path is not a
// themed page so the SPA fallback can answer, and aborts the chain once it has
// answered (or reported a refusal) itself.
func (h *themePageHandler) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if h.serve(c) {
			c.Abort()
			return
		}
		c.Next()
	}
}

func (h *themePageHandler) serve(c *gin.Context) bool {
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		return false
	}
	requestPath := c.Request.URL.Path
	if !themeServablePath(requestPath) {
		return false
	}
	resolved, ok := h.resolveSite(c)
	if !ok {
		return false
	}
	if resolved.IsMembersOnly() {
		// The SPA owns the login gate for members-only sites.
		return false
	}
	if !h.ipAllowed(c, resolved) {
		return true
	}

	document, ok := h.designDocument(c, resolved.ID)
	if !ok {
		return false
	}
	activeID := activeThemeID(document)
	if activeID == "" {
		return false
	}
	themeID := activeID
	if preview := strings.TrimSpace(c.Query("pp_theme_preview")); preview != "" {
		themeID = preview
	}
	theme, ok := h.deps.Themes.Get(themeID)
	if !ok {
		return false
	}

	design := themes.ParseDesign(document, themes.SiteInfo{
		ID:          resolved.ID,
		Name:        resolved.Name,
		Description: resolved.Description,
	}, themeID)
	siteInfo := themes.SiteInfo{
		ID:          resolved.ID,
		Name:        resolved.Name,
		Description: resolved.Description,
		Origin:      siteOrigin(c, h.trusted, design.SEO.CanonicalBase),
	}

	page, relative, article, ok := h.resolvePage(c.Request.Context(), requestPath, theme, design, resolved, document)
	if !ok {
		return false
	}
	source, err := h.deps.Themes.ReadFile(theme.Manifest.ID, relative)
	if err != nil {
		return false
	}
	page.URL = requestPath
	output, err := themes.Render(themes.RenderInput{
		Source:       source,
		Theme:        theme,
		Page:         page,
		Site:         siteInfo,
		Design:       design,
		Article:      article,
		Edits:        themes.EditsFor(design.Edits, page.Key),
		Components:   themeComponents(h.deps.Themes, theme),
		PreviewTheme: themeID != activeID,
	})
	if err != nil {
		return false
	}
	c.Header("Cache-Control", "no-cache")
	c.Data(http.StatusOK, "text/html; charset=utf-8", output)
	return true
}

// resolveSite maps the request host to a site without aborting the SPA fallback.
func (h *themePageHandler) resolveSite(c *gin.Context) (site.Site, bool) {
	if h.deps.SiteResolver == nil {
		return site.Site{}, false
	}
	host := middleware.RequestHost(c, h.trusted)
	if host == "" {
		return site.Site{}, false
	}
	resolved, err := h.deps.SiteResolver.Resolve(c.Request.Context(), host)
	if err != nil {
		return site.Site{}, false
	}
	return resolved, true
}

// ipAllowed applies the site IP policy. A policy failure fails open, matching
// middleware.SiteIPGuard: the deny list is an abuse control, not an auth boundary.
func (h *themePageHandler) ipAllowed(c *gin.Context, resolved site.Site) bool {
	if h.deps.IPPolicy == nil {
		return true
	}
	allowed, err := h.deps.IPPolicy.AllowsIP(c.Request.Context(), resolved.ID, c.ClientIP())
	if err != nil || allowed {
		return true
	}
	_ = c.Error(apperr.PermissionDenied().
		WithDetail("reason", "ip_blocked").
		WithRequestID(middleware.RequestIDFrom(c)))
	return false
}

func (h *themePageHandler) designDocument(c *gin.Context, siteID string) ([]byte, bool) {
	if h.deps.Customization == nil {
		return nil, false
	}
	document, err := h.deps.Customization.Customization(c.Request.Context(), siteID)
	if err != nil {
		if errors.Is(err, site.ErrCustomizationNotFound) {
			return nil, true
		}
		return nil, false
	}
	return document.Document, true
}

// resolvePage maps one public path to a page file of the package.
func (h *themePageHandler) resolvePage(
	ctx context.Context,
	requestPath string,
	theme themes.InstalledTheme,
	design themes.Design,
	resolved site.Site,
	document []byte,
) (themes.PageRef, string, *themes.Article, bool) {
	folders := theme.Manifest.Binding()
	pages := theme.Manifest.PageBindings()

	// 1. A site page bound to a theme template wins: the operator created it.
	if slug, ok := singleSlug(requestPath); ok {
		if page, found := design.PageBySlug(slug); found && page.Status == "published" && page.ThemeTemplate != "" {
			if containsString(theme.Capabilities.PageTemplates, page.ThemeTemplate) {
				relative := path.Join(folders.HTML, pages.Page, page.ThemeTemplate+".html")
				return themes.PageRef{
					Kind:  themes.PageKindCustom,
					Key:   "page:" + page.ID,
					Title: page.Title,
					Slug:  page.Slug,
				}, relative, nil, true
			}
		}
	}

	// 2. Explicit extra pages declared in theme.json.
	for _, extra := range theme.Capabilities.ExtraPages {
		if extra.Dir == "" {
			if trimTrailingSlash(requestPath) == trimTrailingSlash(extra.Path) && extra.File != "" {
				return themes.PageRef{
					Kind:  themes.PageKindExtra,
					Key:   "extra:" + extra.ID,
					Title: firstNonEmpty(extra.Title, trimTrailingSlash(extra.Path)),
					Slug:  strings.TrimPrefix(trimTrailingSlash(extra.Path), "/"),
				}, path.Join(folders.HTML, extra.File), nil, true
			}
			continue
		}
		prefix := trimTrailingSlash(extra.Prefix)
		if requestPath == prefix || strings.HasPrefix(requestPath, prefix+"/") {
			sub := strings.TrimPrefix(requestPath, prefix)
			if sub == "" || strings.HasSuffix(sub, "/") {
				sub += "index.html"
			}
			if path.Ext(sub) != ".html" {
				continue
			}
			return themes.PageRef{
				Kind:  themes.PageKindExtra,
				Key:   "extra:" + extra.ID,
				Title: extra.Title,
			}, path.Join(folders.HTML, extra.Dir, strings.TrimPrefix(sub, "/")), nil, true
		}
	}

	// 3. The home page.
	if requestPath == "/" && theme.Capabilities.Home {
		return themes.PageRef{Kind: themes.PageKindHome, Key: "home", Title: resolved.Name},
			path.Join(folders.HTML, pages.Home), nil, true
	}

	// 4. An article or post addressed by the site's permalink structure.
	if theme.Capabilities.Article {
		if article, ok := h.matchArticle(ctx, resolved.ID, requestPath, document); ok {
			return themes.PageRef{
				Kind:  themes.PageKindArticle,
				Key:   "article",
				Title: article.Title,
				Slug:  article.Slug,
			}, path.Join(folders.HTML, pages.Article), &article, true
		}
	}
	return themes.PageRef{}, "", nil, false
}

// themeComponents resolves the declared component partials an override may insert.
func themeComponents(store ThemeStore, theme themes.InstalledTheme) themes.ComponentLoader {
	if store == nil || len(theme.Manifest.Components) == 0 {
		return nil
	}
	folders := theme.Manifest.Binding()
	byID := make(map[string]string, len(theme.Manifest.Components))
	for _, component := range theme.Manifest.Components {
		byID[component.ID] = path.Join(folders.Component, component.File)
	}
	return func(id string) (string, bool) {
		relative, ok := byID[id]
		if !ok {
			return "", false
		}
		data, err := store.ReadFile(theme.Manifest.ID, relative)
		if err != nil {
			return "", false
		}
		return string(data), true
	}
}

// matchArticle resolves the public path through the site's permalink rules. It
// returns the matched item projection so the caller does not read it twice.
func (h *themePageHandler) matchArticle(
	ctx context.Context,
	siteID, requestPath string,
	document []byte,
) (themes.Article, bool) {
	if h.deps.Content == nil {
		return themes.Article{}, false
	}
	settings := permalink.ParseCustomization(document)
	for _, candidate := range permalink.Match(requestPath, settings) {
		contentID, slug, _, _, _, _, _, _, _, ok, err := h.deps.Content.LocateAddress(ctx, siteID, candidate.Kind, candidate.Key)
		if err != nil || !ok {
			continue
		}
		item, err := h.deps.Content.Get(ctx, content.Actor{SiteID: siteID}, contentID)
		if err != nil {
			// Members-only, password protected and unpublished items belong to the
			// SPA, which owns the unlock and login affordances.
			continue
		}
		// A paid article is served by the SPA, which owns the paywall CTA. The
		// theme renderer has no entitlement context, and injecting the full body
		// here would bypass the projection the JSON API performs.
		if item.PaywallEnabled {
			continue
		}
		return h.articleProjection(ctx, siteID, item, slug), true
	}
	return themes.Article{}, false
}

func (h *themePageHandler) articleProjection(ctx context.Context, siteID string, item content.Content, fallbackSlug string) themes.Article {
	article := themes.Article{
		ID:           item.ID,
		Slug:         firstNonEmpty(item.Slug, fallbackSlug),
		Title:        item.Title,
		Summary:      item.Summary,
		RenderedHTML: item.RenderedHTML,
		CoverURL:     item.CoverURL,
		Tags:         item.Tags,
	}
	if item.PublishedAt != nil {
		article.PublishedAt = item.PublishedAt.UTC()
	}
	if h.deps.Authors != nil && item.AuthorID != "" {
		if member, err := h.deps.Authors.Membership(ctx, siteID, item.AuthorID); err == nil {
			article.AuthorName = member.DisplayName
		}
	}
	return article
}

// --- static assets ---------------------------------------------------------

// themeBaseCSS serves the host stylesheet for injected zones.
func themeBaseCSS(c *gin.Context) {
	c.Header("Cache-Control", "public, max-age=3600")
	c.Data(http.StatusOK, "text/css; charset=utf-8", []byte(themes.BaseCSS))
}

// themeAsset serves one file of an installed package. The path is untrusted, so
// the store's resolver rejects traversal before anything is opened.
func themeAsset(store ThemeStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		if store == nil {
			_ = c.Error(apperr.NotFound("theme"))
			return
		}
		themeID := c.Param("themeID")
		relative := strings.TrimPrefix(c.Param("path"), "/")
		if relative == "" || strings.HasSuffix(relative, "/") {
			_ = c.Error(apperr.NotFound("theme asset"))
			return
		}
		file, err := store.Resolve(themeID, relative)
		if err != nil {
			_ = c.Error(apperr.NotFound("theme asset"))
			return
		}
		info, err := os.Stat(file)
		if err != nil || !info.Mode().IsRegular() {
			_ = c.Error(apperr.NotFound("theme asset"))
			return
		}
		c.Header("Cache-Control", "public, max-age=3600")
		if contentType := themeContentType(file); contentType != "" {
			c.Header("Content-Type", contentType)
		}
		c.File(file)
	}
}

func themeContentType(file string) string {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".json":
		return "application/json; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".wasm":
		return "application/wasm"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	case ".ico":
		return "image/x-icon"
	case ".xml":
		return "application/xml; charset=utf-8"
	case ".txt":
		return "text/plain; charset=utf-8"
	}
	if detected := mime.TypeByExtension(filepath.Ext(file)); detected != "" {
		return detected
	}
	return "application/octet-stream"
}

// --- path helpers ----------------------------------------------------------

// reservedThemePrefixes are first path segments the host owns. A theme page must
// never shadow the API, the admin console, auth flows or the editor.
var reservedThemePrefixes = map[string]bool{
	"api": true, "admin": true, "write": true, "themes": true, "plugins": true,
	"assets": true, "theme-runtime": true, "healthz": true, "readyz": true,
	"metrics": true, "setup": true, "login": true, "register": true,
	"forgot-password": true, "reset-password": true, "verify-email": true,
	"newsletter": true, "me": true, "messages": true, "notifications": true,
}

func themeServablePath(requestPath string) bool {
	trimmed := strings.TrimPrefix(requestPath, "/")
	if trimmed == "" {
		return true
	}
	segment := trimmed
	if index := strings.IndexByte(segment, '/'); index >= 0 {
		segment = segment[:index]
	}
	if reservedThemePrefixes[strings.ToLower(segment)] {
		return false
	}
	switch trimmed {
	case "sitemap.xml", "robots.txt", "rss.xml", "atom.xml", "feed.xml":
		return false
	}
	// A missing static asset is a real 404, not an SPA navigation. Only .html is
	// allowed through, because an extra page may register /tools/page.html.
	if extension := strings.ToLower(path.Ext(requestPath)); extension != "" && extension != ".html" {
		return false
	}
	return true
}

func singleSlug(requestPath string) (string, bool) {
	trimmed := strings.Trim(requestPath, "/")
	if trimmed == "" || strings.Contains(trimmed, "/") {
		return "", false
	}
	decoded, err := url.PathUnescape(trimmed)
	if err != nil || decoded == "" || strings.Contains(decoded, "/") {
		return "", false
	}
	return decoded, true
}

func trimTrailingSlash(value string) string {
	if value == "/" {
		return value
	}
	return strings.TrimRight(value, "/")
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// activeThemeID reads only the active_theme field of an opaque design document.
func activeThemeID(document []byte) string {
	var decoded struct {
		ActiveTheme string `json:"active_theme"`
	}
	if len(document) == 0 {
		return ""
	}
	if err := json.Unmarshal(document, &decoded); err != nil {
		return ""
	}
	return strings.TrimSpace(decoded.ActiveTheme)
}
