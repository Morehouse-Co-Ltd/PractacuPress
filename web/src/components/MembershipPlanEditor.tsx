import { useEffect, useState } from 'react';
import type { PaymentCurrency, VIPPlan } from '../types';
import { useT } from '../lib/i18n';
import { useToast } from '../lib/toast';
import {
  formatMoney,
  newVipPlanId,
  parseMoneyInput,
  safeVipColor,
  safeVipIcon,
  vipPlanName,
} from '../lib/payments';
import { Badge, Button, Field, Input, Toggle } from './ui';
import { Icon } from './Icon';

const EMPTY_PLAN: VIPPlan = {
  id: '',
  enabled: false,
  price_minor: 0,
  duration_days: 30,
  names: { 'zh-CN': '会员', en: 'Member' },
  icon: 'sparkle',
  color: '#8b5cf6',
};

const PLAN_COLORS = ['#8b5cf6', '#0ea5e9', '#f59e0b', '#10b981', '#ec4899'];

/**
 * 后台多会员方案编辑器。每个方案是一个独立可折叠面板；状态仍由父页面保存，
 * 所有改动通过 onChange 交给自动保存逻辑。
 */
export function MembershipPlanEditor({
  plans,
  currency,
  onChange,
}: {
  plans: VIPPlan[];
  currency: PaymentCurrency;
  onChange: (plans: VIPPlan[]) => void;
}) {
  const t = useT();
  const toast = useToast();
  const [openIds, setOpenIds] = useState<string[]>(() => {
    const firstID = plans[0]?.id;
    return firstID ? [firstID] : [];
  });

  useEffect(() => {
    if (!plans.length) return;
    if (!openIds.some((id) => plans.some((plan) => plan.id === id))) {
      setOpenIds([plans[0]?.id ?? '']);
    }
  }, [plans, openIds]);

  const update = (index: number, patch: Partial<VIPPlan>) => {
    onChange(plans.map((plan, planIndex) => (planIndex === index ? { ...plan, ...patch } : plan)));
  };

  const toggleOpen = (id: string) => {
    setOpenIds((current) =>
      current.includes(id) ? current.filter((item) => item !== id) : [...current, id],
    );
  };

  const addPlan = () => {
    if (plans.length >= 12) {
      toast.push('error', t('最多设置 12 个会员方案'));
      return;
    }
    const index = plans.length + 1;
    const id = newVipPlanId();
    const plan: VIPPlan = {
      ...EMPTY_PLAN,
      id,
      names: { 'zh-CN': t('新会员方案 {n}', { n: index }), en: `Plan ${index}` },
      color: PLAN_COLORS[(index - 1) % PLAN_COLORS.length],
    };
    onChange([...plans, plan]);
    setOpenIds([id]);
  };

  const removePlan = (index: number) => {
    const removed = plans[index];
    if (plans.length <= 1) {
      // 后端总是至少保留一个（兼容旧版单方案）配置。删除最后一个方案时，换成
      // 一个干净的未启用方案，用户可以继续重命名或重新添加。
      const id = newVipPlanId();
      onChange([{ ...EMPTY_PLAN, id, names: { 'zh-CN': t('新会员方案 {n}', { n: 1 }), en: 'Plan 1' } }]);
      setOpenIds([id]);
      return;
    }
    onChange(plans.filter((_, planIndex) => planIndex !== index));
    if (removed?.id) {
      setOpenIds((current) => current.filter((id) => id !== removed.id));
    }
  };

  return (
    <div className="vip-plan-editor-list">
      {plans.map((plan, index) => {
        const id = plan.id ?? `vip-${index + 1}`;
        const open = openIds.includes(id);
        return (
          <section
            className={`vip-plan-accordion${open ? ' is-open' : ''}${plan.enabled ? '' : ' is-disabled'}`}
            key={id}
          >
            <div className="vip-plan-accordion-head">
              <button
                type="button"
                className="vip-plan-accordion-toggle"
                aria-expanded={open}
                aria-controls={`vip-plan-body-${id}`}
                onClick={() => toggleOpen(id)}
              >
                <span className="vip-plan-accordion-chevron">
                  <Icon name={open ? 'chevron-down' : 'chevron-right'} size={16} />
                </span>
                <span className="vip-plan-editor-icon" style={{ color: safeVipColor(plan.color) }}>
                  <Icon name={safeVipIcon(plan.icon) as never} size={18} />
                </span>
                <span className="vip-plan-accordion-copy">
                  <strong style={{ color: safeVipColor(plan.color) }}>
                    {vipPlanName(plan) || t('未命名方案')}
                  </strong>
                  <span className="tiny faint">
                    {formatMoney(plan.price_minor, currency)} · {t('{days} 天', { days: plan.duration_days })}
                  </span>
                </span>
              </button>
              <div className="vip-plan-accordion-actions">
                <Badge tone={plan.enabled ? 'ok' : 'neutral'}>
                  {plan.enabled ? t('已启用') : t('未启用')}
                </Badge>
                <Toggle
                  checked={plan.enabled}
                  onChange={(checked) => update(index, { enabled: checked })}
                  label={plan.enabled ? t('已启用') : t('未启用')}
                />
                <Button variant="quiet" size="sm" onClick={() => removePlan(index)}>
                  <Icon name="trash" size={14} /> {t('删除')}
                </Button>
              </div>
            </div>

            {open ? (
              <div className="vip-plan-accordion-body" id={`vip-plan-body-${id}`}>
                <div className="form-grid">
                  <Field label={t('价格')}>
                    <Input
                      value={String(plan.price_minor / 10 ** (currency === 'JPY' ? 0 : 2))}
                      onChange={(event) => {
                        const parsed = parseMoneyInput(event.target.value, currency);
                        if (parsed !== null) update(index, { price_minor: parsed });
                      }}
                    />
                  </Field>
                  <Field label={t('时长（天）')}>
                    <Input
                      type="number"
                      min={1}
                      max={3650}
                      value={String(plan.duration_days)}
                      onChange={(event) =>
                        update(index, { duration_days: Number(event.target.value) || 1 })
                      }
                    />
                  </Field>
                  <Field label={t('中文名称')}>
                    <Input
                      value={plan.names['zh-CN'] ?? ''}
                      maxLength={40}
                      onChange={(event) => update(index, { names: { ...plan.names, 'zh-CN': event.target.value } })}
                    />
                  </Field>
                  <Field label={t('英文名称')}>
                    <Input
                      value={plan.names.en ?? ''}
                      maxLength={40}
                      onChange={(event) => update(index, { names: { ...plan.names, en: event.target.value } })}
                    />
                  </Field>
                  <Field label={t('图标')} hint={t('图标名，例如 sparkle、credit-card。')}>
                    <Input
                      value={plan.icon}
                      maxLength={32}
                      onChange={(event) => update(index, { icon: event.target.value })}
                    />
                  </Field>
                  <Field label={t('字体颜色')}>
                    <input
                      type="color"
                      className="input"
                      value={safeVipColor(plan.color)}
                      onChange={(event) => update(index, { color: event.target.value })}
                    />
                  </Field>
                </div>
                <div className="pay-vip-preview">
                  <span style={{ color: safeVipColor(plan.color) }}>
                    <Icon name={safeVipIcon(plan.icon) as never} size={16} /> {vipPlanName(plan)}
                  </span>
                  <span className="faint">
                    {formatMoney(plan.price_minor, currency)} · {t('{days} 天', { days: plan.duration_days })}
                  </span>
                </div>
                <span className="tiny faint vip-plan-id">#{id}</span>
              </div>
            ) : null}
          </section>
        );
      })}
      <Button variant="secondary" size="sm" onClick={addPlan}>
        <Icon name="plus" size={15} /> {t('新增方案')}
      </Button>
    </div>
  );
}
