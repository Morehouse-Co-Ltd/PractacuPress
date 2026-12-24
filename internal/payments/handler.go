package payments

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	apperr "github.com/practacu/practacu-press/internal/platform/errors"
	"github.com/practacu/practacu-press/internal/site"
)

// PrincipalFunc returns the authenticated caller.
type PrincipalFunc func(*gin.Context) (Actor, bool)

// SiteFunc returns the site the request host resolved to.
type SiteFunc func(*gin.Context) (site.Site, bool)

// HandlerConfig configures the HTTP surface.
type HandlerConfig struct {
	Principal PrincipalFunc
	Site      SiteFunc
	// Attachments is the content/media bridge used by the article attachment
	// routes. Nil keeps those routes off the table.
	Attachments AttachmentContentPort
	Media       AttachmentMediaPort
}

// Handler exposes payments over HTTP.
type Handler struct {
	service     *Service
	principal   PrincipalFunc
	site        SiteFunc
	attachments AttachmentContentPort
	media       AttachmentMediaPort
}

// NewHandler builds a Handler.
func NewHandler(service *Service, cfg HandlerConfig) *Handler {
	principal := cfg.Principal
	if principal == nil {
		principal = func(*gin.Context) (Actor, bool) { return Actor{}, false }
	}
	siteOf := cfg.Site
	if siteOf == nil {
		siteOf = func(*gin.Context) (site.Site, bool) { return site.Site{}, false }
	}
	return &Handler{service: service, principal: principal, site: siteOf, attachments: cfg.Attachments, media: cfg.Media}
}

// Routes mounts the payment endpoints under /api/v1.
func (h *Handler) Routes(r gin.IRouter, requireAuth, optionalAuth gin.HandlerFunc) {
	r.GET("/payments/options", optionalAuth, h.Options)
	r.GET("/payments/users/:userID/membership", optionalAuth, h.MembershipBadge)
	// Provider callbacks are anonymous by design: the signature is the
	// authentication. The site segment is part of the path because WeChat Pay
	// notifications cannot carry a query string, so the site cannot be inferred
	// from the order until the body is decrypted.
	r.GET("/payments/callbacks/:provider/:siteID", h.Callback)
	r.POST("/payments/callbacks/:provider/:siteID", h.Callback)
	r.GET("/payments/wechat/oauth/callback", h.WeChatOAuthCallback)
	r.GET("/payments/alipay/oauth/callback", h.AlipayOAuthCallback)
	r.GET("/articles/:contentID/attachments", optionalAuth, h.ArticleAttachments)
	r.GET("/articles/:contentID/attachments/:assetID", optionalAuth, h.DownloadAttachment)
	r.GET("/posts/:contentID/attachments", optionalAuth, h.ArticleAttachments)
	r.GET("/posts/:contentID/attachments/:assetID", optionalAuth, h.DownloadAttachment)

	member := r.Group("", requireAuth)
	member.GET("/me/wallet", h.Wallet)
	member.GET("/me/wallet/entries", h.WalletEntries)
	member.POST("/me/recharges", h.CreateRecharge)
	member.POST("/payments/purchases", h.Purchase)
	member.GET("/payments/orders/:orderID", h.Order)
	member.POST("/payments/orders/:orderID/confirm", h.Confirm)
	member.POST("/payments/orders/:orderID/alipay-face", h.SubmitAlipayFacePayment)
	member.POST("/payments/orders/:orderID/alipay-face/timeout", h.CancelAlipayFacePayment)
	member.POST("/payments/wechat/oauth/start", h.WeChatOAuthStart)
	member.POST("/payments/alipay/oauth/start", h.AlipayOAuthStart)

	admin := r.Group("/sites/:siteID/payments", requireAuth)
	admin.GET("/settings", h.AdminSettings)
	admin.PUT("/settings", h.SaveSettings)
	admin.GET("/summary", h.AdminSummary)
	admin.GET("/orders", h.AdminOrders)
	admin.POST("/orders/:orderID/mark-paid", h.MarkPaid)
	admin.POST("/orders/:orderID/retry", h.RetryOrder)
	admin.POST("/orders/:orderID/cancel", h.CancelOrder)
	admin.POST("/orders/:orderID/refund", h.AdminRefund)
	admin.POST("/orders/:orderID/dispute", h.AdminOpenDispute)
	admin.GET("/refunds", h.AdminRefunds)
	admin.GET("/disputes", h.AdminDisputes)
	admin.POST("/disputes/:disputeID/resolve", h.AdminResolveDispute)
	admin.POST("/wallets/query", h.AdminWallets)
	admin.POST("/members/:userID/adjust", h.AdjustWallet)
}

