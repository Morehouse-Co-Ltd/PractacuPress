import { describe, expect, it } from 'vitest';
import type { InspectedComponent, InspectedField, InstalledTheme, ThemeEditOp } from '../types';
import {
  componentHidden,
  componentHideOp,
  fieldCurrentValue,
  fieldEditOp,
  htmlPageOptions,
  insertComponentOp,
  isHtmlTheme,
  moveComponentOp,
  orderedComponents,
  removeOpsForTarget,
  upsertOp,
} from './themeBuilderHtml';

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
      admin_pages: false,
      backend: false,
    },
    ...overrides,
  };
}

function field(overrides: Partial<InspectedField> = {}): InspectedField {
  return { key: 'title', label: '标题', type: 'text', value: '原值', target: 'id:hero', ...overrides };
}

describe('html theme builder helpers', () => {
  it('detects whether a disk theme has html pages', () => {
    expect(isHtmlTheme(theme())).toBe(true);
    expect(isHtmlTheme(theme({ capabilities: { home: false, article: false, article_edit: false, components: false, admin_pages: false, backend: false } }))).toBe(false);
    expect(isHtmlTheme(null)).toBe(false);
  });

  it('offers page options from capabilities and bound pages', () => {
    const options = htmlPageOptions(
      theme({ capabilities: { home: true, article: false, article_edit: false, page_templates: ['about'], extra_pages: [{ id: 'archive', path: '/articles' }], components: false, admin_pages: false, backend: false } }),
      [{ id: 'p1', title: '关于', slug: 'about', body: '', status: 'published', show_in_nav: true, created_at: '', updated_at: '', theme_template: 'about' }],
    );
    expect(options.map((option) => option.key)).toEqual(['home', 'page:p1', 'extra:archive']);
    expect(options[1]?.url).toBe('/about');
  });

  it('turns field edits into ops of the right type', () => {
    expect(fieldEditOp(field(), '新标题')).toEqual({ op: 'set_text', target: 'id:hero', value: '新标题' });
    expect(fieldEditOp(field({ type: 'url', attr: 'href' }), '/x')).toEqual({
      op: 'set_attr', target: 'id:hero', attr: 'href', value: '/x',
    });
    expect(fieldEditOp(field({ type: 'image', attr: 'src' }), '/a.jpg')).toEqual({
      op: 'set_image', target: 'id:hero', value: '/a.jpg',
    });
    expect(fieldEditOp(field({ type: 'boolean' }), 'false')).toEqual({
      op: 'hide', target: 'id:hero', hidden: true,
    });
    expect(fieldEditOp(field({ type: 'image' }), ' ')).toBeNull();
  });

  it('overlays saved ops on the detected values', () => {
    const ops: ThemeEditOp[] = [
      { op: 'set_text', target: 'id:hero', value: 'A' },
      { op: 'set_text', target: 'id:hero', value: 'B' },
    ];
    expect(fieldCurrentValue(field(), ops)).toBe('B');
    expect(fieldCurrentValue(field(), [])).toBe('原值');
    expect(fieldCurrentValue(field({ type: 'boolean', value: 'true' }), [{ op: 'hide', target: 'id:hero', hidden: true }])).toBe('false');
  });

  it('upserts and removes ops without touching insert ops', () => {
    const insert = insertComponentOp('pricing');
    const first = upsertOp([insert], { op: 'set_text', target: 'id:hero', value: 'A' });
    const second = upsertOp(first, { op: 'set_text', target: 'id:hero', value: 'B' });
    expect(second).toEqual([insert, { op: 'set_text', target: 'id:hero', value: 'B' }]);
    expect(removeOpsForTarget(second, 'id:hero')).toEqual([insert]);
  });

  it('reports and toggles component visibility', () => {
    const component: InspectedComponent = { id: 'hero', name: 'Hero', target: 'id:hero', fields: [] };
    expect(componentHidden(component, [])).toBe(false);
    expect(componentHidden(component, [componentHideOp(component, true)])).toBe(true);
  });

  it('builds move ops from the displayed order', () => {
    const components: InspectedComponent[] = [
      { id: 'a', name: 'A', target: 'id:a', fields: [] },
      { id: 'b', name: 'B', target: 'id:b', fields: [] },
      { id: 'c', name: 'C', target: 'id:c', fields: [] },
    ];
    expect(moveComponentOp(components, 2, -1)).toEqual({ op: 'move', target: 'id:c', before: 'id:b' });
    expect(moveComponentOp(components, 0, 1)).toEqual({ op: 'move', target: 'id:a', after: 'id:b' });
    expect(moveComponentOp(components, 0, -1)).toBeNull();

    const moved = orderedComponents(components, [{ op: 'move', target: 'id:c', before: 'id:b' }]);
    expect(moved.map((item) => item.id)).toEqual(['a', 'c', 'b']);
  });
});
