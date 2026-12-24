import { useCallback, useEffect, useRef, useState } from 'react';
import type { PaymentDispute, PaymentRefund } from '../../types';
import { useBackend } from '../../lib/backend';
import { useAuth } from '../../lib/session';
import { useTitle } from '../../lib/hooks';
import { useToast } from '../../lib/toast';
import { errorText, useT } from '../../lib/i18n';
import { formatDateTime } from '../../lib/format';
import { formatMoney, providerLabel } from '../../lib/payments';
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

/**
 * 「支付与订单 → 退款与拒付」：退款记录、拒付记录与拒付处理状态。
 *
 * 退款 / 拒付的发起仍在订单页完成，本页只负责查看与更新拒付处理结果，
 * 因此只读取退款与拒付两个列表，不再加载整套支付设置。
 */
export function PaymentsAfterSalesPage() {
  return (
    <RoleGate capability="manage_site" need="站点管理员">
      <PaymentsAfterSalesInner />
    </RoleGate>
  );
}

const DISPUTE_STATUSES = ['needs_response', 'under_review', 'won', 'lost', 'closed'];

function PaymentsAfterSalesInner() {
  const t = useT();
  useTitle(t('退款与拒付'));
  const backend = useBackend();
  const { me } = useAuth();
  const toast = useToast();
  const siteId = me?.site_id ?? '';
  const [refunds, setRefunds] = useState<PaymentRefund[]>([]);
  const [disputes, setDisputes] = useState<PaymentDispute[]>([]);
  const [loaded, setLoaded] = useState(false);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  const [resolveTarget, setResolveTarget] = useState<PaymentDispute | null>(null);
  const [resolveStatus, setResolveStatus] = useState('under_review');
  const [resolveNote, setResolveNote] = useState('');
  const requestRef = useRef(0);

  const loadAfterSales = useCallback(async () => {
    if (!siteId) {
      setLoaded(true);
      return;
    }
    if (
      typeof backend.adminPaymentRefunds !== 'function' &&
      typeof backend.adminPaymentDisputes !== 'function'
    ) {
      setError(t('当前后端未启用支付模块。'));
      setLoaded(true);
      return;
    }
    const seq = ++requestRef.current;
    setError('');
    try {
      const [refundPage, disputePage] = await Promise.all([
        backend.adminPaymentRefunds?.(siteId) ?? Promise.resolve({ items: [] }),
        backend.adminPaymentDisputes?.(siteId) ?? Promise.resolve({ items: [] }),
      ]);
      if (seq !== requestRef.current) return;
      setRefunds(refundPage.items ?? []);
      setDisputes(disputePage.items ?? []);
    } catch (err) {
      if (seq !== requestRef.current) return;
      const message = errorText(err);
      setError(message);
      toast.push('error', t('无法读取退款与拒付记录'), message);
    } finally {
      if (seq === requestRef.current) setLoaded(true);
    }
  }, [backend, siteId, t, toast]);

  useEffect(() => {
    void loadAfterSales();
  }, [loadAfterSales]);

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
    } catch (err) {
      toast.push('error', t('更新失败'), errorText(err));
    } finally {
      setBusy(false);
    }
  };

  if (!loaded) return <PageLoading label={t('正在载入退款与拒付记录')} />;
  if (error && refunds.length === 0 && disputes.length === 0) {
    return (
      <div className="shell shell-narrow">
        <EmptyState icon="credit-card" title={t('无法读取退款与拒付记录')} body={error} />
      </div>
    );
  }

  return (
    <div className="admin-page payments-page">
      <header className="admin-page-head">
        <div>
          <p className="eyebrow">Payments</p>
          <h1>{t('退款与拒付')}</h1>
          <p className="muted">{t('查看退款记录与拒付处理进度。')}</p>
        </div>
        <div className="row gap-8" style={{ flexWrap: 'wrap' }}>
          <Button variant="secondary" onClick={() => void loadAfterSales()}>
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
              <EmptyState
                icon="shield"
                title={t('还没有拒付记录')}
                body={t('渠道拒付通知或人工登记的拒付会出现在这里。')}
              />
            )}
          </div>
        </section>
      </div>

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
              {DISPUTE_STATUSES.map((status) => (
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