// Options returns the public catalogue.
func (h *Handler) Options(c *gin.Context) {
	siteID := h.siteID(c, "")
	if siteID == "" {
		_ = c.Error(apperr.New(apperr.CodeSiteNotFound))
		return
	}
	options, err := h.service.Options(c.Request.Context(), siteID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, options)
}

// MembershipBadge returns the public VIP badge of one user.
func (h *Handler) MembershipBadge(c *gin.Context) {
	siteID := h.siteID(c, "")
	if siteID == "" {
		_ = c.Error(apperr.New(apperr.CodeSiteNotFound))
		return
	}
	badge, err := h.service.MembershipBadge(c.Request.Context(), siteID, c.Param("userID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, badge)
}

// Wallet returns the caller's wallet summary.
func (h *Handler) Wallet(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	summary, err := h.service.WalletSummary(c.Request.Context(), actor)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, summary)
}

// WalletEntries returns one page of the caller's ledger.
func (h *Handler) WalletEntries(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	after, err := parseCursor(c.Query("cursor"))
	if err != nil {
		_ = c.Error(apperr.New(apperr.CodeInvalidCursor))
		return
	}
	entries, next, err := h.service.Entries(c.Request.Context(), actor, limit, after)
	if err != nil {
		fail(c, err)
		return
	}
	items := make([]entryResponse, 0, len(entries))
	for _, entry := range entries {
		items = append(items, entryResponse{
			ID: entry.ID, Kind: entry.Kind,
			BalanceDeltaMinor: entry.BalanceDeltaMinor, PointsDelta: entry.PointsDelta,
			BalanceAfterMinor: entry.BalanceAfterMinor, PointsAfter: entry.PointsAfter,
			OrderID: entry.OrderID, ContentID: entry.ContentID, Note: entry.Note,
			CreatedAt: entry.CreatedAt,
		})
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "next_cursor": next})
}

type rechargeRequest struct {
	AmountMinor int64  `json:"amount_minor"`
	Provider    string `json:"provider"`
	Scene       string `json:"scene"`
}

// CreateRecharge starts a recharge order.
func (h *Handler) CreateRecharge(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	var req rechargeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperr.Validation("malformed json body"))
		return
	}
	order, payload, err := h.service.CreateRecharge(c.Request.Context(), actor, RechargeInput{
		AmountMinor:    req.AmountMinor,
		Provider:       req.Provider,
		Scene:          req.Scene,
		PayerIP:        c.ClientIP(),
		UserAgent:      c.Request.UserAgent(),
		IdempotencyKey: c.GetHeader("Idempotency-Key"),
		RequestHash:    requestHash(c, req),
		BaseURL:        requestBaseURL(c),
	})
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusCreated, orderWithPayment(order, payload))
}

type purchaseRequest struct {
	Purpose  string `json:"purpose"`
	TargetID string `json:"target_id"`
	Provider string `json:"provider"`
	Scene    string `json:"scene"`
}

