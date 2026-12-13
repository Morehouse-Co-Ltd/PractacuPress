import { useCallback, useEffect, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useBackend } from '../../lib/backend';
import { useTitle } from '../../lib/hooks';
import { errorText, useT } from '../../lib/i18n';
import { formatMoney, orderStatusLabel } from '../../lib/payments';
import { Badge, Button, Callout, EmptyState, PageLoading } from '../../components/ui';

/** 浏览器从渠道回跳后的落地页：主动确认一次，再展示服务端订单状态。 */
export function PayResultPage() {
  const t = useT();
  useTitle(t('支付结果'));
  const backend = useBackend();
  const [params] = useSearchParams();
  const orderId = params.get('order') ?? '';
  const [status, setStatus] = useState<'loading' | 'paid' | 'pending' | 'error'>('loading');
  const [message, setMessage] = useState('');
  const [amount, setAmount] = useState('');

  const check = useCallback(async () => {
    if (!orderId || typeof backend.confirmPayment !== 'function') {
      setStatus('error');
      setMessage(t('缺少订单信息。'));
      return;
    }
    try {
      const order = await backend.confirmPayment(orderId);
      setAmount(formatMoney(order.amount_minor, order.currency));
      if (order.status === 'paid') {
        setStatus('paid');
        return;
      }
      setStatus('pending');
      setMessage(orderStatusLabel(order.status));
    } catch (err) {
      setStatus('error');
      setMessage(errorText(err));
    }
  }, [backend, orderId, t]);

  useEffect(() => {
    void check();
  }, [check]);

  if (status === 'loading') return <PageLoading label={t('正在确认支付')} />;

  return (
    <div className="shell shell-narrow">
      {status === 'paid' ? (
        <EmptyState
          icon="check-circle"
          title={t('支付成功')}
          body={t('已到账 {amount}。', { amount })}
          action={
            <div className="row gap-8">
              <Link to="/me/wallet" className="btn btn-primary btn-sm">
                {t('查看余额')}
              </Link>
              <Link to="/vip" className="btn btn-secondary btn-sm">
                {t('会员中心')}
              </Link>
            </div>
          }
        />
      ) : status === 'pending' ? (
        <EmptyState
          icon="clock"
          title={t('支付结果待确认')}
          body={t('渠道尚未确认到账（当前状态：{status}）。稍后刷新即可，不要重复支付。', {
            status: message,
          })}
          action={
            <div className="row gap-8">
              <Button size="sm" onClick={() => void check()}>
                {t('再查一次')}
              </Button>
              <Link to="/me/wallet" className="btn btn-secondary btn-sm">
                {t('查看余额')}
              </Link>
            </div>
          }
        />
      ) : (
        <EmptyState
          icon="alert"
          title={t('无法确认支付结果')}
          body={message}
          action={
            <Link to="/me/wallet" className="btn btn-secondary btn-sm">
              {t('返回余额')}
            </Link>
          }
        />
      )}
      <div style={{ marginTop: 16 }}>
        <Callout tone="info" icon="info">
          {t('订单状态以服务端为准；渠道回跳参数不会被当作支付依据。')}
        </Callout>
      </div>
      <p className="tiny faint" style={{ textAlign: 'center', marginTop: 12 }}>
        <Badge>{orderId.slice(0, 12)}</Badge>
      </p>
    </div>
  );
}
