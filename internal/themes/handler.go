package themes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/practacu/practacu-press/internal/audit"
	apperr "github.com/practacu/practacu-press/internal/platform/errors"
	"github.com/practacu/practacu-press/internal/site"
	"github.com/practacu/practacu-press/internal/transport/http/gin/middleware"
)

// MaxUploadBytes is the ceiling of one uploaded theme package. The store
// enforces the same value; the handler checks it first so an oversized upload is
// refused before it is buffered.
const MaxUploadBytes int64 = DefaultMaxPackageBytes

// Service is the application surface the HTTP handler needs. It is an interface
// so contract tests can mount the routes with an inert implementation.
type Service interface {
	List() []CatalogTheme
	Catalog(id string) (CatalogTheme, bool)
	Get(id string) (InstalledTheme, bool)
	ReadFile(id, relative string) ([]byte, error)
	Import(reader io.Reader, maxBytes int64) (CatalogTheme, error)
	Remove(id string) error
	WriteArchive(w io.Writer, id string) error
}

// CustomizationReader reads the site design document the page builder inspects.
type CustomizationReader interface {
	Customization(ctx context.Context, siteID string) (site.Customization, error)
}

// UsageChecker answers which sites currently select a theme. When wired, a
// theme still in use is refused instead of silently breaking those sites.
type UsageChecker interface {
	SitesUsingTheme(ctx context.Context, themeID string) ([]string, error)
}

// PrincipalFunc returns the authenticated caller's role.
type PrincipalFunc func(*gin.Context) (role string, ok bool)

// ActorInfo is the audit attribution of a theme operation.
type ActorInfo struct {
	UserID    string
	SiteID    string
	RequestID string
}

// ActorFunc resolves the caller for audit attribution.
type ActorFunc func(*gin.Context) (ActorInfo, bool)

// HandlerConfig configures a Handler.
type HandlerConfig struct {
	// Principal resolves the caller. Nil rejects every management request, which
	// is the safe default: a package can run browser code and a sandboxed backend.
	Principal PrincipalFunc
	// Audit records install and removal. Nil records nothing.
	Audit audit.Recorder
	// Actor resolves the caller's ids for the audit row. Optional.
	Actor ActorFunc
	// Usage refuses to delete a theme still selected by a site. Optional.
	Usage UsageChecker
	// Sites reads the design document the page builder inspects. Optional: without
	// it the inspection endpoint answers "no theme".
	Sites CustomizationReader
	// CanManageSite authorizes the inspection call for one site. Nil rejects every
	// call, which is the safe default for a route mounted under a site guard.
	CanManageSite func(*gin.Context, string) bool
}

// Handler serves the theme catalogue and package administration API.
//
// Reading the catalogue is public: a theme is already downloadable code once it
// is installed, and the admin console needs the list before any site session is
// resolved. Every write requires the platform administrator seat because a theme
// is same-origin browser code.
type Handler struct {
	service       Service
	principal     PrincipalFunc
	audit         audit.Recorder
	actor         ActorFunc
	usage         UsageChecker
	sites         CustomizationReader
	canManageSite func(*gin.Context, string) bool
}

// NewHandler builds a Handler over a Service.
func NewHandler(service Service, cfg HandlerConfig) *Handler {
	principal := cfg.Principal
	if principal == nil {
		principal = func(*gin.Context) (string, bool) { return "", false }
	}
	return &Handler{
		service:       service,
		principal:     principal,
		audit:         cfg.Audit,
		actor:         cfg.Actor,
		usage:         cfg.Usage,
		sites:         cfg.Sites,
		canManageSite: cfg.CanManageSite,
	}
}

// Routes mounts the theme endpoints under /api/v1.
func (h *Handler) Routes(r gin.IRouter, requireAuth gin.HandlerFunc) {
	// The catalogue stays readable without a session (the admin console and the
	// public runtime both read it); writes are guarded and re-checked below.
	r.GET("/themes", h.list)
	r.GET("/themes/:themeID", h.get)

	secured := r.Group("/themes", requireAuth)
	secured.POST("/import", h.importPackage)
	secured.GET("/:themeID/archive", h.archive)
	secured.DELETE("/:themeID", h.remove)

	// The page builder reads the active theme structure for one site.
	r.GET("/sites/:siteID/theme-inspection", requireAuth, h.inspect)
}

