import { describe, expect, it } from 'vitest';
import type { Content } from '../types';
import {
  contentLinkFor,
  contentPermalink,
  DEFAULT_PERMALINKS,
  isValidPermalinkTemplate,
  isValidTaxonomyBase,
  matchTaxonomyPath,
  matchContentPermalinks,
  taxonomyBase,
  taxonomyPath,
} from './permalinks';

const article = {
  id: 'art_42',
  kind: 'article',
  slug: 'quiet-yard',
  public_id: 'a1b2c3d4e5f6g7h8i9',
  numeric_id: '87654321',
  category_id: 'cat_9',
  author_id: 'usr_7',
  created_at: '2026-11-19T08:30:00Z',
  published_at: '2026-11-19T08:30:00Z',
} as Content;

describe('permalinks', () => {
  it('uses the article name as the default address', () => {
    expect(contentPermalink(article, DEFAULT_PERMALINKS)).toBe('/quiet-yard');
    expect(contentPermalink(article, {
      ...DEFAULT_PERMALINKS,
      article_structure: 'legacy',
    })).toBe('/a/quiet-yard');
  });

  it('renders and matches date, numeric and custom formats', () => {
    expect(contentPermalink(article, { ...DEFAULT_PERMALINKS, article_structure: 'date_name' })).toBe(
      '/2026/11/19/quiet-yard',
    );
    expect(contentPermalink(article, { ...DEFAULT_PERMALINKS, article_structure: 'numeric' })).toBe(
      '/archives/87654321',
    );
    expect(
      matchContentPermalinks('/archives/87654321', {
        ...DEFAULT_PERMALINKS,
        article_structure: 'numeric',
      }),
    ).toContainEqual({ kind: 'article', key: '87654321' });
    expect(
      contentPermalink(article, {
        ...DEFAULT_PERMALINKS,
        article_structure: 'custom',
        article_custom: '/story/%year%/%postname%-%post_id%',
      }),
    ).toBe('/story/2026/quiet-yard-art_42');
    expect(matchContentPermalinks('/2026/11/19/quiet-yard', {
      ...DEFAULT_PERMALINKS,
      article_structure: 'date_name',
    })).toContainEqual({ kind: 'article', key: 'quiet-yard' });
  });

  it('matches saved legacy aliases and validates custom patterns', () => {
    expect(matchContentPermalinks('/a/quiet-yard', {
      ...DEFAULT_PERMALINKS,
      article_structure: 'post_name',
      article_aliases: [{ structure: 'legacy' }],
    })).toContainEqual({ kind: 'article', key: 'quiet-yard' });
    expect(isValidPermalinkTemplate('/%year%/%postname%')).toBe(true);
    expect(isValidPermalinkTemplate('/%year%')).toBe(false);
    expect(isValidPermalinkTemplate('/%postname%?preview=1')).toBe(false);
  });

  it('renders and matches the plain ?p=123 structure', () => {
    const plain = { ...DEFAULT_PERMALINKS, article_structure: 'plain' as const };
    expect(contentPermalink(article, plain)).toBe('/?p=a1b2c3d4e5f6g7h8i9');
    expect(matchContentPermalinks('/', plain, '?p=a1b2c3d4e5f6g7h8i9')).toContainEqual({
      kind: 'article',
      key: 'a1b2c3d4e5f6g7h8i9',
    });
    expect(matchContentPermalinks('/', plain)).toEqual([]);
  });

  it('renders all custom tags including time, category and author', () => {
    const settings = {
      ...DEFAULT_PERMALINKS,
      article_structure: 'custom' as const,
      article_custom: '/%year%/%monthnum%/%day%/%hour%/%minute%/%second%/%category%/%author%/%postname%-%post_id%.html',
    };
    const path =
      '/2026/11/19/08/30/00/cat_9/usr_7/quiet-yard-art_42.html';
    expect(contentPermalink(article, settings)).toBe(path);
    expect(isValidPermalinkTemplate(settings.article_custom)).toBe(true);
    expect(matchContentPermalinks(path, settings)).toContainEqual({
      kind: 'article',
      key: 'quiet-yard',
    });
  });

  it('builds category and tag paths with configurable bases', () => {
    const settings = {
      ...DEFAULT_PERMALINKS,
      category_base: 'topics',
      tag_base: 'labels',
    };
    expect(taxonomyBase(settings, 'category')).toBe('topics');
    expect(taxonomyPath(settings, 'category', 'news')).toBe('/topics/news');
    expect(taxonomyPath(settings, 'tag', 'go')).toBe('/labels/go');
    expect(matchTaxonomyPath('/topics/news', settings)).toEqual({
      mode: 'category',
      slug: 'news',
    });
    expect(matchTaxonomyPath('/labels/go', settings)).toEqual({ mode: 'tag', slug: 'go' });
    expect(matchTaxonomyPath('/category/news', settings)).toBeNull();
    expect(taxonomyPath(DEFAULT_PERMALINKS, 'category', 'news')).toBe('/category/news');
    expect(taxonomyPath(DEFAULT_PERMALINKS, 'tag', 'go')).toBe('/tag/go');
    expect(isValidTaxonomyBase('topic-1')).toBe(true);
    expect(isValidTaxonomyBase('bad/path')).toBe(false);
    expect(isValidTaxonomyBase('')).toBe(true);
  });

  it('keeps block links unchanged except date/month, plain and numeric use their public ids', () => {
    const date = { ...DEFAULT_PERMALINKS, article_structure: 'date_name' as const };
    const month = { ...DEFAULT_PERMALINKS, article_structure: 'month_name' as const };
    expect(contentLinkFor(article, date)).toBe('/2026/11/19/quiet-yard');
    expect(contentLinkFor(article, month)).toBe('/2026/11/quiet-yard');
    expect(contentLinkFor(article, date)).not.toContain(article.id);
    expect(contentLinkFor(article, month)).not.toContain(article.id);
    const plain = { ...DEFAULT_PERMALINKS, article_structure: 'plain' as const };
    expect(contentLinkFor(article, plain)).toBe('/?p=a1b2c3d4e5f6g7h8i9');
    expect(contentLinkFor(article, plain)).not.toContain(article.id);
    const numeric = { ...DEFAULT_PERMALINKS, article_structure: 'numeric' as const };
    expect(contentLinkFor(article, numeric)).toBe('/archives/87654321');
    expect(contentLinkFor(article, numeric)).not.toContain(article.id);
    for (const structure of ['post_name', 'custom', 'legacy'] as const) {
      expect(contentLinkFor(article, { ...DEFAULT_PERMALINKS, article_structure: structure })).toBe(
        `/a/${article.id}`,
      );
    }
  });
});
