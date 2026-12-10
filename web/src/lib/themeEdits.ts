import type { ThemeEditDocument, ThemeEditOp } from '../types';

/**
 * HTML 主题页面编排的覆盖数据。
 *
 * 服务端把主题源 HTML 解析成可识别的组件与字段，编辑器只产出「ops」：改文字、改属性、
 * 换图片、隐藏、排序、插入组件。渲染时服务端按 target 重新解析并套用，因此这里只需要
 * 把 ops 收敛成安全形状——绝不存 HTML。
 *
 * 这里与 `internal/themes/overrides.go` 是同一份规则的两端：前端负责不让坏数据写进
 * 设计文档，服务端负责让坏数据渲染不出来。两边上限保持一致。
 */

export const MAX_THEME_EDIT_OPS = 300;
export const MAX_THEME_EDIT_THEMES = 40;
export const MAX_THEME_EDIT_PAGES = 100;
export const MAX_THEME_EDIT_TARGET = 200;
export const MAX_THEME_EDIT_VALUE = 4000;
export const MAX_THEME_EDIT_ATTR_VALUE = 2000;

const THEME_ID = /^[a-z0-9][a-z0-9_-]{1,63}$/;
const PAGE_KEY = /^(home|article|article_edit|(page|template|extra):[a-z0-9][a-z0-9_-]{0,63})$/;
const COMPONENT_ID = /^[a-z0-9][a-z0-9_-]{1,63}$/;

/** 允许通过编排修改的属性；其余属性一律忽略，避免把任意属性写进页面。 */
export const THEME_EDIT_ATTRS = new Set([
  'href',
  'src',
  'alt',
  'title',
  'poster',
  'class',
  'role',
  'aria-label',
]);

function text(value: unknown, max: number): string {
  return typeof value === 'string' ? value.slice(0, max) : '';
}

function target(value: unknown): string {
  return text(value, MAX_THEME_EDIT_TARGET).trim();
}

function normalizeOp(value: unknown): ThemeEditOp | null {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return null;
  const raw = value as Record<string, unknown>;
  switch (raw.op) {
    case 'set_text': {
      const key = target(raw.target);
      if (!key) return null;
      return { op: 'set_text', target: key, value: text(raw.value, MAX_THEME_EDIT_VALUE) };
    }
    case 'set_attr': {
      const key = target(raw.target);
      const attr = text(raw.attr, 40).toLowerCase();
      if (!key || !THEME_EDIT_ATTRS.has(attr)) return null;
      return { op: 'set_attr', target: key, attr, value: text(raw.value, MAX_THEME_EDIT_ATTR_VALUE) };
    }
    case 'set_image': {
      const key = target(raw.target);
      if (!key) return null;
      const alt = text(raw.alt, 300);
      return {
        op: 'set_image',
        target: key,
        value: text(raw.value, MAX_THEME_EDIT_ATTR_VALUE),
        ...(alt ? { alt } : {}),
      };
    }
    case 'hide': {
      const key = target(raw.target);
      if (!key) return null;
      return { op: 'hide', target: key, hidden: raw.hidden === false ? false : true };
    }
    case 'move': {
      const key = target(raw.target);
      if (!key) return null;
      const before = target(raw.before);
      const after = target(raw.after);
      if (!before && !after) return null;
      return {
        op: 'move',
        target: key,
        ...(before ? { before } : {}),
        ...(after && !before ? { after } : {}),
      };
    }
    case 'insert_component': {
      const component = text(raw.component, 64).trim();
      if (!COMPONENT_ID.test(component)) return null;
      const zone = text(raw.zone, 60).trim();
      const index = Number(raw.index);
      return {
        op: 'insert_component',
        component,
        ...(zone ? { zone } : {}),
        ...(Number.isFinite(index) && index >= 0 ? { index: Math.min(Math.round(index), 200) } : {}),
      };
    }
    default:
      return null;
  }
}

/** 收敛一页的 ops；没有可用条目时返回 undefined。 */
export function normalizeThemeEditDocument(value: unknown): ThemeEditDocument | undefined {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return undefined;
  const raw = value as Record<string, unknown>;
  const ops = Array.isArray(raw.ops)
    ? raw.ops
        .map(normalizeOp)
        .filter((op): op is ThemeEditOp => op !== null)
        .slice(0, MAX_THEME_EDIT_OPS)
    : [];
  if (!ops.length) return undefined;
  return { version: 1, ops };
}

