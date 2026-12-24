import { useCallback, useEffect, useRef, useState } from 'react';
import type { PaymentOrder, PaymentProviderId } from '../../types';
import { useBackend } from '../../lib/backend';
import { useAuth } from '../../lib/session';
import { useTitle } from '../../lib/hooks';
import { useToast } from '../../lib/toast';
import { errorText, useT } from '../../lib/i18n';
import { formatDateTime } from '../../lib/format';
import { formatMoney, orderStatusLabel, parseMoneyInput, providerLabel } from '../../lib/payments';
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
} from '../../components/ui';
import { Icon } from '../../components/Icon';
import { RoleGate } from '../../components/Guards';

const ORDER_STATUSES: PaymentOrder['status'][] = [
  'pending',
  'paid',
  'partially_refunded',
  'refunded',
  'disputed',
  'failed',
  'expired',
  'review',
  'cancelled',
];

type OrderAction = 'manual' | 'retry' | 'cancel';

/** 待支付 / 待人工确认 / 已过期但没有到账的订单才允许执行人工处理。 */
function isOperableOrder(order: PaymentOrder): boolean {
  return order.status === 'pending' || order.status === 'review' || order.status === 'expired';
}

/**
 * 「支付与订单 → 订单」：订单列表、人工确认、重查渠道与发起退款 / 登记拒付。
 *
 * 这些操作原先在「站点设置 → 支付设置」的订单页签里；拆出后本页自行加载订单与
 * 维护筛选、分页游标和弹窗状态，不再订阅设置页的自动保存状态。
 */
export function PaymentsOrdersPage() {
  return (
    <RoleGate capability="manage_site" need="站点管理员">
      <PaymentsOrdersInner />
    </RoleGate>
  );
}

