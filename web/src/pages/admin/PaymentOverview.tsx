import { useCallback, useEffect, useState } from 'react';
import type { PaymentSettings, PaymentSummary } from '../../types';
import { useBackend } from '../../lib/backend';
import { useAuth } from '../../lib/session';
import { useTitle } from '../../lib/hooks';
import { errorText, useT } from '../../lib/i18n';
import { formatMoney, formatPoints, vipPlanName } from '../../lib/payments';
import { Badge, Button, EmptyState, PageLoading } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { RoleGate } from '../../components/Guards';
import { EMPTY_SETTINGS, normalizePaymentSettings } from './paymentAdminShared';

/**
 * 「支付与订单 → 概览」：只读的支付经营看板。
 *
 * 原先它是「站点设置 → 支付设置」里的一个页签，所有数据都随设置页一起加载。
 * 拆出后本页独立读取设置（用于币种、开关与会员方案）与汇总数据，不再依赖设置页状态。
 */
export function PaymentsOverviewPage() {
  return (
    <RoleGate capability="manage_site" need="站点管理员">
      <PaymentsOverviewInner />
    </RoleGate>
  );
}

function PaymentsOverviewInner() {
  const t = useT();
  useTitle(t('支付概览'));
  const backend = useBackend();
  const { me } = useAuth();
  const siteId = me?.site_id ?? '';
  const [settings, setSettings] = useState<PaymentSettings>(EMPTY_SETTINGS);
  const [configured, setConfigured] = useState<Record<string, boolean>>({});
  const [summary, setSummary] = useState<PaymentSummary | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');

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
      setSettings(normalizePaymentSettings(saved.settings));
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

  if (loading) return <PageLoading label={t('正在载入支付概览')} />;
  if (error) {
    return (
      <div className="shell shell-narrow">
        <EmptyState icon="credit-card" title={t('支付模块不可用')} body={error} />
      </div>
    );
  }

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
    <div className="admin-page payments-page">
      <header className="admin-page-head">
        <div>
          <p className="eyebrow">Payments</p>
          <h1>{t('支付概览')}</h1>
          <p className="muted">{t('查看支付收入、订单与会员资产的整体情况。')}</p>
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
              <Badge tone={settings.enabled ? 'ok' : 'warn'}>
                {settings.enabled ? t('已启用') : t('已停用')}
              </Badge>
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
    </div>
  );
}
