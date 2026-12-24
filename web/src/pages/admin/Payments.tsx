import { useCallback, useEffect, useRef, useState } from 'react';
import type {
  AdminMemberWallet,
  PaymentSettings,
} from '../../types';
import { useBackend } from '../../lib/backend';
import { useAuth } from '../../lib/session';
import { useTitle } from '../../lib/hooks';
import { useToast } from '../../lib/toast';
import { errorText, useT } from '../../lib/i18n';
import { formatDateTime } from '../../lib/format';
import { formatMoney, formatPoints, parseMoneyInput } from '../../lib/payments';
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
import { EMPTY_SETTINGS, normalizePaymentSettings } from './paymentAdminShared';

type Tab = 'settings' | 'members';

const TABS: Tab[] = ['settings', 'members'];

export function PaymentsPage() {
  return (
    <RoleGate capability="manage_site" need="站点管理员">
      <PaymentsInner />
    </RoleGate>
  );
}

function PaymentsInner() {
  const t = useT();
  useTitle(t('支付设置'));
  const backend = useBackend();
  const { me } = useAuth();
  const toast = useToast();
  const siteId = me?.site_id ?? '';
  const [tab, setTab] = useState<Tab>('settings');
  const [settings, setSettings] = useState<PaymentSettings>(EMPTY_SETTINGS);
  const [revision, setRevision] = useState(0);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [members, setMembers] = useState<{ user_id: string; display_name: string; email?: string }[]>([]);
  const [wallets, setWallets] = useState<Record<string, AdminMemberWallet>>({});
  const [adjustTarget, setAdjustTarget] = useState<{ user_id: string; display_name: string } | null>(null);
  const [adjustBalance, setAdjustBalance] = useState('');
  const [adjustPoints, setAdjustPoints] = useState('');
  const [adjustNote, setAdjustNote] = useState('');
  const [saveState, setSaveState] = useState<'idle' | 'dirty' | 'saving' | 'saved' | 'error'>('idle');
  const [saveMessage, setSaveMessage] = useState('');
  const settingsRef = useRef(settings);
  const revisionRef = useRef(revision);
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
      const saved = await backend.adminPaymentSettings(siteId);
      const loaded = normalizePaymentSettings(saved.settings);
      setSettings(loaded);
      settingsRef.current = loaded;
      revisionRef.current = saved.revision;
      setRevision(saved.revision);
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
    setSaveState('saving');
    setSaveMessage('');
    try {
      const saved = await backend.savePaymentSettings(siteId, {
        settings: sentSettings,
        secrets: {},
        clear_secrets: [],
        revision: revisionRef.current,
      });
      revisionRef.current = saved.revision;
      setRevision(saved.revision);
      if (changeVersionRef.current === sentVersion) {
        const loaded = normalizePaymentSettings(saved.settings);
        settingsRef.current = loaded;
        setSettings(loaded);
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

  // 切到「支付与订单」的其他页面时设置页会卸载：把还在防抖窗口里的改动立即提交，
  // 避免用户改完设置马上离开而丢掉最后一次保存。
  useEffect(() => {
    return () => {
      if (saveTimerRef.current !== null) {
        window.clearTimeout(saveTimerRef.current);
        saveTimerRef.current = null;
        void persistSettings();
      }
    };
  }, [persistSettings]);

  const updateSettings = (patch: Partial<PaymentSettings>) => {
    const next = { ...settingsRef.current, ...patch };
    settingsRef.current = next;
    setSettings(next);
    scheduleAutoSave();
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
    settings: t('设置'),
    members: t('会员资产'),
  };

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
          <h1>{t('支付设置')}</h1>
          <p className="muted">
            {t('在这里配置支付总开关、币种、余额、积分与付费文章；支付接口请前往“支付接口”页面管理。')}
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

          <Callout tone="info" icon="info">
            {t('回调地址示例：{base}/api/v1/payments/callbacks/{provider}/{site}', {
              base: settings.notify_base_url || t('站点域名'),
              provider: 'provider',
              site: siteId.slice(0, 8) || 'site',
            })}
          </Callout>
        </div>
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
