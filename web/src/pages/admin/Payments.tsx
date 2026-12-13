import { useCallback, useEffect, useMemo, useState } from 'react';
import type {
  AdminMemberWallet,
  PaymentOrder,
  PaymentProviderId,
  PaymentSettings,
  PaymentSummary,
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
  orderStatusLabel,
  parseMoneyInput,
  providerLabel,
  safeVipColor,
  safeVipIcon,
  vipPlanName,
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

type Tab = 'overview' | 'settings' | 'orders' | 'members';

const TABS: Tab[] = ['overview', 'settings', 'orders', 'members'];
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
  wechat: ['private_key', 'api_v3_key', 'platform_public_key'],
  alipay: ['private_key', 'public_key'],
  epay: ['key'],
  epay_card: ['key'],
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
  vip: {
    enabled: false,
    price_minor: 0,
    duration_days: 30,
    names: { 'zh-CN': '会员', en: 'Member' },
    icon: 'sparkle',
    color: '#8b5cf6',
  },
  providers: {},
};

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
      setSettings({ ...EMPTY_SETTINGS, ...saved.settings, providers: saved.settings.providers ?? {} });
      setRevision(saved.revision);
      setConfigured(saved.secrets_configured ?? {});
      setSummary(overview);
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

  const updateSettings = (patch: Partial<PaymentSettings>) => {
    setSettings((current) => ({ ...current, ...patch }));
  };

  const updateProvider = (id: PaymentProviderId, patch: Record<string, unknown>) => {
    setSettings((current) => ({
      ...current,
      providers: {
        ...current.providers,
        [id]: { ...(current.providers[id] ?? { enabled: false }), ...patch },
      },
    }));
  };

  const save = async () => {
    if (!siteId || typeof backend.savePaymentSettings !== 'function') return;
    setBusy(true);
    try {
      const secrets: Record<string, string> = {};
      for (const [key, value] of Object.entries(secretDrafts)) {
        if (value.trim()) secrets[key] = value.trim();
      }
      const saved = await backend.savePaymentSettings(siteId, {
        settings,
        secrets,
        clear_secrets: clearSecrets,
        revision,
      });
      setSettings({ ...EMPTY_SETTINGS, ...saved.settings, providers: saved.settings.providers ?? {} });
      setRevision(saved.revision);
      setConfigured(saved.secrets_configured ?? {});
      setSecretDrafts({});
      setClearSecrets([]);
      toast.push('ok', t('支付设置已保存'));
      void load();
    } catch (err) {
      toast.push('error', t('保存失败'), errorText(err));
    } finally {
      setBusy(false);
    }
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

  const labels: Record<Tab, string> = {
    overview: t('概览'),
    settings: t('设置'),
    orders: t('订单'),
    members: t('会员资产'),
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
          <Button variant="secondary" onClick={() => void load()}>
            <Icon name="refresh" size={15} /> {t('刷新')}
          </Button>
        </div>
      </header>

      <div className="admin-tabs" role="tablist">
        {TABS.map((item) => (
          <button
            key={item}
            type="button"
            role="tab"
            aria-selected={tab === item}
            className={tab === item ? 'is-active' : undefined}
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
        <div className="pay-layout">
          <div className="form-stack">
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
                <h3>{t('会员方案')}</h3>
                <p className="muted">{t('单一套餐；有效期内免费阅读付费文章并下载附件。')}</p>
              </div>
              <div className="panel-body form-stack">
                <Toggle
                  checked={settings.vip.enabled}
                  onChange={(checked) =>
                    updateSettings({ vip: { ...settings.vip, enabled: checked } })
                  }
                  label={t('启用会员方案')}
                />
                <div className="form-grid">
                  <Field label={t('价格')}>
                    <Input
                      value={String(settings.vip.price_minor / 10 ** (settings.currency === 'JPY' ? 0 : 2))}
                      onChange={(event) => {
                        const parsed = parseMoneyInput(event.target.value, settings.currency);
                        if (parsed !== null) updateSettings({ vip: { ...settings.vip, price_minor: parsed } });
                      }}
                    />
                  </Field>
                  <Field label={t('时长（天）')}>
                    <Input
                      type="number"
                      min={1}
                      max={3650}
                      value={String(settings.vip.duration_days)}
                      onChange={(event) =>
                        updateSettings({
                          vip: { ...settings.vip, duration_days: Number(event.target.value) || 1 },
                        })
                      }
                    />
                  </Field>
                  <Field label={t('中文名称')}>
                    <Input
                      value={settings.vip.names['zh-CN'] ?? ''}
                      maxLength={40}
                      onChange={(event) =>
                        updateSettings({
                          vip: { ...settings.vip, names: { ...settings.vip.names, 'zh-CN': event.target.value } },
                        })
                      }
                    />
                  </Field>
                  <Field label={t('英文名称')}>
                    <Input
                      value={settings.vip.names.en ?? ''}
                      maxLength={40}
                      onChange={(event) =>
                        updateSettings({
                          vip: { ...settings.vip, names: { ...settings.vip.names, en: event.target.value } },
                        })
                      }
                    />
                  </Field>
                  <Field label={t('图标')} hint={t('图标名，例如 sparkle、credit-card。')}>
                    <Input
                      value={settings.vip.icon}
                      maxLength={32}
                      onChange={(event) =>
                        updateSettings({ vip: { ...settings.vip, icon: event.target.value } })
                      }
                    />
                  </Field>
                  <Field label={t('字体颜色')}>
                    <input
                      type="color"
                      className="input"
                      value={safeVipColor(settings.vip.color)}
                      onChange={(event) =>
                        updateSettings({ vip: { ...settings.vip, color: event.target.value } })
                      }
                    />
                  </Field>
                </div>
                <div className="pay-vip-preview">
                  <span style={{ color: safeVipColor(settings.vip.color) }}>
                    <Icon name={safeVipIcon(settings.vip.icon) as never} size={16} />{' '}
                    {vipPlanName(settings.vip)}
                  </span>
                  <span className="faint">
                    {formatMoney(settings.vip.price_minor, settings.currency)} ·{' '}
                    {t('{days} 天', { days: settings.vip.duration_days })}
                  </span>
                </div>
              </div>
            </section>

            <section className="panel">
              <div className="panel-head">
                <h3>{t('支付渠道')}</h3>
                <p className="muted">{t('留空密钥表示保持不变；勾选“清除”后保存会删除已存储的密钥。')}</p>
              </div>
              <div className="panel-body form-stack">
                {providers.map(({ id, settings: provider }) => (
                  <div className="pay-provider" key={id}>
                    <div className="pay-provider-head">
                      <strong>
                        <Icon name={id === 'wechat' ? 'message' : id === 'paypal' ? 'wallet' : 'credit-card'} size={16} />{' '}
                        {providerLabel(id)}
                      </strong>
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
                        </>
                      ) : null}
                      {(SECRET_FIELDS[id] ?? []).map((field) => {
                        const key = `${id}.${field}`;
                        const isConfigured = configured[key];
                        return (
                          <Field
                            key={field}
                            label={t('密钥 {field}', { field })}
                            hint={isConfigured ? t('已配置；留空保持不变。') : t('尚未配置。')}
                          >
                            <div className="pay-secret-row">
                              <Input
                                type="password"
                                value={secretDrafts[key] ?? ''}
                                onChange={(event) =>
                                  setSecretDrafts((current) => ({ ...current, [key]: event.target.value }))
                                }
                                placeholder={isConfigured ? '••••••••' : ''}
                                autoComplete="new-password"
                              />
                              {isConfigured ? (
                                <label className="pay-clear">
                                  <input
                                    type="checkbox"
                                    checked={clearSecrets.includes(key)}
                                    onChange={(event) =>
                                      setClearSecrets((current) =>
                                        event.target.checked
                                          ? [...current, key]
                                          : current.filter((item) => item !== key),
                                      )
                                    }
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
          </div>

          <aside className="settings-side">
            <div className="panel">
              <div className="panel-head">
                <h3>{t('保存')}</h3>
                <p className="muted">{t('密钥只写不读；保存后生效。')}</p>
              </div>
              <div className="panel-body form-stack">
                <Button loading={busy} onClick={() => void save()}>
                  {t('保存支付设置')}
                </Button>
                <Callout tone="info" icon="info">
                  {t('回调地址示例：{base}/api/v1/payments/callbacks/{provider}/{site}', {
                    base: settings.notify_base_url || t('站点域名'),
                    provider: 'provider',
                    site: siteId.slice(0, 8) || 'site',
                  })}
                </Callout>
              </div>
            </div>
          </aside>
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
                {['pending', 'paid', 'failed', 'expired', 'review', 'cancelled'].map((status) => (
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
                        <td>{formatMoney(order.amount_minor, order.currency)}</td>
                        <td>
                          <Badge tone={order.status === 'paid' ? 'ok' : order.status === 'review' ? 'warn' : 'neutral'}>
                            {orderStatusLabel(order.status)}
                          </Badge>
                        </td>
                        <td className="tiny faint">{formatDateTime(order.created_at)}</td>
                        <td>
                          {order.status !== 'paid' ? (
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
                                {vipPlanName(settings.vip)}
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
  const cards = [
    { label: t('已支付订单'), value: summary ? String(summary.paid_orders) : '—' },
    { label: t('平台收入'), value: summary ? formatMoney(summary.revenue_minor, summary.currency) : '—' },
    { label: t('有效会员'), value: summary ? String(summary.active_vips) : '—' },
    { label: t('余额负债'), value: summary ? formatMoney(summary.wallet_balance_minor, summary.currency) : '—' },
    { label: t('未消费积分'), value: summary ? formatPoints(summary.points_outstanding) : '—' },
    { label: t('待确认订单'), value: summary ? String(summary.review_orders) : '—' },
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
          <p className="muted">
            {settings.vip.enabled
              ? t('会员方案：{name} · {price} / {days} 天', {
                  name: vipPlanName(settings.vip),
                  price: formatMoney(settings.vip.price_minor, settings.currency),
                  days: settings.vip.duration_days,
                })
              : t('会员方案尚未启用。')}
          </p>
        </div>
      </section>
    </div>
  );
}
