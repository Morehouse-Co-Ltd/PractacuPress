import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { act, createElement } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router-dom';
import type { WebConfig } from '../../types';
import type { Backend } from '../../lib/backend';
import { BackendProvider } from '../../lib/backend';
import { AuthProvider } from '../../lib/session';
import { ToastProvider } from '../../lib/toast';
import { ApiError, fallbackProblem } from '../../lib/api';
import { ADMIN_THEME_KEY, setAdminTheme } from '../../lib/adminTheme';
import { AuthPage } from './Auth';

/**
 * 后台登录页复用站点登录外壳，但亮暗必须跟随后台设置（data-admin-theme），
 * 而不是站点主题（data-mode）。读者普通登录页不能被套上后台属性。
 */

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

function configOf(patch: Partial<WebConfig> = {}): WebConfig {
  return {
    version: 1,
    setup_complete: true,
    mode: 'live',
    api_base: 'http://api.test',
    site_id: 'site_1',
    database: 'sqlite',
    created_at: '2026-11-02T00:00:00Z',
    docs_url: 'http://api.test/api/v1/docs',
    admin_ui: 'modern',
    ...patch,
  };
}

function anonymousBackend(overrides: Partial<Backend> = {}): Backend {
  const base = {
    mode: 'live' as const,
    origin: 'http://api.test',
    refresh: async () => {
      throw new ApiError({ ...fallbackProblem(401), code: 'unauthenticated' });
    },
    passwordResetPolicy: async () => ({ enabled: false }),
    phonePolicy: async () => ({ enabled: false }),
  };
  return { ...base, ...overrides } as unknown as Backend;
}

let container: HTMLDivElement;
let root: Root | null = null;

function clearAdminDataset(): void {
  const rootEl = document.documentElement;
  delete rootEl.dataset.surface;
  delete rootEl.dataset.adminTheme;
  delete rootEl.dataset.adminUi;
  rootEl.style.colorScheme = '';
}

beforeEach(() => {
  localStorage.clear();
  clearAdminDataset();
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
  clearAdminDataset();
});

async function renderLogin(entry: string, config: WebConfig = configOf()): Promise<void> {
  const backend = anonymousBackend();
  await act(async () => {
    root = createRoot(container);
    root.render(
      createElement(ToastProvider, null,
        createElement(BackendProvider, {
          backend,
          children: createElement(AuthProvider, {
            config,
            backend,
            onConfigChange: () => undefined,
            children: createElement(MemoryRouter, {
              initialEntries: [entry],
              children: createElement(AuthPage, { mode: 'login' }),
            }),
          }),
        }),
      ),
    );
  });
}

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

describe('后台登录页的后台明暗联动', () => {
  it('进入后台的登录页套用后台暗色与界面风格，卸载后清理属性', async () => {
    localStorage.setItem(ADMIN_THEME_KEY, 'dark');
    await renderLogin('/login?next=%2Fadmin');
    await waitFor(() => !!container.querySelector('#auth-email'));

    const html = document.documentElement;
    expect(html.dataset.surface).toBe('admin');
    expect(html.dataset.adminTheme).toBe('dark');
    expect(html.dataset.adminUi).toBe('modern');
    expect(html.style.colorScheme).toBe('dark');

    await act(async () => {
      root?.unmount();
    });
    root = null;

    expect(html.dataset.surface).toBeUndefined();
    expect(html.dataset.adminTheme).toBeUndefined();
    expect(html.dataset.adminUi).toBeUndefined();
    expect(html.style.colorScheme).toBe('');
  });

  it('自定义后台入口与个人博客登录页也识别为后台登录', async () => {
    localStorage.setItem(ADMIN_THEME_KEY, 'dark');
    await renderLogin('/login?next=%2Fmanage', configOf({ admin_path: '/manage' }));
    await waitFor(() => !!container.querySelector('#auth-email'));
    expect(document.documentElement.dataset.surface).toBe('admin');
    expect(document.documentElement.dataset.adminTheme).toBe('dark');

    await act(async () => {
      root?.unmount();
    });
    root = null;
    clearAdminDataset();

    await renderLogin('/login', configOf({ site_kind: 'personal' }));
    await waitFor(() => !!container.querySelector('#auth-email'));
    expect(document.documentElement.dataset.surface).toBe('admin');
    expect(document.documentElement.dataset.adminTheme).toBe('dark');
  });

  it('后台明暗切换会同步到登录页', async () => {
    localStorage.setItem(ADMIN_THEME_KEY, 'dark');
    await renderLogin('/login?next=%2Fadmin');
    await waitFor(() => !!container.querySelector('#auth-email'));

    await act(async () => {
      setAdminTheme('light');
    });

    expect(document.documentElement.dataset.adminTheme).toBe('light');
    expect(document.documentElement.style.colorScheme).toBe('light');
  });

  it('读者普通登录页保持站点外观，不落后台属性', async () => {
    localStorage.setItem(ADMIN_THEME_KEY, 'dark');
    await renderLogin('/login');
    await waitFor(() => !!container.querySelector('#auth-email'));

    const html = document.documentElement;
    expect(html.dataset.surface).toBeUndefined();
    expect(html.dataset.adminTheme).toBeUndefined();
    expect(html.dataset.adminUi).toBeUndefined();
  });
});