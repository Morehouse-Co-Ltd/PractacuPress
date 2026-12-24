import { useEffect, useMemo, useRef, useState } from 'react';
import type { PaymentOrder } from '../types';
import { useBackend } from '../lib/backend';
import { errorText, useT } from '../lib/i18n';
import { formatMoney, providerLabel } from '../lib/payments';
import { Button, Callout, Field, Input, Modal } from './ui';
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
  const [faceCode, setFaceCode] = useState('');
  const [faceSubmitted, setFaceSubmitted] = useState(false);
  const formRef = useRef<HTMLFormElement | null>(null);
  const lastWeChatH5RedirectRef = useRef<string>('');
  const payload = order?.payment;

  useEffect(() => {
    setFaceCode('');
    setFaceSubmitted(false);
  }, [order?.id]);

  function invokeWeixin() {
    if (!order || !payload || payload.kind !== 'wechat_jsapi' || !payload.fields) return;
    setError('');
    const win = window as unknown as {
      WeixinJSBridge?: {
        invoke: (
          api: string,
          params: Record<string, string>,
          callback: (result: { err_msg?: string }) => void,
        ) => void;
      };
    };
    const checkResult = (result: { err_msg?: string }) => {
      setChecking(true);
      const confirm = backend.confirmPayment;
      if (typeof confirm !== 'function') {
        setChecking(false);
        setError(t('支付结果待确认，请稍候或点击“我已完成支付”重新确认。'));
        return;
      }
      void confirm(order.id).then((current) => {
        if (current?.status === 'paid') {
          onPaid();
          return;
        }
        if (result.err_msg === 'get_brand_wcpay_request:cancel') {
          setError(t('已取消支付。'));
        } else if (result.err_msg === 'get_brand_wcpay_request:ok') {
          setError(t('支付结果待确认，请稍候或点击“我已完成支付”重新确认。'));
        } else {
          setError(t('微信支付未完成，请重试。'));
        }
      }).catch((err) => {
        setError(errorText(err));
      }).finally(() => setChecking(false));
    };
    const run = () => {
      const bridge = win.WeixinJSBridge;
      if (!bridge) {
        setError(t('请在微信中打开本页后再使用微信支付。'));
        return;
      }
      bridge.invoke('getBrandWCPayRequest', payload.fields!, (result) => {
        // The Mini Program bridge callback is only a client-side hint. The
        // official guide requires the merchant backend to query the order
        // before treating success or failure as final.
        checkResult(result);
      });
    };
    if (win.WeixinJSBridge) {
      run();
    } else {
      const readyTimeout = window.setTimeout(() => {
        if (!win.WeixinJSBridge) setError(t('请在微信中打开本页后再使用微信支付。'));
      }, 1000);
      document.addEventListener('WeixinJSBridgeReady', () => {
        window.clearTimeout(readyTimeout);
        run();
      }, { once: true });
    }
  }

  useEffect(() => {
    if (!order || !payload || payload.kind !== 'wechat_jsapi') return;
    const timer = window.setTimeout(() => invokeWeixin(), 150);
    return () => window.clearTimeout(timer);
    // The payment payload is immutable for one order; rerun only around a new one.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [order?.id, payload?.kind]);

  /**
   * 支付宝小程序 JSAPI 支付：服务端用 alipay.trade.create 取到 trade_no，前端按
   * 官方 my.tradePay 文档把 trade_no 作为 tradeNO 传入。结果码（包括 9000）只是
   * 客户端提示，必须重新向后端查单，不能直接当作支付成功。
   */
  function invokeAlipay() {
    if (!order || !payload || payload.kind !== 'alipay_jsapi' || !payload.value) return;
    const tradeNo = payload.value;
    type AlipayResult = { resultCode?: string };
    const win = window as unknown as {
      my?: { tradePay?: (options: { tradeNO: string }, callback: (result: AlipayResult) => void) => void };
    };
    const onResult = (result: AlipayResult) => {
      setChecking(true);
      const confirm = backend.confirmPayment;
      if (typeof confirm !== 'function') {
        setChecking(false);
        setError(t('支付结果待确认，请稍候或点击“我已完成支付”重新确认。'));
        return;
      }
      void confirm(order.id).then((current) => {
        if (current?.status === 'paid') {
          onPaid();
          return;
        }
        const code = result?.resultCode;
        if (code === '6001') {
          setError(t('已取消支付。'));
        } else if (code === '9000' || code === '8000' || code === '6004') {
          setError(t('支付结果待确认，请稍候或点击“我已完成支付”重新确认。'));
        } else {
          setError(t('支付宝支付未完成，请重试。'));
        }
      }).catch((err) => {
        setError(errorText(err));
      }).finally(() => setChecking(false));
    };
    if (!win.my?.tradePay) {
      setError(t('请在支付宝小程序中打开本页后再使用 JSAPI 支付。'));
      return;
    }
    win.my.tradePay({ tradeNO: tradeNo }, onResult);
  }

  useEffect(() => {
    if (!order || !payload || payload.kind !== 'alipay_jsapi') return;
    const timer = window.setTimeout(() => invokeAlipay(), 150);
    return () => window.clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [order?.id, payload?.kind]);

  async function submitAlipayFace() {
    if (!order || !payload || payload.kind !== 'alipay_face' || faceSubmitted) return;
    const authCode = faceCode.replace(/\s+/g, '');
    if (!authCode) {
      setError(t('请输入支付宝付款码。'));
      return;
    }
    if (typeof backend.submitAlipayFaceCode !== 'function') {
      setError(t('当前后端不支持支付宝当面付。'));
      return;
    }
    setChecking(true);
    setError('');
    try {
      const current = await backend.submitAlipayFaceCode(order.id, authCode);
      setFaceCode('');
      if (current.status === 'paid') {
        onPaid();
        return;
      }
      if (current.status === 'expired' || current.status === 'failed' || current.status === 'cancelled') {
        setError(t('订单已结束，请重新发起支付。'));
        return;
      }
      setFaceSubmitted(true);
    } catch (err) {
      setError(errorText(err));
    } finally {
      setChecking(false);
    }
  }

  // 付款码提交成功后按支付宝当面付接入要求查单 30 秒（间隔 3 秒）。
  useEffect(() => {
    if (!order || payload?.kind !== 'alipay_face' || !faceSubmitted) return;
    let cancelled = false;
    let attempts = 0;
    let timer: number | null = null;
    const stop = () => {
      cancelled = true;
      if (timer !== null) {
        window.clearInterval(timer);
        timer = null;
      }
    };
    const tick = async () => {
      if (cancelled) return;
      attempts += 1;
      try {
        const current = await backend.confirmPayment?.(order.id);
        if (cancelled) return;
        if (current?.status === 'paid') {
          stop();
          onPaid();
          return;
        }
        if (current && (current.status === 'expired' || current.status === 'failed' || current.status === 'cancelled')) {
          stop();
          setError(t('订单已结束，请重新发起支付。'));
          return;
        }
      } catch {
        // 单次查询失败不终止轮询；结果仍以服务端后续查询为准。
      }
      if (attempts >= 10) {
        stop();
        if (typeof backend.cancelAlipayFacePayment === 'function') {
          try {
            const current = await backend.cancelAlipayFacePayment(order.id);
            if (current?.status === 'paid') {
              onPaid();
              return;
            }
            if (current?.status === 'cancelled') {
              setError(t('付款超时，本次付款已撤销，请重新发起支付。'));
              return;
            }
          } catch (err) {
            setError(errorText(err));
            return;
          }
        }
        setError(t('支付结果暂时无法确认，请稍后点击“我已完成支付”重新查询。'));
      }
    };
    timer = window.setInterval(() => void tick(), 3000);
    return stop;
  }, [backend, onPaid, order, payload?.kind, faceSubmitted, t]);

  // WeChat H5 returns an h5_url that is valid for only five minutes. Jump to
  // it as soon as the new order is shown instead of waiting for an extra
  // click; the fallback button below stays available for blocked navigations.
  const wechatH5RedirectURL =
    order?.provider === 'wechat' && payload?.kind === 'redirect' ? payload.url ?? '' : '';
  useEffect(() => {
    if (!order || !wechatH5RedirectURL || lastWeChatH5RedirectRef.current === order.id) return;
    lastWeChatH5RedirectRef.current = order.id;
    window.location.assign(wechatH5RedirectURL);
  }, [order, wechatH5RedirectURL]);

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
          {!(payload?.kind === 'alipay_face' && !faceSubmitted) ? (
            <Button variant="quiet" loading={checking} onClick={() => void checkNow()}>
              {t('我已完成支付')}
            </Button>
          ) : null}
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
            <p className="muted tiny">{t('请使用微信“扫一扫”扫码完成支付（不支持长按识别或从相册识别二维码）；本页会自动确认。')}</p>
          </div>
        ) : null}
        {payload?.kind === 'alipay_face' ? (
          <div className="form-stack">
            <Callout tone="info" icon="info">
              {t('请顾客打开支付宝出示付款码，由收银员使用扫码枪扫描，或手动输入付款码数字。')}
            </Callout>
            <Field
              label={t('支付宝付款码')}
              hint={t('付款码仅限单次使用并会自动刷新，请让顾客在手机上完成密码确认。')}
            >
              <Input
                value={faceCode}
                onChange={(event) => setFaceCode(event.target.value)}
                onKeyDown={(event) => {
                  if (event.key === 'Enter') {
                    event.preventDefault();
                    void submitAlipayFace();
                  }
                }}
                placeholder={t('扫码或输入支付宝付款码')}
                inputMode="numeric"
                autoComplete="off"
                autoFocus
                disabled={checking || faceSubmitted}
              />
            </Field>
            <Button loading={checking} disabled={faceSubmitted} onClick={() => void submitAlipayFace()}>
              {faceSubmitted ? t('等待付款结果') : t('提交付款码')}
            </Button>
            {faceSubmitted ? (
              <Callout tone="info" icon="clock">
                {t('付款码已提交，请在手机上完成付款；系统正在查询支付结果。')}
              </Callout>
            ) : null}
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
        {payload?.kind === 'alipay_jsapi' ? (
          <div className="form-stack">
            <Callout tone="info">{t('在支付宝小程序内调起支付后请回到本页确认结果。')}</Callout>
            <Button onClick={invokeAlipay}>{t('重新调起支付宝支付')}</Button>
          </div>
        ) : null}
        {!payload ? <Callout tone="info">{t('订单已创建，请刷新订单状态或重新发起支付。')}</Callout> : null}
      </div>
    </Modal>
  );
}
