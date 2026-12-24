import { afterEach, describe, expect, it, vi } from 'vitest';

/**
 * AdminShell 的导航必须真的消费 adminPageRegistry，而不是继续写死性能面板那一行。
 *
 * 这里不渲染整个 App（那会牵扯安装配置与后端），只把 AdminShell 依赖的登录态 /
 * 权限 / 后端 / 后台明暗模式换成稳定的假实现，然后断言：
 * - 内置扩展 pp.performance 注册的页面出现在「概览」分组、紧贴仪表盘；
 * - 非平台管理员看不到 overview 组的扩展页；
 * - extensions 组的页面进入「扩展页面」新分组；
 * - 标题取注册页 label（旧的 /admin/system 标题映射已移除）；
 * - 旧地址 /admin/system 的 nav 项已不存在。
 */

const state = vi.hoisted(() => ({
  role: 'platform_admin' as string,
  permission: true,
  adminUi: 'classic' as string,
}));

/** 稳定的后端桩：每个组件渲染都返回同一个对象，避免 useMediaSrc 的 effect 依赖抖动。 */
const backendStub = vi.hoisted(() => ({
  origin: 'http://api.test',
  listContent: async () => ({ items: [] }),
  allComments: async () => ({ items: [], counts: {} }),
  reports: async () => [],
}));

vi.mock('../lib/session', () => ({
  useAuth: () => ({
    me: {
      role: state.role,
      user: { id: 'u1', display_name: 'Admin', email: 'admin@example.com' },
    },
    site: { name: 'Practacu', domain: 'press.local' },
    logout: async () => undefined,
    config: { mode: 'demo', admin_ui: state.adminUi },
  }),
}));

vi.mock('../lib/backend', () => ({
  isDemo: () => true,
  useBackend: () => backendStub,
}));

vi.mock('../lib/usePermissions', () => ({
  usePermissions: () => ({ can: () => state.permission, personal: false }),
}));

vi.mock('../lib/adminTheme', () => ({
  useAdminTheme: () => ({ mode: 'light', setMode: () => undefined, toggle: () => undefined }),
}));

import { act, createElement } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter, Route, Routes } from 'react-router-dom';
import { AdminShell } from './AdminShell';
import { adminPageRegistry } from '../lib/plugins/adminRegistry';
// 副作用导入：内置扩展（性能面板）在导入时注册到 adminPageRegistry。
import '../lib/extensions/builtin';

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | null = null;
let container: HTMLDivElement;

const TEST_PLUGIN = 'test.adminshell';

afterEach(async () => {
  await act(async () => root?.unmount());
  root = null;
  container.remove();
  adminPageRegistry.clearPlugin(TEST_PLUGIN);
  state.role = 'platform_admin';
  state.permission = true;
  state.adminUi = 'classic';
  try {
    localStorage.removeItem('pp.admin.nav.folded');
    localStorage.removeItem('pp.admin.side.collapsed');
  } catch {
    /* happy-dom 的存储不可用时不影响其它用例 */
  }
});

async function renderAt(path: string): Promise<void> {
  container = document.createElement('div');
  document.body.appendChild(container);
  root = createRoot(container);
  await act(async () => {
    root?.render(
      createElement(
        MemoryRouter,
        { initialEntries: [path] },
        createElement(
          Routes,
          null,
          createElement(
            Route,
            { path: '/admin', element: createElement(AdminShell) },
            createElement(Route, { index: true, element: createElement('div', null, 'dashboard') }),
            createElement(Route, {
              path: 'ext/:pageId',
              element: createElement('div', { id: 'ext-outlet' }, 'extension page'),
            }),
            createElement(Route, {
              path: '*',
              element: createElement('div', { id: 'admin-child' }, 'admin child page'),
            }),
          ),
        ),
      ),
    );
  });
}

function navHrefs(): string[] {
  return [...container.querySelectorAll<HTMLAnchorElement>('.admin-nav a')].map(
    (link) => link.getAttribute('href') ?? '',
  );
}

function navLabels(): string[] {
  return [...container.querySelectorAll<HTMLAnchorElement>('.admin-nav a')].map(
    (link) => link.textContent?.trim() ?? '',
  );
}

