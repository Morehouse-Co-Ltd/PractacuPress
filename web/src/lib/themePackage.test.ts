import { describe, expect, it } from 'vitest';
import type { SiteCustomization, ThemeSettings } from '../types';
import {
  DEFAULT_CUSTOMIZATION,
  applyCustomizationPatch,
  readCustomization,
  readStoredCustomization,
} from './customize';
import { themeApplyPatch } from './themeApply';
import { newThemeId } from './themes';
import {
  THEME_PACKAGE_VERSION,
  buildThemePackage,
  layoutPatches,
  normalizeThemePackageManifest,
  readThemePackage,
  siteThemeFromPackage,
  themeManifestFromCustomization,
  themePackageFileName,
  themePackageReadme,
} from './themePackage';
import { createZip, readZip } from './zip';

const theme: ThemeSettings = {
  preset: 'custom',
  mode: 'light',
  background: '#faf7f2',
  ink: '#1b1a17',
  accent: '#b4552d',
  heading_font: 'serif',
  body_size: 17.5,
  content_width: 720,
  radius: 6,
  soften: {
    enabled: false,
    strength: 45,
    transition_ms: 240,
    gradient: true,
    blend_components: true,
    blur: 8,
  },
};

function baseManifest() {
  return {
    kind: 'pp-theme' as const,
    version: THEME_PACKAGE_VERSION,
    id: 'aurora',
    name: 'Aurora',
    note: '极光主题。',
    variant: 'bento' as const,
    theme,
    pages: [
      { kind: 'home' as const, path: '/', file: 'pages/home.json', title: '首页' },
      { kind: 'page' as const, path: '/about', file: 'pages/page-about.json', slug: 'about' },
    ],
  };
}

describe('zip 读写', () => {
  it('STORE 往返保留文件名与字节', async () => {
    const blob = createZip([
      { name: 'theme.json', data: '{"a":1}' },
      { name: 'pages/home.json', data: '{"blocks":[]}' },
    ]);
    const entries = await readZip(blob);
    expect(entries.map((entry) => entry.name)).toEqual(['theme.json', 'pages/home.json']);
    expect(new TextDecoder().decode(entries[0].data)).toBe('{"a":1}');
  });

  it('拒绝绝对路径与穿越路径', () => {
    expect(() => createZip([{ name: '../evil.js', data: 'x' }])).toThrow();
    expect(() => createZip([{ name: '/etc/passwd', data: 'x' }])).toThrow();
  });
});

describe('主题包清单', () => {
  it('归一化 id、名称、版式并保留页面索引', () => {
    const manifest = normalizeThemePackageManifest(baseManifest());
    expect(manifest.id).toBe('aurora');
    expect(manifest.name).toBe('Aurora');
    expect(manifest.variant).toBe('bento');
    expect(manifest.pages).toHaveLength(2);
  });

  it('拒绝非法 id 与高版本包', () => {
    expect(() => normalizeThemePackageManifest({ ...baseManifest(), id: 'Aurora!' })).toThrow();
    expect(() =>
      normalizeThemePackageManifest({ ...baseManifest(), version: THEME_PACKAGE_VERSION + 1 }),
    ).toThrow(/高于当前支持/);
  });

  it('kind=page 必须写 slug', () => {
    const manifest = baseManifest();
    manifest.pages = [
      { kind: 'page', path: '/about', file: 'pages/a.json', title: '关于' },
    ] as unknown as typeof manifest.pages;
    expect(() => normalizeThemePackageManifest(manifest)).toThrow(/slug/);
  });

  it('保留主题自带预览，非法字段被丢弃', () => {
    const manifest = normalizeThemePackageManifest({
      ...baseManifest(),
      preview: {
        title: '把光留在页面上',
        blocks: [{ type: 'grid', weight: 2 }, { type: 'video' }],
        palette: { accent: '#7AA2FF', ink: 'var(--ink)' },
      },
    });
    expect(manifest.preview).toEqual({
      title: '把光留在页面上',
      blocks: [{ type: 'grid', weight: 2 }],
      palette: { accent: '#7aa2ff' },
    });
  });

  it('没有预览字段时主题包照常通过', () => {
    expect(normalizeThemePackageManifest(baseManifest()).preview).toBeUndefined();
  });
});

