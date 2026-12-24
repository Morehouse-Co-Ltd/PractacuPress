import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { act, createElement, useEffect, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router-dom';
import type { Me, Session, Site, User, WebConfig } from '../../types';
import type { Backend } from '../../lib/backend';
import { BackendProvider } from '../../lib/backend';
import { AuthProvider } from '../../lib/session';
import { ToastProvider } from '../../lib/toast';
import { DEFAULT_CUSTOMIZATION, readCustomization } from '../../lib/customize';
import { setLocale } from '../../lib/i18n';
import { SettingsPage } from './Settings';

/**
 * 站点设置页的自动保存，以及 O-3 注册开关的语义。
 *
 * 页面已经没有「保存修改」按钮：改动在停手约 700ms 后自动写到设置 PATCH。
 * 这里用真实计时器等防抖窗口过去（`waitFor` / `waitPastAutoSave`），不再点按钮。
 */

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const USER: User = {
  id: 'usr_owner',
  display_name: '站长',
  locale: 'zh-CN',
  status: 'active',
  created_at: '2026-11-01T00:00:00Z',
};

const SESSION: Session = {
  user: USER,
  token_type: 'Bearer',
  access_token: 'access',
  access_expires_at: '2026-11-02T01:00:00Z',
  refresh_expires_at: '2026-12-02T00:00:00Z',
  csrf_token: 'csrf',
};

const ME: Me = { user: USER, role: 'platform_admin', site_id: 'site_1' };

function siteOf(registrationOpen: boolean): Site {
  return {
    id: 'site_1',
    slug: 'practacu',
    name: 'Practacu Press',
    domain: '',
    created_at: '2026-10-01T00:00:00Z',
    visibility_mode: 'public',
    publish_mode: 'review',
    disabled: false,
    description: '',
    registration_open: registrationOpen,
  };
}

function configOf(): WebConfig {
  return {
    version: 1,
    setup_complete: true,
    mode: 'live',
    api_base: 'http://api.test',
    site_id: 'site_1',
    database: 'sqlite',
    created_at: '2026-11-01T00:00:00Z',
    docs_url: 'http://api.test/api/v1/docs',
  };
}

interface FakeBackend {
  backend: Backend;
  updateSite: ReturnType<typeof vi.fn>;
}

function fakeBackend(site: Site): FakeBackend {
  const updateSite = vi.fn(async () => undefined);
  const backend = {
    mode: 'live' as const,
    origin: 'http://api.test',
    refresh: async () => SESSION,
    me: async () => ME,
    site: async () => site,
    updateSite,
    setSiteDomain: vi.fn(async () => undefined),
  } as unknown as Backend;
  return { backend, updateSite };
}

let container: HTMLDivElement;
let root: Root | null = null;

beforeEach(() => {
  localStorage.clear();
  container = document.createElement('div');
  document.body.appendChild(container);
});

afterEach(async () => {
  await act(async () => {
    root?.unmount();
  });
  root = null;
  container.remove();
  localStorage.clear();
  setLocale('zh-CN');
});

async function waitFor(check: () => boolean, timeoutMs = 3000): Promise<void> {
  const start = Date.now();
  while (Date.now() - start < timeoutMs) {
    if (check()) return;
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
  }
  throw new Error('等待界面进入预期状态超时');
}

/**
 * 等过自动保存的防抖窗口。
 *
 * 用来断言「什么都没有发生」：水合 / 只渲染不应触发任何写入。
 */
async function waitPastAutoSave(): Promise<void> {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 900));
  });
}

async function renderSettings(backend: Backend): Promise<void> {
  await act(async () => {
    root = createRoot(container);
    root.render(
      createElement(ToastProvider, null,
        createElement(BackendProvider, {
          backend,
          children: createElement(AuthProvider, {
            config: configOf(),
            backend,
            onConfigChange: () => undefined,
            children: createElement(MemoryRouter, {
              children: createElement(SettingsPage),
            }),
          }),
        }),
      ),
    );
  });
}

