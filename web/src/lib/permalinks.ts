import type { Content, ContentKind, PermalinkPattern, PermalinkSettings, PermalinkStructure } from '../types';

// New and unsaved sites use the article name as the address ("/%postname%"). A site
// that has explicitly saved legacy or a custom structure keeps that choice.
export const DEFAULT_PERMALINKS: PermalinkSettings = {
  article_structure: 'post_name',
  article_custom: '/%postname%',
  article_aliases: [],
  posts_follow_articles: false,
  post_structure: 'post_name',
  post_custom: '/%postname%',
  post_aliases: [],
  category_base: '',
  tag_base: '',
};

export const PERMALINK_STRUCTURES: PermalinkStructure[] = [
  'plain',
  'date_name',
  'month_name',
  'numeric',
  'post_name',
  'custom',
  'legacy',
];

export function normalizePermalinks(value: unknown): PermalinkSettings {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return { ...DEFAULT_PERMALINKS };
  const raw = value as Partial<PermalinkSettings>;
  const article = structureOf(raw.article_structure);
  const post = structureOf(raw.post_structure);
  const articleCustom = typeof raw.article_custom === 'string' ? raw.article_custom.slice(0, 200) : '';
  const postCustom = typeof raw.post_custom === 'string' ? raw.post_custom.slice(0, 200) : '';
  const articleAliases = normalizeAliases(raw.article_aliases);
  const postAliases = normalizeAliases(raw.post_aliases);
  return {
    article_structure: article,
    article_custom: isValidPermalinkTemplate(articleCustom) ? articleCustom : DEFAULT_PERMALINKS.article_custom,
    article_aliases: articleAliases,
    posts_follow_articles: raw.posts_follow_articles === true,
    post_structure: post,
    post_custom: isValidPermalinkTemplate(postCustom) ? postCustom : DEFAULT_PERMALINKS.post_custom,
    post_aliases: postAliases,
    category_base: normalizeTaxonomyBase(raw.category_base),
    tag_base: normalizeTaxonomyBase(raw.tag_base),
  };
}

