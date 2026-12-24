import { useCallback, useEffect, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import type { PaymentSettings, VIPPlan } from '../../types';
import { useBackend } from '../../lib/backend';
import { useAuth } from '../../lib/session';
import { useTitle } from '../../lib/hooks';
import { errorText, useT } from '../../lib/i18n';
import {
  Badge,
  Button,
  Callout,
  EmptyState,
  PageLoading,
} from '../../components/ui';
import { Icon } from '../../components/Icon';
import { RoleGate } from '../../components/Guards';
import { MembershipPlanEditor } from '../../components/MembershipPlanEditor';
import { EMPTY_SETTINGS, EMPTY_VIP_PLAN, normalizePaymentSettings } from './paymentAdminShared';

/**
 * 「用户 → 会员方案」：原来藏在「站点设置 → 支付设置」里的会员方案编辑器。
 *
 * 方案与站点其他支付配置保存在同一份 PaymentSettings 里（vip_plans，首项同步到
 * 兼容字段 vip），所以本页仍通过 adminPaymentSettings / savePaymentSettings 读写，
 * 并沿用乐观并发（revision）与自动保存；支付渠道、币种等仍在支付设置页管理。
 */
export function MembershipPage() {
  return (
    <RoleGate capability="manage_site" need="站点管理员">
      <MembershipInner />
    </RoleGate>
  );
}

function MembershipInner() {
  const t = useT();
  useTitle(t('会员方案'));
  const backend = useBackend();
  const { me } = useAuth();
  const siteId = me?.site_id ?? '';
  const [settings, setSettings] = useState<PaymentSettings>(EMPTY_SETTINGS);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [saveState, setSaveState] = useState<'idle' | 'dirty' | 'saving' | 'saved' | 'error'>('idle');
  const [saveMessage, setSaveMessage] = useState('');
  const settingsRef = useRef(settings);
  const revisionRef = useRef(0);
  const savingRef = useRef(false);
  const pendingSaveRef = useRef(false);
  const changeVersionRef = useRef(0);
  const saveTimerRef = useRef<number | null>(null);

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
      revisionRef.current = saved.revision;
      settingsRef.current = loaded;
      setSettings(loaded);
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
        // 本页不编辑渠道密钥：显式传空表示保持服务端已保存的密钥不变。
        secrets: {},
        clear_secrets: [],
        revision: revisionRef.current,
      });
      revisionRef.current = saved.revision;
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

  // 离开会员页（例如点去支付设置或别的后台页面）时，把还在防抖窗口里的改动立即提交。
  useEffect(() => {
    return () => {
      if (saveTimerRef.current !== null) {
        window.clearTimeout(saveTimerRef.current);
        saveTimerRef.current = null;
        void persistSettings();
      }
    };
  }, [persistSettings]);

  const updateVIPPlans = (plans: VIPPlan[]) => {
    // vip 是旧版单方案字段，服务端始终让 vip 镜像 vip_plans[0]；这里同步维护。
    const next = { ...settingsRef.current, vip_plans: plans, vip: plans[0] ?? EMPTY_VIP_PLAN };
    settingsRef.current = next;
    setSettings(next);
    scheduleAutoSave();
  };

  if (loading) return <PageLoading label={t('正在载入会员方案')} />;
  if (error) {
    return (
      <div className="shell shell-narrow">
        <EmptyState icon="credit-card" title={t('会员方案暂不可用')} body={error} />
      </div>
    );
  }

  return (
    <div className="admin-page payments-page membership-page">
      <header className="admin-page-head">
        <div>
          <p className="eyebrow">Membership</p>
          <h1>{t('会员方案')}</h1>
          <p className="muted">{t('管理会员方案的价格、时长、名称与展示样式。')}</p>
        </div>
        <div className="row gap-8" style={{ flexWrap: 'wrap' }}>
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
          <Link to="/admin/payments" className="btn btn-secondary btn-sm">
            <Icon name="credit-card" size={14} /> {t('支付设置')}
          </Link>
          <Button variant="secondary" onClick={() => void load()}>
            <Icon name="refresh" size={15} /> {t('刷新')}
          </Button>
        </div>
      </header>

      <div className="form-stack pay-settings-stack">
        {saveState === 'error' && saveMessage ? (
          <Callout tone="danger" icon="alert">
            {t('自动保存失败：{message}', { message: saveMessage })}
          </Callout>
        ) : null}
        <section className="panel">
          <div className="panel-head">
            <div>
              <h3>{t('全部方案')}</h3>
              <p className="muted">
                {t('可以设置多个会员方案；有效期内免费阅读付费文章并下载附件，用户可自行选择方案。')}
              </p>
            </div>
          </div>
          <div className="panel-body">
            <MembershipPlanEditor
              plans={settings.vip_plans ?? []}
              currency={settings.currency}
              onChange={updateVIPPlans}
            />
          </div>
        </section>
        <Callout tone="info" icon="info">
          {t(
            '会员价格使用站点收款币种（{currency}）；支付总开关、收款币种与支付渠道可在「支付与订单 → 支付设置」中配置。',
            { currency: settings.currency },
          )}
        </Callout>
      </div>
    </div>
  );
}