describe('AdminShell 的扩展导航', () => {
  it('左上角显示管理员身份卡，而不是站点域名', async () => {
    await renderAt('/admin');

    const card = container.querySelector('.admin-identity');
    expect(card).not.toBeNull();
    expect(card?.getAttribute('href')).toBe('/me');
    expect(card?.querySelector('.admin-identity-name')?.textContent).toBe('Admin');
    expect(card?.querySelector('.admin-identity-email')?.textContent).toBe('admin@example.com');
    expect(card?.querySelector('.admin-identity-online')).not.toBeNull();
    expect(container.textContent).not.toContain('press.local');
  });

  it('把站点级的后台界面风格落到 html[data-admin-ui]', async () => {
    state.adminUi = 'modern';
    await renderAt('/admin');

    expect(document.documentElement.dataset.adminUi).toBe('modern');
    // 明暗仍是独立属性：风格不该顺带改掉它。
    expect(document.documentElement.dataset.adminTheme).toBe('light');
  });

  it('「站点更新」排在「登录设置」之后', async () => {    await renderAt('/admin');

    const hrefs = navHrefs();
    const loginIndex = hrefs.indexOf('/admin/login-settings');
    const updateIndex = hrefs.indexOf('/admin/update');
    expect(loginIndex).toBeGreaterThanOrEqual(0);
    expect(updateIndex).toBeGreaterThan(loginIndex);
  });

  it('性能面板（内置扩展注册）出现在仪表盘之后，旧写死入口已移除', async () => {
    await renderAt('/admin');

    const hrefs = navHrefs();
    expect(hrefs[0]).toBe('/admin');
    expect(hrefs).toContain('/admin/ext/system');
    expect(hrefs.indexOf('/admin/ext/system')).toBe(1);
    expect(navLabels()).toContain('性能面板');
    expect(hrefs).not.toContain('/admin/system');
  });

  it('非平台管理员看不到 overview 组扩展页', async () => {
    state.role = 'admin';
    await renderAt('/admin');

    expect(navHrefs()).not.toContain('/admin/ext/system');
  });

  it('extensions 组的页面单独成「扩展页面」分组', async () => {
    adminPageRegistry.register(TEST_PLUGIN, {
      id: 'reports',
      path: 'reports',
      label: '扩展报表',
      icon: 'chart',
      group: 'extensions',
      render: () => null,
    });

    await renderAt('/admin');

    const groupLabels = [...container.querySelectorAll('.admin-nav-label')].map(
      (node) => node.textContent?.trim(),
    );
    expect(groupLabels).toContain('扩展页面');
    expect(navHrefs()).toContain('/admin/ext/reports');
    expect(navLabels()).toContain('扩展报表');
  });

  it('未知图标回退 grid（仍然画出图标），标题取注册页 label', async () => {
    adminPageRegistry.register(TEST_PLUGIN, {
      id: 'fallback',
      path: 'fallback',
      label: '无图标页面',
      icon: 'not-an-icon' as never,
      group: 'overview',
      render: () => null,
    });

    await renderAt('/admin/ext/fallback');

    const link = container.querySelector<HTMLAnchorElement>('a[href="/admin/ext/fallback"]');
    expect(link).not.toBeNull();
    const icon = link?.querySelector('svg');
    expect(icon).not.toBeNull();
    // 未知图标回退到 grid：grid 图标有子节点，空图标没有。
    expect((icon?.childElementCount ?? 0)).toBeGreaterThan(0);
    expect(container.querySelector('.admin-topbar h1')?.textContent).toBe('无图标页面');
    expect(container.querySelector('#ext-outlet')).not.toBeNull();
  });

  it('进入后台时命令面板保持关闭，Ctrl+K 才打开', async () => {
    await renderAt('/admin');

    // 回归：面板曾经被无条件挂载，进入后台就弹出遮罩。
    expect(document.querySelector('.admin-cmd-overlay')).toBeNull();

    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true }));
    });
    expect(document.querySelector('.admin-cmd-overlay')).not.toBeNull();

    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true }));
    });
    expect(document.querySelector('.admin-cmd-overlay')).toBeNull();
  });

  it('命令面板按权限过滤细节功能', async () => {
    state.permission = false;
    await renderAt('/admin');
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true }));
    });
    const input = document.querySelector<HTMLInputElement>('.admin-cmd-input');
    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        'value',
      )?.set;
      setter?.call(input, 'sitemap');
      input?.dispatchEvent(new Event('input', { bubbles: true }));
    });
    const labels = [...document.querySelectorAll<HTMLElement>('.admin-cmd-option')].map(
      (node) => node.textContent ?? '',
    );
    expect(labels.some((label) => label.includes('sitemap.xml'))).toBe(false);
  });

  it('非平台管理员搜不到平台专属的细节功能', async () => {
    state.role = 'admin';
    state.permission = true;
    await renderAt('/admin');
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true }));
    });
    const input = document.querySelector<HTMLInputElement>('.admin-cmd-input');
    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        'value',
      )?.set;
      setter?.call(input, 'cpu');
      input?.dispatchEvent(new Event('input', { bubbles: true }));
    });
    const labels = [...document.querySelectorAll<HTMLElement>('.admin-cmd-option')].map(
      (node) => node.textContent ?? '',
    );
    expect(labels.some((label) => label.includes('CPU 占用'))).toBe(false);
  });

  it('命令面板能搜到页面里的细节功能并导航', async () => {
    await renderAt('/admin');
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'k', metaKey: true, bubbles: true }));
    });

    const input = document.querySelector<HTMLInputElement>('.admin-cmd-input');
    expect(input).not.toBeNull();
    await act(async () => {
      const setter = Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        'value',
      )?.set;
      setter?.call(input, 'cpu');
      input?.dispatchEvent(new Event('input', { bubbles: true }));
    });

    const options = [...document.querySelectorAll<HTMLElement>('.admin-cmd-option')];
    expect(options.length).toBeGreaterThan(0);
    expect(options[0].textContent).toContain('CPU');

    await act(async () => {
      options[0].dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });
    expect(document.querySelector('.admin-cmd-overlay')).toBeNull();
    // CPU 占用属于内置性能面板扩展页，测试路由里渲染 #ext-outlet。
    expect(container.querySelector('#ext-outlet')).not.toBeNull();
  });

  it('「支付与订单」分组提供概览、订单、退款与拒付、支付接口、支付设置五个入口', async () => {
    await renderAt('/admin/payments/orders');

    const groupButton = [...container.querySelectorAll<HTMLButtonElement>('.admin-nav-label')].find(
      (node) => node.textContent?.trim() === '支付与订单',
    );
    expect(groupButton).toBeTruthy();
    const group = groupButton?.closest('.admin-nav-group');
    const links = [...(group?.querySelectorAll<HTMLAnchorElement>('.admin-nav-items a') ?? [])];
    expect(links.map((link) => link.getAttribute('href'))).toEqual([
      '/admin/payments/overview',
      '/admin/payments/orders',
      '/admin/payments/after-sales',
      '/admin/payments/interfaces',
      '/admin/payments',
    ]);
    expect(links.map((link) => link.textContent?.trim())).toEqual([
      '支付概览',
      '订单',
      '退款与拒付',
      '支付接口',
      '支付设置',
    ]);
    expect(links[1].classList.contains('is-active')).toBe(true);
    // 已迁移到新分组的子页面不再属于站点设置的横向二级导航。
    expect(container.querySelector('.admin-subnav')).toBeNull();
    expect(container.querySelector('.admin-topbar .crumb')?.textContent).toContain('订单');
  });

  it('「支付与订单」分组可折叠，折叠状态会持久化', async () => {
    await renderAt('/admin/payments/overview');

    const findGroup = () => {
      const button = [...container.querySelectorAll<HTMLButtonElement>('.admin-nav-label')].find(
        (node) => node.textContent?.trim() === '支付与订单',
      );
      return {
        button: button as HTMLButtonElement,
        group: button?.closest('.admin-nav-group') as HTMLElement,
      };
    };
    const first = findGroup();
    expect(first.button.getAttribute('aria-expanded')).toBe('true');
    expect(first.group.querySelectorAll('.admin-nav-items a').length).toBe(5);

    await act(async () => first.button.click());
    const folded = findGroup();
    expect(folded.button.getAttribute('aria-expanded')).toBe('false');
    expect(folded.group.querySelectorAll('.admin-nav-items a').length).toBe(0);
    expect(JSON.parse(localStorage.getItem('pp.admin.nav.folded') ?? '[]')).toContain('支付与订单');

    // 重新挂载（等价于刷新页面）后仍然保持折叠。
    await act(async () => root?.unmount());
    root = null;
    container.remove();
    await renderAt('/admin/payments/overview');
    const restored = findGroup();
    expect(restored.button.getAttribute('aria-expanded')).toBe('false');
    expect(restored.group.querySelectorAll('.admin-nav-items a').length).toBe(0);

    await act(async () => restored.button.click());
    expect(findGroup().button.getAttribute('aria-expanded')).toBe('true');
    expect(findGroup().group.querySelectorAll('.admin-nav-items a').length).toBe(5);
  });

  it('整个后台侧边栏仍可收起为图标栏并重新展开', async () => {
    await renderAt('/admin/payments/after-sales');

    const shell = container.querySelector('.admin-shell') as HTMLElement;
    expect(shell.classList.contains('is-side-collapsed')).toBe(false);
    await act(async () => {
      (container.querySelector('.admin-side-collapse') as HTMLButtonElement).click();
    });
    expect(shell.classList.contains('is-side-collapsed')).toBe(true);
    const toggle = container.querySelector('.admin-side-collapse') as HTMLButtonElement;
    expect(toggle.getAttribute('aria-label')).toBe('展开侧边栏');
    expect(toggle.getAttribute('aria-expanded')).toBe('false');
    await act(async () => toggle.click());
    expect(shell.classList.contains('is-side-collapsed')).toBe(false);
    expect((container.querySelector('.admin-side-collapse') as HTMLButtonElement).getAttribute('aria-expanded')).toBe('true');
  });

  it('「支付设置」已迁到「支付与订单」分组，不再是站点设置的二级页', async () => {
    await renderAt('/admin/payments');

    // 站点设置自己的二级导航与高亮都不应再接管支付设置页。
    expect(container.querySelector('.admin-subnav')).toBeNull();
    const paymentSettings = container.querySelector<HTMLAnchorElement>('.admin-nav a[href="/admin/payments"]');
    expect(paymentSettings?.textContent?.trim()).toBe('支付设置');
    expect(paymentSettings?.classList.contains('is-active')).toBe(true);
    const group = paymentSettings?.closest('.admin-nav-group');
    expect(group?.querySelector('.admin-nav-label')?.textContent?.trim()).toBe('支付与订单');
    expect(container.querySelector('.admin-nav a.is-active')?.textContent?.trim()).toBe('支付设置');
    expect(container.querySelector('.admin-topbar .crumb')?.textContent).toContain('支付设置');
  });

  it('在支付设置页上支付设置入口高亮，切到概览时不再误亮', async () => {
    await renderAt('/admin/payments/overview');

    const settingsLink = container.querySelector<HTMLAnchorElement>('.admin-nav a[href="/admin/payments"]');
    expect(settingsLink?.classList.contains('is-active')).toBe(false);
    // 概览页上只有概览高亮；支付设置入口必须用 end 精确匹配，不能被前缀匹配带亮。
    const activeLinks = [...container.querySelectorAll<HTMLAnchorElement>('.admin-nav a.is-active')];
    expect(activeLinks.map((link) => link.getAttribute('href'))).toEqual(['/admin/payments/overview']);
  });

  it('支付接口页面在「支付与订单」分组下正确高亮', async () => {
    await renderAt('/admin/payments/interfaces');

    const interfaceLink = container.querySelector<HTMLAnchorElement>('.admin-nav a[href="/admin/payments/interfaces"]');
    expect(interfaceLink?.textContent?.trim()).toBe('支付接口');
    expect(interfaceLink?.classList.contains('is-active')).toBe(true);
    const activeLinks = [...container.querySelectorAll<HTMLAnchorElement>('.admin-nav a.is-active')];
    expect(activeLinks.map((link) => link.getAttribute('href'))).toEqual(['/admin/payments/interfaces']);
    expect(container.querySelector('.admin-topbar .crumb')?.textContent).toContain('支付接口');
  });

  it('「用户」分组下新增「会员方案」页面入口并正确高亮', async () => {
    await renderAt('/admin/membership');

    const link = container.querySelector<HTMLAnchorElement>('.admin-nav a[href="/admin/membership"]');
    expect(link).not.toBeNull();
    expect(link?.textContent?.trim()).toBe('会员方案');
    expect(link?.classList.contains('is-active')).toBe(true);
    const group = link?.closest('.admin-nav-group');
    expect(group?.querySelector('.admin-nav-label')?.textContent?.trim()).toBe('用户');
    expect(group?.querySelector('a[href="/admin/users"]')).not.toBeNull();
    expect(container.querySelector('.admin-topbar .crumb')?.textContent).toContain('会员方案');
    expect(container.querySelector('.admin-topbar h1')?.textContent).toBe('会员方案');
    // 会员页是「用户」分组的独立页面，不应再被站点设置的二级导航接管。
    expect(container.querySelector('.admin-subnav')).toBeNull();
  });
});
