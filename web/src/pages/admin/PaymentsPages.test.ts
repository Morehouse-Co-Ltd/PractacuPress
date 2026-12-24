import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, createElement, type ReactElement } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router-dom';
import type {
  AdminPaymentSettings,
  PaymentDispute,
  PaymentOrder,
  PaymentRefund,
  PaymentSettings,
  PaymentSummary,
} from '../../types';

/**
 * 支付后台拆分回归：概览 / 订单 / 退款与拒付离开「站点设置 → 支付设置」的页签，
 * 变成「支付与订单」分组下的三个独立页面；设置页只保留设置与会员资产。
 *
 * 会员方案也迁移成「用户 → 会员方案」页面，设置页不再渲染方案编辑器。
 *
 * 这里不渲染 AdminShell（导航由 AdminShell.test.ts 覆盖），而是直接用假后端
 * 渲染各个页面，确保每个页面仍然能独立取数并完成原有的关键操作。
 */

const mocks = vi.hoisted(() => ({
  push: vi.fn(),
  adminPaymentSettings: vi.fn(),
  adminPaymentSummary: vi.fn(),
  adminPaymentOrders: vi.fn(),
  markPaymentOrderPaid: vi.fn(),
  retryPaymentOrder: vi.fn(),
  cancelPaymentOrder: vi.fn(),
  adminRefundPaymentOrder: vi.fn(),
  adminPaymentRefunds: vi.fn(),
  adminPaymentDisputes: vi.fn(),
  adminOpenPaymentDispute: vi.fn(),
  adminResolvePaymentDispute: vi.fn(),
  adminMemberWallets: vi.fn(),
  adjustMemberWallet: vi.fn(),
  members: vi.fn(),
  savePaymentSettings: vi.fn(),
  upload: vi.fn(),
}));

vi.mock('../../lib/backend', () => ({
  useBackend: () => mocks,
}));

vi.mock('../../lib/session', () => ({
  useAuth: () => ({
    status: 'authenticated',
    me: {
      role: 'platform_admin',
      site_id: 'site-1',
      user: { id: 'u-admin', display_name: 'Admin', email: 'admin@example.com' },
    },
    site: { name: 'Test site', domain: 'example.test' },
  }),
}));

vi.mock('../../lib/usePermissions', () => ({
  usePermissions: () => ({ can: () => true, canRole: () => true, personal: false }),
}));

// useToast 在真实应用里返回稳定对象；测试桩也必须稳定，否则依赖 toast 的
// useCallback / useEffect 会在每次渲染后重新执行，造成测试里的无限取数循环。
vi.mock('../../lib/toast', () => {
  const api = { push: mocks.push };
  return { useToast: () => api };
});

import { PaymentsPage } from './Payments';
import { PaymentsOverviewPage } from './PaymentOverview';
import { PaymentsOrdersPage } from './PaymentOrders';
import { PaymentsAfterSalesPage } from './PaymentAfterSales';
import { PaymentsInterfacesPage } from './PaymentInterfaces';
import { MembershipPage } from './Membership';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const vipPlan = {
  id: 'vip-default',
  enabled: true,
  price_minor: 1000,
  duration_days: 30,
  names: { 'zh-CN': '月度会员', en: 'Monthly member' },
  icon: 'sparkle',
  color: '#8b5cf6',
};

const settings: PaymentSettings = {
  enabled: true,
  currency: 'CNY',
  wallet_enabled: true,
  points_enabled: true,
  points_per_unit: 1,
  recharge_min_minor: 100,
  recharge_max_minor: 500000,
  default_preview_percent: 30,
  attachments_locked: true,
  notify_base_url: '',
  vip: vipPlan,
  vip_plans: [vipPlan],
  providers: {},
};

const savedSettings: AdminPaymentSettings = {
  settings,
  revision: 4,
  secrets_configured: { 'stripe.secret_key': true },
};

const summary: PaymentSummary = {
  currency: 'CNY',
  paid_orders: 7,
  revenue_minor: 12345,
  active_vips: 2,
  wallet_balance_minor: 500,
  points_outstanding: 90,
  pending_orders: 1,
  review_orders: 3,
  refunded_minor: 200,
  open_disputes: 1,
};

const paidOrder: PaymentOrder = {
  id: 'ord-paid',
  out_trade_no: 'ORDER-PAID-1',
  provider: 'stripe',
  purpose: 'recharge',
  amount_minor: 1000,
  currency: 'CNY',
  status: 'paid',
  expires_at: '2026-12-23T00:00:00Z',
  paid_at: '2026-12-22T00:00:00Z',
  created_at: '2026-12-22T00:00:00Z',
};

const pendingOrder: PaymentOrder = {
  id: 'ord-pending',
  out_trade_no: 'ORDER-PENDING-2',
  provider: 'epay',
  purpose: 'article',
  target_id: 'article-1',
  amount_minor: 500,
  currency: 'CNY',
  status: 'pending',
  expires_at: '2026-12-23T00:00:00Z',
  created_at: '2026-12-22T01:00:00Z',
};

const refund: PaymentRefund = {
  id: 'rf-1',
  site_id: 'site-1',
  order_id: 'ord-paid',
  user_id: 'u-1',
  provider: 'stripe',
  amount_minor: 1000,
  currency: 'CNY',
  status: 'succeeded',
  reason: '重复支付',
  note: '',
  created_at: '2026-12-22T02:00:00Z',
  updated_at: '2026-12-22T02:00:00Z',
};

const dispute: PaymentDispute = {
  id: 'dp-1',
  site_id: 'site-1',
  order_id: 'ord-paid',
  user_id: 'u-1',
  provider: 'stripe',
  status: 'open',
  reason: '未经授权的交易',
  amount_minor: 1000,
  currency: 'CNY',
  note: '',
  created_at: '2026-12-22T03:00:00Z',
};

let container: HTMLDivElement;
let root: Root | null = null;

beforeEach(() => {
  vi.resetAllMocks();
  mocks.adminPaymentSettings.mockResolvedValue(savedSettings);
  mocks.adminPaymentSummary.mockResolvedValue(summary);
  mocks.adminPaymentOrders.mockResolvedValue({ items: [paidOrder, pendingOrder] });
  mocks.adminPaymentRefunds.mockResolvedValue({ items: [refund] });
  mocks.adminPaymentDisputes.mockResolvedValue({ items: [dispute] });
  mocks.adminMemberWallets.mockResolvedValue({ items: {} });
  mocks.members.mockResolvedValue([
    { user_id: 'u-1', display_name: 'Alice', email: 'alice@example.com' },
  ]);
  mocks.savePaymentSettings.mockResolvedValue(savedSettings);
  mocks.markPaymentOrderPaid.mockResolvedValue(paidOrder);
  mocks.retryPaymentOrder.mockResolvedValue(pendingOrder);
  mocks.cancelPaymentOrder.mockResolvedValue({ ...pendingOrder, status: 'cancelled' });
  mocks.adminRefundPaymentOrder.mockResolvedValue({ refund, order: paidOrder });
  mocks.adminOpenPaymentDispute.mockResolvedValue({ dispute, order: paidOrder });
  mocks.adminResolvePaymentDispute.mockResolvedValue(dispute);
  mocks.adjustMemberWallet.mockResolvedValue({});
  container = document.createElement('div');
  document.body.appendChild(container);
});

afterEach(async () => {
  await act(async () => root?.unmount());
  root = null;
  container.remove();
});

async function settle(rounds = 3): Promise<void> {
  for (let i = 0; i < rounds; i += 1) {
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
  }
}

async function mount(element: ReactElement): Promise<void> {
  await act(async () => {
    root = createRoot(container);
    root.render(element);
  });
  await settle();
}

async function click(element: Element): Promise<void> {
  await act(async () => {
    element.dispatchEvent(new MouseEvent('click', { bubbles: true }));
  });
  await settle();
}

function buttonByText(text: string, scope: ParentNode = container): HTMLButtonElement {
  const button = buttonByTextOrNull(text, scope);
  if (!button) throw new Error(`找不到按钮：${text}`);
  return button;
}

function buttonByTextOrNull(text: string, scope: ParentNode = container): HTMLButtonElement | null {
  return (
    [...scope.querySelectorAll<HTMLButtonElement>('button')].find(
      (node) => node.textContent?.trim() === text,
    ) ?? null
  );
}

function inputByLabel(scope: ParentNode, label: string): HTMLInputElement {
  const field = fieldByLabel(scope, label);
  const input = field?.querySelector<HTMLInputElement>('input');
  if (!input) throw new Error(`找不到输入框：${label}`);
  return input;
}

function textareaByLabel(scope: ParentNode, label: string): HTMLTextAreaElement {
  const field = fieldByLabel(scope, label);
  const textarea = field?.querySelector<HTMLTextAreaElement>('textarea');
  if (!textarea) throw new Error(`找不到多行密钥输入框：${label}`);
  return textarea;
}

function fieldByLabel(scope: ParentNode, label: string): HTMLElement | undefined {
  return [...scope.querySelectorAll<HTMLElement>('.field')].find(
    (node) => node.querySelector('.field-label')?.textContent?.trim() === label,
  );
}