// list returns the installed catalogue.
func (h *Handler) list(c *gin.Context) {
	if h.service == nil {
		_ = c.Error(apperr.Internal(errors.New("theme service is not configured")))
		return
	}
	items := h.service.List()
	if items == nil {
		items = []CatalogTheme{}
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// get returns one catalogue entry.
func (h *Handler) get(c *gin.Context) {
	if h.service == nil {
		_ = c.Error(apperr.Internal(errors.New("theme service is not configured")))
		return
	}
	theme, ok := h.service.Catalog(c.Param("themeID"))
	if !ok {
		_ = c.Error(apperr.NotFound("theme"))
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"theme": theme})
}

// importPackage accepts one multipart zip upload.
func (h *Handler) importPackage(c *gin.Context) {
	if !h.authorize(c) {
		return
	}
	if h.service == nil {
		_ = c.Error(apperr.Internal(errors.New("theme service is not configured")))
		return
	}
	// "package" is the documented field; "file" is accepted because every other
	// upload endpoint in this API uses it.
	header, err := c.FormFile("package")
	if err != nil {
		header, err = c.FormFile("file")
	}
	if err != nil {
		_ = c.Error(apperr.Validation("a zip theme package is required").WithDetail("field", "package"))
		return
	}
	if header.Size <= 0 {
		_ = c.Error(apperr.Validation("the theme package is empty").WithDetail("field", "package"))
		return
	}
	if header.Size > MaxUploadBytes {
		_ = c.Error(apperr.Validation("the theme package exceeds 32 MiB").
			WithDetail("field", "package").
			WithDetail("reason", "package_too_large"))
		return
	}
	opened, err := header.Open()
	if err != nil {
		_ = c.Error(apperr.Internal(err))
		return
	}
	defer opened.Close()

	theme, err := h.service.Import(opened, MaxUploadBytes)
	if err != nil {
		_ = c.Error(mapError(err))
		return
	}
	h.record(c, "theme.installed", "success", theme.ID, map[string]any{
		"version":      theme.Version,
		"checksum":     theme.Checksum,
		"schema":       theme.Schema,
		"capabilities": theme.Capabilities,
	})
	c.JSON(http.StatusCreated, gin.H{"theme": theme})
}

// archive streams the package zip for download.
func (h *Handler) archive(c *gin.Context) {
	if !h.authorize(c) {
		return
	}
	if h.service == nil {
		_ = c.Error(apperr.Internal(errors.New("theme service is not configured")))
		return
	}
	id := c.Param("themeID")
	theme, ok := h.service.Catalog(id)
	if !ok {
		_ = c.Error(apperr.NotFound("theme"))
		return
	}
	c.Header("Content-Type", "application/zip")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"practacu-theme-%s.zip\"", id))
	c.Header("Cache-Control", "no-store")
	c.Status(http.StatusOK)
	if err := h.service.WriteArchive(c.Writer, id); err != nil {
		// Headers are gone by now; the client receives a truncated zip, which is a
		// visibly failed download instead of a success with silent data loss.
		_ = c.Error(apperr.Internal(err))
		return
	}
	h.record(c, "theme.exported", "success", theme.ID, nil)
}

// remove deletes one package after checking no site still uses it.
func (h *Handler) remove(c *gin.Context) {
	if !h.authorize(c) {
		return
	}
	if h.service == nil {
		_ = c.Error(apperr.Internal(errors.New("theme service is not configured")))
		return
	}
	id := c.Param("themeID")
	if _, ok := h.service.Catalog(id); !ok {
		_ = c.Error(apperr.NotFound("theme"))
		return
	}
	if h.usage != nil {
		sites, err := h.usage.SitesUsingTheme(c.Request.Context(), id)
		if err != nil {
			_ = c.Error(apperr.Internal(err))
			return
		}
		if len(sites) > 0 {
			_ = c.Error(apperr.Conflict("").
				WithMessage("该主题仍被站点使用，切换后才能删除。").
				WithDetail("reason", "theme_in_use").
				WithDetail("used_by", sites))
			return
		}
	}
	if err := h.service.Remove(id); err != nil {
		_ = c.Error(mapError(err))
		return
	}
	h.record(c, "theme.removed", "success", id, nil)
	c.Status(http.StatusNoContent)
}