export function isValidPermalinkTemplate(template: string): boolean {
  const value = template.trim();
  if (!value || value.length > 200 || !value.startsWith('/') || /[?#\\\s<>]/.test(value) || value.includes('//')) {
    return false;
  }
  const tokens = value.replace(
    /%(?:year|monthnum|day|hour|minute|second|postname|post_id|category|author)%/g,
    'x',
  );
  if (tokens.includes('%') || (!value.includes('%postname%') && !value.includes('%post_id%'))) return false;
  return !value.split('/').some((segment) => segment === '.' || segment === '..');
}

export function permalinkStructureFor(
  kind: ContentKind,
  settings?: PermalinkSettings,
): { structure: PermalinkStructure; custom: string } {
  const normalized = normalizePermalinks(settings);
  if (kind === 'post') {
    return normalized.posts_follow_articles
      ? { structure: normalized.article_structure, custom: normalized.article_custom }
      : { structure: normalized.post_structure, custom: normalized.post_custom };
  }
  return { structure: normalized.article_structure, custom: normalized.article_custom };
}

/** 当前或遗留结构中是否使用 ?p= 的朴素地址。 */
export function usesPlainPermalink(settings?: PermalinkSettings): boolean {
  const normalized = normalizePermalinks(settings);
  return (
    permalinkStructureFor('article', normalized).structure === 'plain' ||
    permalinkStructureFor('post', normalized).structure === 'plain' ||
    (normalized.article_aliases ?? []).some((pattern) => pattern.structure === 'plain') ||
    (normalized.post_aliases ?? []).some((pattern) => pattern.structure === 'plain')
  );
}

export function contentPermalink(item: Content, settings?: PermalinkSettings): string {
  const { structure, custom } = permalinkStructureFor(item.kind, settings);
  const slug = item.slug?.trim() || item.id;
  const date = new Date(item.published_at || item.created_at);
  const validDate = !Number.isNaN(date.valueOf());
  const year = validDate ? String(date.getUTCFullYear()) : '1970';
  const month = validDate ? String(date.getUTCMonth() + 1).padStart(2, '0') : '01';
  const day = validDate ? String(date.getUTCDate()).padStart(2, '0') : '01';
  const hour = validDate ? String(date.getUTCHours()).padStart(2, '0') : '00';
  const minute = validDate ? String(date.getUTCMinutes()).padStart(2, '0') : '00';
  const second = validDate ? String(date.getUTCSeconds()).padStart(2, '0') : '00';
  const category = item.category_id?.trim() || 'uncategorized';
  const author = item.author_id?.trim() || 'author';
  if (structure === 'plain') {
    const publicID = item.public_id?.trim() || item.slug?.trim() || item.id;
    return `/?p=${encodeURIComponent(publicID)}`;
  }
  if (structure === 'legacy') return `/${item.kind === 'post' ? 'p' : 'a'}/${encodeURIComponent(slug)}`;
  if (structure === 'date_name') return `/${year}/${month}/${day}/${encodeURIComponent(slug)}`;
  if (structure === 'month_name') return `/${year}/${month}/${encodeURIComponent(slug)}`;
  if (structure === 'numeric') return `/archives/${encodeURIComponent(item.numeric_id?.trim() ?? '')}`;
  if (structure === 'post_name') return `/${encodeURIComponent(slug)}`;
  return custom.replace(
    /%(year|monthnum|day|hour|minute|second|postname|post_id|category|author)%/g,
    (_token, name: string) => {
    const values: Record<string, string> = {
      year,
      monthnum: month,
      day,
      hour,
      minute,
      second,
      postname: encodeURIComponent(slug),
      post_id: encodeURIComponent(item.id),
      category: encodeURIComponent(category),
      author: encodeURIComponent(author),
    };
    return values[name] ?? '';
    },
  ).replace(/\/+$/, '') || '/';
}

export function matchContentPermalink(pathname: string, settings?: PermalinkSettings): {
  kind: ContentKind;
  key: string;
} | null {
  return matchContentPermalinks(pathname, settings)[0] ?? null;
}

export function matchContentPermalinks(pathname: string, settings?: PermalinkSettings, search = ''): {
  kind: ContentKind;
  key: string;
}[] {
  const path = decodePath(pathname);
  const normalized = normalizePermalinks(settings);
  const matches: { kind: ContentKind; key: string }[] = [];
  for (const kind of ['article', 'post'] as const) {
    const patterns = patternsFor(kind, normalized);
    for (const pattern of patterns) {
      const key = matchTemplate(path, templateFor(pattern.structure, pattern.custom ?? ''));
      if (key && !matches.some((match) => match.kind === kind && match.key === key)) {
        matches.push({ kind, key });
      }
    }
  }
  if (!matches.length && path === '/' && search) {
    const query = new URLSearchParams(search.startsWith('?') ? search.slice(1) : search);
    const id = query.get('p')?.trim();
    if (id) {
      for (const kind of ['article', 'post'] as const) {
        const aliases =
          kind === 'article'
            ? normalized.article_aliases ?? []
            : normalized.posts_follow_articles
              ? [...(normalized.article_aliases ?? []), ...(normalized.post_aliases ?? [])]
              : normalized.post_aliases ?? [];
        const usesPlain =
          permalinkStructureFor(kind, normalized).structure === 'plain' ||
          aliases.some((pattern) => pattern.structure === 'plain');
        if (usesPlain) matches.push({ kind, key: id });
      }
    }
  }
  if (!matches.length) {
    const legacy = /^\/(a|p)\/([^/]+)$/.exec(path);
    if (!legacy) return [];
    try {
      matches.push({ kind: legacy[1] === 'p' ? 'post' : 'article', key: decodeURIComponent(legacy[2]) });
    } catch {
      return [];
    }
  }
  return matches;
}

function structureOf(value: unknown): PermalinkStructure {
  return PERMALINK_STRUCTURES.includes(value as PermalinkStructure)
    ? (value as PermalinkStructure)
    : DEFAULT_PERMALINKS.article_structure;
}

function templateFor(structure: PermalinkStructure, custom: string): string {
  if (structure === 'plain') return '';
  if (structure === 'date_name') return '/%year%/%monthnum%/%day%/%postname%';
  if (structure === 'month_name') return '/%year%/%monthnum%/%postname%';
  if (structure === 'numeric') return '/archives/%post_id%';
  if (structure === 'post_name') return '/%postname%';
  if (structure === 'custom') return custom.replace(/\/+$/, '');
  return '';
}

function patternsFor(kind: ContentKind, settings: PermalinkSettings): PermalinkPattern[] {
  const active = permalinkStructureFor(kind, settings);
  const aliases = kind === 'article'
    ? settings.article_aliases ?? []
    : settings.posts_follow_articles
      ? [...(settings.article_aliases ?? []), ...(settings.post_aliases ?? [])]
      : settings.post_aliases ?? [];
  return [
    { structure: active.structure, custom: active.custom },
    ...aliases,
  ];
}

function normalizeAliases(value: unknown): PermalinkPattern[] {
  if (!Array.isArray(value)) return [];
  return value
    .filter((item): item is PermalinkPattern => {
      if (!item || typeof item !== 'object') return false;
      const pattern = item as Partial<PermalinkPattern>;
      return PERMALINK_STRUCTURES.includes(pattern.structure as PermalinkStructure) &&
        (pattern.structure !== 'custom' || (typeof pattern.custom === 'string' && isValidPermalinkTemplate(pattern.custom)));
    })
    .map((item) => ({ ...item }))
    .slice(-12);
}

function matchTemplate(path: string, template: string): string | null {
  if (!template) return null;
  const tokens = [
    ...template.matchAll(
      /%(year|monthnum|day|hour|minute|second|postname|post_id|category|author)%/g,
    ),
  ];
  let source = '^';
  let cursor = 0;
  for (const token of tokens) {
    source += escapeRegExp(template.slice(cursor, token.index));
    const name = token[1];
    source +=
      name === 'postname' || name === 'post_id' || name === 'category' || name === 'author'
        ? '([^/]+)'
        : '(\\d+)';
    cursor = (token.index ?? 0) + token[0].length;
  }
  source += `${escapeRegExp(template.slice(cursor))}/?$`;
  const match = new RegExp(source).exec(path);
  if (!match) return null;
  const index = tokens.findIndex((token) => token[1] === 'postname' || token[1] === 'post_id');
  if (index < 0) return null;
  try {
    return decodeURIComponent(match[index + 1]);
  } catch {
    return null;
  }
}

/**
 * 首页 / 搜索 / 通知等原有区块使用的文章链接。
 *
 * 「日期和名称型」「月份和名称型」使用日期 + 文章名（slug）；「朴素」使用
 * 随机 public_id（?p=）；「数字型」使用随机 numeric_id（/archives/）。
 * 其余结构保持这些区块原本的 /a/:id、/p/:id 行为。
 */
export function contentLinkFor(item: Content, settings?: PermalinkSettings): string {
  const { structure } = permalinkStructureFor(item.kind, settings);
  if (
    structure === 'plain' ||
    structure === 'date_name' ||
    structure === 'month_name' ||
    structure === 'numeric'
  ) {
    return contentPermalink(item, settings);
  }
  return `/${item.kind === 'article' ? 'a' : 'p'}/${item.id}`;
}

function decodePath(path: string): string {
  try {
    return decodeURI(path).replace(/\/+$/, '') || '/';
  } catch {
    return path.replace(/\/+$/, '') || '/';
  }
}

function escapeRegExp(value: string): string {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/**
 * 分类与标签归档的 URL 前缀。
 *
 * 留空仍使用历史默认值（category / tag），因此旧配置与旧地址不受影响。输入按单段
 * 路径校验，避免把 `/`、`?` 等字符带进路由或查询串。
 */
export function isValidTaxonomyBase(value: string): boolean {
  const base = value.trim().replace(/^\/+|\/+$/g, '');
  return base === '' || /^[A-Za-z0-9][A-Za-z0-9_-]{0,39}$/.test(base);
}

export function normalizeTaxonomyBase(value: unknown): string {
  if (typeof value !== 'string' || !isValidTaxonomyBase(value)) return '';
  return value.trim().replace(/^\/+|\/+$/g, '');
}

export function taxonomyBase(
  settings: PermalinkSettings | undefined,
  mode: 'category' | 'tag',
): string {
  const normalized = normalizePermalinks(settings);
  return (mode === 'category' ? normalized.category_base : normalized.tag_base) ||
    (mode === 'category' ? 'category' : 'tag');
}

export function taxonomyPath(
  settings: PermalinkSettings | undefined,
  mode: 'category' | 'tag',
  slug: string,
): string {
  return `/${encodeURIComponent(taxonomyBase(settings, mode))}/${encodeURIComponent(slug)}`;
}

/** 在 PublicPathRoute 的后备路径上识别自定义的分类 / 标签归档地址。 */
export function matchTaxonomyPath(
  pathname: string,
  settings?: PermalinkSettings,
): { mode: 'category' | 'tag'; slug: string } | null {
  const segments = pathname.split('/').filter(Boolean);
  if (segments.length !== 2) return null;
  let base = segments[0];
  try {
    base = decodeURIComponent(base);
  } catch {
    // 保持未解码的片段用于比较；后续匹配自然失败。
  }
  if (base === taxonomyBase(settings, 'category')) return { mode: 'category', slug: segments[1] };
  if (base === taxonomyBase(settings, 'tag')) return { mode: 'tag', slug: segments[1] };
  return null;
}