describe('主题包读取', () => {
  it('读取页面编排、组件与后端文件', async () => {
    const blob = buildThemePackage({
      manifest: {
        ...baseManifest(),
        components: { entry: 'components/plugin.json', id: 'com.acme.aurora' },
        backend: { entry: 'backend/plugin.json', id: 'com.acme.aurora.backend' },
        admin: { tabs: 'admin/tabs.json' },
      },
      files: [
        { name: 'pages/home.json', data: JSON.stringify({ blocks: [] }) },
        { name: 'pages/page-about.json', data: JSON.stringify({ blocks: [] }) },
        {
          name: 'components/plugin.json',
          data: JSON.stringify({ id: 'com.acme.aurora', manifest_version: 1 }),
        },
        { name: 'components/client.js', data: '// bundle' },
        {
          name: 'backend/plugin.json',
          data: JSON.stringify({ id: 'com.acme.aurora.backend', manifest_version: 1 }),
        },
        { name: 'backend/theme.wasm', data: new Uint8Array([0, 97, 115, 109]) },
        { name: 'admin/tabs.json', data: JSON.stringify({ version: 1, tabs: [] }) },
      ],
    });
    const parsed = await readThemePackage(blob);
    expect(parsed.manifest.components?.id).toBe('com.acme.aurora');
    expect(parsed.layouts).toHaveLength(2);
    expect(parsed.components?.files.get('client.js')).toBeTruthy();
    expect(parsed.backend?.files.has('theme.wasm')).toBe(true);
    expect(parsed.adminTabs).toMatchObject({ version: 1 });
  });

  it('组件 id 与清单不一致时拒绝', async () => {
    const blob = buildThemePackage({
      manifest: { ...baseManifest(), components: { entry: 'components/plugin.json', id: 'a.b' } },
      files: [
        { name: 'pages/home.json', data: JSON.stringify({ blocks: [] }) },
        { name: 'pages/page-about.json', data: JSON.stringify({ blocks: [] }) },
        { name: 'components/plugin.json', data: JSON.stringify({ id: 'other.id' }) },
      ],
    });
    await expect(readThemePackage(blob)).rejects.toThrow(/不一致/);
  });

  it('缺少 theme.json 时拒绝', async () => {
    const blob = createZip([{ name: 'pages/home.json', data: '{}' }]);
    await expect(readThemePackage(blob)).rejects.toThrow(/主题清单/);
  });

  it('zip 往返保留主题自带预览', async () => {
    const blob = buildThemePackage({
      manifest: {
        ...baseManifest(),
        pages: undefined,
        preview: {
          brand: 'AURORA',
          nav: ['首页', '文章'],
          blocks: [{ type: 'media', weight: 2 }, { type: 'quote', text: '慢慢读完。' }],
        },
      },
      files: [],
    });
    const parsed = await readThemePackage(blob);
    expect(parsed.manifest.preview).toEqual({
      brand: 'AURORA',
      nav: ['首页', '文章'],
      blocks: [{ type: 'media', weight: 2 }, { type: 'quote', text: '慢慢读完。' }],
    });
  });
});