async function typeInto(input: HTMLInputElement, value: string): Promise<void> {
  await act(async () => {
    const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
    setter?.call(input, value);
    input.dispatchEvent(new Event('input', { bubbles: true }));
  });
}

async function typeIntoTextarea(textarea: HTMLTextAreaElement, value: string): Promise<void> {
  await act(async () => {
    const setter = Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, 'value')?.set;
    setter?.call(textarea, value);
    textarea.dispatchEvent(new Event('input', { bubbles: true }));
  });
}

async function choose(select: HTMLSelectElement, value: string): Promise<void> {
  await act(async () => {
    const setter = Object.getOwnPropertyDescriptor(HTMLSelectElement.prototype, 'value')?.set;
    setter?.call(select, value);
    select.dispatchEvent(new Event('change', { bubbles: true }));
  });
  await settle();
}

function modal(): HTMLElement {
  const layer = document.querySelector<HTMLElement>('.modal-layer');
  if (!layer) throw new Error('找不到弹窗');
  return layer;
}

describe('支付后台拆分后的四个页面', () => {
  it('站点设置的支付设置只保留设置与会员资产两个页签', async () => {
    await mount(createElement(PaymentsPage));

    const tabs = [...container.querySelectorAll<HTMLButtonElement>('.pay-tabs [role="tab"]')].map(
      (node) => node.textContent?.trim(),
    );
    expect(tabs).toEqual(['设置', '会员资产']);
    expect(container.querySelector('h1')?.textContent).toBe('支付设置');
    expect(container.textContent).toContain('总开关与币种');
    expect(container.textContent).not.toContain('退款记录');
    // 会员方案已经迁往独立的「用户 → 会员方案」页面，设置页不再渲染方案编辑器。
    expect(container.querySelector('.vip-plan-editor-list')).toBeNull();
    expect(container.textContent).not.toContain('新增方案');
    // 拆分后设置页不再顺带拉取订单、退款与汇总数据。
    expect(mocks.adminPaymentOrders).not.toHaveBeenCalled();
    expect(mocks.adminPaymentRefunds).not.toHaveBeenCalled();
    expect(mocks.adminPaymentSummary).not.toHaveBeenCalled();
  });

  it('会员资产页签仍可加载成员资产并提交调整', async () => {
    mocks.adminMemberWallets.mockResolvedValue({
      items: { 'u-1': { user_id: 'u-1', balance_minor: 1234, points: 50, vip_active: false } },
    });
    await mount(createElement(PaymentsPage));

    const membersTab = [...container.querySelectorAll<HTMLButtonElement>('.pay-tabs [role="tab"]')].find(
      (node) => node.textContent?.trim() === '会员资产',
    );
    if (!membersTab) throw new Error('找不到会员资产页签');
    await click(membersTab);
    expect(mocks.members).toHaveBeenCalledWith('site-1');
    expect(container.textContent).toContain('Alice');
    expect(container.textContent).toContain('12.34');

    await click(buttonByText('调整', container));
    const layer = modal();
    expect(layer.querySelector('h2')?.textContent).toBe('调整会员资产');
    await typeInto(inputByLabel(layer, '余额变化（可负）'), '1.50');
    await typeInto(inputByLabel(layer, '积分变化（可负）'), '10');
    await typeInto(inputByLabel(layer, '备注'), '补偿余额');
    await click(buttonByText('保存调整', layer));

    expect(mocks.adjustMemberWallet).toHaveBeenCalledWith('site-1', 'u-1', {
      balance_delta_minor: 150,
      points_delta: 10,
      note: '补偿余额',
    });
    expect(document.querySelector('.modal-layer')).toBeNull();
  });

  it('概览页独立加载支付设置与汇总数据，不再依赖设置页签', async () => {
    await mount(createElement(PaymentsOverviewPage));

    expect(container.querySelector('h1')?.textContent).toBe('支付概览');
    expect(mocks.adminPaymentSettings).toHaveBeenCalledWith('site-1');
    expect(mocks.adminPaymentSummary).toHaveBeenCalledWith('site-1');
    expect(mocks.adminPaymentOrders).not.toHaveBeenCalled();
    expect(mocks.adminPaymentRefunds).not.toHaveBeenCalled();
    const cards = [...container.querySelectorAll<HTMLElement>('.pay-stat')].map(
      (node) => node.textContent?.replace(/\s+/g, ' ').trim() ?? '',
    );
    expect(cards).toHaveLength(8);
    expect(cards[0]).toContain('已支付订单');
    expect(cards[0]).toContain('7');
    expect(cards[1]).toContain('123.45');
    expect(cards[7]).toContain('1');
    expect(container.textContent).toContain('月度会员');
    expect(container.textContent).toContain('已配置密钥：1');
  });

  it('订单页独立加载订单并完成退款，操作后刷新列表', async () => {
    await mount(createElement(PaymentsOrdersPage));

    expect(container.querySelector('h1')?.textContent).toBe('订单');
    expect(container.textContent).toContain('ORDER-PAID-1');
    expect(container.textContent).toContain('ORDER-PENDING-2');
    expect(mocks.adminPaymentOrders).toHaveBeenCalledWith('site-1', {
      status: undefined,
      limit: 30,
      cursor: undefined,
    });
    expect(mocks.adminPaymentSettings).not.toHaveBeenCalled();
    expect(mocks.adminPaymentSummary).not.toHaveBeenCalled();

    await click(buttonByText('退款'));
    const layer = modal();
    expect(layer.querySelector('h2')?.textContent).toBe('订单退款');
    await typeInto(inputByLabel(layer, '退款原因'), '客户申请退款');
    await typeInto(inputByLabel(layer, '内部备注'), '已核对渠道');
    await click(buttonByText('确认退款', layer));

    expect(mocks.adminRefundPaymentOrder).toHaveBeenCalledWith('site-1', 'ord-paid', {
      amount_minor: 1000,
      reason: '客户申请退款',
      note: '已核对渠道',
    });
    expect(mocks.push).toHaveBeenCalledWith('ok', '退款已完成');
    expect(mocks.adminPaymentOrders).toHaveBeenCalledTimes(2);
    expect(document.querySelector('.modal-layer')).toBeNull();
  });

  it('订单页可以人工确认待处理订单，并按状态重新筛选', async () => {
    await mount(createElement(PaymentsOrdersPage));

    const actionSelect = container.querySelector<HTMLSelectElement>('select[aria-label="订单操作"]');
    if (!actionSelect) throw new Error('找不到订单操作下拉框');
    expect(buttonByTextOrNull('确定')).toBeNull();
    expect(buttonByTextOrNull('取消')).toBeNull();

    await choose(actionSelect, 'manual');
    expect(buttonByTextOrNull('确定')).not.toBeNull();
    expect(buttonByTextOrNull('取消')).not.toBeNull();

    await click(buttonByText('确定'));
    const warning = modal();
    expect(warning.querySelector('h2')?.textContent).toBe('你确定执行该操作吗？');
    await click(buttonByText('确定', warning));

    const layer = modal();
    expect(layer.querySelector('h2')?.textContent).toBe('人工确认订单');
    await typeInto(inputByLabel(layer, '备注'), '渠道后台已确认到账');
    await click(buttonByText('确认已收款', layer));
    expect(mocks.markPaymentOrderPaid).toHaveBeenCalledWith('site-1', 'ord-pending', '渠道后台已确认到账');
    expect(mocks.push).toHaveBeenCalledWith('ok', '订单已人工确认');

    const statusSelect = container.querySelector<HTMLSelectElement>('select[aria-label="订单状态"]');
    if (!statusSelect) throw new Error('找不到订单状态筛选');
    await choose(statusSelect, 'paid');
    expect(mocks.adminPaymentOrders).toHaveBeenLastCalledWith('site-1', {
      status: 'paid',
      limit: 30,
      cursor: undefined,
    });
  });

  it('订单页操作下拉选中后才显示确定和取消按钮，行内取消只收起按钮不执行操作', async () => {
    await mount(createElement(PaymentsOrdersPage));
    const actionSelect = container.querySelector<HTMLSelectElement>('select[aria-label="订单操作"]');
    if (!actionSelect) throw new Error('找不到订单操作下拉框');

    expect(actionSelect.value).toBe('');
    expect(buttonByTextOrNull('确定')).toBeNull();
    expect(buttonByTextOrNull('取消')).toBeNull();

    await choose(actionSelect, 'retry');
    expect(buttonByTextOrNull('确定')).not.toBeNull();
    expect(buttonByTextOrNull('取消')).not.toBeNull();

    await click(buttonByText('取消'));
    expect(actionSelect.value).toBe('');
    expect(buttonByTextOrNull('确定')).toBeNull();
    expect(buttonByTextOrNull('取消')).toBeNull();
    expect(mocks.retryPaymentOrder).not.toHaveBeenCalled();
    expect(mocks.cancelPaymentOrder).not.toHaveBeenCalled();
    expect(mocks.markPaymentOrderPaid).not.toHaveBeenCalled();
  });

  it('订单页点击确定先弹出警告弹窗，警告弹窗点取消不执行任何操作', async () => {
    await mount(createElement(PaymentsOrdersPage));
    const actionSelect = container.querySelector<HTMLSelectElement>('select[aria-label="订单操作"]');
    if (!actionSelect) throw new Error('找不到订单操作下拉框');

    for (const action of ['manual', 'retry', 'cancel'] as const) {
      await choose(actionSelect, action);
      await click(buttonByText('确定'));
      const warning = modal();
      expect(warning.querySelector('h2')?.textContent).toBe('你确定执行该操作吗？');
      await click(buttonByText('取消', warning));
      expect(document.querySelector('.modal-layer')).toBeNull();
      // 警告弹窗点取消只关闭弹窗，不执行操作；已选的操作仍可再次确认。
      expect(actionSelect.value).toBe(action);
      expect(buttonByTextOrNull('确定')).not.toBeNull();
    }
    expect(mocks.markPaymentOrderPaid).not.toHaveBeenCalled();
    expect(mocks.retryPaymentOrder).not.toHaveBeenCalled();
    expect(mocks.cancelPaymentOrder).not.toHaveBeenCalled();
  });

  it('订单页选择重查并确认后重新查询渠道并刷新列表', async () => {
    await mount(createElement(PaymentsOrdersPage));
    const actionSelect = container.querySelector<HTMLSelectElement>('select[aria-label="订单操作"]');
    if (!actionSelect) throw new Error('找不到订单操作下拉框');

    await choose(actionSelect, 'retry');
    await click(buttonByText('确定'));
    const warning = modal();
    expect(warning.querySelector('h2')?.textContent).toBe('你确定执行该操作吗？');
    await click(buttonByText('确定', warning));

    expect(mocks.retryPaymentOrder).toHaveBeenCalledWith('site-1', 'ord-pending');
    expect(mocks.push).toHaveBeenCalledWith('ok', '已重新查询渠道');
    expect(mocks.adminPaymentOrders).toHaveBeenCalledTimes(2);
    expect(actionSelect.value).toBe('');
  });

  it('订单页选择取消订单并确认后取消订单并刷新列表', async () => {
    await mount(createElement(PaymentsOrdersPage));
    const actionSelect = container.querySelector<HTMLSelectElement>('select[aria-label="订单操作"]');
    if (!actionSelect) throw new Error('找不到订单操作下拉框');

    await choose(actionSelect, 'cancel');
    await click(buttonByText('确定'));
    const warning = modal();
    expect(warning.querySelector('h2')?.textContent).toBe('你确定执行该操作吗？');
    await click(buttonByText('确定', warning));

    expect(mocks.cancelPaymentOrder).toHaveBeenCalledWith('site-1', 'ord-pending');
    expect(mocks.push).toHaveBeenCalledWith('ok', '订单已取消');
    expect(mocks.adminPaymentOrders).toHaveBeenCalledTimes(2);
    expect(document.querySelector('.modal-layer')).toBeNull();
    expect(actionSelect.value).toBe('');
  });

  it('订单页可以登记拒付', async () => {
    await mount(createElement(PaymentsOrdersPage));

    await click(buttonByText('登记拒付'));
    const layer = modal();
    expect(layer.querySelector('h2')?.textContent).toBe('登记拒付');
    await typeInto(inputByLabel(layer, '拒付原因'), '持卡人拒付');
    await click(buttonByText('确认登记', layer));

    expect(mocks.adminOpenPaymentDispute).toHaveBeenCalledWith('site-1', 'ord-paid', {
      amount_minor: 1000,
      reason: '持卡人拒付',
      note: '',
    });
    expect(mocks.push).toHaveBeenCalledWith('ok', '拒付已登记，相关权益已自动回滚');
    expect(mocks.adminPaymentOrders).toHaveBeenCalledTimes(2);
  });

  it('退款与拒付页独立加载记录，并可以更新拒付状态', async () => {
    await mount(createElement(PaymentsAfterSalesPage));

    expect(container.querySelector('h1')?.textContent).toBe('退款与拒付');
    expect(container.textContent).toContain('重复支付');
    expect(container.textContent).toContain('未经授权的交易');
    expect(mocks.adminPaymentRefunds).toHaveBeenCalledWith('site-1');
    expect(mocks.adminPaymentDisputes).toHaveBeenCalledWith('site-1');
    expect(mocks.adminPaymentSettings).not.toHaveBeenCalled();
    expect(mocks.adminPaymentOrders).not.toHaveBeenCalled();

    await click(buttonByText('更新状态'));
    const layer = modal();
    expect(layer.querySelector('h2')?.textContent).toBe('更新拒付状态');
    const statusSelect = layer.querySelector<HTMLSelectElement>('select');
    if (!statusSelect) throw new Error('找不到拒付状态下拉框');
    expect(statusSelect.value).toBe('under_review');
    await choose(statusSelect, 'won');
    await typeInto(inputByLabel(layer, '处理备注'), '已提交证据，申诉成功');
    await click(buttonByText('保存状态', layer));

    expect(mocks.adminResolvePaymentDispute).toHaveBeenCalledWith('site-1', 'dp-1', {
      status: 'won',
      note: '已提交证据，申诉成功',
    });
    expect(mocks.push).toHaveBeenCalledWith('ok', '拒付状态已更新');
    expect(mocks.adminPaymentDisputes).toHaveBeenCalledTimes(2);
    expect(document.querySelector('.modal-layer')).toBeNull();
  });

  it('离开支付设置时立即保存仍在防抖窗口里的改动', async () => {
    await mount(createElement(PaymentsPage));
    expect(mocks.savePaymentSettings).not.toHaveBeenCalled();

    const enableSwitch = container.querySelector<HTMLButtonElement>('button[role="switch"][aria-label="启用支付功能"]');
    if (!enableSwitch) throw new Error('找不到启用支付功能开关');
    await click(enableSwitch);
    expect(mocks.savePaymentSettings).not.toHaveBeenCalled();

    await act(async () => {
      root?.unmount();
      root = null;
    });
    await settle();

    expect(mocks.savePaymentSettings).toHaveBeenCalledTimes(1);
    const [siteId, update] = mocks.savePaymentSettings.mock.calls[0] as [
      string,
      {
        settings: PaymentSettings;
        revision: number;
        secrets: Record<string, string>;
        clear_secrets: string[];
      },
    ];
    expect(siteId).toBe('site-1');
    expect(update.settings.enabled).toBe(false);
    expect(update.revision).toBe(4);
    expect(update.secrets).toEqual({});
    expect(update.clear_secrets).toEqual([]);
  });
});

