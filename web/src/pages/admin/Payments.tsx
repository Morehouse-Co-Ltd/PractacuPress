import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type {
  AdminMemberWallet,
  PaymentDispute,
  PaymentOrder,
  PaymentProviderId,
  PaymentRefund,
  PaymentSettings,
  PaymentSummary,
  VIPPlan,
} from '../../types';
import { useBackend } from '../../lib/backend';
import { useAuth } from '../../lib/session';
import { useTitle } from '../../lib/hooks';
import { useToast } from '../../lib/toast';
import { errorText, useT } from '../../lib/i18n';
import { formatDateTime } from '../../lib/format';
import {
  formatMoney,
  formatPoints,
  newVipPlanId,
  orderStatusLabel,
  parseMoneyInput,
  providerLabel,
  safeVipColor,
  safeVipIcon,
  vipPlanName,
  vipPlansOf,
} from '../../lib/payments';
import {
  Badge,
  Button,
  Callout,
  EmptyState,
  Field,
  Input,
  Modal,
  PageLoading,
  Select,
  Toggle,
} from '../../components/ui';
import { Icon } from '../../components/Icon';
import { RoleGate } from '../../components/Guards';

type Tab = 'overview' | 'settings' | 'orders' | 'members' | 'after-sales';

const TABS: Tab[] = ['overview', 'settings', 'orders', 'members', 'after-sales'];
const PROVIDER_ORDER: PaymentProviderId[] = [
  'stripe',
  'epay_card',
  'paypal',
  'wechat',
  'alipay',
  'epay',
];

const SECRET_FIELDS: Partial<Record<PaymentProviderId, string[]>> = {
  stripe: ['secret_key', 'webhook_secret'],
  paypal: ['client_secret', 'webhook_id'],
  wechat: ['private_key', 'api_v3_key', 'platform_public_key', 'app_secret'],
  alipay: ['private_key', 'public_key'],
  epay: ['key'],
  epay_card: ['key'],
};

const SECRET_LABELS: Record<string, string> = {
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
};

const PROVIDER_HINT: Record<PaymentProviderId, string> = {
  stripe: 'Stripe Checkout 银行卡支付，填写 Secret Key 与 Webhook Secret。',
  epay_card: '易支付银行卡通道，填写网关地址、PID 和商户密钥。',
  paypal: 'PayPal Checkout，填写 Client ID 与 Client Secret。',
  wechat: '微信支付 Native / H5 / 公众号 JSAPI，填写商户号与证书。',
  alipay: '支付宝电脑网站支付，填写应用 App ID 与 RSA2 密钥。',
  epay: '彩虹易支付聚合收银台，填写网关地址、PID 和商户密钥。',
};

const EMPTY_VIP_PLAN: VIPPlan = {
  id: 'vip-default',
  enabled: false,
  price_minor: 0,
  duration_days: 30,
  names: { 'zh-CN': '会员', en: 'Member' },
  icon: 'sparkle',
  color: '#8b5cf6',
};