describe('站点设置页的注册开关', () => {
  it('autosaves registration_open=false in the settings PATCH when turned off', async () => {
    const { backend, updateSite } = fakeBackend(siteOf(true));

    await renderSettings(backend);

    await waitFor(() => !!container.querySelector('button[aria-label="开放注册"]'));
    const toggle = container.querySelector<HTMLButtonElement>('button[aria-label="开放注册"]')!;
    expect(toggle.getAttribute('aria-checked')).toBe('true');

    await act(async () => {
      toggle.click();
    });
    expect(toggle.getAttribute('aria-checked')).toBe('false');

    // 没有「保存修改」按钮：等防抖窗口过去，设置 PATCH 应该自己发出去。
    await waitFor(() => updateSite.mock.calls.length > 0);
    expect(updateSite).toHaveBeenCalledWith(
      'site_1',
      expect.objectContaining({ registration_open: false }),
    );
    // 保存成功后状态角标会显示「已自动保存」（同时有 toast）。
    await waitFor(() => (container.textContent ?? '').includes('已自动保存'));
    // 自动保存不能因为 applySite / 水合重算又发一次重复请求。
    await waitPastAutoSave();
    expect(updateSite).toHaveBeenCalledTimes(1);
  });

  it('shows the switch as on for an open site and leaves it untouched without edits', async () => {
    const { backend, updateSite } = fakeBackend(siteOf(true));

    await renderSettings(backend);

    await waitFor(() => !!container.querySelector('button[aria-label="开放注册"]'));
    const toggle = container.querySelector<HTMLButtonElement>('button[aria-label="开放注册"]')!;
    expect(toggle.getAttribute('aria-checked')).toBe('true');
    // 挂载 / 水合只建立基线：等过防抖窗口也不该发出保存请求。
    await waitPastAutoSave();
    expect(updateSite).not.toHaveBeenCalled();
  });
});

interface ConfigHarness {
  config: () => WebConfig;
}

/**
 * 真实 AuthProvider + 受控 config 的测试外壳。
 *
 * 语言切换走 customization 更新，需要父组件像 App 一样把 patch 合并回 config，
 * 再把新的 language 同步到 i18n；真正的 App 里这两步由 applyConfig 和 layout
 * effect 完成。这里复刻同一条链路，才能断言界面确实随语言切换。
 */
async function renderSettingsWithConfig(backend: Backend, initial: WebConfig): Promise<ConfigHarness> {
  let latest = initial;
  function Harness() {
    const [cfg, setCfg] = useState<WebConfig>(initial);
    latest = cfg;
    useEffect(() => {
      setLocale(readCustomization(cfg).language);
    }, [cfg]);
    return createElement(AuthProvider, {
      config: cfg,
      backend,
      onConfigChange: (patch: Partial<WebConfig>) => {
        setCfg((prev) => ({ ...prev, ...patch }));
      },
      children: createElement(MemoryRouter, null, createElement(SettingsPage)),
    });
  }
  await act(async () => {
    root = createRoot(container);
    root.render(
      createElement(
        ToastProvider,
        null,
        createElement(BackendProvider, { backend, children: createElement(Harness) }),
      ),
    );
  });
  return { config: () => latest };
}

