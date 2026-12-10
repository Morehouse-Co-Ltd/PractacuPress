import { describe, expect, it } from 'vitest';
import {
  MAX_THEME_EDIT_OPS,
  normalizeThemeEditDocument,
  normalizeThemeEdits,
  removeThemeEditsFor,
  themeEditsFor,
  upsertThemeEditOp,
  withThemeEdits,
  withoutThemeEdits,
} from './themeEdits';
import type { ThemeEditOp } from '../types';

describe('theme edits normalization', () => {
  it('keeps valid operations and drops unsafe ones', () => {
    const document = normalizeThemeEditDocument({
      version: 1,
      ops: [
        { op: 'set_text', target: 'hero.title', value: '新的标题' },
        { op: 'set_attr', target: 'hero.cta', attr: 'href', value: '/archive' },
        { op: 'set_attr', target: 'hero.cta', attr: 'onclick', value: 'alert(1)' },
        { op: 'set_image', target: 'hero.cover', value: '/media/a.jpg', alt: '封面' },
        { op: 'hide', target: 'promo', hidden: true },
        { op: 'move', target: 'features', before: 'hero' },
        { op: 'insert_component', component: 'pricing', zone: 'components', index: 2 },
        { op: 'unknown', target: 'x' },
      ],
    });
    expect(document?.ops).toHaveLength(6);
    expect(document?.ops.map((op) => op.op)).toEqual([
      'set_text',
      'set_attr',
      'set_image',
      'hide',
      'move',
      'insert_component',
    ]);
  });

  it('rejects empty targets, empty documents and too many ops', () => {
    expect(normalizeThemeEditDocument({ ops: [] })).toBeUndefined();
    expect(normalizeThemeEditDocument({ ops: [{ op: 'set_text', target: ' ', value: 'x' }] })).toBeUndefined();
    expect(normalizeThemeEditDocument('nope')).toBeUndefined();

    const many = Array.from({ length: MAX_THEME_EDIT_OPS + 5 }, (_, index) => ({
      op: 'set_text' as const,
      target: `t${index}`,
      value: 'x',
    }));
    expect(normalizeThemeEditDocument({ ops: many })?.ops).toHaveLength(MAX_THEME_EDIT_OPS);
  });

  it('normalizes a whole map and ignores invalid theme or page keys', () => {
    const edits = normalizeThemeEdits({
      aurora: {
        home: { ops: [{ op: 'set_text', target: 'hero', value: 'A' }] },
        'page:p1': { ops: [{ op: 'hide', target: 'promo' }] },
        'bad key': { ops: [{ op: 'set_text', target: 'x', value: 'x' }] },
      },
      'Bad Theme': { home: { ops: [] } },
    });
    expect(Object.keys(edits ?? {})).toEqual(['aurora']);
    expect(Object.keys(edits?.aurora ?? {})).toEqual(['home', 'page:p1']);
  });

  it('writes, reads and removes per theme page edits', () => {
    const ops: ThemeEditOp[] = [{ op: 'set_text', target: 'hero', value: 'A' }];
    const withEdit = withThemeEdits(undefined, 'aurora', 'home', ops);
    expect(themeEditsFor(withEdit, 'aurora', 'home')).toEqual(ops);
    expect(themeEditsFor(withEdit, 'aurora', 'article')).toEqual([]);

    const replaced = upsertThemeEditOp(ops, { op: 'set_text', target: 'hero', value: 'B' });
    expect(replaced).toEqual([{ op: 'set_text', target: 'hero', value: 'B' }]);

    const removed = removeThemeEditsFor(
      [{ op: 'insert_component', component: 'pricing' }, ...replaced],
      'hero',
    );
    expect(removed).toEqual([{ op: 'insert_component', component: 'pricing' }]);

    expect(withoutThemeEdits(withEdit, 'aurora')).toBeUndefined();
    expect(withThemeEdits(withEdit, 'aurora', 'home', [])).toBeUndefined();
  });
});