async function waitForAutosave(): Promise<void> {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 800));
  });
  await settle(2);
}

describe('用户 → 会员方案页', () => {
  it('独立加载会员方案，编辑与新增方案后自动保存，并保留其他支付设置', async () => {
    mocks.savePaymentSettings.mockImplementation(
      async (_siteId: string, update: { settings: PaymentSettings; revision: number }) => ({
        ...savedSettings,
        settings: update.settings,
        revision: update.revision + 1,
      }),
    );
    await mount(createElement(MemoryRouter, null, createElement(MembershipPage)));

    expect(container.querySelector('h1')?.textContent).toBe('会员方案');
    expect(container.querySelectorAll('.vip-plan-accordion')).toHaveLength(1);
    expect(container.textContent).toContain('月度会员');
    expect(container.querySelector('a[href="/admin/payments"]')).not.toBeNull();
    expect(mocks.adminPaymentSettings).toHaveBeenCalledWith('site-1');
    expect(mocks.adminPaymentSummary).not.toHaveBeenCalled();
    expect(mocks.adminPaymentOrders).not.toHaveBeenCalled();

    await typeInto(inputByLabel(container, '中文名称'), '年度会员');
    expect(mocks.savePaymentSettings).not.toHaveBeenCalled();
    await waitForAutosave();
    expect(mocks.savePaymentSettings).toHaveBeenCalledTimes(1);

    const [siteId, first] = mocks.savePaymentSettings.mock.calls[0] as [
      string,
      {
        settings: PaymentSettings;
        secrets: Record<string, string>;
        clear_secrets: string[];
        revision: number;
      },
    ];
    expect(siteId).toBe('site-1');
    expect(first.settings.vip_plans?.[0]?.names['zh-CN']).toBe('年度会员');
    expect(first.settings.vip.names['zh-CN']).toBe('年度会员');
    expect(first.settings.enabled).toBe(true);
    expect(first.secrets).toEqual({});
    expect(first.clear_secrets).toEqual([]);
    expect(first.revision).toBe(4);
    expect(container.textContent).toContain('已自动保存');

    await click(buttonByText('新增方案'));
    expect(container.querySelectorAll('.vip-plan-accordion')).toHaveLength(2);
    expect(container.textContent).toContain('新会员方案 2');
    await waitForAutosave();
    expect(mocks.savePaymentSettings).toHaveBeenCalledTimes(2);
    const second = mocks.savePaymentSettings.mock.calls[1]?.[1] as { settings: PaymentSettings; revision: number };
    expect(second.settings.vip_plans).toHaveLength(2);
    expect(second.settings.vip_plans?.[1]?.names['zh-CN']).toBe('新会员方案 2');
    expect(second.settings.vip_plans?.[0]?.names['zh-CN']).toBe('年度会员');
    expect(second.revision).toBe(5);
  });

  it('离开会员页时立即保存仍在防抖窗口里的改动', async () => {
    await mount(createElement(MemoryRouter, null, createElement(MembershipPage)));
    expect(mocks.savePaymentSettings).not.toHaveBeenCalled();

    await typeInto(inputByLabel(container, '中文名称'), '立即保存的会员');
    expect(mocks.savePaymentSettings).not.toHaveBeenCalled();

    await act(async () => {
      root?.unmount();
      root = null;
    });
    await settle();

    expect(mocks.savePaymentSettings).toHaveBeenCalledTimes(1);
    const [siteId, update] = mocks.savePaymentSettings.mock.calls[0] as [
      string,
      { settings: PaymentSettings; revision: number },
    ];
    expect(siteId).toBe('site-1');
    expect(update.settings.vip_plans?.[0]?.names['zh-CN']).toBe('立即保存的会员');
    expect(update.settings.vip.names['zh-CN']).toBe('立即保存的会员');
    expect(update.revision).toBe(4);
  });
});

