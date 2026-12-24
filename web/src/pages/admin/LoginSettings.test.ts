import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { act, createElement, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router-dom';
import type { Me, Session, Site, User, WebConfig } from '../../types';
import type { Backend } from '../../lib/backend';
import { BackendProvider } from '../../lib/backend';
import { AuthProvider } from '../../lib/session';
import { ToastProvider } from '../../lib/toast';
import { LoginSettingsPage } from './LoginSettings';

/**
 * 登录设置改成「中等尺寸卡片 + 配置弹窗」后的回归。
 *
 * 真实 AuthProvider 负责水合与 updateConfig，测试外壳把配置 patch 合并回 state，
 * 因此弹窗里的开关/字段改动可以像真实页面一样回流到卡片状态。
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

const SITE: Site = {
  id: 'site_1',
  slug: 'practacu',
  name: 'Practacu Press',
  domain: '',
  created_at: '2026-10-01T00:00:00Z',
  visibility_mode: 'public',
  publish_mode: 'review',
  disabled: false,
  description: '',
  registration_open: true,
};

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

function fakeBackend(): Backend {
  return {
    mode: 'live',
    origin: 'http://api.test',
    refresh: async () => SESSION,
    me: async () => ME,
    site: async () => SITE,
    passwordResetPolicy: async () => ({
      enabled: false,
      delivery: 'email',
      expires_in: 1800,
      cooldown: 60,
    }),
  } as unknown as Backend;
}

let container: HTMLDivElement;
let root: Root | null = null;
let latestConfig: WebConfig;

beforeEach(() => {
  localStorage.clear();
  latestConfig = configOf();
  container = document.createElement('div');
  document.body.appendChild(container);
});

afterEach(async () => {
  await act(async () => root?.unmount());
  root = null;
  container.remove();
  localStorage.clear();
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

async function renderLoginSettings(): Promise<void> {
  const backend = fakeBackend();
  function Harness() {
    const [cfg, setCfg] = useState<WebConfig>(configOf());
    latestConfig = cfg;
    return createElement(AuthProvider, {
      config: cfg,
      backend,
      onConfigChange: (patch: Partial<WebConfig>) => {
        setCfg((prev) => ({ ...prev, ...patch }));
      },
      children: createElement(MemoryRouter, null, createElement(LoginSettingsPage)),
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
  await waitFor(() => !!container.querySelector('.login-summary-card'));
}

function cardOf(method: string): HTMLButtonElement {
  const card = container.querySelector<HTMLButtonElement>(
    `.login-summary-card[data-login-method="${method}"]`,
  );
  if (!card) throw new Error(`找不到登录方式卡片：${method}`);
  return card;
}

async function click(element: Element): Promise<void> {
  await act(async () => {
    (element as HTMLElement).click();
  });
}

const METHODS: [string, string][] = [
  ['email', '邮箱与密码'],
  ['phone', '手机验证码'],
  ['google', 'Google'],
  ['github', 'GitHub'],
  ['wechat', '微信'],
  ['qq', 'QQ'],
  ['authenticator', '身份验证器'],
];

describe('登录设置：中等尺寸卡片 + 配置弹窗', () => {
  it('七种登录方式都是中等尺寸的卡片按钮，不再使用页签，点击各自打开对应弹窗', async () => {
    await renderLoginSettings();

    const cards = [...container.querySelectorAll<HTMLButtonElement>('.login-summary-card')];
    expect(cards).toHaveLength(7);
    expect(cards.every((card) => card.classList.contains('is-md'))).toBe(true);
    expect(cards.every((card) => card.getAttribute('aria-haspopup') === 'dialog')).toBe(true);
    expect(cards.map((card) => card.querySelector('strong')?.textContent?.trim())).toEqual(
      METHODS.map(([, title]) => title),
    );
    expect(container.querySelector('.login-summary')?.getAttribute('role')).toBe('group');
    expect(container.querySelector('[role="tablist"]')).toBeNull();
    expect(container.querySelector('[role="tab"]')).toBeNull();
    expect(container.querySelector('.auth-env-code')).toBeNull();
    expect(container.textContent).not.toContain('服务端环境变量');
    expect(document.querySelector('.modal-layer')).toBeNull();

    for (const [method, title] of METHODS) {
      await click(cardOf(method));
      await waitFor(() => !!document.querySelector('.modal-layer'));
      const layer = document.querySelector('.modal-layer')!;
      expect(layer.querySelector('.modal-head h2')?.textContent?.trim()).toBe(title);
      expect(layer.getAttribute('role')).toBe('dialog');
      expect(layer.textContent).not.toContain('环境变量');

      await act(async () => {
        document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
      });
      await waitFor(() => !document.querySelector('.modal-layer'));
    }
  });

  it('邮箱与密码的配置弹窗保留邮件通知设置，启用找回密码后出现 SMTP 字段', async () => {
    await renderLoginSettings();
    await click(cardOf('email'));
    await waitFor(() => !!document.querySelector('.modal-layer'));

    const layer = document.querySelector('.modal-layer')!;
    // 已移除邮箱弹窗里的技术信息列表与环境变量/状态说明。
    expect(layer.querySelector('.mini-list')).toBeNull();
    expect(layer.textContent).not.toContain('令牌');
    expect(layer.textContent).not.toContain('防跨站');
    expect(layer.textContent).not.toContain('还需要把配置写进服务端');
    expect(layer.textContent).not.toContain('服务端环境变量');
    expect(layer.querySelector('.auth-env')).toBeNull();
    expect(layer.querySelector('.modal-head h2')?.textContent?.trim()).toBe('邮箱与密码');
    expect(layer.textContent).toContain('邮件通知');
    expect(layer.textContent).toContain('找回密码邮件');
    const mailSwitch = layer.querySelector<HTMLButtonElement>(
      'button[role="switch"][aria-label="启用找回密码"]',
    );
    expect(mailSwitch).not.toBeNull();
    // 默认 mail.enabled 为 true，SMTP 字段直接显示；关闭后字段消失，再打开恢复。
    expect(mailSwitch!.getAttribute('aria-checked')).toBe('true');
    expect(layer.querySelector('#login-settings-mail-host')).not.toBeNull();

    await click(mailSwitch!);
    await waitFor(() => latestConfig.mail?.enabled === false);
    // 配置变化后重新查询弹窗节点：状态更新期间 React 会重建 portal 子树。
    const closedLayer = document.querySelector<HTMLElement>('.modal-layer')!;
    expect(closedLayer).not.toBeNull();
    await waitFor(() => !closedLayer.querySelector('#login-settings-mail-host'));
    expect(closedLayer.textContent).not.toContain('SMTP 主机');

    await click(
      closedLayer.querySelector<HTMLButtonElement>('button[role="switch"][aria-label="启用找回密码"]')!,
    );
    await waitFor(() => latestConfig.mail?.enabled === true);
    const reopenedLayer = document.querySelector<HTMLElement>('.modal-layer')!;
    expect(reopenedLayer).not.toBeNull();
    await waitFor(() => !!reopenedLayer.querySelector('#login-settings-mail-host'));
    expect(reopenedLayer.querySelector('#login-settings-mail-host')).not.toBeNull();
    expect(reopenedLayer.textContent).toContain('SMTP 主机');

    // 弹窗底部的完成按钮关闭弹窗，页面恢复焦点到邮箱与密码卡片。
    const done = [...reopenedLayer.querySelectorAll<HTMLButtonElement>('button')].find(
      (button) => button.textContent?.trim() === '完成',
    )!;
    await click(done);
    await waitFor(() => !document.querySelector('.modal-layer'));
  });

  it('Google 弹窗只展示 Google 自己的配置，开关与密钥仍能更新站点配置', async () => {
    await renderLoginSettings();
    await click(cardOf('google'));
    await waitFor(() => !!document.querySelector('.modal-layer'));

    const layer = document.querySelector('.modal-layer')!;
    expect(layer.querySelectorAll('.auth-provider')).toHaveLength(1);
    expect(layer.textContent).toContain('Client ID');
    expect(layer.textContent).toContain('Client Secret');
    expect(layer.textContent).not.toContain('GitHub');
    expect(layer.textContent).toContain('GET /api/v1/auth/oauth/google/start');

    const googleSwitch = layer.querySelector<HTMLButtonElement>(
      'button[role="switch"][aria-label="启用Google登录"]',
    );
    expect(googleSwitch).not.toBeNull();
    expect(googleSwitch!.getAttribute('aria-checked')).toBe('false');
    await click(googleSwitch!);
    await waitFor(() => latestConfig.auth?.google?.enabled === true);
    const enabledLayer = document.querySelector<HTMLElement>('.modal-layer')!;
    expect(enabledLayer).not.toBeNull();
    expect(
      enabledLayer.querySelector<HTMLButtonElement>('button[role="switch"][aria-label="启用Google登录"]')
        ?.getAttribute('aria-checked'),
    ).toBe('true');
    await waitFor(() => !!enabledLayer.querySelector('#login-settings-google-client_id'));

    expect(enabledLayer.querySelector('#login-settings-google-secret')).not.toBeNull();
    // 打开 Google 开关后配置仍会生效，但页面不再展示服务端环境变量内容。
    expect(enabledLayer.querySelector('#login-settings-google-client_id')).not.toBeNull();
    expect(container.querySelector('.auth-env-code')).toBeNull();
    expect(container.textContent).not.toContain('服务端环境变量');

    const done = [...enabledLayer.querySelectorAll<HTMLButtonElement>('button')].find(
      (button) => button.textContent?.trim() === '完成',
    )!;
    await click(done);
    await waitFor(() => !document.querySelector('.modal-layer'));
    await waitFor(() => {
      const card = cardOf('google');
      const badge = card.querySelector('.badge');
      return badge?.textContent?.trim() === '已启用' && card.classList.contains('is-on');
    });
  });
});
