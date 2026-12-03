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
import {
  REMEMBERED_LOGIN_KEY,
  REMEMBERED_LOGIN_SECRET_KEY,
  readRememberedLogin,
  saveRememberedLogin,
} from '../../lib/rememberedLogin';
import { AuthPage } from './Auth';

/**
 * 登录页的「记住密码」。
 *
 * 这里只锁行为约定：打开登录页会把本机保存的凭据填回表单并勾上；取消勾选当场
 * 删掉凭据。加密与损坏处理在 `src/lib/rememberedLogin.test.ts` 里测。
 */

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const SAVED = { identifier: 'owner@example.com', password: 'long-password-1' };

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
});

async function renderLogin(backend: Backend = anonymousBackend()): Promise<void> {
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
              initialEntries: ['/login'],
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

function input(selector: string): HTMLInputElement {
  return container.querySelector<HTMLInputElement>(selector)!;
}

describe('登录页的「记住密码」', () => {
  it('prefills the form and ticks the box when a credential is saved', async () => {
    await saveRememberedLogin(SAVED);
    await renderLogin();

    await waitFor(() => input('#auth-email').value === SAVED.identifier);

    expect(input('#auth-email').value).toBe(SAVED.identifier);
    expect(input('#auth-password').value).toBe(SAVED.password);
    expect(input('#auth-remember').checked).toBe(true);
  });

  it('leaves the form empty and the box unchecked without a saved credential', async () => {
    await renderLogin();
    await waitFor(() => !!container.querySelector('#auth-email'));

    expect(input('#auth-email').value).toBe('');
    expect(input('#auth-password').value).toBe('');
    expect(input('#auth-remember').checked).toBe(false);
  });

  it('deletes the saved credential as soon as the box is cleared', async () => {
    await saveRememberedLogin(SAVED);
    await renderLogin();
    await waitFor(() => input('#auth-remember').checked);

    const box = input('#auth-remember');
    await act(async () => {
      box.click();
    });

    expect(box.checked).toBe(false);
    expect(localStorage.getItem(REMEMBERED_LOGIN_KEY)).toBeNull();
    expect(localStorage.getItem(REMEMBERED_LOGIN_SECRET_KEY)).toBeNull();
    await expect(readRememberedLogin()).resolves.toBeNull();
    // 取消勾选只删存储，不擅自清空用户正在看的输入框。
    expect(input('#auth-email').value).toBe(SAVED.identifier);
  });
});
