package apperr

import (
	"net/http"
	"sort"
)

// Code is a stable, machine readable error identifier.
//
// Clients branch on Code, never on Message: Message is localised and may change.
type Code string

// The complete set of error codes the API can return.
const (
	CodeValidationFailed     Code = "validation_failed"
	CodeUnauthenticated      Code = "unauthenticated"
	CodePermissionDenied     Code = "permission_denied"
	CodeNotFound             Code = "not_found"
	CodeConflict             Code = "conflict"
	CodeRateLimited          Code = "rate_limited"
	CodeInternal             Code = "internal"
	CodeInvalidCursor        Code = "invalid_cursor"
	CodeIdempotencyKeyReuse  Code = "idempotency_key_reuse"
	CodeSiteNotFound         Code = "site_not_found"
	CodeSiteDomainUnverified Code = "site_domain_unverified"
	CodeContentStateInvalid  Code = "content_state_invalid"
	// CodeContentVersionConflict answers a stale optimistic concurrency token on a
	// content edit (contract F): the caller's revision no longer matches the stored
	// one, so the write would silently overwrite someone else's work.
	CodeContentVersionConflict Code = "content_version_conflict"
	CodeSecurityUnavailable    Code = "security_unavailable"
	CodeProviderNotConfigured  Code = "provider_not_configured"
	CodeInvalidDatabaseDriver  Code = "invalid_database_driver"
	CodeEmailNotConfigured     Code = "email_not_configured"
	CodeQuotaExceeded          Code = "quota_exceeded"
	// CodeStorageQuotaExceeded answers a full media storage target, not a request
	// rate limit: the upload cannot be written until the operator switches strategy
	// or frees space.
	CodeStorageQuotaExceeded Code = "storage_quota_exceeded"
	// Payment codes. Money moving endpoints get their own vocabulary so a client
	// can branch on "you need to pay", "your wallet is too small" and "this site
	// has not configured a gateway" without parsing a message.
	CodePaymentNotEnabled          Code = "payment_not_enabled"
	CodePaymentProviderUnavailable Code = "payment_provider_not_configured"
	CodePaymentProviderError       Code = "payment_provider_error"
	CodePaymentCurrencyUnsupported Code = "payment_currency_unsupported"
	CodeInsufficientBalance        Code = "insufficient_balance"
	CodePaymentRequired            Code = "payment_required"
	CodeWalletDisabled             Code = "wallet_disabled"
	CodeVIPNotAvailable            Code = "vip_not_available"
	CodePurchaseNotAllowed         Code = "purchase_not_allowed"
	CodeOrderNotFound              Code = "order_not_found"
	CodeOrderNotPayable            Code = "order_not_payable"
	CodePaymentAmountMismatch      Code = "payment_amount_mismatch"
	CodePaymentSignatureInvalid    Code = "payment_signature_invalid"
	CodeInvalidPaymentSettings     Code = "invalid_payment_settings"
	CodeCurrencyLocked             Code = "currency_locked"
	CodeWeChatOAuthRequired        Code = "wechat_oauth_required"
	CodeAlipayOAuthRequired        Code = "alipay_oauth_required"
	CodeWeChatSceneUnsupported     Code = "wechat_scene_unsupported"
	CodeRefundNotAllowed           Code = "refund_not_allowed"
	CodeDisputeExists              Code = "dispute_exists"
)

// spec is the fixed HTTP projection of a code. Keeping it in one table is what
// makes status codes consistent across the whole API.
type spec struct {
	status  int
	title   string
	message string
}

