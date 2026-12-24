import { useEffect, useMemo, useRef, useState } from 'react';
import { Link } from 'react-router-dom';
import type { PermalinkSettings, PermalinkStructure } from '../../types';
import { useAsync, useTitle } from '../../lib/hooks';
import { useBackend } from '../../lib/backend';
import { useT } from '../../lib/i18n';
import { useCustomization } from '../../lib/customize';
import { siteOrigin } from '../../lib/seo';
import { RoleGate } from '../../components/Guards';
import { Icon } from '../../components/Icon';
import { Field, Input } from '../../components/ui';
import {
  ARTICLE_PERMALINK_OPTIONS,
  ARTICLE_PERMALINK_TOKENS,
  articlePermalinkPreview,
  changePermalinkSettings,
  insertPermalinkToken,
} from '../../lib/articlePermalinksConfig';
import {
  isValidPermalinkTemplate,
  isValidTaxonomyBase,
  normalizeTaxonomyBase,
} from '../../lib/permalinks';

/**
 * 站点设置 · 文章固定链接。
 *
 * 配置数据在 lib/articlePermalinksConfig.ts；这里只负责渲染表单。
 * 结构与旧链接别名沿用 Seo 页面同一套设置（seo.permalinks），因此 SEO、站点地图、
 * 订阅源与前台路由看到的永远是同一份固定链接配置。
 */
export function PermalinksPage() {
  const t = useT();
  useTitle(t('文章固定链接'));
  return (
    <RoleGate capability="manage_site" need={t('站点管理员')}>
      <PermalinksWorkspace />
    </RoleGate>
  );
}