const EMPTY_SETTINGS: PaymentSettings = {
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

function normalizePaymentSettings(raw: PaymentSettings): PaymentSettings {
  const plans = vipPlansOf(raw).map((plan, index) => ({
    ...plan,
    id: plan.id || (index === 0 ? 'vip-default' : newVipPlanId()),
    names: plan.names ?? {},
  }));
  const normalized = plans.length ? plans : [EMPTY_VIP_PLAN];
  return {
    ...EMPTY_SETTINGS,
    ...raw,
    providers: raw.providers ?? {},
    vip_plans: normalized,
    vip: normalized[0],
  };
}

export function PaymentsPage() {
  return (
    <RoleGate capability="manage_site" need="站点管理员">
      <PaymentsInner />
    </RoleGate>
  );
}

function PaymentsInner() {
  const t = useT();
  useTitle(t('支付与会员'));
  const backend = useBackend();
  const { me } = useAuth();
  const toast = useToast();
  const siteId = me?.site_id ?? '';
  const [tab, setTab] = useState<Tab>('overview');
  const [settings, setSettings] = useState<PaymentSettings>(EMPTY_SETTINGS);
  const [revision, setRevision] = useState(0);
  const [configured, setConfigured] = useState<Record<string, boolean>>({});
  const [secretDrafts, setSecretDrafts] = useState<Record<string, string>>({});
  const [clearSecrets, setClearSecrets] = useState<string[]>([]);
  const [summary, setSummary] = useState<PaymentSummary | null>(null);
  const [orders, setOrders] = useState<PaymentOrder[]>([]);
  const [orderCursor, setOrderCursor] = useState('');
  const [orderStatus, setOrderStatus] = useState('');
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [manualTarget, setManualTarget] = useState<PaymentOrder | null>(null);
  const [manualNote, setManualNote] = useState('');
  const [members, setMembers] = useState<{ user_id: string; display_name: string; email?: string }[]>([]);
  const [wallets, setWallets] = useState<Record<string, AdminMemberWallet>>({});
  const [adjustTarget, setAdjustTarget] = useState<{ user_id: string; display_name: string } | null>(null);
  const [adjustBalance, setAdjustBalance] = useState('');
  const [adjustPoints, setAdjustPoints] = useState('');
  const [adjustNote, setAdjustNote] = useState('');
  const [refunds, setRefunds] = useState<PaymentRefund[]>([]);
  const [disputes, setDisputes] = useState<PaymentDispute[]>([]);
  const [refundTarget, setRefundTarget] = useState<PaymentOrder | null>(null);
  const [refundAmount, setRefundAmount] = useState('');
  const [refundReason, setRefundReason] = useState('');
  const [refundNote, setRefundNote] = useState('');
  const [disputeTarget, setDisputeTarget] = useState<PaymentOrder | null>(null);
  const [disputeReason, setDisputeReason] = useState('');
  const [disputeNote, setDisputeNote] = useState('');
  const [resolveTarget, setResolveTarget] = useState<PaymentDispute | null>(null);
  const [resolveStatus, setResolveStatus] = useState('under_review');
  const [resolveNote, setResolveNote] = useState('');
  const [saveState, setSaveState] = useState<'idle' | 'dirty' | 'saving' | 'saved' | 'error'>('idle');
  const [saveMessage, setSaveMessage] = useState('');
  const settingsRef = useRef(settings);
  const revisionRef = useRef(revision);
  const secretDraftsRef = useRef(secretDrafts);
  const clearSecretsRef = useRef(clearSecrets);
  const saveTimerRef = useRef<number | null>(null);
  const savingRef = useRef(false);
  const pendingSaveRef = useRef(false);
  const changeVersionRef = useRef(0);

  const load = useCallback(async () => {
    if (!siteId || typeof backend.adminPaymentSettings !== 'function') {
      setError(t('当前后端未启用支付模块。'));
      setLoading(false);
      return;
    }
    setLoading(true);
    setError('');
    try {
      const [saved, overview] = await Promise.all([
        backend.adminPaymentSettings(siteId),
        backend.adminPaymentSummary?.(siteId) ?? Promise.resolve(null),
      ]);
      const loaded = normalizePaymentSettings(saved.settings);
      setSettings(loaded);
      settingsRef.current = loaded;
      revisionRef.current = saved.revision;
      setRevision(saved.revision);
      setConfigured(saved.secrets_configured ?? {});
      setSummary(overview);
      setSaveState('idle');
      setSaveMessage('');
    } catch (err) {
      setError(errorText(err));
    } finally {
      setLoading(false);
    }
  }, [backend, siteId, t]);

  useEffect(() => {
    void load();
  }, [load]);

  const loadOrders = useCallback(
    async (cursor = '') => {
      if (!siteId || typeof backend.adminPaymentOrders !== 'function') return;
      try {
        const page = await backend.adminPaymentOrders(siteId, {
          status: orderStatus || undefined,
          limit: 30,
          cursor: cursor || undefined,
        });
        setOrders((previous) => (cursor ? [...previous, ...page.items] : page.items));
        setOrderCursor(page.next_cursor ?? '');
      } catch (err) {
        toast.push('error', t('无法读取订单'), errorText(err));
      }
    },
    [backend, orderStatus, siteId, t, toast],
  );

  useEffect(() => {
    if (tab === 'orders') void loadOrders();
  }, [tab, loadOrders]);

  const loadMembers = useCallback(async () => {
    if (!siteId) return;
    try {
      const list = await backend.members(siteId);
      setMembers(list.map((item) => ({ user_id: item.user_id, display_name: item.display_name, email: item.email })));
      if (typeof backend.adminMemberWallets === 'function') {
        const ids = list.slice(0, 200).map((item) => item.user_id);
        const page = await backend.adminMemberWallets(siteId, ids);
        setWallets(page.items ?? {});
      }
    } catch (err) {
      toast.push('error', t('无法读取会员资产'), errorText(err));
    }
  }, [backend, siteId, t, toast]);

  useEffect(() => {
    if (tab === 'members') void loadMembers();
  }, [tab, loadMembers]);

  const loadAfterSales = useCallback(async () => {
    if (!siteId) return;
    try {
      const [refundPage, disputePage] = await Promise.all([
        backend.adminPaymentRefunds?.(siteId) ?? Promise.resolve({ items: [] }),
        backend.adminPaymentDisputes?.(siteId) ?? Promise.resolve({ items: [] }),
      ]);
      setRefunds(refundPage.items ?? []);
      setDisputes(disputePage.items ?? []);
    } catch (err) {
      toast.push('error', t('无法读取退款与拒付记录'), errorText(err));
    }
  }, [backend, siteId, t, toast]);

  useEffect(() => {
    if (tab === 'after-sales') void loadAfterSales();
  }, [tab, loadAfterSales]);

  const persistSettings = useCallback(async () => {
    if (!siteId || typeof backend.savePaymentSettings !== 'function') return;
    saveTimerRef.current = null;
    if (savingRef.current) {
      pendingSaveRef.current = true;
      return;
    }
    savingRef.current = true;
    const sentVersion = changeVersionRef.current;
    const sentSettings = settingsRef.current;
    const sentDrafts = secretDraftsRef.current;
    const sentClear = clearSecretsRef.current;
    setSaveState('saving');
    setSaveMessage('');
    try {
      const secrets: Record<string, string> = {};
      for (const [key, value] of Object.entries(sentDrafts)) {
        if (value.trim()) secrets[key] = value.trim();
      }
      const saved = await backend.savePaymentSettings(siteId, {
        settings: sentSettings,
        secrets,
        clear_secrets: sentClear,
        revision: revisionRef.current,
      });
      revisionRef.current = saved.revision;
      setRevision(saved.revision);
      setConfigured(saved.secrets_configured ?? {});
      if (changeVersionRef.current === sentVersion) {
        const loaded = normalizePaymentSettings(saved.settings);
        settingsRef.current = loaded;
        setSettings(loaded);
        secretDraftsRef.current = {};
        setSecretDrafts({});
        clearSecretsRef.current = [];
        setClearSecrets([]);
      }
      setSaveState('saved');
    } catch (err) {
      setSaveState('error');
      setSaveMessage(errorText(err));
    } finally {
      savingRef.current = false;
      if (pendingSaveRef.current || changeVersionRef.current !== sentVersion) {
        pendingSaveRef.current = false;
        saveTimerRef.current = window.setTimeout(() => void persistSettings(), 60);
      }
    }
  }, [backend, siteId]);

  const scheduleAutoSave = useCallback(
    (delay = 650) => {
      changeVersionRef.current += 1;
      setSaveState('dirty');
      setSaveMessage('');
      if (saveTimerRef.current !== null) {
        window.clearTimeout(saveTimerRef.current);
      }
      saveTimerRef.current = window.setTimeout(() => void persistSettings(), delay);
    },
    [persistSettings],
  );

  const updateSettings = (patch: Partial<PaymentSettings>) => {
    const next = { ...settingsRef.current, ...patch };
    settingsRef.current = next;
    setSettings(next);
    scheduleAutoSave();
  };

  const updateProvider = (id: PaymentProviderId, patch: Record<string, unknown>) => {
    const current = settingsRef.current;
    const next = {
      ...current,
      providers: {
        ...current.providers,
        [id]: { ...(current.providers[id] ?? { enabled: false }), ...patch },
      },
    };
    settingsRef.current = next;
    setSettings(next);
    scheduleAutoSave();
  };

  const updateVIPPlans = (plans: VIPPlan[]) => {
    const first = plans[0] ?? EMPTY_VIP_PLAN;
    updateSettings({ vip_plans: plans, vip: first });
  };

  const changeSecretDraft = (key: string, value: string) => {
    const next = { ...secretDraftsRef.current, [key]: value };
    secretDraftsRef.current = next;
    setSecretDrafts(next);
    changeVersionRef.current += 1;
    setSaveState('dirty');
    setSaveMessage('');
  };

  const flushSecretSave = () => {
    if (Object.values(secretDraftsRef.current).some((value) => value.trim())) {
      scheduleAutoSave(0);
    }
  };

  const toggleClearSecret = (key: string, checked: boolean) => {
    const next = checked
      ? Array.from(new Set([...clearSecretsRef.current, key]))
      : clearSecretsRef.current.filter((item) => item !== key);
    clearSecretsRef.current = next;
    setClearSecrets(next);
    scheduleAutoSave(checked ? 0 : 300);
  };

  const addVIPPlan = () => {
    const plans = settingsRef.current.vip_plans ?? [];
    if (plans.length >= 12) {
      toast.push('error', t('最多设置 12 个会员方案'));
      return;
    }
    const palette = ['#8b5cf6', '#0ea5e9', '#f59e0b', '#10b981', '#ec4899'];
    const index = plans.length + 1;
    updateVIPPlans([
      ...plans,
      {
        ...EMPTY_VIP_PLAN,
        id: newVipPlanId(),
        names: { 'zh-CN': t('新会员方案 {n}', { n: index }), en: `Plan ${index}` },
        color: palette[(index - 1) % palette.length],
      },
    ]);
  };

  const removeVIPPlan = (index: number) => {
    const plans = settingsRef.current.vip_plans ?? [];
    if (plans.length <= 1) {
      toast.push('error', t('至少保留一个会员方案'));
      return;
    }
    updateVIPPlans(plans.filter((_, planIndex) => planIndex !== index));
  };

  const updateVIPPlan = (index: number, patch: Partial<VIPPlan>) => {
    const plans = settingsRef.current.vip_plans ?? [];
    updateVIPPlans(plans.map((plan, planIndex) => (planIndex === index ? { ...plan, ...patch } : plan)));
  };

  const manualPaid = async () => {
    if (!siteId || !manualTarget || typeof backend.markPaymentOrderPaid !== 'function') return;
    if (!manualNote.trim()) {
      toast.push('error', t('请填写人工确认备注'));
      return;
    }
    setBusy(true);
    try {
      await backend.markPaymentOrderPaid(siteId, manualTarget.id, manualNote.trim());
      toast.push('ok', t('订单已人工确认'));
      setManualTarget(null);
      setManualNote('');
      void loadOrders();
      void load();
    } catch (err) {
      toast.push('error', t('操作失败'), errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const retryOrder = async (order: PaymentOrder) => {
    if (!siteId || typeof backend.retryPaymentOrder !== 'function') return;
    setBusy(true);
    try {
      await backend.retryPaymentOrder(siteId, order.id);
      toast.push('ok', t('已重新查询渠道'));
      void loadOrders();
    } catch (err) {
      toast.push('error', t('查询失败'), errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const adjust = async () => {
    if (!siteId || !adjustTarget || typeof backend.adjustMemberWallet !== 'function') return;
    const rawBalance = adjustBalance.trim();
    const negativeBalance = rawBalance.startsWith('-');
    const parsedBalance = rawBalance
      ? parseMoneyInput(negativeBalance ? rawBalance.slice(1) : rawBalance, settings.currency)
      : 0;
    if (parsedBalance === null) {
      toast.push('error', t('余额格式不正确'));
      return;
    }
    const balance = negativeBalance ? -parsedBalance : parsedBalance;
    const points = adjustPoints.trim() ? Number(adjustPoints) : 0;
    if (!Number.isFinite(points) || !Number.isInteger(points)) {
      toast.push('error', t('积分必须是整数'));
      return;
    }
    if (!adjustNote.trim()) {
      toast.push('error', t('请填写调整备注'));
      return;
    }
    setBusy(true);
    try {
      await backend.adjustMemberWallet(siteId, adjustTarget.user_id, {
        balance_delta_minor: balance,
        points_delta: points,
        note: adjustNote.trim(),
      });
      toast.push('ok', t('资产调整已保存'));
      setAdjustTarget(null);
      setAdjustBalance('');
      setAdjustPoints('');
      setAdjustNote('');
      void loadMembers();
    } catch (err) {
      toast.push('error', t('调整失败'), errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const submitRefund = async () => {
    if (!siteId || !refundTarget || typeof backend.adminRefundPaymentOrder !== 'function') return;
    if (!refundReason.trim()) {
      toast.push('error', t('请填写退款原因'));
      return;
    }
    const remaining = refundTarget.amount_minor - (refundTarget.refunded_minor ?? 0);
    let amount = remaining;
    if (refundAmount.trim()) {
      const parsed = parseMoneyInput(refundAmount, refundTarget.currency);
      if (parsed === null || parsed <= 0 || parsed > remaining) {
        toast.push('error', t('退款金额必须不超过可退余额'));
        return;
      }
      amount = parsed;
    }
    if (refundTarget.purpose !== 'recharge' && amount !== remaining) {
      toast.push('error', t('文章和会员订单只能全额退款'));
      return;
    }
    setBusy(true);
    try {
      await backend.adminRefundPaymentOrder(siteId, refundTarget.id, {
        amount_minor: amount,
        reason: refundReason.trim(),
        note: refundNote.trim(),
      });
      toast.push('ok', t('退款已完成'));
      setRefundTarget(null);
      setRefundAmount('');
      setRefundReason('');
      setRefundNote('');
      void loadOrders();
      void loadAfterSales();
      void load();
    } catch (err) {
      toast.push('error', t('退款失败'), errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const submitDispute = async () => {
    if (!siteId || !disputeTarget || typeof backend.adminOpenPaymentDispute !== 'function') return;
    if (!disputeReason.trim()) {
      toast.push('error', t('请填写拒付原因'));
      return;
    }
    setBusy(true);
    try {
      await backend.adminOpenPaymentDispute(siteId, disputeTarget.id, {
        amount_minor: disputeTarget.amount_minor,
        reason: disputeReason.trim(),
        note: disputeNote.trim(),
      });
      toast.push('ok', t('拒付已登记，相关权益已自动回滚'));
      setDisputeTarget(null);
      setDisputeReason('');
      setDisputeNote('');
      void loadOrders();
      void loadAfterSales();
      void load();
    } catch (err) {
      toast.push('error', t('拒付登记失败'), errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const submitResolveDispute = async () => {
    if (!siteId || !resolveTarget || typeof backend.adminResolvePaymentDispute !== 'function') return;
    setBusy(true);
    try {
      await backend.adminResolvePaymentDispute(siteId, resolveTarget.id, {
        status: resolveStatus,
        note: resolveNote.trim(),
      });
      toast.push('ok', t('拒付状态已更新'));
      setResolveTarget(null);
      setResolveNote('');
      void loadAfterSales();
      void load();
    } catch (err) {
      toast.push('error', t('更新失败'), errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const labels: Record<Tab, string> = {
    overview: t('概览'),
    settings: t('设置'),
    orders: t('订单'),
    members: t('会员资产'),
    'after-sales': t('退款与拒付'),
  };

  const providers = useMemo(
    () =>
      PROVIDER_ORDER.map((id) => ({
        id,
        settings: settings.providers[id] ?? { enabled: false },
      })),
    [settings.providers],
  );

  if (loading) return <PageLoading label={t('正在载入支付设置')} />;
  if (error) {
    return (
      <div className="shell shell-narrow">
        <EmptyState icon="credit-card" title={t('支付模块不可用')} body={error} />
      </div>
    );
  }

  return (
    <div className="admin-page payments-page">
      <header className="admin-page-head">
        <div>
          <p className="eyebrow">Payments</p>
          <h1>{t('支付与会员')}</h1>
          <p className="muted">
            {t('银行卡、PayPal、微信支付、支付宝与易支付；余额、积分、会员和付费文章都在这里配置。')}
          </p>
        </div>
        <div className="row gap-8" style={{ flexWrap: 'wrap' }}>
          <Badge tone={settings.enabled ? 'ok' : 'warn'}>
            {settings.enabled ? t('已启用') : t('已停用')}
          </Badge>
          <Badge tone="accent">{settings.currency}</Badge>
          <span className={`pay-autosave is-${saveState}`} role="status" aria-live="polite">
            <Icon name={saveState === 'error' ? 'alert' : saveState === 'saving' ? 'refresh' : 'check-circle'} size={14} />
            {saveState === 'saving'
              ? t('正在自动保存…')
              : saveState === 'saved'
                ? t('已自动保存')
                : saveState === 'dirty'
                  ? t('有改动，即将自动保存')
                  : saveState === 'error'
                    ? t('自动保存失败')
                    : t('自动保存已开启')}
          </span>
          {saveState === 'error' ? (
            <Button variant="quiet" size="sm" onClick={() => void persistSettings()}>
              {t('重试')}
            </Button>
          ) : null}
          <Button variant="secondary" onClick={() => void load()}>
            <Icon name="refresh" size={15} /> {t('刷新')}
          </Button>
        </div>
      </header>

      <div className="admin-tabs pay-tabs" role="tablist">
        {TABS.map((item) => (
          <button
            key={item}
            type="button"
            role="tab"
            aria-selected={tab === item}
            className={`admin-tab pay-tab${tab === item ? ' is-active' : ''}`}
            onClick={() => setTab(item)}
          >
            {labels[item]}
          </button>
        ))}
      </div>

      {tab === 'overview' ? (
        <OverviewTab summary={summary} settings={settings} configured={configured} />
      ) : null}

      {tab === 'settings' ? (
        <div className="form-stack pay-settings-stack">
          {saveState === 'error' && saveMessage ? (
            <Callout tone="danger" icon="alert">
              {t('自动保存失败：{message}', { message: saveMessage })}
            </Callout>
          ) : null}
            <section className="panel">
              <div className="panel-head">
                <h3>{t('总开关与币种')}</h3>
                <p className="muted">{t('币种是站点级的；存在余额或历史订单时不能修改。')}</p>
              </div>
              <div className="panel-body form-stack">
                <Toggle
                  checked={settings.enabled}
                  onChange={(checked) => updateSettings({ enabled: checked })}
                  label={t('启用支付功能')}
                  description={t('关闭后付费文章仍然锁定，但不会展示支付按钮。')}
                />
                <div className="form-grid">
                  <Field label={t('收款币种')}>
                    <Select
                      value={settings.currency}
                      onChange={(event) =>
                        updateSettings({ currency: event.target.value as PaymentSettings['currency'] })
                      }
                    >
                      {['CNY', 'USD', 'EUR', 'GBP', 'HKD', 'SGD', 'JPY', 'AUD', 'CAD'].map((code) => (
                        <option key={code} value={code}>
                          {code}
                        </option>
                      ))}
                    </Select>
                  </Field>
                  <Field label={t('回调基础地址')} hint={t('例如 https://example.com；留空时按请求地址推导。')}>
                    <Input
                      value={settings.notify_base_url}
                      onChange={(event) => updateSettings({ notify_base_url: event.target.value })}
                      placeholder="https://example.com"
                    />
                  </Field>
                </div>
              </div>
            </section>

            <section className="panel">
              <div className="panel-head">
                <h3>{t('余额、积分与预览')}</h3>
              </div>
              <div className="panel-body form-stack">
                <Toggle
                  checked={settings.wallet_enabled}
                  onChange={(checked) => updateSettings({ wallet_enabled: checked })}
                  label={t('存储余额')}
                  description={t('关闭后禁止充值，文章与会员改为单次渠道支付。')}
                />
                <Toggle
                  checked={settings.points_enabled}
                  onChange={(checked) => updateSettings({ points_enabled: checked })}
                  label={t('开启积分制')}
                  description={t('支付成功时按每 1 货币单位发放积分；余额消费不返积分。')}
                />
                <Toggle
                  checked={settings.attachments_locked}
                  onChange={(checked) => updateSettings({ attachments_locked: checked })}
                  label={t('付费文章的附件需要解锁')}
                  description={t('关闭后附件不随文章收费。')}
                />
                <div className="form-grid">
                  <Field label={t('每单位积分')}>
                    <Input
                      type="number"
                      min={0}
                      value={String(settings.points_per_unit)}
                      onChange={(event) => updateSettings({ points_per_unit: Number(event.target.value) || 0 })}
                    />
                  </Field>
                  <Field label={t('默认免费预览比例')} hint={t('0–95，仅作为编辑器默认值。')}>
                    <Input
                      type="number"
                      min={0}
                      max={95}
                      value={String(settings.default_preview_percent)}
                      onChange={(event) =>
                        updateSettings({ default_preview_percent: Number(event.target.value) || 0 })
                      }
                    />
                  </Field>
                  <Field label={t('单次充值最小金额')}>
                    <Input
                      value={String(settings.recharge_min_minor / 10 ** (settings.currency === 'JPY' ? 0 : 2))}
                      onChange={(event) => {
                        const parsed = parseMoneyInput(event.target.value, settings.currency);
                        if (parsed !== null) updateSettings({ recharge_min_minor: parsed });
                      }}
                    />
                  </Field>
                  <Field label={t('单次充值最大金额')}>
                    <Input
                      value={String(settings.recharge_max_minor / 10 ** (settings.currency === 'JPY' ? 0 : 2))}
                      onChange={(event) => {
                        const parsed = parseMoneyInput(event.target.value, settings.currency);
                        if (parsed !== null) updateSettings({ recharge_max_minor: parsed });
                      }}
                    />
                  </Field>
                </div>
              </div>
            </section>

            <section className="panel">
              <div className="panel-head">
                <div>
                  <h3>{t('会员方案')}</h3>
                  <p className="muted">
                    {t('可以设置多个会员方案；有效期内免费阅读付费文章并下载附件，用户可自行选择方案。')}
                  </p>
                </div>
                <Button variant="secondary" size="sm" onClick={addVIPPlan}>
                  <Icon name="plus" size={15} /> {t('新增方案')}
                </Button>
              </div>
              <div className="panel-body form-stack">
                {(settings.vip_plans ?? []).map((plan, index) => (
                  <div className={`vip-plan-editor${plan.enabled ? '' : ' is-disabled'}`} key={plan.id ?? index}>
                    <div className="vip-plan-editor-head">
                      <div className="vip-plan-editor-title">
                        <span className="vip-plan-editor-icon" style={{ color: safeVipColor(plan.color) }}>
                          <Icon name={safeVipIcon(plan.icon) as never} size={18} />
                        </span>
                        <div>
                          <strong>{vipPlanName(plan) || t('未命名方案')}</strong>
                          <span className="tiny faint">#{plan.id}</span>
                        </div>
                      </div>
                      <div className="row gap-8" style={{ flexWrap: 'wrap' }}>
                        <Toggle
                          checked={plan.enabled}
                          onChange={(checked) => updateVIPPlan(index, { enabled: checked })}
                          label={plan.enabled ? t('已启用') : t('未启用')}
                        />
                        <Button
                          variant="quiet"
                          size="sm"
                          disabled={(settings.vip_plans ?? []).length <= 1}
                          onClick={() => removeVIPPlan(index)}
                        >
                          <Icon name="trash" size={14} /> {t('删除')}
                        </Button>
                      </div>
                    </div>
                    <div className="form-grid">
                      <Field label={t('价格')}>
                        <Input
                          value={String(plan.price_minor / 10 ** (settings.currency === 'JPY' ? 0 : 2))}
                          onChange={(event) => {
                            const parsed = parseMoneyInput(event.target.value, settings.currency);
                            if (parsed !== null) updateVIPPlan(index, { price_minor: parsed });
                          }}
                        />
                      </Field>
                      <Field label={t('时长（天）')}>
                        <Input
                          type="number"
                          min={1}
                          max={3650}
                          value={String(plan.duration_days)}
                          onChange={(event) =>
                            updateVIPPlan(index, { duration_days: Number(event.target.value) || 1 })
                          }
                        />
                      </Field>
                      <Field label={t('中文名称')}>
                        <Input
                          value={plan.names['zh-CN'] ?? ''}
                          maxLength={40}
                          onChange={(event) =>
                            updateVIPPlan(index, { names: { ...plan.names, 'zh-CN': event.target.value } })
                          }
                        />
                      </Field>
                      <Field label={t('英文名称')}>
                        <Input
                          value={plan.names.en ?? ''}
                          maxLength={40}
                          onChange={(event) =>
                            updateVIPPlan(index, { names: { ...plan.names, en: event.target.value } })
                          }
                        />
                      </Field>
                      <Field label={t('图标')} hint={t('图标名，例如 sparkle、credit-card。')}>
                        <Input
                          value={plan.icon}
                          maxLength={32}
                          onChange={(event) => updateVIPPlan(index, { icon: event.target.value })}
                        />
                      </Field>
                      <Field label={t('字体颜色')}>
                        <input
                          type="color"
                          className="input"
                          value={safeVipColor(plan.color)}
                          onChange={(event) => updateVIPPlan(index, { color: event.target.value })}
                        />
                      </Field>
                    </div>
                    <div className="pay-vip-preview">
                      <span style={{ color: safeVipColor(plan.color) }}>
                        <Icon name={safeVipIcon(plan.icon) as never} size={16} /> {vipPlanName(plan)}
                      </span>
                      <span className="faint">
                        {formatMoney(plan.price_minor, settings.currency)} ·{' '}
                        {t('{days} 天', { days: plan.duration_days })}
                      </span>
                    </div>
                  </div>
                ))}
              </div>
            </section>

            <section className="panel">
              <div className="panel-head">
                <h3>{t('支付渠道')}</h3>
                <p className="muted">
                  {t('每个平台独立配置；密钥留空表示保持不变，输入后离开输入框会自动保存。')}
                </p>
              </div>
              <div className="panel-body form-stack">
                {providers.map(({ id, settings: provider }) => (
                  <div className={`pay-provider${provider.enabled ? ' is-enabled' : ' is-disabled'}`} key={id}>
                    <div className="pay-provider-head">
                      <div className="pay-provider-title">
                        <span className="pay-provider-icon">
                          <Icon
                            name={id === 'wechat' ? 'message' : id === 'paypal' ? 'wallet' : 'credit-card'}
                            size={17}
                          />
                        </span>
                        <div>
                          <strong>{providerLabel(id)}</strong>
                          <p className="muted tiny">{t(PROVIDER_HINT[id])}</p>
                        </div>
                      </div>
                      <Toggle
                        checked={provider.enabled}
                        onChange={(checked) => updateProvider(id, { enabled: checked })}
                        label={provider.enabled ? t('已启用') : t('未启用')}
                      />
                    </div>
                    <div className="form-grid">
                      {(id === 'epay' || id === 'epay_card') ? (
                        <>
                          <Field label={t('网关地址')}>
                            <Input
                              value={provider.gateway_url ?? ''}
                              onChange={(event) => updateProvider(id, { gateway_url: event.target.value })}
                              placeholder="https://pay.example.com"
                            />
                          </Field>
                          <Field label={t('商户号 PID')}>
                            <Input
                              value={provider.pid ?? ''}
                              onChange={(event) => updateProvider(id, { pid: event.target.value })}
                            />
                          </Field>
                          {id === 'epay_card' ? (
                            <Field label={t('银行卡通道 type')}>
                              <Input
                                value={provider.card_type ?? 'bank'}
                                onChange={(event) => updateProvider(id, { card_type: event.target.value })}
                              />
                            </Field>
                          ) : null}
                        </>
                      ) : null}
                      {id === 'stripe' ? (
                        <Field label={t('测试模式')} hint={t('使用 sk_test_ 密钥时自动进入测试模式。')}>
                          <Toggle
                            checked={Boolean(provider.sandbox)}
                            onChange={(checked) => updateProvider(id, { sandbox: checked })}
                            label={t('测试模式')}
                          />
                        </Field>
                      ) : null}
                      {id === 'paypal' ? (
                        <>
                          <Field label={t('Client ID')}>
                            <Input
                              value={provider.client_id ?? ''}
                              onChange={(event) => updateProvider(id, { client_id: event.target.value })}
                            />
                          </Field>
                          <Field label={t('沙箱')}>
                            <Toggle
                              checked={Boolean(provider.sandbox)}
                              onChange={(checked) => updateProvider(id, { sandbox: checked })}
                              label={t('沙箱环境')}
                            />
                          </Field>
                        </>
                      ) : null}
                      {id === 'alipay' ? (
                        <>
                          <Field label={t('应用 App ID')}>
                            <Input
                              value={provider.app_id ?? ''}
                              onChange={(event) => updateProvider(id, { app_id: event.target.value })}
                            />
                          </Field>
                          <Field label={t('沙箱')}>
                            <Toggle
                              checked={Boolean(provider.sandbox)}
                              onChange={(checked) => updateProvider(id, { sandbox: checked })}
                              label={t('沙箱环境')}
                            />
                          </Field>
                        </>
                      ) : null}
                      {id === 'wechat' ? (
                        <>
                          <Field label={t('AppID')}>
                            <Input
                              value={provider.app_id ?? ''}
                              onChange={(event) => updateProvider(id, { app_id: event.target.value })}
                            />
                          </Field>
                          <Field label={t('商户号 mchid')}>
                            <Input
                              value={provider.mchid ?? ''}
                              onChange={(event) => updateProvider(id, { mchid: event.target.value })}
                            />
                          </Field>
                          <Field label={t('商户证书序列号')}>
                            <Input
                              value={provider.serial_no ?? ''}
                              onChange={(event) => updateProvider(id, { serial_no: event.target.value })}
                            />
                          </Field>
                          <Field label={t('H5 支付')} hint={t('手机浏览器跳转微信 H5 收银台。')}>
                            <Toggle
                              checked={!provider.wechat_h5_disabled}
                              onChange={(checked) => updateProvider(id, { wechat_h5_disabled: !checked })}
                              label={t('启用 H5 支付')}
                            />
                          </Field>
                          <Field label={t('公众号 JSAPI')} hint={t('需公众号 AppSecret、网页授权域名与商户 JSAPI 权限。')}>
                            <Toggle
                              checked={!provider.wechat_jsapi_disabled}
                              onChange={(checked) => updateProvider(id, { wechat_jsapi_disabled: !checked })}
                              label={t('启用 JSAPI 支付')}
                            />
                          </Field>
                        </>
                      ) : null}
                      {(SECRET_FIELDS[id] ?? []).map((field) => {
                        const key = `${id}.${field}`;
                        const isConfigured = configured[key];
                        return (
                          <Field
                            key={field}
                            label={t(SECRET_LABELS[field] ?? field)}
                            hint={isConfigured ? t('已配置；留空保持不变。') : t('尚未配置。')}
                          >
                            <div className="pay-secret-row">
                              <Input
                                type="password"
                                value={secretDrafts[key] ?? ''}
                                onChange={(event) => changeSecretDraft(key, event.target.value)}
                                onBlur={flushSecretSave}
                                placeholder={isConfigured ? '••••••••' : ''}
                                autoComplete="new-password"
                              />
                              {isConfigured ? (
                                <label className="pay-clear">
                                  <input
                                    type="checkbox"
                                    checked={clearSecrets.includes(key)}
                                    onChange={(event) => toggleClearSecret(key, event.target.checked)}
                                  />
                                  {t('清除')}
                                </label>
                              ) : null}
                            </div>
                          </Field>
                        );
                      })}
                    </div>
                  </div>
                ))}
              </div>
            </section>
          <Callout tone="info" icon="info">
            {t('回调地址示例：{base}/api/v1/payments/callbacks/{provider}/{site}', {
              base: settings.notify_base_url || t('站点域名'),
              provider: 'provider',
              site: siteId.slice(0, 8) || 'site',
            })}
          </Callout>
        </div>
      ) : null}

      {tab === 'orders' ? (
        <section className="panel">
          <div className="panel-head">
            <h3>{t('订单')}</h3>
            <p className="muted">{t('Epay 没有可靠查单接口，未到账的订单可以人工确认。')}</p>
          </div>
          <div className="panel-body">
            <div className="row gap-8 mb-16" style={{ flexWrap: 'wrap' }}>
              <Select value={orderStatus} onChange={(event) => setOrderStatus(event.target.value)}>
                <option value="">{t('全部状态')}</option>
                {['pending', 'paid', 'partially_refunded', 'refunded', 'disputed', 'failed', 'expired', 'review', 'cancelled'].map((status) => (
                  <option key={status} value={status}>
                    {orderStatusLabel(status as PaymentOrder['status'])}
                  </option>
                ))}
              </Select>
              <Button variant="secondary" onClick={() => void loadOrders()}>
                {t('筛选')}
              </Button>
            </div>
            {orders.length ? (
              <div className="table-wrap">
                <table className="table">
                  <thead>
                    <tr>
                      <th>{t('订单号')}</th>
                      <th>{t('用途')}</th>
                      <th>{t('渠道')}</th>
                      <th>{t('金额')}</th>
                      <th>{t('状态')}</th>
                      <th>{t('时间')}</th>
                      <th />
                    </tr>
                  </thead>
                  <tbody>
                    {orders.map((order) => (
                      <tr key={order.id}>
                        <td className="mono tiny">{order.out_trade_no}</td>
                        <td>{order.purpose}</td>
                        <td>{order.provider === 'balance' ? t('余额') : providerLabel(order.provider as PaymentProviderId)}</td>
                        <td>
                          {formatMoney(order.amount_minor, order.currency)}
                          {(order.refunded_minor ?? 0) > 0 ? (
                            <div className="tiny faint">
                              {t('已退 {amount}', {
                                amount: formatMoney(order.refunded_minor ?? 0, order.currency),
                              })}
                            </div>
                          ) : null}
                        </td>
                        <td>
                          <Badge tone={order.status === 'paid' ? 'ok' : order.status === 'review' ? 'warn' : 'neutral'}>
                            {orderStatusLabel(order.status)}
                          </Badge>
                        </td>
                        <td className="tiny faint">{formatDateTime(order.created_at)}</td>
                        <td>
                          {order.status === 'pending' || order.status === 'review' || order.status === 'expired' ? (
                            <div className="row gap-8">
                              <Button
                                variant="quiet"
                                size="sm"
                                onClick={() => {
                                  setManualTarget(order);
                                  setManualNote('');
                                }}
                              >
                                {t('人工确认')}
                              </Button>
                              <Button variant="quiet" size="sm" onClick={() => void retryOrder(order)}>
                                {t('重查')}
                              </Button>
                            </div>
                          ) : null}
                          {order.status === 'paid' || order.status === 'partially_refunded' ? (
                            <div className="row gap-8">
                              <Button
                                variant="quiet"
                                size="sm"
                                onClick={() => {
                                  setRefundTarget(order);
                                  setRefundAmount('');
                                  setRefundReason('');
                                  setRefundNote('');
                                }}
                              >
                                {t('退款')}
                              </Button>
                              {order.status === 'paid' && (order.refunded_minor ?? 0) === 0 ? (
                                <Button
                                  variant="quiet"
                                  size="sm"
                                  onClick={() => {
                                    setDisputeTarget(order);
                                    setDisputeReason('');
                                    setDisputeNote('');
                                  }}
                                >
                                  {t('登记拒付')}
                                </Button>
                              ) : null}
                            </div>
                          ) : null}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <EmptyState icon="credit-card" title={t('还没有订单')} body={t('用户充值或购买后会出现在这里。')} />
            )}
            {orderCursor ? (
              <Button variant="secondary" onClick={() => void loadOrders(orderCursor)}>
                {t('加载更多')}
              </Button>
            ) : null}
          </div>
        </section>
      ) : null}

      {tab === 'members' ? (
        <section className="panel">
          <div className="panel-head">
            <h3>{t('会员资产')}</h3>
            <p className="muted">{t('余额与积分调整会写入流水和审计日志。')}</p>
          </div>
          <div className="panel-body">
            {members.length ? (
              <div className="table-wrap">
                <table className="table">
                  <thead>
                    <tr>
                      <th>{t('成员')}</th>
                      <th>{t('余额')}</th>
                      <th>{t('积分')}</th>
                      <th>{t('会员')}</th>
                      <th />
                    </tr>
                  </thead>
                  <tbody>
                    {members.map((member) => {
                      const wallet = wallets[member.user_id];
                      return (
                        <tr key={member.user_id}>
                          <td>
                            <strong>{member.display_name}</strong>
                            {member.email ? <div className="tiny faint">{member.email}</div> : null}
                          </td>
                          <td>{formatMoney(wallet?.balance_minor ?? 0, settings.currency)}</td>
                          <td>{formatPoints(wallet?.points ?? 0)}</td>
                          <td>
                            {wallet?.vip_active ? (
                              <Badge tone="accent">
                                {t('会员')}
                                {wallet.vip_expires_at ? ` · ${formatDateTime(wallet.vip_expires_at)}` : ''}
                              </Badge>
                            ) : (
                              <span className="faint">—</span>
                            )}
                          </td>
                          <td>
                            <Button
                              variant="quiet"
                              size="sm"
                              onClick={() => {
                                setAdjustTarget(member);
                                setAdjustBalance('');
                                setAdjustPoints('');
                                setAdjustNote('');
                              }}
                            >
                              {t('调整')}
                            </Button>
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
            ) : (
              <EmptyState icon="users" title={t('还没有成员')} body={t('成员加入后会出现在这里。')} />
            )}
          </div>
        </section>
      ) : null}

      {tab === 'after-sales' ? (
        <div className="form-stack">
          <section className="panel">
            <div className="panel-head">
              <h3>{t('退款记录')}</h3>
              <p className="muted">{t('渠道退款成功后会自动回滚余额、积分和对应权益。')}</p>
            </div>
            <div className="panel-body">
              {refunds.length ? (
                <div className="table-wrap">
                  <table className="table">
                    <thead>
                      <tr>
                        <th>{t('订单')}</th>
                        <th>{t('退款金额')}</th>
                        <th>{t('渠道')}</th>
                        <th>{t('状态')}</th>
                        <th>{t('原因')}</th>
                        <th>{t('时间')}</th>
                      </tr>
                    </thead>
                    <tbody>
                      {refunds.map((refund) => (
                        <tr key={refund.id}>
                          <td className="mono tiny">{refund.order_id}</td>
                          <td>{formatMoney(refund.amount_minor, refund.currency)}</td>
                          <td>{refund.provider === 'balance' ? t('余额') : providerLabel(refund.provider)}</td>
                          <td>
                            <Badge tone={refund.status === 'succeeded' ? 'ok' : refund.status === 'failed' ? 'danger' : 'warn'}>
                              {refund.status === 'succeeded'
                                ? t('已完成')
                                : refund.status === 'failed'
                                  ? t('失败')
                                  : t('处理中')}
                            </Badge>
                          </td>
                          <td className="tiny">{refund.reason}</td>
                          <td className="tiny faint">{formatDateTime(refund.created_at)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              ) : (
                <EmptyState icon="credit-card" title={t('还没有退款记录')} body={t('订单退款后会出现在这里。')} />
              )}
            </div>
          </section>

          <section className="panel">
            <div className="panel-head">
              <h3>{t('拒付记录')}</h3>
              <p className="muted">{t('Stripe / PayPal 拒付通知会自动登记；其他渠道可人工登记。登记时即撤销对应权益。')}</p>
            </div>
            <div className="panel-body">
              {disputes.length ? (
                <div className="table-wrap">
                  <table className="table">
                    <thead>
                      <tr>
                        <th>{t('订单')}</th>
                        <th>{t('金额')}</th>
                        <th>{t('渠道')}</th>
                        <th>{t('状态')}</th>
                        <th>{t('原因')}</th>
                        <th>{t('时间')}</th>
                        <th />
                      </tr>
                    </thead>
                    <tbody>
                      {disputes.map((dispute) => (
                        <tr key={dispute.id}>
                          <td className="mono tiny">{dispute.order_id}</td>
                          <td>{formatMoney(dispute.amount_minor, dispute.currency)}</td>
                          <td>{dispute.provider === 'balance' ? t('余额') : providerLabel(dispute.provider)}</td>
                          <td>
                            <Badge tone={dispute.status === 'won' ? 'ok' : dispute.status === 'lost' ? 'danger' : 'warn'}>
                              {dispute.status}
                            </Badge>
                          </td>
                          <td className="tiny">{dispute.reason}</td>
                          <td className="tiny faint">{formatDateTime(dispute.created_at)}</td>
                          <td>
                            <Button
                              variant="quiet"
                              size="sm"
                              onClick={() => {
                                setResolveTarget(dispute);
                                setResolveStatus(dispute.status === 'open' ? 'under_review' : dispute.status);
                                setResolveNote(dispute.note ?? '');
                              }}
                            >
                              {t('更新状态')}
                            </Button>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              ) : (
                <EmptyState icon="shield" title={t('还没有拒付记录')} body={t('渠道拒付通知或人工登记的拒付会出现在这里。')} />
              )}
            </div>
          </section>
        </div>
      ) : null}

      <Modal
        open={manualTarget !== null}
        title={t('人工确认订单')}
        onClose={() => setManualTarget(null)}
        footer={
          <div className="row gap-8">
            <Button variant="secondary" onClick={() => setManualTarget(null)}>
              {t('取消')}
            </Button>
            <Button loading={busy} onClick={() => void manualPaid()}>
              {t('确认已收款')}
            </Button>
          </div>
        }
      >
        <div className="form-stack">
          <p className="muted">
            {t('只在渠道后台已确认到账时使用。备注会写入审计日志。')}
          </p>
          <Field label={t('备注')}>
            <Input value={manualNote} maxLength={500} onChange={(event) => setManualNote(event.target.value)} />
          </Field>
        </div>
      </Modal>

      <Modal
        open={adjustTarget !== null}
        title={t('调整会员资产')}
        onClose={() => setAdjustTarget(null)}
        footer={
          <div className="row gap-8">
            <Button variant="secondary" onClick={() => setAdjustTarget(null)}>
              {t('取消')}
            </Button>
            <Button loading={busy} onClick={() => void adjust()}>
              {t('保存调整')}
            </Button>
          </div>
        }
      >
        <div className="form-stack">
          <p className="muted">{adjustTarget?.display_name}</p>
          <Field label={t('余额变化（可负）')}>
            <Input value={adjustBalance} onChange={(event) => setAdjustBalance(event.target.value)} placeholder="10.00" />
          </Field>
          <Field label={t('积分变化（可负）')}>
            <Input value={adjustPoints} onChange={(event) => setAdjustPoints(event.target.value)} placeholder="100" />
          </Field>
          <Field label={t('备注')}>
            <Input value={adjustNote} maxLength={200} onChange={(event) => setAdjustNote(event.target.value)} />
          </Field>
        </div>
      </Modal>

      <Modal
        open={refundTarget !== null}
        title={t('订单退款')}
        onClose={() => setRefundTarget(null)}
        footer={
          <div className="row gap-8">
            <Button variant="secondary" onClick={() => setRefundTarget(null)}>
              {t('取消')}
            </Button>
            <Button loading={busy} onClick={() => void submitRefund()}>
              {t('确认退款')}
            </Button>
          </div>
        }
      >
        <div className="form-stack">
          <Callout tone="warn" icon="alert">
            {t('退款会先请求支付渠道，成功后自动扣回充值余额和积分，或撤销文章/会员权益。扣回后余额可能为负数。')}
          </Callout>
          {refundTarget ? (
            <p className="muted">
              {refundTarget.out_trade_no} · {formatMoney(refundTarget.amount_minor, refundTarget.currency)}
              {(refundTarget.refunded_minor ?? 0) > 0
                ? ` · ${t('已退 {amount}', { amount: formatMoney(refundTarget.refunded_minor ?? 0, refundTarget.currency) })}`
                : ''}
            </p>
          ) : null}
          <Field label={t('退款金额（留空为全额）')}>
            <Input value={refundAmount} onChange={(event) => setRefundAmount(event.target.value)} placeholder="10.00" />
          </Field>
          <Field label={t('退款原因')}>
            <Input value={refundReason} maxLength={200} onChange={(event) => setRefundReason(event.target.value)} />
          </Field>
          <Field label={t('内部备注')}>
            <Input value={refundNote} maxLength={500} onChange={(event) => setRefundNote(event.target.value)} />
          </Field>
        </div>
      </Modal>

      <Modal
        open={disputeTarget !== null}
        title={t('登记拒付')}
        onClose={() => setDisputeTarget(null)}
        footer={
          <div className="row gap-8">
            <Button variant="secondary" onClick={() => setDisputeTarget(null)}>
              {t('取消')}
            </Button>
            <Button loading={busy} onClick={() => void submitDispute()}>
              {t('确认登记')}
            </Button>
          </div>
        }
      >
        <div className="form-stack">
          <Callout tone="warn" icon="alert">
            {t('登记拒付会立即标记订单为拒付，并回滚该订单的余额、积分与文章/会员权益。请仅在收到银行或渠道拒付通知后操作。')}
          </Callout>
          {disputeTarget ? (
            <p className="muted">
              {disputeTarget.out_trade_no} · {formatMoney(disputeTarget.amount_minor, disputeTarget.currency)}
            </p>
          ) : null}
          <Field label={t('拒付原因')}>
            <Input value={disputeReason} maxLength={200} onChange={(event) => setDisputeReason(event.target.value)} />
          </Field>
          <Field label={t('内部备注')}>
            <Input value={disputeNote} maxLength={500} onChange={(event) => setDisputeNote(event.target.value)} />
          </Field>
        </div>
      </Modal>

      <Modal
        open={resolveTarget !== null}
        title={t('更新拒付状态')}
        onClose={() => setResolveTarget(null)}
        footer={
          <div className="row gap-8">
            <Button variant="secondary" onClick={() => setResolveTarget(null)}>
              {t('取消')}
            </Button>
            <Button loading={busy} onClick={() => void submitResolveDispute()}>
              {t('保存状态')}
            </Button>
          </div>
        }
      >
        <div className="form-stack">
          <Callout tone="info" icon="info">
            {t('“胜诉”只更新拒付状态，不会自动恢复权益或余额；如渠道已返还资金，请通过会员资产调整补回。')}
          </Callout>
          <Field label={t('状态')}>
            <Select value={resolveStatus} onChange={(event) => setResolveStatus(event.target.value)}>
              {['needs_response', 'under_review', 'won', 'lost', 'closed'].map((status) => (
                <option key={status} value={status}>
                  {status}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('处理备注')}>
            <Input value={resolveNote} maxLength={500} onChange={(event) => setResolveNote(event.target.value)} />
          </Field>
        </div>
      </Modal>
    </div>
  );
}

function OverviewTab({
  summary,
  settings,
  configured,
}: {
  summary: PaymentSummary | null;
  settings: PaymentSettings;
  configured: Record<string, boolean>;
}) {
  const t = useT();
  const configuredCount = Object.values(configured).filter(Boolean).length;
  const enabledVIPPlans = (settings.vip_plans ?? []).filter((plan) => plan.enabled);
  const cards = [
    { label: t('已支付订单'), value: summary ? String(summary.paid_orders) : '—' },
    { label: t('平台收入'), value: summary ? formatMoney(summary.revenue_minor, summary.currency) : '—' },
    { label: t('有效会员'), value: summary ? String(summary.active_vips) : '—' },
    { label: t('余额负债'), value: summary ? formatMoney(summary.wallet_balance_minor, summary.currency) : '—' },
    { label: t('未消费积分'), value: summary ? formatPoints(summary.points_outstanding) : '—' },
    { label: t('待确认订单'), value: summary ? String(summary.review_orders) : '—' },
    { label: t('累计退款'), value: summary ? formatMoney(summary.refunded_minor ?? 0, summary.currency) : '—' },
    { label: t('处理中拒付'), value: summary ? String(summary.open_disputes ?? 0) : '—' },
  ];
  return (
    <div className="form-stack">
      <div className="pay-stat-grid">
        {cards.map((card) => (
          <div className="panel pay-stat" key={card.label}>
            <span className="faint tiny">{card.label}</span>
            <strong>{card.value}</strong>
          </div>
        ))}
      </div>
      <section className="panel">
        <div className="panel-head">
          <h3>{t('状态')}</h3>
        </div>
        <div className="panel-body form-stack">
          <p>
            {t('支付功能：')}
            <Badge tone={settings.enabled ? 'ok' : 'warn'}>{settings.enabled ? t('已启用') : t('已停用')}</Badge>
            {' · '}
            {t('余额：')}
            <Badge tone={settings.wallet_enabled ? 'ok' : 'warn'}>
              {settings.wallet_enabled ? t('存储') : t('单次支付')}
            </Badge>
            {' · '}
            {t('积分：')}
            <Badge tone={settings.points_enabled ? 'ok' : 'warn'}>
              {settings.points_enabled ? t('已开启') : t('已关闭')}
            </Badge>
            {' · '}
            {t('已配置密钥：{count}', { count: configuredCount })}
          </p>
          {enabledVIPPlans.length ? (
            <p className="muted">
              {enabledVIPPlans
                .map((plan) =>
                  t('会员方案：{name} · {price} / {days} 天', {
                    name: vipPlanName(plan),
                    price: formatMoney(plan.price_minor, settings.currency),
                    days: plan.duration_days,
                  }),
                )
                .join('；')}
            </p>
          ) : (
            <p className="muted">{t('会员方案尚未启用。')}</p>
          )}
        </div>
      </section>
    </div>
  );
}