describe('支付设置 → 支付渠道卡片已移除', () => {
  it('does not render provider tabs, cards or credential fields on the payment settings page', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: {
        ...savedSettings.settings,
        providers: {
          alipay: { enabled: true, app_id: '2021000000000000' },
          wechat: { enabled: true, wechat_scene: 'jsapi' },
          stripe: { enabled: true },
        },
      },
      secrets_configured: {
        'alipay.private_key': true,
        'alipay.public_key': true,
        'stripe.secret_key': true,
        'wechat.app_secret': true,
      },
    });
    await mount(createElement(PaymentsPage));

    expect(container.querySelector('.pay-provider-strip')).toBeNull();
    expect(container.querySelector('.pay-provider')).toBeNull();
    expect(container.querySelector('.pay-provider-chip')).toBeNull();
    expect(container.textContent).not.toContain('支付渠道');
    expect(container.textContent).not.toContain('前往支付接口配置');
    for (const label of ['Client ID', '沙箱', '应用 App ID', '测试模式', 'Secret Key', 'Webhook Secret', '商户私钥', '支付宝公钥']) {
      expect(fieldByLabel(container, label)).toBeFalsy();
    }
    expect(container.textContent).toContain('总开关与币种');
    expect(container.textContent).toContain('余额、积分与预览');
    expect(container.textContent).toContain('支付接口请前往“支付接口”页面管理。');
  });
});

function radioLabels(scope: ParentNode): string[] {
  return [...scope.querySelectorAll<HTMLInputElement>('input[type="radio"]')].map(
    (input) => input.closest('label')?.textContent?.trim() ?? '',
  );
}

async function chooseRadio(scope: ParentNode, value: string): Promise<void> {
  const input = scope.querySelector<HTMLInputElement>(`input[type="radio"][value="${value}"]`);
  if (!input) throw new Error(`找不到单选项：${value}`);
  await click(input);
}