function PermalinksWorkspace() {
  const t = useT();
  const backend = useBackend();
  const { customization, update } = useCustomization();
  const seo = customization.seo;
  const permalinks = seo.permalinks;
  const [articleCustom, setArticleCustom] = useState(permalinks.article_custom);
  const [categoryBase, setCategoryBase] = useState(permalinks.category_base ?? '');
  const [tagBase, setTagBase] = useState(permalinks.tag_base ?? '');
  const customInputRef = useRef<HTMLInputElement>(null);

  useEffect(() => setArticleCustom(permalinks.article_custom), [permalinks.article_custom]);
  useEffect(() => setCategoryBase(permalinks.category_base ?? ''), [permalinks.category_base]);
  useEffect(() => setTagBase(permalinks.tag_base ?? ''), [permalinks.tag_base]);

  const origin = siteOrigin(seo, window.location.origin);
  const recentArticles = useAsync(async () => {
    if (typeof backend.listContent !== 'function') return [];
    const result = await backend.listContent('article', { limit: 5 });
    return result.items.filter((item) => !!item.slug?.trim());
  }, [backend]);
  const dateSample = recentArticles.data?.[0];
  const customValid = isValidPermalinkTemplate(articleCustom);
  const normalizedCategory = normalizeTaxonomyBase(categoryBase);
  const normalizedTag = normalizeTaxonomyBase(tagBase);
  const baseConflict =
    normalizedCategory !== '' &&
    normalizedCategory === normalizedTag &&
    normalizedTag !== '';
  const categoryInvalid = !isValidTaxonomyBase(categoryBase) || baseConflict;
  const tagInvalid = !isValidTaxonomyBase(tagBase) || baseConflict;

  const patchPermalinks = (patch: Partial<PermalinkSettings>) => {
    update({ seo: { ...seo, permalinks: changePermalinkSettings(permalinks, patch) } });
  };

  const previews = useMemo(() => {
    const result: Partial<Record<PermalinkStructure, string>> = {};
    for (const option of ARTICLE_PERMALINK_OPTIONS) {
      const custom = option.value === 'custom' ? articleCustom : permalinks.article_custom;
      const dateSampleForOption =
        option.value === 'date_name' || option.value === 'month_name' ? dateSample : undefined;
      result[option.value] = articlePermalinkPreview(
        {
          ...permalinks,
          article_structure: option.value,
          article_custom: custom,
        },
        dateSampleForOption,
      );
    }
    return result;
  }, [articleCustom, dateSample, permalinks]);

  const chooseStructure = (value: PermalinkStructure) => {
    if (value === permalinks.article_structure) return;
    patchPermalinks({ article_structure: value });
  };

  const changeCustom = (value: string) => {
    setArticleCustom(value);
    if (isValidPermalinkTemplate(value)) patchPermalinks({ article_custom: value });
  };

  const addToken = (token: string) => {
    const input = customInputRef.current;
    const selected =
      input && document.activeElement === input
        ? { start: input.selectionStart, end: input.selectionEnd }
        : null;
    const next = insertPermalinkToken(
      articleCustom,
      token,
      selected?.start ?? articleCustom.length,
      selected?.end ?? articleCustom.length,
    );
    changeCustom(next.value);
    queueMicrotask(() => {
      input?.focus();
      input?.setSelectionRange(next.caret, next.caret);
    });
  };

  const changeBase = (mode: 'category' | 'tag', value: string) => {
    if (mode === 'category') setCategoryBase(value);
    else setTagBase(value);
    if (!isValidTaxonomyBase(value)) return;
    const normalized = normalizeTaxonomyBase(value);
    const other = normalizeTaxonomyBase(mode === 'category' ? tagBase : categoryBase);
    if (normalized && other === normalized) return;
    patchPermalinks(
      mode === 'category' ? { category_base: normalized } : { tag_base: normalized },
    );
  };

  return (
    <>
      <div className="admin-page-head">
        <div>
          <h1>{t('文章固定链接')}</h1>
        </div>
        <div className="admin-page-actions">
          <Link to="/admin/seo" className="btn btn-secondary btn-sm">
            <Icon name="search" size={14} /> SEO
          </Link>
        </div>
      </div>

      <section className="panel permalinks-panel">
        <div className="panel-head">
          <div>
            <h3>{t('常用设置')}</h3>
            <p>
              {t(
                '选择您的站点所要使用的固定链接结构。纳入 %postname% 标签能让链接更容易理解，也能帮助您的文章在搜索引擎中有更好的排名。',
              )}
            </p>
          </div>
        </div>
        <div className="panel-body">
          <div className="permalink-setting">
            <div className="permalink-setting-label">{t('固定链接结构')}</div>
            <div
              className="permalink-options"
              role="radiogroup"
              aria-label={t('固定链接结构')}
            >
              {ARTICLE_PERMALINK_OPTIONS.map((option) => {
                const checked = permalinks.article_structure === option.value;
                return (
                  <div className="permalink-option-wrap" key={option.value}>
                    <label
                      className={`permalink-option${checked ? ' is-selected' : ''}`}
                    >
                      <input
                        type="radio"
                        name="article-permalink-structure"
                        value={option.value}
                        checked={checked}
                        onChange={() => chooseStructure(option.value)}
                      />
                      <span className="permalink-option-body">
                        <span className="permalink-option-title">{t(option.label)}</span>
                        <code className="permalink-option-example">
                          {origin}
                          {previews[option.value]}
                        </code>
                      </span>
                    </label>

                    {checked && option.value === 'custom' ? (
                      <div className="permalink-custom-editor">
                        <div className="permalink-custom-input">
                          <span className="permalink-origin">{origin}</span>
                          <input
                            ref={customInputRef}
                            id="article-permalink-custom"
                            className="input mono"
                            value={articleCustom}
                            aria-label={t('自定义结构')}
                            aria-invalid={!customValid}
                            spellCheck={false}
                            autoComplete="off"
                            onChange={(event) => changeCustom(event.target.value)}
                            placeholder="/posts/%post_id%.html"
                            maxLength={200}
                          />
                        </div>
                        {!customValid ? (
                          <p className="field-error" role="alert">
                            {t('结构必须以 / 开头，并包含 %postname% 或 %post_id%。')}
                          </p>
                        ) : null}
                        <div className="permalink-tokens">
                          <span className="permalink-tokens-label">{t('可用标签：')}</span>
                          <div className="permalink-token-list">
                            {ARTICLE_PERMALINK_TOKENS.map((token) => (
                              <button
                                type="button"
                                key={token}
                                className="permalink-token"
                                onMouseDown={(event) => event.preventDefault()}
                                onClick={() => addToken(token)}
                              >
                                {token}
                              </button>
                            ))}
                          </div>
                        </div>
                      </div>
                    ) : null}
                  </div>
                );
              })}
            </div>
          </div>
        </div>
      </section>

      <section className="panel permalinks-panel mt-20">
        <div className="panel-head">
          <div>
            <h3>{t('可选')}</h3>
            <p>
              {t(
                '如果您喜欢，您可以在此给您的分类和标签自定义 URL。例如，使用 topics 作为您的分类前缀后，分类链接会变成 {origin}/topics/uncategorized/。如果您留空此处，将使用默认值。',
                { origin },
              )}
            </p>
          </div>
        </div>
        <div className="panel-body">
          <div className="permalink-base-grid">
            <Field
              label={t('分类前缀')}
              htmlFor="article-permalink-category-base"
              error={
                categoryInvalid
                  ? baseConflict
                    ? t('分类前缀和标签前缀不能相同。')
                    : t('前缀只能包含字母、数字、连字符和下划线，且不超过 40 个字符。')
                  : undefined
              }
              hint={t('留空使用默认值 category。例如填写 topics，分类地址变为 /topics/分类名/。')}
            >
              <Input
                id="article-permalink-category-base"
                value={categoryBase}
                placeholder="category"
                maxLength={40}
                aria-invalid={categoryInvalid}
                autoComplete="off"
                onChange={(event) => changeBase('category', event.target.value)}
              />
            </Field>
            <Field
              label={t('标签前缀')}
              htmlFor="article-permalink-tag-base"
              error={
                tagInvalid
                  ? baseConflict
                    ? t('分类前缀和标签前缀不能相同。')
                    : t('前缀只能包含字母、数字、连字符和下划线，且不超过 40 个字符。')
                  : undefined
              }
              hint={t('留空使用默认值 tag。例如填写 topics，标签地址变为 /topics/标签名/。')}
            >
              <Input
                id="article-permalink-tag-base"
                value={tagBase}
                placeholder="tag"
                maxLength={40}
                aria-invalid={tagInvalid}
                autoComplete="off"
                onChange={(event) => changeBase('tag', event.target.value)}
              />
            </Field>
          </div>
        </div>
      </section>
    </>
  );
}