// inspect returns the detected component/field structure of one active theme page.
func (h *Handler) inspect(c *gin.Context) {
	siteID := c.Param("siteID")
	if h.canManageSite == nil || !h.canManageSite(c, siteID) {
		_ = c.Error(apperr.PermissionDenied().WithDetail("reason", "manage_site_required"))
		return
	}
	if h.service == nil || h.sites == nil {
		_ = c.Error(apperr.Internal(errors.New("theme inspection is not configured")))
		return
	}
	page := strings.TrimSpace(c.Query("page"))
	if page == "" {
		page = "home"
	}
	stored, err := h.sites.Customization(c.Request.Context(), siteID)
	if err != nil {
		if errors.Is(err, site.ErrCustomizationNotFound) {
			c.Header("Cache-Control", "no-store")
			c.JSON(http.StatusOK, gin.H{"inspection": Inspection{Page: page, Reason: "no_theme"}})
			return
		}
		_ = c.Error(apperr.Internal(err))
		return
	}
	var raw struct {
		ActiveTheme string `json:"active_theme"`
	}
	_ = json.Unmarshal(stored.Document, &raw)
	active := strings.TrimSpace(raw.ActiveTheme)
	design := ParseDesign(stored.Document, SiteInfo{ID: siteID}, active)
	theme, ok := h.service.Get(active)
	if !ok {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"inspection": Inspection{Theme: active, Page: page, Reason: "no_theme"}})
		return
	}
	relative, ok := PageFileFor(theme, page, design)
	if !ok {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"inspection": Inspection{
			Theme: theme.Manifest.ID, Page: page, Reason: InspectionNoHTMLPage,
		}})
		return
	}
	source, err := h.service.ReadFile(theme.Manifest.ID, relative)
	if err != nil {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"inspection": Inspection{
			Theme: theme.Manifest.ID, Page: page, Reason: InspectionNoHTMLPage,
		}})
		return
	}
	inspection := Inspect(source, theme.Manifest.ID, page)
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"inspection": inspection})
}

// authorize enforces the platform administrator seat.
func (h *Handler) authorize(c *gin.Context) bool {
	role, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated().WithDetail("reason", "missing_principal"))
		return false
	}
	if role != "platform_admin" {
		_ = c.Error(apperr.PermissionDenied().WithDetail("reason", "platform_admin_required"))
		return false
	}
	return true
}

// record writes one best effort audit row for a theme operation. A failed audit
// write never fails the operation.
func (h *Handler) record(c *gin.Context, action, outcome, targetID string, detail map[string]any) {
	if h.audit == nil {
		return
	}
	actor := ActorInfo{RequestID: middleware.RequestIDFrom(c)}
	if h.actor != nil {
		if resolved, ok := h.actor(c); ok {
			actor = resolved
			if actor.RequestID == "" {
				actor.RequestID = middleware.RequestIDFrom(c)
			}
		}
	}
	if actor.UserID == "" && actor.SiteID == "" {
		if principal, ok := middleware.PrincipalFrom(c); ok {
			actor.UserID = principal.UserID
			actor.SiteID = principal.SiteID
		}
	}
	_ = h.audit.Record(c.Request.Context(), audit.Entry{
		SiteID:     actor.SiteID,
		ActorID:    actor.UserID,
		Action:     action,
		TargetType: "theme",
		TargetID:   targetID,
		RequestID:  actor.RequestID,
		Outcome:    outcome,
		Detail:     detail,
		At:         time.Now().UTC(),
	})
}

// mapError translates the store sentinels into problem documents.
func mapError(err error) *apperr.Problem {
	switch {
	case errors.Is(err, ErrPackageTooLarge):
		return apperr.Validation("the theme package exceeds the permitted size").
			WithDetail("reason", "package_too_large").
			WithCause(err)
	case errors.Is(err, ErrInvalidPackage):
		return apperr.Validation("the uploaded file is not a valid theme package").
			WithDetail("reason", "invalid_theme_package").
			WithCause(err)
	case errors.Is(err, ErrNotFound):
		return apperr.NotFound("theme").WithCause(err)
	case errors.Is(err, ErrInUse):
		return apperr.Conflict("").WithDetail("reason", "theme_in_use").WithCause(err)
	default:
		var problem *apperr.Problem
		if errors.As(err, &problem) {
			return problem
		}
		return apperr.Internal(err)
	}
}
