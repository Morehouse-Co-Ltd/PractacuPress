import type {
  AlipayScene,
  PaymentCurrency,
  PaymentOrderStatus,
  PaymentProviderId,
  PaymentWalletEntry,
  VIPPlan,
} from '../types';
import { getLocale, t } from './i18n';

/**
 * 支付相关的纯函数：金额换算、渠道/状态文案、会员名称与颜色。
 *
 * 所有金额在 API 里都是最小货币单位（整数）。这里只做显示与输入解析，绝不把
 * 浮点数回传给服务端：`parseMoneyInput` 返回 null 表示格式不合法。
 */

const CURRENCY_DIGITS: Record<PaymentCurrency, number> = {
  CNY: 2,
  USD: 2,
  EUR: 2,
  GBP: 2,
  HKD: 2,
  SGD: 2,
  JPY: 0,
  AUD: 2,
  CAD: 2,
};

export function currencyDigits(currency: PaymentCurrency): number {
  return CURRENCY_DIGITS[currency] ?? 2;
}

/** 把最小单位格式化成可读金额。 */
export function formatMoney(minor: number, currency: PaymentCurrency): string {
  const safe = Number.isFinite(minor) ? minor : 0;
  try {
    return new Intl.NumberFormat(getLocale() === 'en' ? 'en' : 'zh-CN', {
      style: 'currency',
      currency,
      minimumFractionDigits: currencyDigits(currency),
      maximumFractionDigits: currencyDigits(currency),
    }).format(safe / 10 ** currencyDigits(currency));
  } catch {
    return `${(safe / 10 ** currencyDigits(currency)).toFixed(currencyDigits(currency))} ${currency}`;
  }
}

/** 把“12.30”解析成最小单位；非法输入返回 null。 */
export function parseMoneyInput(value: string, currency: PaymentCurrency): number | null {
  const text = value.trim();
  if (!text || !/^\d+(?:\.\d+)?$/.test(text)) return null;
  const digits = currencyDigits(currency);
  const [whole, fraction = ''] = text.split('.');
  if (fraction.length > digits) return null;
  const minor = Number(`${whole}${fraction.padEnd(digits, '0')}`);
  if (!Number.isSafeInteger(minor) || minor < 0) return null;
  return minor;
}

/** 最小单位转成输入框里的十进制文本。 */
export function minorToAmountInput(minor: number, currency: PaymentCurrency): string {
  const digits = currencyDigits(currency);
  const safe = Number.isFinite(minor) ? Math.max(0, Math.trunc(minor)) : 0;
  if (digits === 0) return String(safe);
  return (safe / 10 ** digits).toFixed(digits);
}

/** 积分按“每 1 货币单位 N 积分”展示。 */
export function formatPoints(points: number): string {
  return new Intl.NumberFormat(getLocale() === 'en' ? 'en' : 'zh-CN').format(
    Number.isFinite(points) ? Math.trunc(points) : 0,
  );
}

const PROVIDER_LABEL: Record<PaymentProviderId, string> = {
  stripe: '银行卡（Stripe）',
  paypal: 'PayPal',
  wechat: '微信支付',
  alipay: '支付宝',
  epay: '易支付',
};

export function providerLabel(id: PaymentProviderId): string {
  return t(PROVIDER_LABEL[id] ?? id);
}

export function providerIcon(id: PaymentProviderId): string {
  switch (id) {
    case 'stripe':
      return 'credit-card';
    case 'paypal':
      return 'wallet';
    case 'wechat':
      return 'message';
    case 'alipay':
      return 'wallet';
    case 'epay':
      return 'grid';
    default:
      return 'credit-card';
  }
}

const STATUS_LABEL: Record<PaymentOrderStatus, string> = {
  pending: '待支付',
  paid: '已支付',
  failed: '失败',
  expired: '已过期',
  review: '待人工确认',
  cancelled: '已取消',
  refunded: '已退款',
  partially_refunded: '部分退款',
  disputed: '拒付处理中',
};

export function orderStatusLabel(status: PaymentOrderStatus): string {
  return t(STATUS_LABEL[status] ?? status);
}

const ENTRY_LABEL: Record<PaymentWalletEntry['kind'], string> = {
  recharge: '充值',
  points_earn: '支付获得积分',
  purchase_article: '解锁文章',
  purchase_vip: '购买会员',
  adjustment: '管理员调整',
  refund: '退款',
  dispute: '拒付',
};

export function walletEntryLabel(kind: PaymentWalletEntry['kind']): string {
  return t(ENTRY_LABEL[kind] ?? kind);
}

/** 会员名称按当前语言取，缺失时回退中文再回退英文。 */
export function vipPlanName(plan: Pick<VIPPlan, 'names'>, locale = getLocale()): string {
  return plan.names?.[locale] || plan.names?.['zh-CN'] || plan.names?.en || t('会员');
}

/** 后端新版返回 vip_plans；旧响应或调用方只给 vip 时无缝回退。 */
export function vipPlansOf(value: {
  vip?: VIPPlan;
  vip_plans?: VIPPlan[];
}): VIPPlan[] {
  if (value.vip_plans?.length) return value.vip_plans;
  return value.vip ? [value.vip] : [];
}

export function newVipPlanId(): string {
  return `vip-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}`;
}

