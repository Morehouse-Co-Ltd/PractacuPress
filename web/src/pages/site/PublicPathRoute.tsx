import { useLocation } from 'react-router-dom';
import { PageLoading } from '../../components/ui';
import { useBackend } from '../../lib/backend';
import { ApiError } from '../../lib/api';
import { useAsync } from '../../lib/hooks';
import { matchContentPermalinks, matchTaxonomyPath, usesPlainPermalink } from '../../lib/permalinks';
import { useCustomization } from '../../lib/customize';
import { NotFoundPage } from '../NotFound';
import { ContentDetailPage } from './ContentDetail';
import { CustomPage } from './CustomPage';
import { CategoryPage, TagPage } from './Taxonomy';
import { HomePage } from './Home';

/** 首页；朴素固定链接 `?p={id}` 的地址改由公共路径解析器展示文章。 */
export function HomeEntry() {
  const location = useLocation();
  const { customization } = useCustomization();
  const permalinks = customization.seo.permalinks;
  if (usesPlainPermalink(permalinks) && new URLSearchParams(location.search).get('p')) {
    return <PublicPathRoute />;
  }
  return <HomePage />;
}

export function PublicPathRoute() {
  const location = useLocation();
  const backend = useBackend();
  const { customization } = useCustomization();
  const permalinks = customization.seo.permalinks;
  const taxonomyMatch = matchTaxonomyPath(location.pathname, permalinks);
  const matches = taxonomyMatch
    ? []
    : matchContentPermalinks(location.pathname, permalinks, location.search);
  const previewToken = new URLSearchParams(location.search).get('preview_token') ?? undefined;
  const result = useAsync(async () => {
    if (taxonomyMatch) return null;
    for (const match of matches) {
      try {
        const item = await backend.getContent(match.kind, match.key, previewToken);
        return { kind: match.kind, key: match.key, item };
      } catch (error) {
        // A password/members-only item answers 401/403 with a reason the detail
        // page knows how to render. Returning null here would hide that UI behind
        // a 404; only a real miss falls through to the next permalink candidate.
        if (error instanceof ApiError && (error.problem.status === 401 || error.problem.status === 403)) {
          return { kind: match.kind, key: match.key, item: null };
        }
        continue;
      }
    }
    return null;
  }, [backend, location.pathname, location.search, JSON.stringify(matches), JSON.stringify(taxonomyMatch)]);

  if (matches.length) {
    if (result.loading) return <PageLoading />;
    if (result.data) {
      return (
        <ContentDetailPage
          kind={result.data.kind}
          contentKey={result.data.item?.id ?? result.data.key}
          initialItem={result.data.item ?? undefined}
        />
      );
    }
  }

  if (taxonomyMatch) {
    return taxonomyMatch.mode === 'category' ? (
      <CategoryPage slugOverride={taxonomyMatch.slug} />
    ) : (
      <TagPage slugOverride={taxonomyMatch.slug} />
    );
  }

  const segments = location.pathname.split('/').filter(Boolean);
  if (segments.length === 1) {
    const pageSlug = decodePathSegment(segments[0]);
    if (customization.pages.some((page) => page.slug === pageSlug)) return <CustomPage pageSlug={pageSlug} />;
  }
  return <NotFoundPage />;
}

function decodePathSegment(value: string): string {
  try {
    return decodeURIComponent(value);
  } catch {
    return value;
  }
}
