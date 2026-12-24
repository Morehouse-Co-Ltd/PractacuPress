import { useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import type { PaymentOrder, PaymentPurchaseResult, PaymentOptions, WalletSummary } from '../../types';
import { useBackend } from '../../lib/backend';
import { useAuth } from '../../lib/session';
import { useAsync, useTitle } from '../../lib/hooks';
import { errorText, useT } from '../../lib/i18n';
import { formatDate } from '../../lib/format';
import {
  alipayScene,
  formatMoney,
  isAlipayOAuthRequired,
  isWeChatOAuthRequired,
  safeVipColor,
  safeVipIcon,
  startAlipayOAuth,
  startWeChatOAuth,
  vipPlanName,
  vipPlansOf,
  weChatScene,
} from '../../lib/payments';
import { Badge, Button, Callout, EmptyState, PageLoading } from '../../components/ui';
import { Icon } from '../../components/Icon';
import { PaymentCheckout } from '../../components/PaymentCheckout';

/** 会员方案页：公开可看，购买需要登录。 */
export function VipPage() {
  const t = useT();
  useTitle(t('会员'));
  const backend = useBackend();
  const { me } = useAuth();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [checkout, setCheckout] = useState<PaymentOrder | null>(null);
  const [selectedPlanId, setSelectedPlanId] = useState('');
  const options = useAsync<PaymentOptions | null>(
    () => (backend.paymentOptions ? backend.paymentOptions() : Promise.resolve(null)),
    [backend],
  );
  const wallet = useAsync<WalletSummary | null>(
    () => (me && backend.myWallet ? backend.myWallet() : Promise.resolve(null)),
    [backend, me],
  );
  const plans = useMemo(
    () => vipPlansOf(options.data ?? {}).filter((item) => item.enabled),
    [options.data],
  );
  useEffect(() => {
    if (!plans.length) return;
    if (!plans.some((item) => item.id === selectedPlanId)) {
      setSelectedPlanId(plans[0].id ?? '');
    }
  }, [plans, selectedPlanId]);

  if (options.loading) return <PageLoading label={t('正在载入会员方案')} />;
  if (options.error) {
    return (
      <div className="shell shell-narrow">
        <EmptyState
          icon="wallet"
          title={t('会员方案暂不可用')}
          body={errorText(options.error)}
        />
      </div>
    );
  }
  const plan = plans.find((item) => item.id === selectedPlanId) ?? plans[0];
  if (!plan) {
    return (
      <div className="shell shell-narrow">
        <EmptyState
          icon="wallet"
          title={t('本站还没有开放会员')}
          body={t('站长可以在后台「用户 → 会员方案」里配置多个会员方案。')}
          action={
            <Link to="/articles" className="btn btn-secondary btn-sm">
              {t('去看看文章')}
            </Link>
          }
        />
      </div>
    );
  }

  const active = wallet.data?.vip.active ?? false;
  const buy = async (selectedPlan: typeof plan) => {
    if (!backend.purchasePayment) return;
    setBusy(true);
    setError('');
    try {
      const provider = options.data?.providers[0]?.id;
      const result: PaymentPurchaseResult = await backend.purchasePayment({
        purpose: 'vip',
        target_id: selectedPlan.id,
        provider,
        scene: provider === 'wechat'
          ? weChatScene(undefined, options.data?.wechat_scenes ?? options.data?.wechat_scene)
          : provider === 'alipay'
            ? alipayScene(undefined, options.data?.alipay_scenes)
            : undefined,
      });
      if (result.settled) {
        wallet.reload();
        return;
      }
      if (result.order) setCheckout({ ...result.order, payment: result.payment });
    } catch (err) {
      if (isWeChatOAuthRequired(err)) {
        try {
          if (await startWeChatOAuth(backend, window.location.pathname + window.location.search)) return;
        } catch (oauthErr) {
          setError(errorText(oauthErr));
          return;
        }
      }
      if (isAlipayOAuthRequired(err)) {
        try {
          if (await startAlipayOAuth(backend, window.location.pathname + window.location.search)) return;
        } catch (oauthErr) {
          setError(errorText(oauthErr));
          return;
        }
      }
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const color = safeVipColor(plan.color);
  return (
    <div className="shell shell-narrow">
      <header className="page-head">
        <p className="eyebrow">Membership</p>
        <h1 style={{ color }}>{t('会员')}</h1>
        <p>{t('会员有效期内可以免费阅读全部付费文章，并下载文章附件。')}</p>
      </header>

      {error ? (
        <Callout tone="danger" icon="alert">
          {error}
        </Callout>
      ) : null}

      <div className="vip-plan-head">
        <h2>{t('选择会员方案')}</h2>
        <p className="muted">{t('不同方案对应不同价格和有效期，请选择适合你的方案。')}</p>
      </div>
      <div className="vip-plan-grid">
        {plans.map((item) => {
          const selected = item.id === plan.id;
          const itemColor = safeVipColor(item.color);
          return (
            <button
              key={item.id ?? vipPlanName(item)}
              type="button"
              className={`vip-plan-card${selected ? ' is-selected' : ''}`}
              aria-pressed={selected}
              onClick={() => setSelectedPlanId(item.id ?? '')}
            >
              <span className="vip-plan-card-icon" style={{ color: itemColor }}>
                <Icon name={safeVipIcon(item.icon) as never} size={22} />
              </span>
              <span className="vip-plan-card-name" style={{ color: itemColor }}>
                {vipPlanName(item)}
              </span>
              <strong>{formatMoney(item.price_minor, options.data?.currency ?? 'CNY')}</strong>
              <span className="muted tiny">{t('{days} 天', { days: item.duration_days })}</span>
              {selected ? <Badge tone="accent">{t('已选择')}</Badge> : null}
            </button>
          );
        })}
      </div>

      <section className="panel" style={{ marginTop: 20 }}>
        <div className="panel-head">
          <h3 style={{ color }}>
            <Icon name={safeVipIcon(plan.icon) as never} size={18} /> {vipPlanName(plan)}
          </h3>
          <p className="muted">
            {formatMoney(plan.price_minor, options.data?.currency ?? 'CNY')} ·{' '}
            {t('{days} 天', { days: plan.duration_days })}
          </p>
        </div>
        <div className="panel-body form-stack">
          {active ? (
            <Callout tone="ok" icon="check-circle">
              {t('你已经是会员。')}
              {wallet.data?.vip.plan
                ? ` ${t('当前方案：{name}', { name: vipPlanName(wallet.data.vip.plan) })}`
                : ''}
              {wallet.data?.vip.expires_at
                ? ` ${t('到期时间：{date}', { date: formatDate(wallet.data.vip.expires_at) })}`
                : ''}
            </Callout>
          ) : null}
          <div className="row gap-8" style={{ flexWrap: 'wrap' }}>
            <Badge tone="accent">
              {active ? t('会员生效中') : t('会员未开通')}
            </Badge>
            <Badge>{t('余额：{value}', {
              value: formatMoney(wallet.data?.balance_minor ?? 0, options.data?.currency ?? 'CNY'),
            })}</Badge>
          </div>
          {me ? (
            <div className="row gap-8" style={{ flexWrap: 'wrap' }}>
              <Button loading={busy} onClick={() => void buy(plan)}>
                {active ? t('续费会员') : t('开通会员')}
              </Button>
              <Link to="/me/wallet" className="btn btn-secondary">
                {t('去充值')}
              </Link>
            </div>
          ) : (
            <Link to={`/login?next=${encodeURIComponent('/vip')}`} className="btn btn-primary">
              {t('登录后开通')}
            </Link>
          )}
        </div>
      </section>

      <PaymentCheckout
        order={checkout}
        onClose={() => setCheckout(null)}
        onPaid={() => {
          setCheckout(null);
          wallet.reload();
        }}
      />
    </div>
  );
}
