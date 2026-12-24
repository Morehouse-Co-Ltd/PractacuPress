import type { PaymentInterfaceRecord, PaymentProviderId, PaymentSettings, VIPPlan } from '../../types';
import { newVipPlanId, vipPlansOf } from '../../lib/payments';

/**
 * 「支付与订单」和「站点设置 → 支付设置」共用的支付后台常量。
 *
 * 概览、订单、退款与拒付拆成独立页面后，设置页与它们各自从服务端读取所需的数据；
 * 这里只保留不会随页面状态变化的默认值与展示文案，避免各页各写一份口径。
 */

export const PROVIDER_ORDER: PaymentProviderId[] = [
  'stripe',
  'paypal',
  'wechat',
  'alipay',
  'epay',
];

export const SECRET_FIELDS: Partial<Record<PaymentProviderId, string[]>> = {
  stripe: ['secret_key', 'webhook_secret'],
  paypal: ['client_secret', 'webhook_id'],
  wechat: ['private_key', 'api_v3_key', 'platform_public_key', 'app_secret'],
  alipay: ['private_key', 'public_key'],
  epay: ['key', 'merchant_public_key', 'merchant_private_key', 'platform_public_key'],
};

export const SECRET_LABELS: Record<string, string> = {
  secret_key: 'Secret Key',
  webhook_secret: 'Webhook Secret',
  client_secret: 'Client Secret',
  webhook_id: 'Webhook ID',
  private_key: '商户私钥',
  api_v3_key: 'APIv3 密钥',
  platform_public_key: '微信支付公钥',
  app_secret: '公众号 AppSecret',
  public_key: '支付宝公钥',
  key: '商户密钥',
  merchant_public_key: '商户公钥',
  merchant_private_key: '商户私钥',
};

export const PROVIDER_HINT: Record<PaymentProviderId, string> = {
  stripe: '银行卡支付（Stripe）：支持中国银联、Visa、Mastercard、JCB、American Express 的借记卡与信用卡。',
  paypal: 'PayPal Checkout，填写 Client ID 与 Client Secret。',
  wechat: '微信支付：选择 JSAPI支付、H5支付或 Native支付，并填写对应的商户参数与密钥。',
  alipay: '支付宝：选择 JSAPI支付、手机网站支付、电脑网站支付或当面付，并填写对应的应用参数与密钥。',
  epay: '彩虹易支付 v1（MD5）或 v2（RSA）聚合收银台，填写网关、商户号及对应算法配置。',
};

export const EMPTY_VIP_PLAN: VIPPlan = {
  id: 'vip-default',
  enabled: false,
  price_minor: 0,
  duration_days: 30,
  names: { 'zh-CN': '会员', en: 'Member' },
  icon: 'sparkle',
  color: '#8b5cf6',
};

export const EMPTY_SETTINGS: PaymentSettings = {
  enabled: true,
  currency: 'CNY',
  wallet_enabled: true,
  points_enabled: true,
  points_per_unit: 0,
  recharge_min_minor: 100,
  recharge_max_minor: 500000,
  default_preview_percent: 30,
  attachments_locked: true,
  notify_base_url: '',
  vip: EMPTY_VIP_PLAN,
  vip_plans: [EMPTY_VIP_PLAN],
  providers: {},
};

export function normalizePaymentSettings(raw: PaymentSettings): PaymentSettings {
  const plans = vipPlansOf(raw).map((plan, index) => ({
    ...plan,
    id: plan.id || (index === 0 ? 'vip-default' : newVipPlanId()),
    names: plan.names ?? {},
  }));
  const normalized = plans.length ? plans : [EMPTY_VIP_PLAN];
  const next: PaymentSettings = {
    ...EMPTY_SETTINGS,
    ...raw,
    providers: raw.providers ?? {},
    vip_plans: normalized,
    vip: normalized[0],
  };
  if (raw.payment_interfaces) {
    next.payment_interfaces = normalizePaymentInterfaces(raw.payment_interfaces);
  }
  return next;
}

/**
 * 银行卡支付原先把借记卡和信用卡拆成两个接口；现在二者合并为一个 Stripe 银行卡接口。
 * 返回的新数组会合并旧的两个选项并保留首个卡片及其可用图片，不再把 option 传给保存。
 */
export function normalizePaymentInterfaces(records: PaymentInterfaceRecord[]): PaymentInterfaceRecord[] {
  const merged: PaymentInterfaceRecord[] = [];
  let stripeIndex = -1;
  for (const record of records) {
    if (record.provider !== 'stripe') {
      merged.push(record);
      continue;
    }
    const { option: _option, algorithm: _algorithm, ...card } = record;
    if (stripeIndex < 0) {
      stripeIndex = merged.length;
      merged.push(card);
    } else if (!merged[stripeIndex].image_url && card.image_url) {
      merged[stripeIndex] = { ...merged[stripeIndex], image_url: card.image_url };
    }
  }
  return merged;
}