describe('导入到主题库', () => {
  /**
   * 复刻 ChooseTheme 的导入与导出路径：zip 解析 → 主题库条目 → 重读 → 再导出。
   *
   * 这条用例锁住两件事：上传的 .zip 是按 zip 解出来的（清单、页面、后台页、组件与
   * 后端文件都读到），以及主题库里保存的 JSON 条目在整份设计重读之后仍然可用——
   * 令牌、设置、预览、首页编排都在，导出的 zip 也能再次导入。
   */
  it('zip 里的主题、设置、预览与编排落库后，重读与再导出仍然可用', async () => {
    const blob = buildThemePackage({
      manifest: {
        ...baseManifest(),
        appearance: { sections: ['hero', 'branding'] },
        preview: { title: '把光留在页面上', blocks: [{ type: 'grid', weight: 2 }] },
        admin: { tabs: 'admin/tabs.json' },
        components: { entry: 'components/plugin.json', id: 'com.acme.aurora' },
        backend: { entry: 'backend/plugin.json', id: 'com.acme.aurora.backend' },
      },
      files: [
        {
          name: 'pages/home.json',
          data: JSON.stringify({
            blocks: [
              {
                id: 'blk_hero',
                type: 'aurora.hero',
                title: '极光开屏',
                props: { heading: 'Aurora' },
                animation: 'none',
                hidden: false,
              },
            ],
          }),
        },
        {
          name: 'pages/page-about.json',
          data: JSON.stringify({
            blocks: [
              {
                id: 'blk_about',
                type: 'text',
                title: '关于',
                props: { body: '关于我们' },
                animation: 'none',
                hidden: false,
              },
            ],
          }),
        },
        {
          name: 'admin/tabs.json',
          data: JSON.stringify({
            version: 1,
            tabs: [
              {
                id: 'aurora-home',
                label: 'Aurora 首页',
                fields: [{ key: 'eyebrow', label: '眉题', type: 'text' }],
              },
            ],
          }),
        },
        {
          name: 'components/plugin.json',
          data: JSON.stringify({ manifest_version: 1, id: 'com.acme.aurora' }),
        },
        { name: 'components/client.js', data: '// bundle' },
        {
          name: 'backend/plugin.json',
          data: JSON.stringify({ manifest_version: 1, id: 'com.acme.aurora.backend' }),
        },
        { name: 'backend/theme.wasm', data: new Uint8Array([0, 97, 115, 109]) },
      ],
    });

    // 1. 上传的是真正的 zip：四类附属文件都从压缩包里读出来了，不是按 JSON 读文本。
    const parsed = await readThemePackage(blob);
    expect(parsed.components?.files.has('client.js')).toBe(true);
    expect(parsed.backend?.files.has('theme.wasm')).toBe(true);
    expect(parsed.adminTabs).toMatchObject({ version: 1 });

    // 2. 与 ChooseTheme.confirmImport 相同的落库方式：主题条目 + 原始编排 + 页面补丁。
    const themeId = newThemeId();
    const bundle = siteThemeFromPackage(parsed, themeId);
    const layouts = layoutPatches(parsed);
    bundle.layout = {
      ...(layouts.home ? { home: layouts.home } : {}),
      ...(layouts.article ? { article: layouts.article } : {}),
    };
    const now = new Date().toISOString();
    const storedDocument = applyCustomizationPatch(DEFAULT_CUSTOMIZATION, {
      ...themeApplyPatch(DEFAULT_CUSTOMIZATION, bundle).patch,
      themes: [bundle],
      ...(parsed.manifest.appearance ? { appearance: parsed.manifest.appearance } : {}),
      pages: [
        ...DEFAULT_CUSTOMIZATION.pages,
        ...layouts.pages.map((item) => ({
          id: newThemeId(),
          title: item.title,
          slug: item.slug,
          body: '',
          status: 'published' as const,
          show_in_nav: false,
          created_at: now,
          updated_at: now,
          layout: item.layout,
        })),
      ],
    });

    // 3. 重读已存形状（开机水合 / 刷新后走同一条归一化）：主题条目没有丢字段。
    const reloaded = readStoredCustomization({ customization: storedDocument });
    const saved = reloaded.themes?.find((item) => item.id === themeId);
    expect(saved?.theme?.background).toBe(theme.background);
    expect(saved?.appearance).toEqual({ sections: ['hero', 'branding'] });
    expect(saved?.settings?.tabs[0]?.id).toBe('aurora-home');
    expect(saved?.preview?.title).toBe('把光留在页面上');
    expect(saved?.layout?.home?.blocks[0]?.type).toBe('aurora.hero');

    // 4. 渲染用的有效视图把主题自带的首页编排投影出来，切换后立即生效。
    const view = readCustomization({ customization: storedDocument });
    expect(view.active_theme).toBe(themeId);
    expect(view.home.blocks[0]?.type).toBe('aurora.hero');

    // 5. 「导出当前主题」按现有实现重新打包；导出的 zip 能再次完整导入。
    const exported = themeManifestFromCustomization(view, {
      id: themeId,
      name: saved?.name ?? 'Aurora',
      appearance: saved?.appearance,
      preview: saved?.preview,
    });
    const exportedTabs = saved?.settings
      ? {
          version: 1,
          theme: exported.manifest.id,
          replace_default: saved.settings.replace_default,
          tabs: saved.settings.tabs,
        }
      : null;
    const again = await readThemePackage(
      buildThemePackage({
        manifest: exportedTabs
          ? { ...exported.manifest, admin: { tabs: 'admin/tabs.json' } }
          : exported.manifest,
        files: [
          ...exported.pages.map((page) => ({ name: page.file, data: page.data })),
          ...(exportedTabs
            ? [{ name: 'admin/tabs.json', data: JSON.stringify(exportedTabs) }]
            : []),
        ],
      }),
    );
    expect(again.manifest.theme.background).toBe(theme.background);
    expect(again.layouts.some((item) => item.page.kind === 'home')).toBe(true);
    expect(again.layouts).toHaveLength(2);
    expect(again.adminTabs).toMatchObject({ version: 1, tabs: [{ id: 'aurora-home' }] });
  });
});