describe('站点设置 → 基础设置：站点语言切换', () => {
  it('中文 / English 切换按钮立即切换站点语言，且不触发基础设置自动保存', async () => {
    const { backend, updateSite } = fakeBackend(siteOf(true));
    const initial: WebConfig = {
      ...configOf(),
      customization: { ...DEFAULT_CUSTOMIZATION, language: 'zh-CN' },
    };
    const handle = await renderSettingsWithConfig(backend, initial);

    await waitFor(() => !!container.querySelector('.setting-language-switch'));
    const switchGroup = container.querySelector('.setting-language-switch')!;
    expect(switchGroup.getAttribute('role')).toBe('group');
    expect(switchGroup.getAttribute('aria-label')).toBe('站点语言');
    // 站点语言是后台入口地址右侧的普通设置行（不是高亮块）。
    const filingSwitch = container.querySelector<HTMLButtonElement>(
      'button[role="switch"][aria-label="在页脚展示中国内地备案信息"]',
    );
    expect(filingSwitch).not.toBeNull();
    const languageRow = container.querySelector<HTMLElement>('.setting-language-row')!;
    const adminPathField = container.querySelector('#setting-admin-path')?.closest('.field');
    const adminPathGrid = adminPathField?.parentElement;
    expect(adminPathGrid?.classList.contains('form-grid')).toBe(true);
    expect(adminPathField?.nextElementSibling).toBe(languageRow);
    expect(
      Boolean(languageRow.compareDocumentPosition(filingSwitch!) & Node.DOCUMENT_POSITION_FOLLOWING),
    ).toBe(true);
    expect(languageRow.parentElement).toBe(adminPathGrid);
    const buttonOf = (text: string) =>
      [...switchGroup.querySelectorAll<HTMLButtonElement>('button')].find(
        (node) => node.textContent?.trim() === text,
      )!;
    expect(buttonOf('简体中文').getAttribute('aria-pressed')).toBe('true');
    expect(buttonOf('English').getAttribute('aria-pressed')).toBe('false');
    await waitFor(() => document.documentElement.lang === 'zh-CN');

    await act(async () => buttonOf('English').click());
    await waitFor(() => handle.config().customization?.language === 'en');
    await waitFor(() => (container.textContent ?? '').includes('Site settings'));
    expect(document.documentElement.lang).toBe('en');
    expect(container.textContent).toContain('Basic settings');
    expect(container.textContent).toContain('Site language');
    expect(container.textContent).toContain(
      'Switch the front end and dashboard to the selected language immediately and save it as the site default.',
    );
    const englishPressed = () =>
      [...container.querySelectorAll<HTMLButtonElement>('.setting-language-switch button')].find(
        (node) => node.textContent?.trim() === 'English',
      )!;
    const chinesePressed = () =>
      [...container.querySelectorAll<HTMLButtonElement>('.setting-language-switch button')].find(
        (node) => node.textContent?.trim() === '简体中文',
      )!;
    expect(englishPressed().getAttribute('aria-pressed')).toBe('true');
    expect(chinesePressed().getAttribute('aria-pressed')).toBe('false');

    // 语言是站点设计的一部分（customization），不是基础设置表单字段：不能顺带 PATCH 站点设置。
    await waitPastAutoSave();
    expect(updateSite).not.toHaveBeenCalled();

    await act(async () => chinesePressed().click());
    await waitFor(() => handle.config().customization?.language === 'zh-CN');
    await waitFor(() => (container.textContent ?? '').includes('站点设置'));
    expect(document.documentElement.lang).toBe('zh-CN');
    expect(container.textContent).toContain('基础设置');
    expect(
      [...container.querySelectorAll<HTMLButtonElement>('.setting-language-switch button')].find(
        (node) => node.textContent?.trim() === '简体中文',
      )?.getAttribute('aria-pressed'),
    ).toBe('true');
    await waitPastAutoSave();
    expect(updateSite).not.toHaveBeenCalled();
  });
});

describe('站点设置页不再包含媒体额度', () => {
  it('does not render the media quota field after the move', async () => {
    const { backend } = fakeBackend(siteOf(true));

    await renderSettings(backend);
    await waitFor(() => !!container.querySelector('button[aria-label="开放注册"]'));

    expect(container.querySelector('input[aria-label="本站媒体额度（MB）"]')).toBeNull();
    expect(container.textContent ?? '').not.toContain('媒体额度');
  });
});

