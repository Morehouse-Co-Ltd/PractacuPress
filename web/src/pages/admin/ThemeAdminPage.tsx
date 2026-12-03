import { useState } from 'react';
import { useParams } from 'react-router-dom';
import { useTitle } from '../../lib/hooks';
import { useT } from '../../lib/i18n';
import { useThemeLibrary } from '../../lib/themeLibrary';
import { themeAdminPageUrl } from '../../lib/themeAdminPages';
import { Button, Callout } from '../../components/ui';
import { Icon } from '../../components/Icon';

/**
 * 主题注册的后台页：同源 iframe + 主题自己的 HTML/JS。
 *
 * 页面文件放在主题包的 `assets/admin_page/`（或清单绑定的目录），通过 `/themes/<id>/...`
 * 作为静态资源提供；数据请求由现有 API 按登录态鉴权。宿主只提供外壳（标题、刷新），
 * 不介入页面逻辑。
 */
export function ThemeAdminPage() {
  const t = useT();
  const { themeId = '', pageId = '' } = useParams();
  const { installed } = useThemeLibrary();
  const theme = installed.find((item) => item.id === themeId);
  const page = theme?.admin_pages?.find((item) => item.id === pageId);
  const src = theme && page ? themeAdminPageUrl(theme, page.file) : '';
  const [nonce, setNonce] = useState(0);
  useTitle(page?.label ?? t('主题页面'));

  return (
    <div className="panel theme-admin-page">
      <header className="theme-admin-page-head">
        <div>
          <h1>{page?.label ?? t('主题页面')}</h1>
          <p className="field-hint">
            {theme ? t('来自主题「{name}」', { name: theme.name }) : t('主题未安装或已被删除。')}
          </p>
        </div>
        <Button
          variant="secondary"
          size="sm"
          icon="refresh"
          disabled={!src}
          onClick={() => setNonce((value) => value + 1)}
        >
          {t('刷新')}
        </Button>
      </header>
      {src ? (
        <iframe
          key={`${src}-${nonce}`}
          className="theme-admin-frame"
          src={src}
          title={page?.label ?? t('主题页面')}
        />
      ) : (
        <Callout tone="warn" icon="alert" title={t('页面不可用')}>
          {t('这个主题页面不存在，或主题包没有安装。')}
        </Callout>
      )}
      <p className="field-hint">
        <Icon name="info" size={13} />{' '}
        {t('主题后台页运行在站点的同源 iframe 里；它使用的 API 仍然按当前登录身份鉴权。')}
      </p>
    </div>
  );
}