function PaymentsOrdersInner() {
  const t = useT();
  useTitle(t('订单'));
  const backend = useBackend();
  const { me } = useAuth();
  const toast = useToast();
  const siteId = me?.site_id ?? '';
  const [orders, setOrders] = useState<PaymentOrder[]>([]);
  const [orderCursor, setOrderCursor] = useState('');
  const [orderStatus, setOrderStatus] = useState('');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const requestRef = useRef(0);
  const [orderActions, setOrderActions] = useState<Record<string, OrderAction | ''>>({});
  const [actionConfirm, setActionConfirm] = useState<{ order: PaymentOrder; action: OrderAction } | null>(null);
  const [manualTarget, setManualTarget] = useState<PaymentOrder | null>(null);
  const [manualNote, setManualNote] = useState('');
  const [refundTarget, setRefundTarget] = useState<PaymentOrder | null>(null);
  const [refundAmount, setRefundAmount] = useState('');
  const [refundReason, setRefundReason] = useState('');
  const [refundNote, setRefundNote] = useState('');
  const [disputeTarget, setDisputeTarget] = useState<PaymentOrder | null>(null);
  const [disputeReason, setDisputeReason] = useState('');
  const [disputeNote, setDisputeNote] = useState('');

  const loadOrders = useCallback(
    async (cursor = '') => {
      if (!siteId || typeof backend.adminPaymentOrders !== 'function') {
        setError(t('当前后端未启用支付模块。'));
        setLoading(false);
        return;
      }
      // 切换筛选或连续点击「加载更多」时，旧的响应可能晚到；用序号丢弃过期结果。
      const seq = ++requestRef.current;
      if (!cursor) setLoading(true);
      setError('');
      try {
        const page = await backend.adminPaymentOrders(siteId, {
          status: orderStatus || undefined,
          limit: 30,
          cursor: cursor || undefined,
        });
        if (seq !== requestRef.current) return;
        setOrders((previous) => (cursor ? [...previous, ...page.items] : page.items));
        // 重新载入整页（筛选、刷新或操作后）时收起行内尚未确认的操作选择。
        if (!cursor) setOrderActions({});
        setOrderCursor(page.next_cursor ?? '');
      } catch (err) {
        if (seq !== requestRef.current) return;
        const message = errorText(err);
        setError(message);
        toast.push('error', t('无法读取订单'), message);
      } finally {
        if (seq === requestRef.current) setLoading(false);
      }
    },
    [backend, orderStatus, siteId, t, toast],
  );

  useEffect(() => {
    void loadOrders();
  }, [loadOrders]);

  const clearOrderAction = (orderId: string) => {
    setOrderActions((previous) => (previous[orderId] ? { ...previous, [orderId]: '' } : previous));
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
      clearOrderAction(manualTarget.id);
      setManualTarget(null);
      setManualNote('');
      void loadOrders();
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
      clearOrderAction(order.id);
      toast.push('ok', t('已重新查询渠道'));
      void loadOrders();
    } catch (err) {
      toast.push('error', t('查询失败'), errorText(err));
    } finally {
      setBusy(false);
    }
  };

  const cancelOrder = async (order: PaymentOrder) => {
    if (!siteId) return;
    if (typeof backend.cancelPaymentOrder !== 'function') {
      toast.push('error', t('取消失败'), t('当前后端不支持取消订单'));
      return;
    }
    setBusy(true);
    try {
      await backend.cancelPaymentOrder(siteId, order.id);
      clearOrderAction(order.id);
      toast.push('ok', t('订单已取消'));
      void loadOrders();
    } catch (err) {
      toast.push('error', t('取消失败'), errorText(err));
    } finally {
      setBusy(false);
    }
  };

  /** 警告弹窗里点「确定」后才真正分派到对应操作；点「取消」只关闭弹窗。 */
  const confirmOrderAction = async () => {
    if (!actionConfirm || busy) return;
    const { order, action } = actionConfirm;
    setActionConfirm(null);
    if (action === 'manual') {
      clearOrderAction(order.id);
      setManualTarget(order);
      setManualNote('');
      return;
    }
    if (action === 'retry') {
      await retryOrder(order);
      return;
    }
    await cancelOrder(order);
  };

  const actionLabel = (action: OrderAction): string => {
    if (action === 'manual') return t('人工确认');
    if (action === 'retry') return t('重查');
    return t('取消订单');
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
    } catch (err) {
      toast.push('error', t('拒付登记失败'), errorText(err));
    } finally {
      setBusy(false);
    }
  };

  if (loading && orders.length === 0 && !error) {
    return <PageLoading label={t('正在载入订单')} />;
  }
  if (error && orders.length === 0) {
    return (
      <div className="shell shell-narrow">
        <EmptyState icon="credit-card" title={t('无法读取订单')} body={error} />
      </div>
    );
  }

  return (
    <div className="admin-page payments-page">
      <header className="admin-page-head">
        <div>
          <p className="eyebrow">Payments</p>
          <h1>{t('订单')}</h1>
          <p className="muted">{t('Epay 没有可靠查单接口，未到账的订单可以人工确认。')}</p>
        </div>
        <div className="row gap-8" style={{ flexWrap: 'wrap' }}>
          <Button variant="secondary" onClick={() => void loadOrders()}>
            <Icon name="refresh" size={15} /> {t('刷新')}
          </Button>
        </div>
      </header>

      {error ? (
        <div className="mb-16">
          <Callout tone="danger" icon="alert">
            {error}
          </Callout>
        </div>
      ) : null}

      <section className="panel">
        <div className="panel-body">
          <div className="row gap-8 mb-16" style={{ flexWrap: 'wrap' }}>
            <Select
              aria-label={t('订单状态')}
              value={orderStatus}
              onChange={(event) => setOrderStatus(event.target.value)}
            >
              <option value="">{t('全部状态')}</option>
              {ORDER_STATUSES.map((status) => (
                <option key={status} value={status}>
                  {orderStatusLabel(status)}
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
                      <td>
                        {order.provider === 'balance'
                          ? t('余额')
                          : providerLabel(order.provider as PaymentProviderId)}
                      </td>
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
                        {isOperableOrder(order) ? (
                          <div className="order-action-cell">
                            <Select
                              aria-label={t('订单操作')}
                              value={orderActions[order.id] ?? ''}
                              disabled={busy}
                              onChange={(event) =>
                                setOrderActions((previous) => ({
                                  ...previous,
                                  [order.id]: event.target.value as OrderAction | '',
                                }))
                              }
                            >
                              <option value="">{t('选择操作')}</option>
                              <option value="manual">{t('人工确认')}</option>
                              <option value="retry">{t('重查')}</option>
                              <option value="cancel">{t('取消订单')}</option>
                            </Select>
                            {orderActions[order.id] ? (
                              <>
                                <Button
                                  size="sm"
                                  disabled={busy}
                                  onClick={() =>
                                    setActionConfirm({
                                      order,
                                      action: orderActions[order.id] as OrderAction,
                                    })
                                  }
                                >
                                  {t('确定')}
                                </Button>
                                <Button
                                  size="sm"
                                  variant="secondary"
                                  disabled={busy}
                                  onClick={() => clearOrderAction(order.id)}
                                >
                                  {t('取消')}
                                </Button>
                              </>
                            ) : null}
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

      <Modal
        open={actionConfirm !== null}
        title={t('你确定执行该操作吗？')}
        width={420}
        onClose={() => setActionConfirm(null)}
        footer={
          <div className="row gap-8">
            <Button variant="secondary" onClick={() => setActionConfirm(null)}>
              {t('取消')}
            </Button>
            <Button loading={busy} onClick={() => void confirmOrderAction()}>
              {t('确定')}
            </Button>
          </div>
        }
      >
        {actionConfirm ? (
          <p className="muted">
            {actionConfirm.order.out_trade_no} · {actionLabel(actionConfirm.action)}
          </p>
        ) : null}
      </Modal>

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
          <p className="muted">{t('只在渠道后台已确认到账时使用。备注会写入审计日志。')}</p>
          <Field label={t('备注')}>
            <Input value={manualNote} maxLength={500} onChange={(event) => setManualNote(event.target.value)} />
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
                ? ` · ${t('已退 {amount}', {
                    amount: formatMoney(refundTarget.refunded_minor ?? 0, refundTarget.currency),
                  })}`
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
    </div>
  );
}
