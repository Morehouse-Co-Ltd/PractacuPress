import { describe, expect, it } from 'vitest';
import type { InstalledTheme } from '../types';
import { themeAdminPageUrl } from './themeAdminPages';

function theme(overrides: Partial<InstalledTheme> = {}): InstalledTheme {
  return {
    id: 'aurora',
    name: 'Aurora',
    description: '',
    primary_color: '#7aa2ff',
    schema: 3,
    source: 'disk',
    state: 'installed',
    capabilities: {
      home: true,
      article: true,
      article_edit: false,
      components: false,
      admin_pages: true,
      backend: false,
    },
    ...overrides,
  };
}

describe('theme admin page url', () => {
  it('joins the server-provided base and the declared file', () => {
    expect(
      themeAdminPageUrl(theme({ admin_page_base: '/themes/aurora/assets/admin_page' }), 'home.html'),
    ).toBe('/themes/aurora/assets/admin_page/home.html');
    expect(
      themeAdminPageUrl(theme({ admin_page_base: '/themes/aurora/assets/admin_page/' }), '/home.html'),
    ).toBe('/themes/aurora/assets/admin_page/home.html');
  });

  it('refuses a missing base or a traversal file', () => {
    expect(themeAdminPageUrl(theme(), 'home.html')).toBe('');
    expect(themeAdminPageUrl(theme({ admin_page_base: '/themes/aurora/x' }), '../secret.html')).toBe('');
    expect(themeAdminPageUrl(theme({ admin_page_base: '/themes/aurora/x' }), '')).toBe('');
  });
});