describe('从站点设计导出', () => {
  const customization = {
    theme,
    layout: { variant: 'classic' },
    home: {
      blocks: [{ id: 'b1', type: 'text', title: '文字', props: { body: 'hi' }, animation: 'none', hidden: false }],
    },
    article: { blocks: [] },
    pages: [
      {
        id: 'p1',
        title: '关于',
        slug: 'about',
        body: '',
        status: 'published',
        show_in_nav: true,
        created_at: '',
        updated_at: '',
        layout: {
          blocks: [
            { id: 'b2', type: 'text', title: '文字', props: { body: 'about' }, animation: 'none', hidden: false },
          ],
        },
      },
    ],
  } as unknown as SiteCustomization;

  it('页面编排取自 page.layout.blocks，并生成 pages/*.json', () => {
    const { manifest, pages } = themeManifestFromCustomization(customization, {
      id: 'aurora',
      name: 'Aurora',
    });
    expect(manifest.pages?.map((page) => page.kind)).toEqual(['home', 'page']);
    expect(pages.map((file) => file.file)).toEqual(['pages/home.json', 'pages/page-about.json']);
    expect(JSON.parse(pages[1].data).blocks).toHaveLength(1);
  });

  it('导入补丁只包含 home / article / 页面编排，不直接造 SitePage', () => {
    const patch = layoutPatches({
      manifest: normalizeThemePackageManifest({
        ...baseManifest(),
        pages: [{ kind: 'page', path: '/about', file: 'pages/page-about.json', slug: 'about' }],
      }),
      layouts: [
        {
          page: { kind: 'page', path: '/about', file: 'pages/page-about.json', slug: 'about' },
          layout: { blocks: [] },
        },
      ],
    });
    expect(patch.home).toBeUndefined();
    expect(patch.pages[0].slug).toBe('about');
  });
});

describe('README 与文件名', () => {
  it('README 回链主题开发文档', () => {
    const manifest = normalizeThemePackageManifest(baseManifest());
    const readme = themePackageReadme(manifest, 'docs/themes');
    expect(readme).toContain('docs/themes/README.md');
    expect(readme).toContain('docs/themes/10-migration.md');
  });

  it('文件名替换保留字符', () => {
    expect(themePackageFileName('Aurora / 夜航')).toBe('practacu-theme-Aurora-夜航.zip');
  });
});