describe('站点设置 → 站点形态：合并注册、访客与发布设置', () => {
  const siteKindPanelOf = (): HTMLElement | undefined =>
    [...container.querySelectorAll<HTMLElement>('.panel')].find(
      (panel) => panel.querySelector('.panel-head h3')?.textContent?.trim() === '站点形态',
    );

  it('把注册与账户、访客模式、发布模式收进同一张站点形态面板', async () => {
    const { backend } = fakeBackend(siteOf(true));
    await renderSettings(backend);
    await waitFor(() => !!container.querySelector('button[aria-label="开放注册"]'));

    const panel = siteKindPanelOf();
    expect(panel).toBeTruthy();
    expect(panel?.querySelector('input[name="site-kind"]')).not.toBeNull();
    expect(panel?.querySelector('button[aria-label="开放注册"]')).not.toBeNull();
    expect(panel?.querySelectorAll('input[name="visibility"]')).toHaveLength(2);
    expect(panel?.querySelectorAll('input[name="publish-mode-setting"]')).toHaveLength(3);
    const panelTitles = [...container.querySelectorAll('.panel .panel-head h3')].map((node) =>
      node.textContent?.trim(),
    );
    expect(panelTitles.filter((title) => title === '站点形态')).toHaveLength(1);
    expect(panelTitles).not.toContain('注册与账户');
    expect(panelTitles).not.toContain('访客模式');
    expect(panelTitles).not.toContain('发布模式');
    const subsections = [...(panel?.querySelectorAll<HTMLElement>('.site-kind-subsection') ?? [])];
    expect(subsections.map((node) => node.querySelector('h4')?.textContent?.trim())).toEqual([
      '注册与账户',
      '访客模式',
      '发布模式',
    ]);
    for (const subsection of subsections) {
      expect(subsection.getAttribute('role')).toBe('group');
      expect(subsection.getAttribute('aria-labelledby')).toBe(subsection.querySelector('h4')?.id);
    }
  });

  it('合并后的访客模式与发布模式选项仍会自动保存', async () => {
    const { backend, updateSite } = fakeBackend(siteOf(true));
    await renderSettings(backend);
    await waitFor(() => !!container.querySelector('button[aria-label="开放注册"]'));
    const panel = siteKindPanelOf()!;

    const membersOnly = [...panel.querySelectorAll<HTMLInputElement>('input[name="visibility"]')].find(
      (input) => input.closest('label')?.textContent?.includes('登录后浏览'),
    )!;
    await act(async () => membersOnly.click());
    await waitFor(() => updateSite.mock.calls.length > 0);
    expect(updateSite).toHaveBeenCalledWith(
      'site_1',
      expect.objectContaining({ visibility_mode: 'members_only' }),
    );
    await waitFor(() => (container.textContent ?? '').includes('已自动保存'));

    const openPublish = [...panel.querySelectorAll<HTMLInputElement>('input[name="publish-mode-setting"]')].find(
      (input) => input.closest('label')?.textContent?.includes('开放发布'),
    )!;
    await act(async () => openPublish.click());
    await waitFor(() =>
      updateSite.mock.calls.some(
        (call) => (call[1] as { publish_mode?: string } | undefined)?.publish_mode === 'open',
      ),
    );
    expect(updateSite).toHaveBeenLastCalledWith(
      'site_1',
      expect.objectContaining({ visibility_mode: 'members_only', publish_mode: 'open' }),
    );
  });

  it('个人博客仍在同一张站点形态面板内显示固定规则并禁用注册开关', async () => {
    const { backend } = fakeBackend(siteOf(true));
    await renderSettingsWithConfig(backend, { ...configOf(), site_kind: 'personal' });
    await waitFor(() => !!container.querySelector('button[aria-label="开放注册"]'));

    const panel = siteKindPanelOf();
    expect(panel).toBeTruthy();
    const toggle = panel?.querySelector<HTMLButtonElement>('button[aria-label="开放注册"]');
    expect(toggle?.disabled).toBe(true);
    expect(panel?.querySelectorAll('input[name="visibility"]')).toHaveLength(0);
    expect(panel?.querySelectorAll('input[name="publish-mode-setting"]')).toHaveLength(0);
    expect(panel?.textContent).toContain('固定的阅读与发布规则');
    expect(panel?.querySelector('.site-kind-subsection h4')?.textContent?.trim()).toBe('注册与账户');
    expect(
      [...container.querySelectorAll('.panel .panel-head h3')].map((node) => node.textContent?.trim()),
    ).not.toContain('注册与账户');
  });
});

describe('站点设置 → 基础设置：简介上限与字段布局', () => {
  it('把站点图标放到访问域名下方，并将站点简介限制为 50 字', async () => {
    const { backend } = fakeBackend(siteOf(true));
    await renderSettings(backend);
    await waitFor(() => !!container.querySelector('#setting-description'));

    const description = container.querySelector<HTMLTextAreaElement>('#setting-description')!;
    const icon = container.querySelector<HTMLInputElement>('#setting-site-icon')!;
    const grid = description.closest('.form-grid');
    expect(grid).toBeTruthy();
    expect(icon.closest('.form-grid')).toBe(grid);
    expect(
      [...grid!.children].map((field) =>
        field.querySelector('.field-label')?.textContent?.trim(),
      ).filter(Boolean),
    ).toEqual(['站点名称', '访问域名', '站点简介', '站点图标', '后台入口地址']);
    expect(grid!.lastElementChild).toBe(container.querySelector('.setting-language-row'));
    expect(
      container.querySelector('#setting-admin-path')?.closest('.field')?.nextElementSibling,
    ).toBe(grid!.lastElementChild);
    expect(description.maxLength).toBe(50);
    expect(description.closest('.field')?.querySelector('.field-aside')?.textContent).toBe(
      '0/50',
    );
  });
});
