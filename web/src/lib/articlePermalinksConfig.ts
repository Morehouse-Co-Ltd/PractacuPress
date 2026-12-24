import type { Content, PermalinkPattern, PermalinkSettings, PermalinkStructure } from '../types';
import { contentPermalink, permalinkStructureFor } from './permalinks';

/**
 * 「文章固定链接」页的配置数据。
 *
 * 选项与顺序对照 WordPress 固定链接设置：朴素、日期和名称型、月份和名称型、
 * 数字型、文章名、自定义结构。`legacy` 是本应用已有的旧版 /a/ 路径，继续保留
 * 作为兼容选项，旧站点打开页面时仍能看到当前生效的结构。
 */
export interface ArticlePermalinkOption {
  value: PermalinkStructure;
  label: string;
}

export const ARTICLE_PERMALINK_OPTIONS: ArticlePermalinkOption[] = [
  { value: 'plain', label: '朴素' },
  { value: 'date_name', label: '日期和名称型' },
  { value: 'month_name', label: '月份和名称型' },
  { value: 'numeric', label: '数字型' },
  { value: 'post_name', label: '文章名' },
  { value: 'custom', label: '自定义结构' },
  { value: 'legacy', label: '旧版类型路径（兼容）' },
];

/** 自定义结构里可用的占位符（标签按钮按此顺序展示）。 */
export const ARTICLE_PERMALINK_TOKENS = [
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
] as const;

const SAMPLE_ARTICLE = {
  id: '123',
  kind: 'article',
  slug: 'sample-post',
  public_id: 'a1b2c3d4e5f6g7h8i9',
  numeric_id: '87654321',
  category_id: 'sample-category',
  author_id: 'sample-author',
  created_at: '2026-12-23T08:30:15Z',
  published_at: '2026-12-23T08:30:15Z',
} as Content;

/** 用固定样例生成一条文章地址，用于设置页的实时预览。 */
export function articlePermalinkPreview(settings: PermalinkSettings, article?: Content): string {
  return contentPermalink(article ?? SAMPLE_ARTICLE, settings);
}

/** 在自定义结构输入框的光标处插入占位符。 */
export function insertPermalinkToken(
  value: string,
  token: string,
  selectionStart: number | null,
  selectionEnd: number | null,
): { value: string; caret: number } {
  const start = selectionStart ?? value.length;
  const end = selectionEnd ?? start;
  const next = value.slice(0, start) + token + value.slice(end);
  return { value: next, caret: start + token.length };
}

function appendPermalinkAlias(
  existing: PermalinkPattern[] | undefined,
  previous: PermalinkPattern,
): PermalinkPattern[] {
  const aliases = [...(existing ?? [])];
  const duplicate = aliases.some(
    (item) => item.structure === previous.structure && item.custom === previous.custom,
  );
  if (!duplicate) aliases.push(previous);
  return aliases.slice(-12);
}

/** 改变文章结构时把上一份结构存为别名，旧地址仍可访问并 301 到新地址。 */
export function changePermalinkSettings(
  current: PermalinkSettings,
  patch: Partial<PermalinkSettings>,
): PermalinkSettings {
  const updated = { ...current, ...patch };
  const articleChanged =
    current.article_structure !== updated.article_structure ||
    current.article_custom !== updated.article_custom;
  const previousPost = permalinkStructureFor('post', current);
  const nextPost = permalinkStructureFor('post', updated);
  const postChanged =
    previousPost.structure !== nextPost.structure || previousPost.custom !== nextPost.custom;
  if (articleChanged) {
    updated.article_aliases = appendPermalinkAlias(current.article_aliases, {
      structure: current.article_structure,
      custom: current.article_custom,
    });
  }
  if (postChanged) {
    updated.post_aliases = appendPermalinkAlias(current.post_aliases, {
      structure: previousPost.structure,
      custom: previousPost.custom,
    });
  }
  return updated;
}
