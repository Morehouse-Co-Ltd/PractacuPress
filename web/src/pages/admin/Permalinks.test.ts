import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { act, createElement, useState } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { MemoryRouter } from 'react-router-dom';
import type { Me, Session, Site, User, WebConfig } from '../../types';
import type { Backend } from '../../lib/backend';
import { BackendProvider } from '../../lib/backend';
import { AuthProvider } from '../../lib/session';
import { ToastProvider } from '../../lib/toast';
import { PermalinksPage } from './Permalinks';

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

async function renderPage(): Promise<void> {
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
      children: createElement(MemoryRouter, null, createElement(PermalinksPage)),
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
  await waitFor(() => !!container.querySelector('.permalink-options'));
}

function permalinksOf(cfg: WebConfig) {
  return (cfg.customization as { seo: { permalinks: Record<string, unknown> } } | undefined)?.seo
    ?.permalinks;
}

async function click(element: Element): Promise<void> {
  await act(async () => {
    (element as HTMLElement).click();
  });
}

function setInputValue(input: HTMLInputElement, value: string): void {
  input.focus();
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
  setter?.call(input, value);
  input.dispatchEvent(new Event('input', { bubbles: true }));
  input.dispatchEvent(new Event('change', { bubbles: true }));
}

describe('站点设置 → 文章固定链接', () => {
  it('显示截图中的结构选项与全部可用标签', async () => {
    await renderPage();

    const radios = [...container.querySelectorAll<HTMLInputElement>(
      'input[name="article-permalink-structure"]',
    )];
    expect(radios.map((radio) => radio.value)).toEqual([
      'plain',
      'date_name',
      'month_name',
      'numeric',
      'post_name',
      'custom',
      'legacy',
    ]);
    expect(container.textContent).toContain('朴素');
    expect(container.textContent).toContain('日期和名称型');
    expect(container.textContent).toContain('文章名');
    expect(container.textContent).toContain('分类前缀');
    expect(container.textContent).toContain('标签前缀');
    expect(container.textContent).toContain(`${window.location.origin}/?p=a1b2c3d4e5f6g7h8i9`);

    await click(
      container.querySelector<HTMLInputElement>(
        'input[name="article-permalink-structure"][value="custom"]',
      )!,
    );
    await waitFor(() =>
      !!container.querySelector('#article-permalink-custom'),
    );
    expect(
      [...container.querySelectorAll('.permalink-token')].map((button) =>
        button.textContent?.trim(),
      ),
    ).toEqual([
      '%year%',
      '%monthnum%',
      '%day%',
      '%hour%',
      '%minute%',
      '%second%',
      '%post_id%',
      '%postname%',
      '%category%',
      '%author%',
    ]);
  });

  it('选择结构会保存并记录旧别名，自定义标签与分类标签前缀都会落盘', async () => {
    await renderPage();
    const radios = [...container.querySelectorAll<HTMLInputElement>(
      'input[name="article-permalink-structure"]',
    )];
    await click(radios.find((radio) => radio.value === 'date_name')!);
    await waitFor(
      () => permalinksOf(latestConfig)?.article_structure === 'date_name',
    );
    expect(
      (permalinksOf(latestConfig)?.article_aliases as { structure: string }[])[0]?.structure,
    ).toBe('post_name');

    await click(
      container.querySelector<HTMLInputElement>(
        'input[name="article-permalink-structure"][value="custom"]',
      )!,
    );
    await waitFor(() => permalinksOf(latestConfig)?.article_structure === 'custom');
    const input = container.querySelector<HTMLInputElement>('#article-permalink-custom')!;
    await act(async () => {
      setInputValue(input, '/posts/%post_id%');
      input.setSelectionRange(input.value.length, input.value.length);
    });
    await waitFor(() => permalinksOf(latestConfig)?.article_custom === '/posts/%post_id%');

    // 点击可用标签会插入到光标处，并让结构保持可保存。
    const yearButton = [...container.querySelectorAll<HTMLButtonElement>('.permalink-token')].find(
      (button) => button.textContent?.trim() === '%year%',
    )!;
    await click(yearButton);
    await waitFor(
      () => permalinksOf(latestConfig)?.article_custom === '/posts/%post_id%%year%',
    );
    expect(
      container.querySelector<HTMLInputElement>('#article-permalink-custom')?.value,
    ).toBe('/posts/%post_id%%year%');

    const categoryBase = container.querySelector<HTMLInputElement>(
      '#article-permalink-category-base',
    )!;
    await act(async () => {
      setInputValue(categoryBase, 'topics');
    });
    await waitFor(() => permalinksOf(latestConfig)?.category_base === 'topics');

    const tagBase = container.querySelector<HTMLInputElement>('#article-permalink-tag-base')!;
    await act(async () => {
      setInputValue(tagBase, 'labels');
    });
    await waitFor(() => permalinksOf(latestConfig)?.tag_base === 'labels');
  });
});
