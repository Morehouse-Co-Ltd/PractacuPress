import { describe, expect, it } from 'vitest';
import type { InstalledTheme, SiteTheme } from '../types';
import { installedThemeToBundle, mergeThemeLibrary, settingsSchemaOf } from './themeLibrary';

function installed(overrides: Partial<InstalledTheme> = {}): InstalledTheme {
  return {
    id: 'aurora',
    name: 'Aurora',
    description: '极光专题',
    primary_color: '#7aa2ff',
    schema: 3,
    source: 'disk',
    state: 'installed',
    capabilities: {
      home: true,
      article: true,
      article_edit: false,
      components: false,
      admin_pages: false,
      backend: false,
    },
    ...overrides,
  };
}

describe('theme library', () => {
  it('merges builtins, legacy JSON themes and disk themes in that order', () => {
    const legacy: SiteTheme = { id: 'legacy_1', name: '旧主题', note: '' };
    const library = mergeThemeLibrary([installed()], [legacy]);
    expect(library[0]?.id).toBe('default');
    expect(library[1]?.id).toBe('contemplation');
    expect(library[2]?.id).toBe('night');
    expect(library[3]?.id).toBe('aurora');
    expect(library[4]?.id).toBe('legacy_1');
  });

  it('projects a disk theme onto the SiteTheme shape', () => {
    const bundle = installedThemeToBundle(installed());
    expect(bundle.id).toBe('aurora');
    expect(bundle.note).toBe('极光专题');
    expect(bundle.primaryColor).toBe('#7aa2ff');
    expect(bundle.theme).toBeUndefined();
  });

  it('uses full tokens when the manifest declares them', () => {
    const bundle = installedThemeToBundle(
      installed({
        primary_color: '#ff0000',
        tokens: { preset: 'night', mode: 'dark', accent: '#00ff00' },
      }),
    );
    expect(bundle.primaryColor).toBeUndefined();
    expect(bundle.theme?.mode).toBe('dark');
    expect(bundle.theme?.accent).toBe('#00ff00');
  });

  it('maps theme settings tabs to the existing schema', () => {
    const schema = settingsSchemaOf(
      installed({
        settings: [
          {
            id: 'home',
            label: '首页',
            fields: [{ key: 'eyebrow', label: '眉题', type: 'text' }],
          },
        ],
      }),
    );
    expect(schema.replace_default).toBe(true);
    expect(schema.tabs[0]?.fields[0]?.key).toBe('eyebrow');
  });

  it('skips failed packages', () => {
    const library = mergeThemeLibrary([installed({ id: 'broken', state: 'failed' })]);
    expect(library.some((theme) => theme.id === 'broken')).toBe(false);
  });
});
