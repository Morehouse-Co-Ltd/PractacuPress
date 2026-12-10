import type {
  InspectedComponent,
  InspectedField,
  InstalledTheme,
  SitePage,
  ThemeEditOp,
} from '../types';

/**
 * HTML 页面编排的纯函数部分。
 *
 * 服务端识别页面，前端只负责把「字段改成什么」翻译成一条 op。所有规则与
 * `internal/themes/edits.go` 对齐：op 类型固定、target 由服务端给出、绝不存 HTML。
 */

/** 这套磁盘主题是否有任何 HTML 页面可编排。 */
export function isHtmlTheme(theme: InstalledTheme | null | undefined): boolean {
  if (!theme) return false;
  const capabilities = theme.capabilities;
  if (!capabilities) return false;
  return Boolean(
    capabilities.home ||
      capabilities.article ||
      capabilities.article_edit ||
      (capabilities.page_templates ?? []).length ||
      (capabilities.extra_pages ?? []).length,
  );
}

export interface HtmlPageOption {
  key: string;
  label: string;
  /** 预览用的公开地址；没有可预览地址时为空。 */
  url: string;
}

/** 页面编排器顶部的页面选择。 */
export function htmlPageOptions(
  theme: InstalledTheme,
  pages: SitePage[] = [],
): HtmlPageOption[] {
  const options: HtmlPageOption[] = [];
  if (theme.capabilities.home) options.push({ key: 'home', label: '首页', url: '/' });
  if (theme.capabilities.article) options.push({ key: 'article', label: '文章页', url: '' });
  if (theme.capabilities.article_edit) {
    options.push({ key: 'article_edit', label: '文章编辑页', url: '' });
  }
  for (const page of pages) {
    if (!page.theme_template) continue;
    options.push({
      key: `page:${page.id}`,
      label: page.title || page.slug,
      url: `/${page.slug}`,
    });
  }
  for (const extra of theme.capabilities.extra_pages ?? []) {
    const url = extra.path || extra.prefix || '';
    if (!url) continue;
    options.push({
      key: `extra:${extra.id}`,
      label: extra.title || url,
      url,
    });
  }
  return options;
}

/** 把一次字段编辑翻译成 op。 */
export function fieldEditOp(field: InspectedField, value: string): ThemeEditOp | null {
  if (!field.target) return null;
  switch (field.type) {
    case 'url':
      return { op: 'set_attr', target: field.target, attr: field.attr || 'href', value };
    case 'image':
      if (!value.trim()) return null;
      return { op: 'set_image', target: field.target, value };
    case 'boolean':
      return { op: 'hide', target: field.target, hidden: value !== 'true' };
    default:
      if (field.attr && field.attr !== '') {
        return { op: 'set_attr', target: field.target, attr: field.attr, value };
      }
      return { op: 'set_text', target: field.target, value };
  }
}

/** 字段在已有 ops 之上的当前值；没有修改时返回识别到的原值。 */
export function fieldCurrentValue(field: InspectedField, ops: ThemeEditOp[]): string {
  for (let index = ops.length - 1; index >= 0; index -= 1) {
    const op = ops[index];
    if (!('target' in op) || op.target !== field.target) continue;
    if (op.op === 'set_text') return op.value;
    if (op.op === 'set_attr' && op.attr === (field.attr || 'href')) return op.value;
    if (op.op === 'set_image') return op.value;
    if (op.op === 'hide') return op.hidden === false ? 'true' : 'false';
  }
  return field.value;
}

/** 一个组件是否被隐藏。 */
export function componentHidden(component: InspectedComponent, ops: ThemeEditOp[]): boolean {
  for (let index = ops.length - 1; index >= 0; index -= 1) {
    const op = ops[index];
    if (op.op === 'hide' && 'target' in op && op.target === component.target) {
      return op.hidden !== false;
    }
  }
  return false;
}

/** 隐藏 / 显示一个组件。 */
export function componentHideOp(component: InspectedComponent, hidden: boolean): ThemeEditOp {
  return { op: 'hide', target: component.target, hidden };
}

/** 与相邻组件交换顺序；没有相邻组件时返回 null。 */
export function moveComponentOp(
  components: InspectedComponent[],
  index: number,
  direction: -1 | 1,
): ThemeEditOp | null {
  const target = components[index];
  const neighbor = components[index + direction];
  if (!target || !neighbor) return null;
  return direction < 0
    ? { op: 'move', target: target.target, before: neighbor.target }
    : { op: 'move', target: target.target, after: neighbor.target };
}

/** 插入一个主题声明的组件。 */
export function insertComponentOp(componentID: string, zone = 'components'): ThemeEditOp {
  return { op: 'insert_component', component: componentID, zone };
}

/** 页面是否有任何改动（用于「重置本页」按钮）。 */
export function pageHasEdits(ops: ThemeEditOp[]): boolean {
  return ops.length > 0;
}

/** 同一个字段/属性的旧 op 被新 op 取代；插入组件不动。 */
export function upsertOp(ops: ThemeEditOp[], next: ThemeEditOp): ThemeEditOp[] {
  if (!('target' in next)) return [...ops, next];
  const kept = ops.filter((op) => {
    if (!('target' in op) || op.target !== next.target) return true;
    if (op.op !== next.op) return true;
    if (next.op === 'set_attr' && op.op === 'set_attr') return op.attr !== next.attr;
    return false;
  });
  return [...kept, next];
}

/** 移除某个 target 上的全部改动。 */
export function removeOpsForTarget(ops: ThemeEditOp[], target: string): ThemeEditOp[] {
  return ops.filter((op) => !('target' in op) || op.target !== target);
}

/** 按保存的 move ops 计算当前展示顺序，供编排器画列表。 */
export function orderedComponents(
  components: InspectedComponent[],
  ops: ThemeEditOp[],
): InspectedComponent[] {
  const list = components.slice();
  for (const op of ops) {
    if (op.op !== 'move' || !('target' in op)) continue;
    const from = list.findIndex((item) => item.target === op.target);
    if (from < 0) continue;
    const [item] = list.splice(from, 1);
    const before = 'before' in op && op.before ? list.findIndex((entry) => entry.target === op.before) : -1;
    if (before >= 0) {
      list.splice(before, 0, item);
      continue;
    }
    const after = 'after' in op && op.after ? list.findIndex((entry) => entry.target === op.after) : -1;
    if (after >= 0) {
      list.splice(after + 1, 0, item);
      continue;
    }
    list.splice(from, 0, item);
  }
  return list;
}