describe('支付与订单 → 支付接口页', () => {
  it('adds a WeChat interface using radio options and edits its scene config', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: { ...savedSettings.settings, providers: {} },
      secrets_configured: {},
    });
    mocks.savePaymentSettings.mockImplementation(
      async (
        _siteId: string,
        update: {
          settings: PaymentSettings;
          revision: number;
          secrets?: Record<string, string>;
          clear_secrets?: string[];
        },
      ) => ({
        ...savedSettings,
        settings: update.settings,
        revision: update.revision + 1,
        secrets_configured: {},
      }),
    );
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));

    expect(container.querySelector('h1')?.textContent).toBe('支付接口');
    expect(container.textContent).toContain('还没有添加支付接口');
    expect(container.querySelectorAll('.pay-interface-card')).toHaveLength(0);

    await click(buttonByText('添加支付接口'));
    const layer = modal();
    expect(layer.querySelector('h2')?.textContent).toBe('添加支付接口');
    expect(layer.querySelector('input[type="file"]')).toBeTruthy();
    const interfaceSelect = layer.querySelector<HTMLSelectElement>('select');
    if (!interfaceSelect) throw new Error('找不到支付接口类型选择框');
    expect([...interfaceSelect.options].map((option) => option.value)).toEqual([
      'stripe',
      'paypal',
      'wechat',
      'alipay',
      'epay',
    ]);

    await choose(interfaceSelect, 'wechat');
    expect(radioLabels(layer)).toEqual(['JSAPI', 'H5支付', 'Native支付']);
    expect(layer.querySelector<HTMLInputElement>('input[type="radio"]:checked')?.value).toBe('jsapi');
    expect(fieldByLabel(layer, 'JSAPI 支付授权目录')).toBeTruthy();
    expect(fieldByLabel(layer, 'JSAPI 网页授权域名')).toBeTruthy();
    expect(fieldByLabel(layer, '公众号 AppSecret')).toBeTruthy();
    expect(fieldByLabel(layer, 'H5支付域名')).toBeFalsy();

    await chooseRadio(layer, 'h5');
    expect(layer.querySelector<HTMLInputElement>('input[type="radio"]:checked')?.value).toBe('h5');
    expect(fieldByLabel(layer, 'H5支付域名')).toBeTruthy();
    expect(fieldByLabel(layer, 'JSAPI 支付授权目录')).toBeFalsy();
    expect(fieldByLabel(layer, '公众号 AppSecret')).toBeFalsy();

    await chooseRadio(layer, 'native');
    expect(layer.querySelector<HTMLInputElement>('input[type="radio"]:checked')?.value).toBe('native');
    expect(fieldByLabel(layer, 'H5支付域名')).toBeFalsy();
    expect(fieldByLabel(layer, 'JSAPI 支付授权目录')).toBeFalsy();
    expect(fieldByLabel(layer, '公众号 AppSecret')).toBeFalsy();
    expect(inputByLabel(layer, 'AppID')).toBeTruthy();
    expect(inputByLabel(layer, '商户号 mchid')).toBeTruthy();
    expect(inputByLabel(layer, '商户证书序列号')).toBeTruthy();
    expect(inputByLabel(layer, '微信支付公钥 ID')).toBeTruthy();

    await click(buttonByText('确认添加', layer));
    await settle(2);

    expect(mocks.savePaymentSettings).toHaveBeenCalledTimes(1);
    const [siteId, update] = mocks.savePaymentSettings.mock.calls[0] as [
      string,
      {
        settings: PaymentSettings;
        revision: number;
        secrets?: Record<string, string>;
        clear_secrets?: string[];
      },
    ];
    expect(siteId).toBe('site-1');
    expect(update.revision).toBe(4);
    expect(update.secrets).toEqual({});
    expect(update.clear_secrets).toEqual([]);
    expect(update.settings.providers.wechat?.enabled).toBe(true);
    expect(update.settings.providers.wechat?.wechat_scene).toBe('native');
    expect(update.settings.providers.wechat?.wechat_h5_disabled).toBe(true);
    expect(update.settings.providers.wechat?.wechat_jsapi_disabled).toBe(true);
    expect(update.settings.payment_interfaces).toHaveLength(1);
    expect(update.settings.payment_interfaces?.[0]).toMatchObject({ provider: 'wechat', option: 'native' });
    expect(mocks.push).toHaveBeenCalledWith('ok', '支付接口已添加');
    expect(document.querySelector('.modal-layer')).toBeNull();
    expect(container.querySelectorAll('.pay-interface-card')).toHaveLength(1);
    expect(container.textContent).toContain('微信支付');
    expect(container.textContent).toContain('Native支付');
    expect(container.textContent).toContain('待配置');

    await click(buttonByText('完善配置'));
    const editLayer = modal();
    expect(editLayer.querySelector('h2')?.textContent).toBe('编辑支付接口');
    expect(editLayer.querySelector<HTMLSelectElement>('select')?.disabled).toBe(true);
    expect(editLayer.querySelector<HTMLInputElement>('input[type="radio"]:checked')?.value).toBe('native');
    await chooseRadio(editLayer, 'h5');
    await typeInto(inputByLabel(editLayer, 'H5支付域名'), 'pay.example.com');
    await click(buttonByText('保存配置', editLayer));
    await settle(2);

    expect(mocks.savePaymentSettings).toHaveBeenCalledTimes(2);
    const [, updated] = mocks.savePaymentSettings.mock.calls[1] as [
      string,
      { settings: PaymentSettings; revision: number },
    ];
    expect(updated.settings.providers.wechat?.wechat_scene).toBe('h5');
    expect(updated.settings.providers.wechat?.wechat_h5_disabled).toBe(false);
    expect(updated.settings.providers.wechat?.wechat_jsapi_disabled).toBe(true);
    expect(updated.settings.providers.wechat?.wechat_h5_domain).toBe('pay.example.com');
    expect(updated.settings.payment_interfaces).toHaveLength(1);
    expect(updated.settings.payment_interfaces?.[0]).toMatchObject({ provider: 'wechat', option: 'h5' });
    expect(mocks.push).toHaveBeenCalledWith('ok', '支付接口已保存');
  });

  it('shows the radios and distinct option fields for WeChat, Alipay, bank cards and Epay', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: { ...savedSettings.settings, providers: {} },
      secrets_configured: {},
    });
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));
    await click(buttonByText('添加支付接口'));
    const layer = modal();
    const select = (): HTMLSelectElement => {
      const value = layer.querySelector<HTMLSelectElement>('select');
      if (!value) throw new Error('找不到支付接口类型选择框');
      return value;
    };

    await choose(select(), 'wechat');
    expect(radioLabels(layer)).toEqual(['JSAPI', 'H5支付', 'Native支付']);
    await chooseRadio(layer, 'h5');
    expect(fieldByLabel(layer, 'H5支付域名')).toBeTruthy();
    expect(layer.textContent).toContain('H5 支付仅支持在手机浏览器（非微信客户端）中使用，不支持在 App 内使用；微信内请使用 JSAPI 支付。');
    expect(layer.textContent).toContain('可使用已认证的服务号、政府/媒体类型公众号、小程序或移动应用的 AppID，并须与商户号完成绑定。');
    expect(layer.textContent).toContain('须已开通 H5 支付权限，并与上面的 AppID 完成绑定。');
    expect(layer.textContent).toContain('须与支付发起页及 redirect_url 的域名完全一致（区分大小写，最多 5 个）。');
    await chooseRadio(layer, 'native');
    expect(layer.textContent).toContain('Native 支付为商户提供在 PC 端网页浏览器中使用微信支付收款的能力。');
    expect(layer.textContent).toContain('支持的主体类型：个体工商户、企业、事业单位、政府机关、社会组织');
    expect(layer.textContent).toContain('可使用已认证的服务号、政府/媒体类型公众号、小程序或移动应用的 AppID，并须与商户号完成绑定。');
    expect(layer.textContent).toContain('须已开通 Native 支付权限，并与上面的 AppID 完成绑定。');
    // 商户私钥和微信支付公钥需要粘贴 PEM，使用多行文本框；APIv3 密钥是
    // 32 位字母数字串，使用单行密码框。
    for (const label of ['商户私钥', '微信支付公钥']) {
      expect(fieldByLabel(layer, label)?.querySelector('textarea')).toBeTruthy();
    }
    const apiV3KeyField = fieldByLabel(layer, 'APIv3 密钥');
    expect(apiV3KeyField?.querySelector('textarea')).toBeFalsy();
    expect(apiV3KeyField?.querySelector('input[type="password"]')).toBeTruthy();
    await choose(select(), 'alipay');
    // 支付宝的四种支付方式使用单选按钮。
    expect(layer.querySelector('#payment-interface-option')).toBeNull();
    expect(radioLabels(layer)).toEqual([
      'JSAPI支付',
      '手机网站支付',
      '电脑网站支付',
      '当面付',
    ]);
    expect(layer.querySelector('.pay-interface-method-row.is-alipay')).toBeTruthy();
    for (const [value, labels] of [
      ['jsapi', ['小程序 AppID', '支付宝 JSAPI 授权域名']],
      ['wap', ['手机网站支付域名']],
      ['page', ['电脑网站支付域名']],
      ['face', ['当面付门店编号', '当面付终端号']],
    ] as const) {
      await chooseRadio(layer, value);
      expect(layer.querySelector<HTMLInputElement>('input[type="radio"]:checked')?.value).toBe(value);
      for (const label of labels) {
        expect(fieldByLabel(layer, label)).toBeTruthy();
      }
      // seller_id exists only in the official business parameters of
      // alipay.trade.create (JSAPI) and alipay.trade.pay (face-to-face payment code).
      expect(Boolean(fieldByLabel(layer, '卖家支付宝用户 ID'))).toBe(value === 'jsapi' || value === 'face');
      if (value === 'face') {
        expect(layer.textContent).toContain('当面付为付款码支付：顾客在手机上打开支付宝出示付款码，收银员用扫码枪扫描或输入付款码数字后提交。');
      }
      // 四种支付宝产品的商户私钥与支付宝公钥都必须是多行富文本框，而不是密码输入框。
      for (const label of ['商户私钥', '支付宝公钥']) {
        const textarea = fieldByLabel(layer, label)?.querySelector('textarea');
        expect(textarea).toBeTruthy();
        expect(textarea?.className).toContain('pay-secret-textarea');
        expect(fieldByLabel(layer, label)?.querySelector('input[type="password"]')).toBeFalsy();
      }
    }
    // 支付宝签名算法固定为 RSA2，界面不再提供算法选择。
    expect(layer.querySelector('#payment-interface-alipay-algorithm')).toBeNull();
    expect(fieldByLabel(layer, '签名算法')).toBeFalsy();
    // 切换支付方式后另一组配置必须收起。
    expect(fieldByLabel(layer, '卖家支付宝用户 ID')).toBeTruthy();
    expect(fieldByLabel(layer, '支付宝 JSAPI 授权域名')).toBeFalsy();
    expect(fieldByLabel(layer, '手机网站支付域名')).toBeFalsy();
    expect(fieldByLabel(layer, '电脑网站支付域名')).toBeFalsy();
    expect(fieldByLabel(layer, '当面付门店编号')).toBeTruthy();

    await choose(select(), 'stripe');
    // 银行卡支付已删除支付方式：借记卡与信用卡合并为同一接口，也不提供卡组织单选。
    expect(radioLabels(layer)).toEqual([]);
    expect(fieldByLabel(layer, '支付方式')).toBeFalsy();
    expect(layer.textContent).toContain('借记卡与信用卡已合并为同一接口');
    expect(layer.textContent).toContain('中国银联');
    expect(layer.textContent).toContain('Visa');
    expect(layer.textContent).toContain('Mastercard');
    expect(layer.textContent).toContain('JCB');
    expect(layer.textContent).toContain('American Express');
    expect(fieldByLabel(layer, 'Secret Key')).toBeTruthy();
    expect(fieldByLabel(layer, 'Webhook Secret')).toBeTruthy();
    await choose(select(), 'epay');
    expect(layer.querySelector('.pay-interface-method-row.is-alipay')).toBeNull();
    expect(radioLabels(layer)).toEqual([]);
    const epayChoices = [...layer.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')];
    expect(epayChoices.map((input) => input.value)).toEqual(['wxpay', 'alipay', 'qqpay']);
    expect(epayChoices.map((input) => input.closest('label')?.textContent?.trim())).toEqual([
      '微信支付',
      '支付宝',
      'QQ钱包',
    ]);
    expect(epayChoices.filter((input) => input.checked).map((input) => input.value)).toEqual(['wxpay']);
    const algorithm = layer.querySelector<HTMLSelectElement>('#payment-interface-algorithm');
    if (!algorithm) throw new Error('找不到算法选择框');
    expect(layer.querySelector('.pay-interface-method-row #payment-interface-algorithm')).toBeTruthy();
    expect(layer.querySelector('.pay-interface-select-row #payment-interface-algorithm')).toBeFalsy();
    expect([...algorithm.options].map((option) => option.value)).toEqual(['v1', 'v2']);
    expect(algorithm.value).toBe('v1');
    expect(inputByLabel(layer, '商户密钥')).toBeTruthy();
    expect(fieldByLabel(layer, '商户公钥')).toBeFalsy();
    expect(fieldByLabel(layer, '平台公钥')).toBeFalsy();
    await choose(algorithm, 'v2');
    expect(algorithm.value).toBe('v2');
    expect(
      [...layer.querySelectorAll<HTMLInputElement>('input[type="checkbox"]')].map((input) => input.value),
    ).toEqual(['wxpay', 'alipay', 'qqpay']);
    for (const label of ['商户公钥', '商户私钥', '平台公钥']) {
      expect(fieldByLabel(layer, label)?.querySelector('textarea')).toBeTruthy();
    }
    expect(fieldByLabel(layer, '商户密钥')).toBeFalsy();
    expect(inputByLabel(layer, '网关地址')).toBeTruthy();
    expect(inputByLabel(layer, '商户号 PID')).toBeTruthy();
    await choose(algorithm, 'v1');
    expect(layer.querySelector<HTMLSelectElement>('#payment-interface-algorithm')?.value).toBe('v1');
    const qqpay = layer.querySelector<HTMLInputElement>('input[type="checkbox"][value="qqpay"]');
    if (!qqpay) throw new Error('找不到 QQ 钱包多选项');
    await click(qqpay);
    expect(
      [...layer.querySelectorAll<HTMLInputElement>('input[type="checkbox"]:checked')].map((input) => input.value),
    ).toEqual(['wxpay', 'qqpay']);
  });

  it('stores Epay v1 MD5 and v2 RSA configuration with the selected interface algorithm', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: { ...savedSettings.settings, providers: {} },
      secrets_configured: {},
    });
    mocks.savePaymentSettings.mockImplementation(
      async (_siteId: string, update: { settings: PaymentSettings; revision: number }) => ({
        ...savedSettings,
        settings: update.settings,
        revision: update.revision + 1,
        secrets_configured: {},
      }),
    );
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));
    await click(buttonByText('添加支付接口'));
    const layer = modal();
    const typeSelect = (): HTMLSelectElement => {
      const select = layer.querySelector<HTMLSelectElement>('#payment-interface-type');
      if (!select) throw new Error('找不到支付接口类型选择框');
      return select;
    };
    const algorithmSelect = (): HTMLSelectElement => {
      const select = layer.querySelector<HTMLSelectElement>('#payment-interface-algorithm');
      if (!select) throw new Error('找不到算法选择框');
      return select;
    };

    await choose(typeSelect(), 'epay');
    expect(algorithmSelect().value).toBe('v1');
    await typeInto(inputByLabel(layer, '网关地址'), 'https://epay.example.com');
    await typeInto(inputByLabel(layer, '商户号 PID'), '1001');
    await typeInto(inputByLabel(layer, '商户密钥'), 'legacy-md5-key');
    await click(buttonByText('确认添加', layer));
    await settle(2);
    const [, firstUpdate] = mocks.savePaymentSettings.mock.calls.at(-1) as [
      string,
      {
        settings: PaymentSettings;
        revision: number;
        secrets: Record<string, string>;
        clear_secrets: string[];
      },
    ];
    expect(firstUpdate.settings.providers.epay?.epay_algorithm).toBe('v1');
    expect(firstUpdate.settings.providers.epay?.card_type).toBe('wxpay');
    expect(firstUpdate.settings.payment_interfaces?.[0]).toMatchObject({
      provider: 'epay',
      options: ['wxpay'],
      algorithm: 'v1',
    });
    expect(firstUpdate.settings.payment_interfaces?.[0]?.option).toBeUndefined();
    expect(firstUpdate.secrets).toEqual({ 'epay.key': 'legacy-md5-key' });
    expect(firstUpdate.clear_secrets).toEqual([]);
    expect(container.querySelectorAll('.pay-interface-card')).toHaveLength(1);

    await click(buttonByText('添加支付接口'));
    const v2Layer = modal();
    const v2Type = v2Layer.querySelector<HTMLSelectElement>('#payment-interface-type');
    if (!v2Type) throw new Error('找不到支付接口类型选择框');
    await choose(v2Type, 'epay');
    const v2Algorithm = v2Layer.querySelector<HTMLSelectElement>('#payment-interface-algorithm');
    if (!v2Algorithm) throw new Error('找不到算法选择框');
    await choose(v2Algorithm, 'v2');
    for (const label of ['商户公钥', '商户私钥', '平台公钥']) {
      expect(fieldByLabel(v2Layer, label)?.querySelector('textarea')).toBeTruthy();
    }
    expect(fieldByLabel(v2Layer, '商户密钥')).toBeFalsy();
    // The next free Epay channel is checked automatically after wxpay exists.
    expect(v2Layer.querySelector<HTMLInputElement>('input[type="checkbox"]:checked')?.value).toBe('alipay');
    await typeIntoTextarea(textareaByLabel(v2Layer, '商户公钥'), 'MERCHANT-PUBLIC-PEM');
    await typeIntoTextarea(textareaByLabel(v2Layer, '商户私钥'), 'MERCHANT-PRIVATE-PEM');
    await typeIntoTextarea(textareaByLabel(v2Layer, '平台公钥'), 'PLATFORM-PUBLIC-PEM');
    await click(buttonByText('确认添加', v2Layer));
    await settle(2);
    const [, secondUpdate] = mocks.savePaymentSettings.mock.calls.at(-1) as [
      string,
      {
        settings: PaymentSettings;
        revision: number;
        secrets: Record<string, string>;
        clear_secrets: string[];
      },
    ];
    expect(secondUpdate.settings.providers.epay?.epay_algorithm).toBe('v2');
    expect(secondUpdate.settings.providers.epay?.card_type).toBe('alipay');
    expect(secondUpdate.settings.payment_interfaces).toHaveLength(2);
    expect(secondUpdate.settings.payment_interfaces?.[1]).toMatchObject({
      provider: 'epay',
      options: ['alipay'],
      algorithm: 'v2',
    });
    expect(secondUpdate.secrets).toEqual({
      'epay.merchant_public_key': 'MERCHANT-PUBLIC-PEM',
      'epay.merchant_private_key': 'MERCHANT-PRIVATE-PEM',
      'epay.platform_public_key': 'PLATFORM-PUBLIC-PEM',
    });
    expect(secondUpdate.clear_secrets).toEqual([]);
    expect(container.querySelectorAll('.pay-interface-card')).toHaveLength(2);
    expect(container.textContent).toContain('微信支付');
    expect(container.textContent).toContain('支付宝');
  });

  it('saves multiple Epay payment methods on one interface and aggregates them at checkout', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: { ...savedSettings.settings, providers: {} },
      secrets_configured: {},
    });
    mocks.savePaymentSettings.mockImplementation(
      async (_siteId: string, update: { settings: PaymentSettings; revision: number }) => ({
        ...savedSettings,
        settings: update.settings,
        revision: update.revision + 1,
        secrets_configured: { 'epay.key': true },
      }),
    );
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));
    await click(buttonByText('添加支付接口'));
    const layer = modal();
    const typeSelect = layer.querySelector<HTMLSelectElement>('#payment-interface-type');
    if (!typeSelect) throw new Error('找不到支付接口类型选择框');
    await choose(typeSelect, 'epay');
    for (const method of ['alipay', 'qqpay']) {
      const checkbox = layer.querySelector<HTMLInputElement>(`input[type="checkbox"][value="${method}"]`);
      if (!checkbox) throw new Error(`找不到 Epay 支付方式 ${method}`);
      await click(checkbox);
    }
    await typeInto(inputByLabel(layer, '网关地址'), 'https://epay.example.com');
    await typeInto(inputByLabel(layer, '商户号 PID'), '1001');
    await typeInto(inputByLabel(layer, '商户密钥'), 'legacy-md5-key');
    await click(buttonByText('确认添加', layer));
    await settle(2);

    const [, update] = mocks.savePaymentSettings.mock.calls.at(-1) as [
      string,
      { settings: PaymentSettings; revision: number },
    ];
    expect(update.settings.providers.epay?.card_type).toBe('');
    expect(update.settings.payment_interfaces).toHaveLength(1);
    expect(update.settings.payment_interfaces?.[0]).toMatchObject({
      provider: 'epay',
      options: ['wxpay', 'alipay', 'qqpay'],
      algorithm: 'v1',
    });
    expect(container.querySelector('.pay-interface-card .pay-interface-meta')?.textContent).toContain(
      '微信支付、支付宝、QQ钱包',
    );
    await click(buttonByText('编辑配置'));
    const editLayer = modal();
    expect(
      [...editLayer.querySelectorAll<HTMLInputElement>('input[type="checkbox"]:checked')].map((input) => input.value),
    ).toEqual(['wxpay', 'alipay', 'qqpay']);
  });

  it('stores Alipay private key and public key from textareas with RSA2 fixed', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: { ...savedSettings.settings, providers: {} },
      secrets_configured: {},
    });
    mocks.savePaymentSettings.mockImplementation(
      async (
        _siteId: string,
        update: { settings: PaymentSettings; revision: number },
      ) => ({
        ...savedSettings,
        settings: update.settings,
        revision: update.revision + 1,
        secrets_configured: {},
      }),
    );
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));
    await click(buttonByText('添加支付接口'));
    const layer = modal();
    const typeSelect = layer.querySelector<HTMLSelectElement>('#payment-interface-type');
    if (!typeSelect) throw new Error('找不到支付接口类型选择框');
    await choose(typeSelect, 'alipay');

    expect(layer.querySelector('#payment-interface-option')).toBeNull();
    expect(layer.querySelector('#payment-interface-alipay-algorithm')).toBeNull();
    expect(layer.querySelector<HTMLInputElement>('input[type="radio"]:checked')?.value).toBe('jsapi');
    await chooseRadio(layer, 'page');
    expect(layer.querySelector<HTMLInputElement>('input[type="radio"]:checked')?.value).toBe('page');

    const privateKeyPEM = '-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC\n-----END PRIVATE KEY-----';
    const publicKeyPEM = '-----BEGIN PUBLIC KEY-----\nMIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8AMIIBCgKCAQEA\n-----END PUBLIC KEY-----';
    await typeIntoTextarea(textareaByLabel(layer, '商户私钥'), privateKeyPEM);
    await typeIntoTextarea(textareaByLabel(layer, '支付宝公钥'), publicKeyPEM);

    await click(buttonByText('确认添加', layer));
    await settle(2);
    const [, update] = mocks.savePaymentSettings.mock.calls.at(-1) as [
      string,
      {
        settings: PaymentSettings;
        revision: number;
        secrets: Record<string, string>;
        clear_secrets: string[];
      },
    ];
    expect(update.settings.providers.alipay?.alipay_scene).toBe('page');
    expect(update.settings.providers.alipay).not.toHaveProperty('alipay_algorithm');
    expect(update.settings.payment_interfaces?.[0]).toMatchObject({
      provider: 'alipay',
      option: 'page',
    });
    expect(update.secrets).toEqual({
      'alipay.private_key': privateKeyPEM,
      'alipay.public_key': publicKeyPEM,
    });
    expect(update.clear_secrets).toEqual([]);

    // 卡片不再展示签名算法；再次打开编辑时支付方式与多行文本框内容保留。
    expect(container.querySelector('.pay-interface-meta')?.textContent).toContain('电脑网站支付');
    expect(container.querySelector('.pay-interface-meta')?.textContent).not.toContain('签名算法');
    await click(buttonByText('完善配置'));
    const editLayer = modal();
    expect(editLayer.querySelector<HTMLInputElement>('input[type="radio"]:checked')?.value).toBe('page');
    expect(editLayer.querySelector('#payment-interface-alipay-algorithm')).toBeNull();
    expect(textareaByLabel(editLayer, '商户私钥').value).toBe('');
  });

  it('uploads a card image and stores it with the selected interface', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: { ...savedSettings.settings, providers: {} },
      secrets_configured: {},
    });
    mocks.savePaymentSettings.mockImplementation(
      async (_siteId: string, update: { settings: PaymentSettings; revision: number }) => ({
        ...savedSettings,
        settings: update.settings,
        revision: update.revision + 1,
        secrets_configured: {},
      }),
    );
    mocks.upload.mockResolvedValue({
      id: 'asset-1',
      storage_key: 'site/logo.png',
      mime_type: 'image/png',
      size: 4,
      scan_status: 'clean',
      url: '/api/v1/media/asset-1',
    });
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));
    await click(buttonByText('添加支付接口'));
    const layer = modal();
    const select = layer.querySelector<HTMLSelectElement>('select');
    if (!select) throw new Error('找不到支付接口类型选择框');
    await choose(select, 'wechat');
    const fileInput = layer.querySelector<HTMLInputElement>('input[type="file"]');
    if (!fileInput) throw new Error('找不到接口图片上传控件');
    const file = new File([new Uint8Array([137, 80, 78, 71])], 'logo.png', { type: 'image/png' });
    await act(async () => {
      Object.defineProperty(fileInput, 'files', { value: [file], configurable: true });
      fileInput.dispatchEvent(new Event('change', { bubbles: true }));
      await new Promise((resolve) => setTimeout(resolve, 0));
    });
    await settle();
    expect(mocks.upload).toHaveBeenCalledTimes(1);
    expect(mocks.upload.mock.calls[0][0]).toBe(file);
    expect(mocks.upload.mock.calls[0][1]).toBe('site');
    expect(layer.querySelector('.pay-interface-upload-preview img')).toBeTruthy();
    await click(buttonByText('确认添加', layer));
    await settle(2);
    const [, update] = mocks.savePaymentSettings.mock.calls.at(-1) as [
      string,
      { settings: PaymentSettings },
    ];
    expect(update.settings.payment_interfaces).toHaveLength(1);
    expect(update.settings.payment_interfaces?.[0]).toMatchObject({
      provider: 'wechat',
      option: 'jsapi',
      image_url: '/api/v1/media/asset-1',
    });
    expect(container.querySelector('.pay-interface-card img')).toBeTruthy();
  });

  it('allows adding each WeChat payment method separately and shows every card', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: {
        ...savedSettings.settings,
        providers: { wechat: { enabled: true, wechat_scene: 'native' } },
      },
      secrets_configured: {},
    });
    mocks.savePaymentSettings.mockImplementation(
      async (_siteId: string, update: { settings: PaymentSettings; revision: number }) => ({
        ...savedSettings,
        settings: update.settings,
        revision: update.revision + 1,
        secrets_configured: {},
      }),
    );
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));
    expect(container.querySelectorAll('.pay-interface-card')).toHaveLength(1);
    expect(container.textContent).toContain('Native支付');

    await click(buttonByText('添加支付接口'));
    const layer = modal();
    const select = layer.querySelector<HTMLSelectElement>('select');
    if (!select) throw new Error('找不到支付接口类型选择框');
    expect([...select.options].map((option) => option.value)).toContain('wechat');

    await choose(select, 'wechat');
    expect(radioLabels(layer)).toEqual(['JSAPI', 'H5支付', 'Native支付 (已添加)']);
    expect(layer.querySelector<HTMLInputElement>('input[type="radio"][value="native"]')?.disabled).toBe(true);
    expect(layer.querySelector<HTMLInputElement>('input[type="radio"]:checked')?.value).toBe('jsapi');
    expect(fieldByLabel(layer, '公众号 AppID')).toBeTruthy();
    expect(fieldByLabel(layer, '商户号 mchid')).toBeTruthy();
    expect(fieldByLabel(layer, '商户证书序列号')).toBeTruthy();
    expect(fieldByLabel(layer, '微信支付公钥 ID')).toBeTruthy();
    expect(fieldByLabel(layer, '商户私钥')).toBeTruthy();
    expect(fieldByLabel(layer, 'APIv3 密钥')).toBeTruthy();
    expect(fieldByLabel(layer, '微信支付公钥')).toBeTruthy();
    await chooseRadio(layer, 'jsapi');
    expect(fieldByLabel(layer, 'JSAPI 支付授权目录')).toBeTruthy();
    expect(fieldByLabel(layer, 'JSAPI 网页授权域名')).toBeTruthy();
    expect(fieldByLabel(layer, '公众号 AppSecret')).toBeTruthy();
    await chooseRadio(layer, 'h5');
    expect(fieldByLabel(layer, 'H5支付域名')).toBeTruthy();
    await click(buttonByText('确认添加', layer));
    await settle(2);
    const [, firstUpdate] = mocks.savePaymentSettings.mock.calls.at(-1) as [
      string,
      { settings: PaymentSettings; revision: number },
    ];
    expect(firstUpdate.settings.providers.wechat?.enabled).toBe(true);
    expect(firstUpdate.settings.payment_interfaces).toHaveLength(2);
    expect(firstUpdate.settings.payment_interfaces?.map((item) => item.option)).toEqual(['native', 'h5']);
    expect(mocks.push).toHaveBeenCalledWith('ok', '支付接口已添加');
    expect(container.querySelectorAll('.pay-interface-card')).toHaveLength(2);
    expect(container.textContent).toContain('Native支付');
    expect(container.textContent).toContain('H5支付');

    // Add the remaining Native/JSAPI/H5 set: with native and h5 present, the
    // first free WeChat option must be JSAPI.
    await click(buttonByText('添加支付接口'));
    const secondLayer = modal();
    const secondSelect = secondLayer.querySelector<HTMLSelectElement>('select');
    if (!secondSelect) throw new Error('找不到支付接口类型选择框');
    await choose(secondSelect, 'wechat');
    expect(secondLayer.querySelector<HTMLInputElement>('input[type="radio"]:checked')?.value).toBe('jsapi');
    await click(buttonByText('确认添加', secondLayer));
    await settle(2);
    const [, secondUpdate] = mocks.savePaymentSettings.mock.calls.at(-1) as [
      string,
      { settings: PaymentSettings; revision: number },
    ];
    expect(secondUpdate.settings.payment_interfaces?.map((item) => item.option)).toEqual([
      'native',
      'h5',
      'jsapi',
    ]);
    expect(container.querySelectorAll('.pay-interface-card')).toHaveLength(3);
    expect(container.textContent).toContain('JSAPI');
    expect(container.textContent).toContain('H5支付');
    expect(container.textContent).toContain('Native支付');

    await click(buttonByText('添加支付接口'));
    const fullLayer = modal();
    const fullSelect = fullLayer.querySelector<HTMLSelectElement>('select');
    if (!fullSelect) throw new Error('找不到支付接口类型选择框');
    await choose(fullSelect, 'wechat');
    expect([...fullLayer.querySelectorAll<HTMLInputElement>('input[type="radio"]')].every((radio) => radio.disabled)).toBe(true);
    expect(buttonByText('确认添加', fullLayer).disabled).toBe(true);
    expect(fullLayer.textContent).toContain('该接口类型的全部支付方式均已添加。');
  });

  it('does not treat a remembered WeChat scene as an added interface', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: {
        ...savedSettings.settings,
        providers: { wechat: { enabled: false, wechat_scene: 'jsapi', wechat_h5_disabled: true } },
      },
      secrets_configured: {},
    });
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));

    expect(container.querySelectorAll('.pay-interface-card')).toHaveLength(0);
    await click(buttonByText('添加支付接口'));
    const layer = modal();
    const interfaceSelect = layer.querySelector<HTMLSelectElement>('select');
    if (!interfaceSelect) throw new Error('找不到支付接口类型选择框');
    expect([...interfaceSelect.options].map((option) => option.value)).toContain('wechat');
  });

  it('adds Delete configuration before the setup action and keeps everything when choosing Keep it', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: {
        ...savedSettings.settings,
        providers: { alipay: { enabled: true, app_id: '2021000000000000' } },
        payment_interfaces: [{ id: 'if-alipay-page', provider: 'alipay', option: 'page' }],
      },
      secrets_configured: {},
    });
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));
    const card = container.querySelector<HTMLElement>('.pay-interface-card');
    if (!card) throw new Error('找不到支付宝支付接口卡片');
    const actions = [...card.querySelectorAll<HTMLButtonElement>('.pay-interface-card-foot button')];
    expect(actions.map((button) => button.textContent?.trim())).toEqual(['删除配置', '完善配置']);

    // 支付宝卡片只展示支付方式，不再展示已移除的签名算法选择。
    const metas = card.querySelectorAll('.pay-interface-meta');
    expect(metas).toHaveLength(1);
    expect(metas[0]?.textContent).toContain('支付方式');
    expect(metas[0]?.textContent).toContain('电脑网站支付');
    expect(metas[0]?.textContent).not.toContain('签名算法');

    await click(buttonByText('删除配置', card));
    const warning = modal();
    expect(warning.textContent).toContain('确认要删除这个支付配置吗');
    expect(buttonByText('再想想', warning)).toBeTruthy();
    expect(buttonByText('确认删除', warning)).toBeTruthy();
    await click(buttonByText('再想想', warning));

    expect(document.querySelector('.modal-layer')).toBeNull();
    expect(container.querySelectorAll('.pay-interface-card')).toHaveLength(1);
    expect(container.querySelector('.pay-interface-meta')?.textContent).toContain('电脑网站支付');
    expect(mocks.savePaymentSettings).not.toHaveBeenCalled();
    expect(mocks.push).not.toHaveBeenCalled();
  });

  it('removes only the confirmed Alipay card when another method for that provider remains', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: {
        ...savedSettings.settings,
        providers: {
          alipay: {
            enabled: true,
            app_id: '2021000000000000',
            alipay_scene: 'face',
            alipay_jsapi_domain: 'pay.example.com',
          },
        },
        payment_interfaces: [
          { id: 'if-alipay-jsapi', provider: 'alipay', option: 'jsapi' },
          { id: 'if-alipay-face', provider: 'alipay', option: 'face' },
        ],
      },
      secrets_configured: { 'alipay.private_key': true, 'alipay.public_key': true },
    });
    mocks.savePaymentSettings.mockImplementation(
      async (_siteId: string, update: { settings: PaymentSettings; revision: number }) => ({
        ...savedSettings,
        settings: update.settings,
        revision: update.revision + 1,
        secrets_configured: { 'alipay.private_key': true, 'alipay.public_key': true },
      }),
    );
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));
    const cards = [...container.querySelectorAll<HTMLElement>('.pay-interface-card')];
    const faceCard = cards.find((card) => card.querySelector('.pay-interface-meta')?.textContent?.includes('当面付'));
    if (!faceCard) throw new Error('找不到支付宝当面付卡片');
    await click(buttonByText('删除配置', faceCard));
    await click(buttonByText('确认删除', modal()));
    await settle(2);

    expect(mocks.savePaymentSettings).toHaveBeenCalledTimes(1);
    const [, update] = mocks.savePaymentSettings.mock.calls[0] as [
      string,
      {
        settings: PaymentSettings;
        revision: number;
        secrets: Record<string, string>;
        clear_secrets: string[];
      },
    ];
    expect(update.secrets).toEqual({});
    expect(update.clear_secrets).toEqual([]);
    expect(update.settings.payment_interfaces?.map((item) => item.id)).toEqual(['if-alipay-jsapi']);
    expect(update.settings.providers.alipay).toMatchObject({
      enabled: true,
      app_id: '2021000000000000',
      alipay_scene: 'jsapi',
      alipay_jsapi_domain: 'pay.example.com',
    });
    expect(document.querySelector('.modal-layer')).toBeNull();
    const remaining = [...container.querySelectorAll<HTMLElement>('.pay-interface-card')];
    expect(remaining).toHaveLength(1);
    expect(remaining[0]?.querySelector('.pay-interface-meta')?.textContent).toContain('JSAPI支付');
    expect(remaining[0]?.querySelector('.pay-interface-meta')?.textContent).not.toContain('当面付');
    expect(mocks.push).toHaveBeenCalledWith('ok', '支付配置已删除');
  });

  it('removes the last card of a provider together with its provider configuration and credentials', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: {
        ...savedSettings.settings,
        providers: { alipay: { enabled: true, app_id: '2021000000000000' } },
        payment_interfaces: [{ id: 'only-alipay-page', provider: 'alipay', option: 'page' }],
      },
      secrets_configured: { 'alipay.private_key': true, 'alipay.public_key': true },
    });
    mocks.savePaymentSettings.mockImplementation(
      async (_siteId: string, update: { settings: PaymentSettings; revision: number }) => ({
        ...savedSettings,
        settings: update.settings,
        revision: update.revision + 1,
        secrets_configured: {},
      }),
    );
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));
    await click(buttonByText('删除配置', container.querySelector<HTMLElement>('.pay-interface-card') ?? container));
    await click(buttonByText('确认删除', modal()));
    await settle(2);

    const [, update] = mocks.savePaymentSettings.mock.calls[0] as [
      string,
      { settings: PaymentSettings; clear_secrets: string[]; secrets: Record<string, string> },
    ];
    expect(update.secrets).toEqual({});
    expect(update.clear_secrets).toEqual(['alipay.private_key', 'alipay.public_key']);
    expect(update.settings.payment_interfaces).toEqual([]);
    expect(update.settings.providers.alipay).toBeUndefined();
    expect(container.querySelectorAll('.pay-interface-card')).toHaveLength(0);
    expect(container.textContent).toContain('还没有添加支付接口');
    expect(mocks.push).toHaveBeenCalledWith('ok', '支付配置已删除');
  });

  it('keeps the Epay algorithm value on the same meta row as its payment method', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: {
        ...savedSettings.settings,
        providers: {
          epay: {
            enabled: true,
            gateway_url: 'https://epay.example.com',
            pid: '1001',
            card_type: 'alipay',
            epay_algorithm: 'v2',
          },
        },
        payment_interfaces: [{ id: 'if-epay-alipay', provider: 'epay', option: 'alipay', algorithm: 'v2' }],
      },
      secrets_configured: {},
    });
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));
    const metas = container.querySelectorAll('.pay-interface-meta');
    expect(metas).toHaveLength(1);
    expect(metas[0]?.textContent).toContain('支付方式');
    expect(metas[0]?.textContent).toContain('支付宝');
    expect(metas[0]?.textContent).toContain('算法');
    expect(metas[0]?.textContent).toContain('v2');
  });

  it('uses the Epay v1 dialog size for WeChat, Alipay and Epay v2 with scrollable hidden-scrollbar content', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: { ...savedSettings.settings, providers: {} },
      secrets_configured: {},
    });
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));
    await click(buttonByText('添加支付接口'));
    const layer = modal();
    const dialog = layer.querySelector<HTMLElement>('.modal');
    const typeSelect = (): HTMLSelectElement => layer.querySelector<HTMLSelectElement>('#payment-interface-type') as HTMLSelectElement;
    if (!dialog) throw new Error('找不到支付接口弹窗卡片');
    await choose(typeSelect(), 'epay');
    expect(dialog.classList.contains('pay-interface-config-modal')).toBe(true);
    expect(dialog.classList.contains('is-uniform-height')).toBe(true);
    expect(dialog.classList.contains('is-scrolling')).toBe(false);
    await choose(layer.querySelector<HTMLSelectElement>('#payment-interface-algorithm') as HTMLSelectElement, 'v2');
    expect(dialog.classList.contains('is-uniform-height')).toBe(true);
    expect(dialog.classList.contains('is-scrolling')).toBe(true);
    for (const provider of ['wechat', 'alipay']) {
      await choose(typeSelect(), provider);
      expect(dialog.classList.contains('is-uniform-height')).toBe(true);
      expect(dialog.classList.contains('is-scrolling')).toBe(true);
    }
    for (const provider of ['stripe', 'paypal']) {
      await choose(typeSelect(), provider);
      expect(dialog.classList.contains('is-uniform-height')).toBe(false);
      expect(dialog.classList.contains('is-scrolling')).toBe(false);
    }
  });

  it('merges legacy debit/credit Stripe records into one bank-card interface without payment-method options', async () => {
    mocks.adminPaymentSettings.mockResolvedValue({
      ...savedSettings,
      settings: {
        ...savedSettings.settings,
        providers: { stripe: { enabled: true } },
        payment_interfaces: [
          { id: 'stripe-debit', provider: 'stripe', option: 'debit' },
          { id: 'stripe-credit', provider: 'stripe', option: 'credit', image_url: 'https://cdn.example.com/card.png' },
        ],
      },
      secrets_configured: { 'stripe.secret_key': true, 'stripe.webhook_secret': true },
    });
    await mount(createElement(MemoryRouter, null, createElement(PaymentsInterfacesPage)));
    const cards = container.querySelectorAll<HTMLElement>('.pay-interface-card');
    expect(cards).toHaveLength(1);
    expect(cards[0]?.querySelector('.pay-interface-card-title strong')?.textContent).toBe('银行卡（Stripe）');
    expect(cards[0]?.querySelector('.pay-interface-meta')).toBeNull();
    await click(buttonByText('添加支付接口'));
    const layer = modal();
    const typeSelect = layer.querySelector<HTMLSelectElement>('#payment-interface-type') as HTMLSelectElement;
    expect(typeSelect.value).toBe('paypal');
    await choose(typeSelect, 'stripe');
    expect(buttonByText('确认添加', layer).disabled).toBe(true);
    expect(layer.textContent).toContain('银行卡支付已添加，无需重复添加。');
  });
});