/** 收敛整份 `theme_edits`；空值返回 undefined（不写进设计文档）。 */
export function normalizeThemeEdits(
  value: unknown,
): Record<string, Record<string, ThemeEditDocument>> | undefined {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return undefined;
  const out: Record<string, Record<string, ThemeEditDocument>> = {};
  let themes = 0;
  for (const [themeId, pages] of Object.entries(value as Record<string, unknown>)) {
    if (!THEME_ID.test(themeId) || themes >= MAX_THEME_EDIT_THEMES) continue;
    if (!pages || typeof pages !== 'object' || Array.isArray(pages)) continue;
    const pageEdits: Record<string, ThemeEditDocument> = {};
    let pageCount = 0;
    for (const [pageKey, document] of Object.entries(pages as Record<string, unknown>)) {
      if (!PAGE_KEY.test(pageKey) || pageCount >= MAX_THEME_EDIT_PAGES) continue;
      const normalized = normalizeThemeEditDocument(document);
      if (!normalized) continue;
      pageEdits[pageKey] = normalized;
      pageCount += 1;
    }
    if (!pageCount) continue;
    out[themeId] = pageEdits;
    themes += 1;
  }
  return themes ? out : undefined;
}

/** 读取某套主题某一页的 ops（没有时返回空数组）。 */
export function themeEditsFor(
  edits: Record<string, Record<string, ThemeEditDocument>> | undefined,
  themeId: string | undefined,
  pageKey: string,
): ThemeEditOp[] {
  if (!edits || !themeId) return [];
  return edits[themeId]?.[pageKey]?.ops ?? [];
}

/** 写入某套主题某一页的 ops；返回新的 `theme_edits`。 */
export function withThemeEdits(
  edits: Record<string, Record<string, ThemeEditDocument>> | undefined,
  themeId: string,
  pageKey: string,
  ops: ThemeEditOp[],
): Record<string, Record<string, ThemeEditDocument>> | undefined {
  const normalized = normalizeThemeEditDocument({ version: 1, ops });
  const next: Record<string, Record<string, ThemeEditDocument>> = { ...(edits ?? {}) };
  const pages = { ...(next[themeId] ?? {}) };
  if (normalized) pages[pageKey] = normalized;
  else delete pages[pageKey];
  if (Object.keys(pages).length) next[themeId] = pages;
  else delete next[themeId];
  return Object.keys(next).length ? next : undefined;
}

/** 有 target 的 op；插入组件没有 target。 */
type TargetedThemeEditOp = Exclude<ThemeEditOp, { op: 'insert_component' }>;

function isTargeted(op: ThemeEditOp): op is TargetedThemeEditOp {
  return op.op !== 'insert_component';
}

/** 删除某套主题的全部页面覆盖（删除主题或切换后清理时用）。 */
export function withoutThemeEdits(
  edits: Record<string, Record<string, ThemeEditDocument>> | undefined,
  themeId: string,
): Record<string, Record<string, ThemeEditDocument>> | undefined {
  if (!edits || !(themeId in edits)) return edits;
  const next = { ...edits };
  delete next[themeId];
  return Object.keys(next).length ? next : undefined;
}

/** 替换 ops 里某个 target 上的同键修改（编辑器改字段时用）。 */
export function upsertThemeEditOp(ops: ThemeEditOp[], next: TargetedThemeEditOp): ThemeEditOp[] {
  const index = ops.findIndex((op) => {
    if (!isTargeted(op) || op.target !== next.target) return false;
    if (op.op !== next.op) return false;
    return op.op !== 'set_attr' || next.op !== 'set_attr' || op.attr === next.attr;
  });
  if (index < 0) return [...ops, next];
  const copy = ops.slice();
  copy[index] = next;
  return copy;
}

/** 移除某个 target 上的所有修改；插入的组件保留。 */
export function removeThemeEditsFor(ops: ThemeEditOp[], target: string): ThemeEditOp[] {
  return ops.filter((op) => !isTargeted(op) || op.target !== target);
}