// Purchase buys an article or VIP.
func (h *Handler) Purchase(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	var req purchaseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperr.Validation("malformed json body"))
		return
	}
	result, err := h.service.Purchase(c.Request.Context(), actor, PurchaseInput{
		Purpose:        req.Purpose,
		TargetID:       req.TargetID,
		Provider:       req.Provider,
		Scene:          req.Scene,
		PayerIP:        c.ClientIP(),
		UserAgent:      c.Request.UserAgent(),
		IdempotencyKey: c.GetHeader("Idempotency-Key"),
		RequestHash:    requestHash(c, req),
		BaseURL:        requestBaseURL(c),
	})
	if err != nil {
		if errors.Is(err, ErrAlreadyOwned) {
			c.JSON(http.StatusOK, PurchaseResult{Settled: true, AlreadyOwned: true})
			return
		}
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// Order returns one order owned by the caller.
func (h *Handler) Order(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	order, err := h.service.Confirmable(c.Request.Context(), actor, c.Param("orderID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, orderView(order))
}

// Confirm asks the gateway about a pending order.
func (h *Handler) Confirm(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	order, err := h.service.Confirm(c.Request.Context(), actor, c.Param("orderID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, orderView(order))
}

type alipayFacePaymentRequest struct {
	AuthCode string `json:"auth_code"`
}

// SubmitAlipayFacePayment passes a cashier-collected one-time payment code to
// the Alipay face-to-face payment API. The code is deliberately accepted only
// in the POST body and is never stored or returned.
func (h *Handler) SubmitAlipayFacePayment(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	var req alipayFacePaymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperr.Validation("malformed json body"))
		return
	}
	order, err := h.service.SubmitAlipayFacePayment(c.Request.Context(), actor, c.Param("orderID"), req.AuthCode)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, orderView(order))
}

// CancelAlipayFacePayment revokes a pending face-to-face payment after the
// cashier-side polling window expires. The gateway is queried before cancel so
// a paid trade is never discarded locally.
func (h *Handler) CancelAlipayFacePayment(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	order, err := h.service.CancelAlipayFacePayment(c.Request.Context(), actor, c.Param("orderID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, orderView(order))
}

// Callback verifies and settles one provider notification.
func (h *Handler) Callback(c *gin.Context) {
	provider := strings.TrimSpace(c.Param("provider"))
	siteID := strings.TrimSpace(c.Param("siteID"))
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	if err := h.service.HandleCallback(c.Request.Context(), provider, siteID, c.Request); err != nil {
		// Providers only retry on their own failure signal. Returning a plain
		// 400 is enough for them to retry; the body is deliberately terse.
		c.String(http.StatusBadRequest, "fail")
		return
	}
	switch provider {
	case ProviderEpay, ProviderAlipay:
		c.String(http.StatusOK, "success")
	case ProviderWeChat:
		c.Status(http.StatusNoContent)
	default:
		c.Status(http.StatusOK)
	}
}

// AdminSettings returns the masked settings of a site.
func (h *Handler) AdminSettings(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	settings, err := h.service.AdminSettings(c.Request.Context(), actor, c.Param("siteID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, settings)
}

type settingsRequest struct {
	Settings     Settings          `json:"settings"`
	Secrets      map[string]string `json:"secrets"`
	ClearSecrets []string          `json:"clear_secrets"`
	Revision     int               `json:"revision"`
}

// SaveSettings stores the payment configuration.
func (h *Handler) SaveSettings(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	var req settingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperr.Validation("malformed json body"))
		return
	}
	saved, err := h.service.SaveSettings(c.Request.Context(), actor, c.Param("siteID"), SettingsUpdate{
		Settings:         req.Settings,
		Secrets:          req.Secrets,
		ClearSecrets:     req.ClearSecrets,
		ExpectedRevision: req.Revision,
	}, c.GetHeader("X-Request-ID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, saved)
}

// AdminSummary returns the dashboard headline.
func (h *Handler) AdminSummary(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	summary, err := h.service.Summary(c.Request.Context(), actor, c.Param("siteID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, summary)
}

// AdminOrders returns one page of orders.
func (h *Handler) AdminOrders(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	limit, _ := strconv.Atoi(c.Query("limit"))
	after, err := parseCursor(c.Query("cursor"))
	if err != nil {
		_ = c.Error(apperr.New(apperr.CodeInvalidCursor))
		return
	}
	orders, next, err := h.service.ListOrders(c.Request.Context(), actor, OrderFilter{
		SiteID:   c.Param("siteID"),
		Status:   strings.TrimSpace(c.Query("status")),
		Provider: strings.TrimSpace(c.Query("provider")),
		Purpose:  strings.TrimSpace(c.Query("purpose")),
		UserID:   strings.TrimSpace(c.Query("user_id")),
		Limit:    limit,
		After:    after,
	})
	if err != nil {
		fail(c, err)
		return
	}
	items := make([]orderResponse, 0, len(orders))
	for _, order := range orders {
		items = append(items, orderView(order))
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "next_cursor": next})
}

type noteRequest struct {
	Note string `json:"note"`
}

// MarkPaid manually confirms an order.
func (h *Handler) MarkPaid(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	var req noteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperr.Validation("malformed json body"))
		return
	}
	order, err := h.service.MarkPaid(c.Request.Context(), actor, c.Param("siteID"), c.Param("orderID"), req.Note, c.GetHeader("X-Request-ID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, orderView(order))
}

// CancelOrder cancels an unpaid order from the admin console. The JSON body is
// optional; when present its note is stored on the order and in the audit row.
func (h *Handler) CancelOrder(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	var req noteRequest
	if c.Request.Body != nil {
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			_ = c.Error(apperr.Validation("malformed json body"))
			return
		}
	}
	order, err := h.service.CancelOrder(c.Request.Context(), actor, c.Param("siteID"), c.Param("orderID"), req.Note, c.GetHeader("X-Request-ID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, orderView(order))
}

// RetryOrder asks the provider for the order state.
func (h *Handler) RetryOrder(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	if err := h.service.RecheckOrder(c.Request.Context(), actor, c.Param("siteID"), c.Param("orderID")); err != nil {
		fail(c, err)
		return
	}
	order, err := h.service.AdminOrder(c.Request.Context(), actor, c.Param("siteID"), c.Param("orderID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, orderView(order))
}

type walletsRequest struct {
	UserIDs []string `json:"user_ids"`
}

// AdminWallets returns wallet/VIP rows for a bounded user set.
func (h *Handler) AdminWallets(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	var req walletsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperr.Validation("malformed json body"))
		return
	}
	wallets, err := h.service.BatchWallets(c.Request.Context(), actor, c.Param("siteID"), req.UserIDs)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": wallets})
}

type adjustRequest struct {
	BalanceDeltaMinor int64  `json:"balance_delta_minor"`
	PointsDelta       int64  `json:"points_delta"`
	Note              string `json:"note"`
}

// AdjustWallet applies an administrator correction.
func (h *Handler) AdjustWallet(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	var req adjustRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperr.Validation("malformed json body"))
		return
	}
	wallet, err := h.service.AdjustWallet(c.Request.Context(), actor, c.Param("siteID"), c.Param("userID"), req.BalanceDeltaMinor, req.PointsDelta, req.Note, c.GetHeader("X-Request-ID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, wallet)
}

// ArticleAttachments returns the ordered attachment list of one article.
func (h *Handler) ArticleAttachments(c *gin.Context) {
	info, ok := h.attachmentContext(c)
	if !ok {
		return
	}
	locked := h.attachmentsLocked(c, info)
	items := make([]AttachmentView, 0, len(info.AttachmentIDs))
	for _, id := range info.AttachmentIDs {
		meta, err := h.media.DescribeAttachment(c.Request.Context(), info.SiteID, id)
		if err != nil {
			continue
		}
		view := AttachmentView{
			ID: meta.ID, FileName: meta.FileName, MIME: meta.MIME, Size: meta.Size,
			Locked: locked,
		}
		if !locked {
			segment := "articles"
			if info.Kind == "post" {
				segment = "posts"
			}
			view.URL = "/api/v1/" + segment + "/" + info.ContentID + "/attachments/" + meta.ID
		}
		items = append(items, view)
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "locked": locked})
}

// DownloadAttachment streams one attachment after the entitlement check.
func (h *Handler) DownloadAttachment(c *gin.Context) {
	info, ok := h.attachmentContext(c)
	if !ok {
		return
	}
	assetID := c.Param("assetID")
	linked := false
	for _, id := range info.AttachmentIDs {
		if id == assetID {
			linked = true
			break
		}
	}
	if !linked {
		_ = c.Error(apperr.NotFound("attachment"))
		return
	}
	if h.attachmentsLocked(c, info) {
		_ = c.Error(apperr.New(apperr.CodePaymentRequired).
			WithMessage("解锁这篇文章后才能下载附件").
			WithDetail("reason", "payment_required"))
		return
	}
	file, reader, err := h.media.OpenAttachment(c.Request.Context(), info.SiteID, assetID)
	if err != nil {
		_ = c.Error(apperr.NotFound("attachment"))
		return
	}
	defer reader.Close()
	c.Header("Content-Disposition", `attachment; filename="`+sanitizeFileName(file.FileName)+`"`)
	c.Header("Content-Type", firstNonEmpty(file.MIME, "application/octet-stream"))
	c.Header("Cache-Control", "private, no-store")
	c.DataFromReader(http.StatusOK, file.Size, firstNonEmpty(file.MIME, "application/octet-stream"), reader, nil)
}

func (h *Handler) attachmentContext(c *gin.Context) (AttachmentContent, bool) {
	if h.attachments == nil || h.media == nil {
		_ = c.Error(apperr.NotFound("content attachment"))
		return AttachmentContent{}, false
	}
	if resolved, ok := h.site(c); ok && resolved.IsMembersOnly() {
		if _, signedIn := h.principal(c); !signedIn {
			_ = c.Error(apperr.NotFound("content attachment"))
			return AttachmentContent{}, false
		}
	}
	siteID := h.siteID(c, "")
	if siteID == "" {
		_ = c.Error(apperr.New(apperr.CodeSiteNotFound))
		return AttachmentContent{}, false
	}
	info, err := h.attachments.AttachmentContent(c.Request.Context(), siteID, c.Param("contentID"))
	if err != nil || !info.Published {
		_ = c.Error(apperr.NotFound("content attachment"))
		return AttachmentContent{}, false
	}
	info.SiteID = siteID
	return info, true
}

func (h *Handler) attachmentsLocked(c *gin.Context, info AttachmentContent) bool {
	if !info.Paywalled || !info.LockAttachments {
		return false
	}
	global, err := h.service.AttachmentsLocked(c.Request.Context(), info.SiteID)
	if err != nil {
		// Fail closed: an unreadable setting must not turn a paid attachment free.
		return true
	}
	if !global {
		return false
	}
	actor, ok := h.principal(c)
	if ok && (actor.UserID == info.AuthorID || actor.Role.AtLeast(site.RoleEditor)) {
		return false
	}
	userID := ""
	if ok {
		userID = actor.UserID
	}
	access, err := h.service.PaidAccess(c.Request.Context(), info.SiteID, userID, info.ContentID)
	if err != nil {
		return true
	}
	return !access.Entitled && !access.VIP
}

func sanitizeFileName(value string) string {
	value = strings.ReplaceAll(value, `"`, "")
	value = strings.ReplaceAll(value, "\\", "")
	if value == "" {
		return "attachment"
	}
	return value
}

// siteID resolves the tenant for a public request.
func (h *Handler) siteID(c *gin.Context, fallback string) string {
	if resolved, ok := h.site(c); ok && resolved.ID != "" {
		return resolved.ID
	}
	return fallback
}

func requestBaseURL(c *gin.Context) string {
	scheme := "http"
	if c.Request.TLS != nil {
		scheme = "https"
	}
	if forwarded := strings.TrimSpace(strings.Split(c.GetHeader("X-Forwarded-Proto"), ",")[0]); forwarded == "https" || forwarded == "http" {
		scheme = forwarded
	}
	host := c.Request.Host
	if host == "" {
		return ""
	}
	return scheme + "://" + host
}

func requestHash(c *gin.Context, value any) string {
	encoded, _ := json.Marshal(value)
	sum := sha256.Sum256(append([]byte(c.Request.URL.Path+"\x00"), encoded...))
	return hex.EncodeToString(sum[:])
}

func parseCursor(raw string) (Cursor, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Cursor{}, nil
	}
	parts := strings.SplitN(raw, "|", 2)
	if len(parts) != 2 {
		return Cursor{}, ErrInvalidInput
	}
	at, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return Cursor{}, ErrInvalidInput
	}
	return Cursor{CreatedAt: at, ID: parts[1]}, nil
}

// Response projections. The domain structs stay free of JSON tags that would
// accidentally expose internal fields.
type entryResponse struct {
	ID                string    `json:"id"`
	Kind              string    `json:"kind"`
	BalanceDeltaMinor int64     `json:"balance_delta_minor"`
	PointsDelta       int64     `json:"points_delta"`
	BalanceAfterMinor int64     `json:"balance_after_minor"`
	PointsAfter       int64     `json:"points_after"`
	OrderID           string    `json:"order_id,omitempty"`
	ContentID         string    `json:"content_id,omitempty"`
	Note              string    `json:"note,omitempty"`
	CreatedAt         time.Time `json:"created_at"`
}

type orderResponse struct {
	ID            string          `json:"id"`
	OutTradeNo    string          `json:"out_trade_no"`
	Provider      string          `json:"provider"`
	Purpose       string          `json:"purpose"`
	TargetID      string          `json:"target_id,omitempty"`
	AmountMinor   int64           `json:"amount_minor"`
	Currency      string          `json:"currency"`
	Status        string          `json:"status"`
	RefundedMinor int64           `json:"refunded_minor"`
	ExpiresAt     time.Time       `json:"expires_at"`
	PaidAt        *time.Time      `json:"paid_at,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
	Payment       *PaymentPayload `json:"payment,omitempty"`
}

func orderView(order Order) orderResponse {
	view := orderResponse{
		ID: order.ID, OutTradeNo: order.OutTradeNo, Provider: order.Provider,
		Purpose: order.Purpose, TargetID: order.TargetID, AmountMinor: order.AmountMinor,
		Currency: order.Currency, Status: order.Status, ExpiresAt: order.ExpiresAt,
		RefundedMinor: order.RefundedMinor,
		PaidAt:        order.PaidAt, CreatedAt: order.CreatedAt,
	}
	if order.PayPayload != "" {
		payload := PaymentPayload{}
		if err := json.Unmarshal([]byte(order.PayPayload), &payload); err == nil {
			view.Payment = &payload
		}
	}
	return view
}

func orderWithPayment(order Order, payload PaymentPayload) orderResponse {
	view := orderView(order)
	view.Payment = &payload
	return view
}

// fail maps domain errors onto the shared Problem vocabulary.
func fail(c *gin.Context, err error) {
	requestID := c.GetHeader("X-Request-ID")
	var problem *apperr.Problem
	if errors.As(err, &problem) {
		_ = c.Error(problem.WithRequestID(requestID))
		return
	}
	status := apperr.New(apperr.CodeInternal).WithRequestID(requestID)
	switch {
	case errors.Is(err, ErrInvalidInput):
		status = apperr.Validation("invalid payment input").WithRequestID(requestID)
	case errors.Is(err, ErrNotFound):
		status = apperr.New(apperr.CodeOrderNotFound).WithRequestID(requestID)
	case errors.Is(err, ErrPaymentRequired):
		status = apperr.New(apperr.CodePaymentRequired).WithRequestID(requestID)
	case errors.Is(err, ErrDisabled):
		status = apperr.New(apperr.CodePaymentNotEnabled).WithRequestID(requestID)
	case errors.Is(err, ErrWalletDisabled):
		status = apperr.New(apperr.CodeWalletDisabled).WithRequestID(requestID)
	case errors.Is(err, ErrInsufficientBalance):
		status = apperr.New(apperr.CodeInsufficientBalance).WithRequestID(requestID)
	case errors.Is(err, ErrNotConfigured):
		status = apperr.New(apperr.CodePaymentProviderUnavailable).WithRequestID(requestID)
	case errors.Is(err, ErrCurrencyUnsupported):
		status = apperr.New(apperr.CodePaymentCurrencyUnsupported).WithRequestID(requestID)
	case errors.Is(err, ErrCurrencyLocked):
		status = apperr.New(apperr.CodeCurrencyLocked).WithRequestID(requestID)
	case errors.Is(err, ErrNotPayable):
		status = apperr.New(apperr.CodeOrderNotPayable).WithRequestID(requestID)
	case errors.Is(err, ErrAlreadyOwned):
		status = apperr.Conflict(apperr.CodeConflict).WithRequestID(requestID)
	case errors.Is(err, ErrConflict):
		status = apperr.Conflict(apperr.CodeConflict).WithRequestID(requestID)
	case errors.Is(err, ErrProvider):
		status = apperr.New(apperr.CodePaymentProviderError).WithRequestID(requestID)
	case errors.Is(err, ErrWeChatSceneUnsupported):
		status = apperr.New(apperr.CodeWeChatSceneUnsupported).WithRequestID(requestID)
	case errors.Is(err, ErrSignature):
		status = apperr.New(apperr.CodePaymentSignatureInvalid).WithRequestID(requestID)
	case errors.Is(err, ErrOpenIDRequired):
		status = apperr.New(apperr.CodeWeChatOAuthRequired).WithRequestID(requestID)
	case errors.Is(err, ErrAlipayUserIDRequired):
		status = apperr.New(apperr.CodeAlipayOAuthRequired).WithRequestID(requestID)
	case errors.Is(err, ErrRefundNotAllowed):
		status = apperr.Conflict(apperr.CodeRefundNotAllowed).WithRequestID(requestID)
	case errors.Is(err, ErrDisputeExists):
		status = apperr.Conflict(apperr.CodeDisputeExists).WithRequestID(requestID)
	}
	_ = c.Error(status)
}

type refundRequest struct {
	AmountMinor    int64  `json:"amount_minor"`
	Reason         string `json:"reason"`
	Note           string `json:"note"`
	IdempotencyKey string `json:"idempotency_key"`
}

// AdminRefund asks the provider for a refund and reverses the local benefits.
func (h *Handler) AdminRefund(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	var req refundRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperr.Validation("malformed json body"))
		return
	}
	if strings.TrimSpace(req.IdempotencyKey) == "" {
		req.IdempotencyKey = c.GetHeader("Idempotency-Key")
	}
	result, err := h.service.RefundOrder(c.Request.Context(), actor, c.Param("siteID"), c.Param("orderID"), RefundInput{
		AmountMinor: req.AmountMinor, Reason: req.Reason, Note: req.Note, IdempotencyKey: req.IdempotencyKey,
	}, c.GetHeader("X-Request-ID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// AdminRefunds lists refunds for the site, optionally for one order.
func (h *Handler) AdminRefunds(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	items, err := h.service.ListRefunds(c.Request.Context(), actor, c.Param("siteID"), c.Query("order_id"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// AdminDisputes lists chargebacks for the site.
func (h *Handler) AdminDisputes(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	items, err := h.service.ListDisputes(c.Request.Context(), actor, c.Param("siteID"), c.Query("order_id"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

type disputeRequest struct {
	AmountMinor       int64  `json:"amount_minor"`
	Reason            string `json:"reason"`
	Note              string `json:"note"`
	ProviderDisputeID string `json:"provider_dispute_id"`
}

// AdminOpenDispute records a manual chargeback and reverses the order benefit.
func (h *Handler) AdminOpenDispute(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	var req disputeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperr.Validation("malformed json body"))
		return
	}
	result, err := h.service.OpenDispute(c.Request.Context(), actor, c.Param("siteID"), c.Param("orderID"), DisputeInput{
		AmountMinor: req.AmountMinor, Reason: req.Reason, Note: req.Note, ProviderDisputeID: req.ProviderDisputeID,
	}, c.GetHeader("X-Request-ID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}

type resolveDisputeRequest struct {
	Status string `json:"status"`
	Note   string `json:"note"`
}

// AdminResolveDispute records the outcome of a chargeback.
func (h *Handler) AdminResolveDispute(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	var req resolveDisputeRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperr.Validation("malformed json body"))
		return
	}
	dispute, err := h.service.ResolveDispute(c.Request.Context(), actor, c.Param("siteID"), c.Param("disputeID"), req.Status, req.Note, c.GetHeader("X-Request-ID"))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, dispute)
}

type weChatOAuthStartRequest struct {
	Next string `json:"next"`
}

// WeChatOAuthStart returns the WeChat OAuth URL for the current member. The SPA
// navigates to it after this authenticated JSON call.
func (h *Handler) WeChatOAuthStart(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	var req weChatOAuthStartRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperr.Validation("malformed json body"))
		return
	}
	url, err := h.service.WeChatOAuthStart(c.Request.Context(), actor, req.Next, requestBaseURL(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"url": url})
}

// WeChatOAuthCallback receives the browser redirect from open.weixin.qq.com.
func (h *Handler) WeChatOAuthCallback(c *gin.Context) {
	destination, err := h.service.WeChatOAuthCallback(c.Request.Context(), c.Query("code"), c.Query("state"), requestBaseURL(c))
	if err != nil {
		c.Redirect(http.StatusFound, requestBaseURL(c)+"/me/wallet?wechat_oauth=failed")
		return
	}
	c.Redirect(http.StatusFound, destination)
}

type alipayOAuthStartRequest struct {
	Next string `json:"next"`
}

// AlipayOAuthStart returns the 支付宝网页授权 URL for the current member. The SPA
// navigates to it after this authenticated JSON call.
func (h *Handler) AlipayOAuthStart(c *gin.Context) {
	actor, ok := h.principal(c)
	if !ok {
		_ = c.Error(apperr.Unauthenticated())
		return
	}
	var req alipayOAuthStartRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(apperr.Validation("malformed json body"))
		return
	}
	url, err := h.service.AlipayOAuthStart(c.Request.Context(), actor, req.Next, requestBaseURL(c))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"url": url})
}

// AlipayOAuthCallback receives the browser redirect from openauth.alipay.com.
// Alipay names the authorization code auth_code.
func (h *Handler) AlipayOAuthCallback(c *gin.Context) {
	code := c.Query("auth_code")
	if code == "" {
		code = c.Query("code")
	}
	destination, err := h.service.AlipayOAuthCallback(c.Request.Context(), code, c.Query("state"), requestBaseURL(c))
	if err != nil {
		c.Redirect(http.StatusFound, requestBaseURL(c)+"/me/wallet?alipay_oauth=failed")
		return
	}
	c.Redirect(http.StatusFound, destination)
}