/** 服务端会校验颜色，但客户端渲染前仍只接受 #RRGGBB。 */
export function safeVipColor(value: unknown): string {
  return typeof value === 'string' && /^#[0-9a-fA-F]{6}$/.test(value) ? value : '#8b5cf6';
}

/** 会员图标只接受小写名称；未知名称回退 sparkle。 */
export function safeVipIcon(value: unknown): string {
  return typeof value === 'string' && /^[a-z0-9-]{1,32}$/.test(value) ? value : 'sparkle';
}

export function previewPercentLabel(percent: number): string {
  const safe = Math.max(0, Math.min(95, Math.trunc(percent || 0)));
  return t('可免费阅读 {percent}%', { percent: safe });
}

/** 支付载荷是否必须在当前页面提交表单。 */
export function isFormPayload(payload: {
  kind?: string;
  action?: string;
  fields?: Record<string, string>;
}): boolean {
  return payload.kind === 'form' && !!payload.action && !!payload.fields;
}

export type WeChatScene = 'native' | 'h5' | 'jsapi';

/**
 * 选择微信支付场景。支持同一微信支付下同时添加多个支付方式，也兼容
 * 旧版单场景字段；未配置场景时仍按浏览器环境分流。
 */
export function weChatScene(
  userAgent = typeof navigator === 'undefined' ? '' : navigator.userAgent,
  configured?: WeChatScene | readonly WeChatScene[] | null,
): WeChatScene {
  if (Array.isArray(configured)) {
    const scenes = configured as readonly WeChatScene[];
    if (scenes.length > 0) {
      if (/MicroMessenger/i.test(userAgent)) {
        if (scenes.includes('jsapi')) return 'jsapi';
        if (scenes.includes('native')) return 'native';
        return scenes[0];
      }
      if (scenes.includes('h5') && /Android|iPhone|iPad|iPod|Mobile/i.test(userAgent)) return 'h5';
      if (scenes.includes('native')) return 'native';
      return scenes[0];
    }
  }
  if (configured === 'jsapi' || configured === 'h5' || configured === 'native') return configured;
  if (/MicroMessenger/i.test(userAgent)) return 'jsapi';
  if (/Android|iPhone|iPad|iPod|Mobile/i.test(userAgent)) return 'h5';
  return 'native';
}

/** 检测后端“需要先完成微信网页授权”的错误码。 */
export function isWeChatOAuthRequired(error: unknown): boolean {
  return (
    typeof error === 'object' &&
    error !== null &&
    'code' in error &&
    (error as { code?: string }).code === 'wechat_oauth_required'
  );
}

/** 取得微信授权地址并整页跳转；成功启动时返回 true。 */
export async function startWeChatOAuth(
  backend: { wechatOAuthStart?: (next: string) => Promise<{ url: string }> },
  next: string,
): Promise<boolean> {
  const result = await backend.wechatOAuthStart?.(next);
  if (!result?.url) return false;
  window.location.assign(result.url);
  return true;
}

export type { AlipayScene };

/** 是否在支付宝客户端内打开（生活号 H5 / 小程序 webview）。 */
export function isAlipayClient(userAgent = typeof navigator === 'undefined' ? '' : navigator.userAgent): boolean {
  return /AlipayClient|AlipaySDK/i.test(userAgent);
}

/**
 * 选择支付宝产品。同一支付宝接口下可以同时启用四种支付方式，结账时按当前
 * 运行环境挑一个可用的：
 *
 * - 支付宝客户端内：JSAPI 支付优先，调用 my.tradePay；
 * - 手机浏览器：手机网站支付优先；
 * - 电脑浏览器：电脑网站支付优先；
 * - 当面付（付款码支付）仅在未匹配到上述环境产品时回退使用。
 *
 * 未配置任何产品时按同样的顺序回退到官方默认产品。
 */
export function alipayScene(
  userAgent = typeof navigator === 'undefined' ? '' : navigator.userAgent,
  configured?: AlipayScene | readonly AlipayScene[] | null,
): AlipayScene {
  const scenes: readonly AlipayScene[] = Array.isArray(configured)
    ? (configured as readonly AlipayScene[])
    : configured
      ? [configured as AlipayScene]
      : [];
  const inAlipay = isAlipayClient(userAgent);
  const mobile = /Android|iPhone|iPad|iPod|Mobile/i.test(userAgent);
  const order: AlipayScene[] = inAlipay
    ? ['jsapi', 'wap', 'page', 'face']
    : mobile
      ? ['wap', 'face', 'page', 'jsapi']
      : ['page', 'face', 'wap', 'jsapi'];
  if (scenes.length > 0) {
    for (const candidate of order) {
      if (scenes.includes(candidate)) return candidate;
    }
    return scenes[0];
  }
  return order[0];
}

/** 检测后端“需要先完成支付宝网页授权”的错误码（JSAPI 支付需要买家 user_id）。 */
export function isAlipayOAuthRequired(error: unknown): boolean {
  return (
    typeof error === 'object' &&
    error !== null &&
    'code' in error &&
    (error as { code?: string }).code === 'alipay_oauth_required'
  );
}

/** 取得支付宝授权地址并整页跳转；成功启动时返回 true。 */
export async function startAlipayOAuth(
  backend: { alipayOAuthStart?: (next: string) => Promise<{ url: string }> },
  next: string,
): Promise<boolean> {
  const result = await backend.alipayOAuthStart?.(next);
  if (!result?.url) return false;
  window.location.assign(result.url);
  return true;
}
