import { useEffect, useMemo, useRef, useState } from 'react';
import type { PaymentOrder } from '../types';
import { useBackend } from '../lib/backend';
import { errorText, useT } from '../lib/i18n';
import { formatMoney, providerLabel } from '../lib/payments';
import { Button, Callout, Modal } from './ui';
import { QrCode } from './QrCode';

/**
 * 渠道支付弹窗：把后端返回的 redirect / qr / form 载荷变成一次浏览器动作。
 *
 * 订单状态仍以服务端为准：二维码与表单都在轮询 `paymentOrder`，只有服务端确认
 * `paid` 后父组件才刷新。这里不解析任何渠道返回值。
 */
export function PaymentCheckout({
  order,
  onClose,
  onPaid,
}: {
  order: PaymentOrder | null;
  onClose: () => void;
  onPaid: () => void;
}) {
  const t = useT();
  const backend = useBackend();
  const [error, setError] = useState('');
  const [checking, setChecking] = useState(false);
  const formRef = useRef<HTMLFormElement | null>(null);
  const payload = order?.payment;

  function invokeWeixin() {
    if (!order || !payload || payload.kind !== 'wechat_jsapi' || !payload.fields) return;
    const win = window as unknown as {
      WeixinJSBridge?: {
        invoke: (
          api: string,
          params: Record<string, string>,
          callback: (result: { err_msg?: string }) => void,
        ) => void;
      };
    };
    const run = () => {
      const bridge = win.WeixinJSBridge;
      if (!bridge) {
        setError(t('请在微信中打开本页后再使用微信支付。'));
        return;
      }
      bridge.invoke('getBrandWCPayRequest', payload.fields!, (result) => {
        if (result.err_msg === 'get_brand_wcpay_request:ok') {
          setChecking(true);
          void backend.confirmPayment?.(order.id).then((current) => {
            if (current?.status === 'paid') onPaid();
          }).catch(() => undefined).finally(() => setChecking(false));
        } else if (result.err_msg === 'get_brand_wcpay_request:cancel') {
          setError(t('已取消支付。'));
        } else {
          setError(t('微信支付未完成，请重试。'));
        }
      });
    };
    if (win.WeixinJSBridge) {
      run();
    } else {
      document.addEventListener('WeixinJSBridgeReady', run, { once: true });
    }
  }

  useEffect(() => {
    if (!order || !payload || payload.kind !== 'wechat_jsapi') return;
    const timer = window.setTimeout(() => invokeWeixin(), 150);
    return () => window.clearTimeout(timer);
    // The payment payload is immutable for one order; rerun only around a new one.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [order?.id, payload?.kind]);

  const formFields = useMemo(
    () => (payload?.kind === 'form' ? Object.entries(payload.fields ?? {}) : []),
    [payload],
  );

  useEffect(() => {
    if (!order || !payload || payload.kind === 'redirect' || payload.kind === 'form') return;
    let cancelled = false;
    const tick = async () => {
      try {
        const current = await backend.paymentOrder?.(order.id);
        if (cancelled || !current) return;
        if (current.status === 'paid') {
          onPaid();
          return;
        }
        if (current.status === 'expired' || current.status === 'failed' || current.status === 'cancelled') {
          setError(t('订单已结束，请重新发起支付。'));
          return;
        }
      } catch {
        // 轮询失败不结束支付；下一轮继续。
      }
    };
    void tick();
    const timer = window.setInterval(() => void tick(), 3000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [backend, onPaid, order, payload, t]);

  const submitForm = () => {
    const form = formRef.current;
    if (!form || !payload) return;
    form.submit();
  };

  const checkNow = async () => {
    if (!order) return;
    setChecking(true);
    setError('');
    try {
      const current = await backend.confirmPayment?.(order.id);
      if (current?.status === 'paid') {
        onPaid();
        return;
      }
      if (current?.status === 'expired') {
        setError(t('订单已过期，请重新发起支付。'));
      }
    } catch (err) {
      setError(errorText(err));
    } finally {
      setChecking(false);
    }
  };

  return (
    <Modal
      open={order !== null}
      title={order ? t('支付 {amount}', { amount: formatMoney(order.amount_minor, order.currency) }) : t('支付')}
      onClose={onClose}
      footer={
        <div className="row gap-8">
          <Button variant="secondary" onClick={onClose}>
            {t('稍后支付')}
          </Button>
          <Button variant="quiet" loading={checking} onClick={() => void checkNow()}>
            {t('我已完成支付')}
          </Button>
        </div>
      }
    >
      <div className="form-stack">
        {order ? (
          <p className="muted">
            {order.provider === 'balance' ? t('余额支付') : providerLabel(order.provider as never)}
            {' · '}
            {order.status}
          </p>
        ) : null}
        {error ? (
          <Callout tone="danger" icon="alert">
            {error}
          </Callout>
        ) : null}
        {payload?.kind === 'qr' && payload.value ? (
          <div className="pay-qr">
            <QrCode value={payload.value} label={t('扫码支付')} />
            <p className="muted tiny">{t('请使用手机扫码完成支付；本页会自动确认。')}</p>
          </div>
        ) : null}
        {payload?.kind === 'redirect' && payload.url ? (
          <div className="form-stack">
            <p className="muted">{t('即将跳转到支付渠道完成付款。')}</p>
            <Button onClick={() => window.location.assign(payload.url!)}>{t('前往支付')}</Button>
          </div>
        ) : null}
        {payload?.kind === 'form' && payload.action ? (
          <div className="form-stack">
            <form ref={formRef} action={payload.action} method={payload.method ?? 'POST'} target="_self" style={{ display: 'none' }}>
              {formFields.map(([key, value]) => (
                <input key={key} type="hidden" name={key} value={value} />
              ))}
            </form>
            <Button onClick={submitForm}>{t('前往支付')}</Button>
          </div>
        ) : null}
        {payload?.kind === 'wechat_jsapi' ? (
          <div className="form-stack">
            <Callout tone="info">{t('在微信内调起支付后请回到本页确认结果。')}</Callout>
            <Button onClick={invokeWeixin}>{t('重新调起微信支付')}</Button>
          </div>
        ) : null}
        {!payload ? <Callout tone="info">{t('订单已创建，请刷新订单状态或重新发起支付。')}</Callout> : null}
      </div>
    </Modal>
  );
}
