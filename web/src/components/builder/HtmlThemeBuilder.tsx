import { useEffect, useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import type { InstalledTheme, InspectedComponent, InspectedField, ThemeInspection } from '../../types';
import { useAuth } from '../../lib/session';
import { useBackend } from '../../lib/backend';
import { useCustomization } from '../../lib/customize';
import { useTitle } from '../../lib/hooks';
import { useT } from '../../lib/i18n';
import { useToast } from '../../lib/toast';
import { themeEditsFor, withThemeEdits } from '../../lib/themeEdits';
import {
  componentHidden,
  componentHideOp,
  fieldCurrentValue,
  fieldEditOp,
  htmlPageOptions,
  insertComponentOp,
  moveComponentOp,
  orderedComponents,
  pageHasEdits,
  removeOpsForTarget,
  upsertOp,
} from '../../lib/themeBuilderHtml';
import { Badge, Button, Callout, Field, Input, Select, Textarea } from '../ui';
import { Icon } from '../Icon';

/**
 * HTML 主题的页面编排。
 *
 * 页面结构来自服务端对主题源文件的识别；每次修改只写一条 op（改文字/属性/图片/
 * 隐藏/排序/插入组件），渲染时由服务端重新套用。主题样式无法识别时，这里只显示
 * 明确的不支持说明，而不是把块编辑器套在一份静态 HTML 上。
 */
export function HtmlThemeBuilder({ theme }: { theme: InstalledTheme }) {
  const t = useT();
  useTitle(t('页面编排'));
  const { customization, update } = useCustomization();
  const { site, config } = useAuth();
  const backend = useBackend();
  const toast = useToast();
  const siteId = site?.id ?? config.site_id ?? '';

  const options = useMemo(
    () => htmlPageOptions(theme, customization.pages),
    [theme, customization.pages],
  );
  const [params] = useSearchParams();
  const requestedPage = params.get('page');
  const [pageKey, setPageKey] = useState(
    requestedPage && options.some((option) => option.key === `page:${requestedPage}`)
      ? `page:${requestedPage}`
      : options[0]?.key ?? 'home',
  );
  const [inspection, setInspection] = useState<ThemeInspection | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [selected, setSelected] = useState<string | null>(null);
  const [previewUrl, setPreviewUrl] = useState('');
  const [previewNonce, setPreviewNonce] = useState(0);

  useEffect(() => {
    if (!options.some((option) => option.key === pageKey)) {
      setPageKey(options[0]?.key ?? 'home');
    }
  }, [options, pageKey]);

  useEffect(() => {
    let cancelled = false;
    setError('');
    setInspection(null);
    if (!backend.inspectThemePage) {
      setError(t('当前后端不支持页面编排识别。'));
      return () => {
        cancelled = true;
      };
    }
    setLoading(true);
    backend
      .inspectThemePage(siteId, pageKey)
      .then((result) => {
        if (!cancelled) setInspection(result);
      })
      .catch((failure) => {
        if (!cancelled) setError(failure instanceof Error ? failure.message : String(failure));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [backend, pageKey, siteId, t]);

  const defaultUrl = options.find((option) => option.key === pageKey)?.url ?? '';
  useEffect(() => {
    setPreviewUrl(defaultUrl);
  }, [defaultUrl]);

  const ops = themeEditsFor(customization.theme_edits, theme.id, pageKey);
  const components = useMemo(
    () => orderedComponents(inspection?.components ?? [], ops),
    [inspection, ops],
  );
  const selectedComponent = components.find((component) => component.target === selected) ?? null;

  const saveOps = (next: typeof ops) => {
    update({
      theme_edits: withThemeEdits(customization.theme_edits, theme.id, pageKey, next),
    });
  };

  const editField = (field: InspectedField, value: string) => {
    const op = fieldEditOp(field, value);
    if (!op) return;
    saveOps(upsertOp(ops, op) as typeof ops);
  };

  const toggleComponent = (component: InspectedComponent) => {
    saveOps(upsertOp(ops, componentHideOp(component, !componentHidden(component, ops))) as typeof ops);
  };

  const move = (index: number, direction: -1 | 1) => {
    const op = moveComponentOp(components, index, direction);
    if (!op) return;
    saveOps([...ops, op]);
  };

  const insert = (componentID: string) => {
    saveOps([...ops, insertComponentOp(componentID)]);
    toast.push('ok', t('已加入组件'), t('保存后会在预览里出现。'));
  };

  const resetPage = () => {
    saveOps([]);
    toast.push('ok', t('已恢复这一页的默认内容'));
  };

  const reloadPreview = () => {
    if (!previewUrl) return;
    setPreviewNonce((value) => value + 1);
  };

  const unsupportedReason = (reason: string | undefined) => {
    switch (reason) {
      case 'no_theme':
        return t('当前站点没有可用的文件主题。');
      case 'no_html_page':
        return t('这个主题没有为这一页提供 HTML 模板。');
      case 'parse_failed':
        return t('主题页面无法解析，暂时不能编排。');
      default:
        return t('该主题不支持此功能：页面里没有可识别的组件或可修改内容。');
    }
  };

  return (
    <div className="html-builder">
      <section className="panel html-builder-toolbar">
        <div className="field">
          <span className="label">{t('编排页面')}</span>
          <Select value={pageKey} onChange={(event) => setPageKey(event.target.value)}>
            {options.map((option) => (
              <option key={option.key} value={option.key}>
                {t(option.label)}
              </option>
            ))}
          </Select>
        </div>
        <div className="field">
          <span className="label">{t('预览地址')}</span>
          <Input
            value={previewUrl}
            placeholder={t('例如 / 或 /about')}
            onChange={(event) => setPreviewUrl(event.target.value)}
          />
        </div>
        <div className="html-builder-toolbar-actions">
          <Button variant="secondary" size="sm" icon="refresh" onClick={reloadPreview} disabled={!previewUrl}>
            {t('刷新预览')}
          </Button>
          <Button
            variant="ghost"
            size="sm"
            icon="refresh"
            onClick={resetPage}
            disabled={!pageHasEdits(ops)}
          >
            {t('恢复本页默认')}
          </Button>
        </div>
      </section>

      {error ? (
        <Callout tone="danger" icon="alert" title={t('无法读取主题页面')}>
          {error}
        </Callout>
      ) : null}

      {loading ? <p className="field-hint">{t('正在识别页面组件…')}</p> : null}

      {!loading && inspection && !inspection.supported ? (
        <Callout tone="warn" icon="layers" title={t('该主题不支持页面编排')}>
          <p>{unsupportedReason(inspection.reason)}</p>
          <p className="field-hint">
            {t(
              '主题作者可以在 HTML 里写 data-pp-component / data-pp-field 标记，或使用语义清晰的 section、标题、正文与图片；详见主题开发文档。',
            )}
          </p>
        </Callout>
      ) : null}

      {!loading && inspection?.supported ? (
        <div className="html-builder-grid">
          <aside className="panel html-builder-tree">
            <header className="html-builder-panel-head">
              <h3>{t('页面组件')}</h3>
              <Badge tone="muted">{components.length}</Badge>
            </header>
            <ul className="html-builder-components">
              {components.map((component, index) => {
                const hidden = componentHidden(component, ops);
                return (
                  <li key={component.target}>
                    <button
                      type="button"
                      className={`html-builder-component${selected === component.target ? ' is-selected' : ''}${hidden ? ' is-hidden' : ''}`}
                      onClick={() => setSelected(component.target)}
                    >
                      <span>
                        <strong>{component.name || t('组件')}</strong>
                        <small>{t('{count} 个可修改字段', { count: component.fields.length })}</small>
                      </span>
                      {hidden ? <Badge tone="muted">{t('已隐藏')}</Badge> : null}
                    </button>
                    <div className="html-builder-component-tools">
                      <button
                        type="button"
                        className="icon-btn"
                        aria-label={t('上移')}
                        disabled={index === 0}
                        onClick={() => move(index, -1)}
                      >
                        <Icon name="arrow-up" size={14} />
                      </button>
                      <button
                        type="button"
                        className="icon-btn"
                        aria-label={t('下移')}
                        disabled={index === components.length - 1}
                        onClick={() => move(index, 1)}
                      >
                        <Icon name="chevron-down" size={14} />
                      </button>
                      <button
                        type="button"
                        className="icon-btn"
                        aria-label={hidden ? t('显示组件') : t('隐藏组件')}
                        onClick={() => toggleComponent(component)}
                      >
                        <Icon name={hidden ? 'close' : 'eye'} size={14} />
                      </button>
                    </div>
                  </li>
                );
              })}
            </ul>
            {theme.components?.length ? (
              <div className="html-builder-palette">
                <h4>{t('添加组件')}</h4>
                <div className="html-builder-palette-list">
                  {theme.components.map((component) => (
                    <Button
                      key={component.id}
                      variant="secondary"
                      size="sm"
                      onClick={() => insert(component.id)}
                    >
                      {component.name}
                    </Button>
                  ))}
                </div>
              </div>
            ) : null}
          </aside>

          <section className="panel html-builder-preview">
            {previewUrl ? (
              <iframe
                key={`${previewUrl}-${previewNonce}`}
                title={t('主题页面预览')}
                src={previewUrl}
                className="html-builder-frame"
              />
            ) : (
              <Callout tone="info" icon="eye">
                {t('这一页没有可直接预览的公开地址。可以先在「预览地址」里填一个站内路径。')}
              </Callout>
            )}
          </section>

          <aside className="panel html-builder-inspector">
            {selectedComponent ? (
              <>
                <header className="html-builder-panel-head">
                  <h3>{selectedComponent.name || t('组件')}</h3>
                </header>
                <div className="form-stack">
                  {selectedComponent.fields.length ? (
                    selectedComponent.fields.map((field) => {
                      const value = fieldCurrentValue(field, ops);
                      return (
                        <Field key={`${field.target}-${field.key}-${field.attr ?? ''}`} label={field.label}>
                          {field.type === 'textarea' ? (
                            <Textarea
                              rows={3}
                              value={value}
                              onChange={(event) => editField(field, event.target.value)}
                            />
                          ) : field.type === 'boolean' ? (
                            <Select value={value} onChange={(event) => editField(field, event.target.value)}>
                              <option value="true">{t('显示')}</option>
                              <option value="false">{t('隐藏')}</option>
                            </Select>
                          ) : (
                            <Input
                              value={value}
                              onChange={(event) => editField(field, event.target.value)}
                            />
                          )}
                          <div className="row gap-6 mt-6">
                            <button
                              type="button"
                              className="link-btn tiny"
                              onClick={() => saveOps(removeOpsForTarget(ops, field.target))}
                            >
                              {t('恢复默认')}
                            </button>
                          </div>
                        </Field>
                      );
                    })
                  ) : (
                    <p className="field-hint">{t('这个组件里没有可修改字段。')}</p>
                  )}
                </div>
              </>
            ) : (
              <p className="field-hint">{t('从左侧选择一个组件，修改它的内容。')}</p>
            )}
          </aside>
        </div>
      ) : null}
    </div>
  );
}