var specs = map[Code]spec{
	CodeValidationFailed: {
		status:  http.StatusBadRequest,
		title:   "Validation failed",
		message: "请求参数不符合要求",
	},
	CodeUnauthenticated: {
		status:  http.StatusUnauthorized,
		title:   "Unauthenticated",
		message: "请先登录",
	},
	CodePermissionDenied: {
		status:  http.StatusForbidden,
		title:   "Permission denied",
		message: "当前用户没有执行此操作的权限",
	},
	CodeNotFound: {
		status:  http.StatusNotFound,
		title:   "Not found",
		message: "请求的资源不存在",
	},
	CodeConflict: {
		status:  http.StatusConflict,
		title:   "Conflict",
		message: "资源状态冲突",
	},
	CodeRateLimited: {
		status:  http.StatusTooManyRequests,
		title:   "Rate limited",
		message: "请求过于频繁，请稍后重试",
	},
	CodeQuotaExceeded: {
		status:  http.StatusTooManyRequests,
		title:   "Quota exceeded",
		message: "请求超出资源配额，请稍后重试",
	},
	CodeStorageQuotaExceeded: {
		status:  http.StatusInsufficientStorage,
		title:   "Storage quota exceeded",
		message: "储存空间已满，上传已停止",
	},
	CodeInternal: {
		status:  http.StatusInternalServerError,
		title:   "Internal error",
		message: "服务器内部错误",
	},
	CodeInvalidCursor: {
		status:  http.StatusBadRequest,
		title:   "Invalid cursor",
		message: "分页游标无效",
	},
	CodeIdempotencyKeyReuse: {
		status:  http.StatusConflict,
		title:   "Idempotency key reuse",
		message: "相同的幂等键已用于不同的请求内容",
	},
	CodeSiteNotFound: {
		status:  http.StatusNotFound,
		title:   "Site not found",
		message: "站点不存在",
	},
	CodeSiteDomainUnverified: {
		status:  http.StatusForbidden,
		title:   "Site domain unverified",
		message: "站点域名尚未通过验证",
	},
	CodeContentStateInvalid: {
		status:  http.StatusConflict,
		title:   "Invalid content state",
		message: "当前内容状态不允许该操作",
	},
	CodeContentVersionConflict: {
		status:  http.StatusConflict,
		title:   "Content version conflict",
		message: "内容已被其他编辑更新，请刷新后重试",
	},
	CodeSecurityUnavailable: {
		status:  http.StatusServiceUnavailable,
		title:   "Security check unavailable",
		message: "安全检查服务暂不可用，请稍后重试",
	},
	CodeProviderNotConfigured: {
		status:  http.StatusConflict,
		title:   "Provider not configured",
		message: "该登录方式尚未配置",
	},
	CodeInvalidDatabaseDriver: {
		status:  http.StatusInternalServerError,
		title:   "Invalid database driver",
		message: "数据库驱动配置无效",
	},
	CodeEmailNotConfigured: {
		status:  http.StatusServiceUnavailable,
		title:   "Email not configured",
		message: "服务端还没有配置 SMTP，暂时无法发送找回密码邮件",
	},
	CodePaymentNotEnabled: {
		status:  http.StatusForbidden,
		title:   "Payment not enabled",
		message: "本站尚未启用支付功能",
	},
	CodePaymentProviderUnavailable: {
		status:  http.StatusConflict,
		title:   "Payment provider not configured",
		message: "该支付渠道尚未配置完成",
	},
	CodePaymentProviderError: {
		status:  http.StatusBadGateway,
		title:   "Payment provider error",
		message: "支付渠道暂时不可用，请稍后重试",
	},
	CodePaymentCurrencyUnsupported: {
		status:  http.StatusBadRequest,
		title:   "Currency unsupported",
		message: "该支付渠道不支持站点当前币种",
	},
	CodeInsufficientBalance: {
		status:  http.StatusForbidden,
		title:   "Insufficient balance",
		message: "余额不足，请先充值",
	},
	CodePaymentRequired: {
		status:  http.StatusForbidden,
		title:   "Payment required",
		message: "需要登录并完成支付后才能继续",
	},
	CodeWalletDisabled: {
		status:  http.StatusForbidden,
		title:   "Wallet disabled",
		message: "本站当前不存储余额",
	},
	CodeVIPNotAvailable: {
		status:  http.StatusBadRequest,
		title:   "VIP unavailable",
		message: "会员方案当前不可购买",
	},
	CodePurchaseNotAllowed: {
		status:  http.StatusBadRequest,
		title:   "Purchase not allowed",
		message: "该内容当前不可购买",
	},
	CodeOrderNotFound: {
		status:  http.StatusNotFound,
		title:   "Order not found",
		message: "订单不存在",
	},
	CodeOrderNotPayable: {
		status:  http.StatusConflict,
		title:   "Order not payable",
		message: "订单当前状态不可支付",
	},
	CodePaymentAmountMismatch: {
		status:  http.StatusConflict,
		title:   "Payment amount mismatch",
		message: "支付金额或币种与订单不一致",
	},
	CodePaymentSignatureInvalid: {
		status:  http.StatusForbidden,
		title:   "Payment signature invalid",
		message: "支付回调签名无效",
	},
	CodeInvalidPaymentSettings: {
		status:  http.StatusUnprocessableEntity,
		title:   "Invalid payment settings",
		message: "支付设置不符合要求",
	},
	CodeCurrencyLocked: {
		status:  http.StatusConflict,
		title:   "Currency locked",
		message: "存在余额或历史订单时不能修改币种",
	},
	CodeWeChatOAuthRequired: {
		status:  http.StatusPreconditionRequired,
		title:   "WeChat authorization required",
		message: "请先在微信内完成授权再发起支付",
	},
	CodeAlipayOAuthRequired: {
		status:  http.StatusPreconditionRequired,
		title:   "Alipay authorization required",
		message: "请先在支付宝内完成授权再发起支付",
	},
	CodeWeChatSceneUnsupported: {
		status:  http.StatusUnprocessableEntity,
		title:   "WeChat payment unavailable in this browser",
		message: "当前浏览器不支持该微信支付方式，请在手机浏览器或微信内使用对应的微信支付方式。",
	},
	CodeRefundNotAllowed: {
		status:  http.StatusConflict,
		title:   "Refund not allowed",
		message: "当前订单状态不支持此售后操作",
	},
	CodeDisputeExists: {
		status:  http.StatusConflict,
		title:   "Dispute already exists",
		message: "该订单已经存在拒付记录",
	},
}

// AllCodes returns every error code the API can emit.
//
// It exists so contract tests can prove the documented enum and the implementation
// stay in step; a code that is added here without a document entry fails the build.
func AllCodes() []Code {
	codes := make([]Code, 0, len(specs))
	for code := range specs {
		codes = append(codes, code)
	}
	sort.Slice(codes, func(i, j int) bool { return codes[i] < codes[j] })
	return codes
}
