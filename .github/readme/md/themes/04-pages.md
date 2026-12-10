# 04 · HTML 页面、注入与启动数据

HTML 主题的公开内容页由服务端解析主题源文件，注入宿主数据后输出完整 HTML。主题**不需要**
模板语言、不需要构建步骤；主题自己的样式与脚本就是包里的 `.css` / `.js` 外链文件。

## 一、哪些路由会被主题接管

| 公开路径 | 命中条件 | 渲染文件 |
| --- | --- | --- |
| `/<slug>` | 站点自定义页已发布，且该页绑定了主题模板 | `<html>/<page>/<模板>.html`（页面 key `page:<id>`） |
| `extra.path` | 清单声明了单页 | `pages.extra[].file` |
| `extra.prefix/**` | 清单声明了目录挂载 | 目录内 `.html`（页面 key `extra:<id>`） |
| `/` | 能力 `home` | `pages.home` |
| 文章永久链接 | 解析到**已发布且公开可读**的文章/随笔 | `pages.article`（页面 key `article`） |

优先级：自定义页 → extra 单页 → extra 目录 → 首页 → 文章。未命中的路由（`/search`、
分类聚合、登录、`/admin`、`/write`、API、静态资源等）继续由默认 React 架构处理。

回退规则（重要）：

- **members-only 站点**：匿名请求整体回退 SPA（登录门由 SPA 负责）。
- **members-only / 密码文章**：不渲染主题文章页，回退 SPA，由 SPA 提供解锁与登录。
- 主题文件缺失、页面解析失败、读数失败：回退 SPA，不返回 500。
- `/write/...` 当前仍由 SPA 的 React 编辑器处理；`articleEdit.html` 是保留槽位（见第六节）。

预览：`?pp_theme_preview=<已安装主题 id>` 可让页面用另一套已安装主题渲染，不写任何数据。
只接受已安装 id，找不到就按普通页面渲染。

## 二、区域（zone）

在 HTML 里放一个带 `data-pp-zone` 的元素，宿主把内容填进去：

| 区域 | 填充内容 | 覆盖规则 |
| --- | --- | --- |
| `nav` | 站点顶部 Tab（配置的 `layout.nav_tabs` 或自动导航） | **只在元素为空时**注入；主题自带标记则保留 |
| `footer` | 品牌、页脚栏目、快捷链接、版权、备案信息 | 同上 |
| `announce` | 公告条（`layout.announcement`，`extensions.announcement` 关闭时不注入） | 同上 |
| `title` | 当前页面标题（文章标题 / 页面标题 / 站点名） | 总是替换 |
| `content` | 文章已清洗的 `rendered_html` | 总是替换（文章页） |
| `meta` | 文章日期、作者、标签 | 总是替换 |
| `editor` | 编辑页 iframe（保留槽位） | 总是替换 |
| `components` | 页面编排插入的组件片段 | 由 op 写入 |

示例：

```html
<!doctype html>
<html lang="zh-CN">
  <head>
    <meta charset="utf-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1" />
    <title>Aurora</title>
    <link rel="stylesheet" href="/themes/aurora/assets/html/style.css" />
  </head>
  <body>
    <header><nav data-pp-zone="nav"></nav></header>
    <div data-pp-zone="announce"></div>
    <main>
      <h1 data-pp-zone="title"></h1>
      <div data-pp-zone="meta"></div>
      <article data-pp-zone="content"></article>
      <div data-pp-zone="components"></div>
    </main>
    <footer data-pp-zone="footer"></footer>
    <script src="/themes/aurora/assets/html/script.js" defer></script>
  </body>
</html>
```

注入的导航/页脚带有 `.pp-nav`、`.pp-footer`、`.pp-announce`、`.pp-meta`、`.pp-tag` 等类名；
宿主基础样式在 `/theme-runtime/base.css`，自动 `link` 到 `<head>`，主题可以整体覆盖。
导航只渲染文字链接（含二级项），不含前台图标与交互；需要下拉/移动端菜单时由主题 JS 增强。

## 三、主题设置值的注入

已保存的设置值可以用声明式注入，不必写 JS：

```html
<h1 data-pp-setting="home.eyebrow">默认眉题</h1>
<a data-pp-setting="home.link" data-pp-setting-attr="href" href="/">默认链接</a>
<div data-pp-setting="home.promo_on" data-pp-setting-attr="hidden">促销</div>
```

- `data-pp-setting="tab.field"`：没有保存值时保留主题写的默认内容。
- `data-pp-setting-attr="href|src|hidden|..."`：写属性；`hidden` 按布尔语义增删。
- 设置值来自 `customization.theme_settings[themeId][tabId][fieldKey]`。

## 四、主配色、站点 CSS 与自定义 CSS

- 清单的 `primary_color` 注入 `:root{--pp-primary:<color>}`。
- 激活主题时，`tokens` 写入站点 `theme`；没有 `tokens` 时只替换强调色。
- 站点的 `custom_css` 会作为 `<style id="pp-site-custom-css">` 注入主题页（服务端已校验危险构造）。

## 五、`<head>` 与 SEO

服务端在注入阶段会：

- 设置 `<html lang>`（站点语言）；
- 写入/替换 `<title>`：文章/页面为 `标题 · 站点名`，首页为站点名；站点 SEO 的
  `title_template` 支持 `{title}` / `{site}`；
- 补 `<meta name="description">`（文章摘要 → 站点默认描述 → 站点简介）；
- 补 `<link rel="canonical">`（站点 `canonical_base` 或请求 Origin + 路径）；
- 站点关闭收录时补 `<meta name="robots" content="noindex, nofollow">`；
- 补 `og:title` / `og:description` / `og:site_name`，文章页补 `article:published_time`；
- 补基础样式、主配色与站点自定义 CSS。

主题自己写的同名标签会被替换/合并，不重复。

## 六、articleEdit（保留槽位）

清单接受 `pages.article_edit` 与 `assets/html/articleEdit.html`，能力字段会显示 `article_edit`。
当前版本**不会**用主题页替换编辑界面：`/write/...` 仍由宿主的 React 编辑器处理，这样保存、
上传、自动保存与权限行为与默认架构一致。后续会在编辑页槽位接入宿主的嵌入编辑器
（`data-pp-zone="editor"` 已预留），届时主题只需提供外壳与样式。

## 七、启动数据（boot JSON）

每个主题页在 `</body>` 前注入：

```html
<script type="application/json" id="pp-theme-boot">{ ... }</script>
```

它不是可执行脚本（CSP 下安全），字段：

| 字段 | 说明 |
| --- | --- |
| `schema` | 固定 3 |
| `theme` | `{id,name,primary_color,version}` |
| `site` | `{id,name,description,origin,language}` |
| `page` | `{kind,key,title,slug,url}` |
| `article` | 文章页才有：`{id,slug,title,summary,author,published_at,cover,tags}` |
| `nav` | 顶部 Tab（含 children），只有文字与 href |
| `footer` | 品牌、栏目、快捷链接、版权、备案 |
| `settings` | `{tab:{field:value}}`，没有则为 `null` |
| `api` | `{base:"/api/v1", csrf_cookie:"pp_csrf", csrf_header:"X-CSRF-Token"}` |
| `user` | `{authenticated,name,role}`，绝不含令牌/邮箱 |

主题 JS 读取方式：

```js
const boot = JSON.parse(document.getElementById('pp-theme-boot').textContent);
fetch(`${boot.api.base}/articles?limit=6`, { credentials: 'include' })
  .then((response) => response.json())
  .then((page) => renderFeed(page.items));
```

写请求（POST/PATCH/DELETE）需要双提交 CSRF：从 `pp_csrf` Cookie 取出值，放进
`X-CSRF-Token` 请求头。

## 八、资源路径规则

- **本地资源用根绝对路径**：`/themes/<id>/assets/html/...`。主题包的静态目录由服务端按
  主题 id 提供，页面可能挂在 `/`、`/a/<slug>`、`/<page-slug>` 等不同路由，相对路径会按
  当前地址解析而失效。
- 主题自带 CSS 里的 `url(...)` 按样式表自身的地址解析，可以写相对路径。
- 脚本必须是主题包内的外链文件：CSP 为 `script-src 'self'`，内联 `<script>` 会被浏览器拒绝。
- 主题包没有跨域能力；需要的外部图片/字体仍受站点 CSP（`img-src` 允许 https）约束。

## 九、自定义页与快捷创建

- 主题 `page/` 目录下每个 `.html` 自动成为一个页面模板（id = 文件名）。
- 站点的「页面 → 新建」会把主题模板列在模板选择里；创建出的页面保存
  `theme_template: "<id>"`。
- 这类页面由主题模板渲染，文字/图片/组件的修改走页面编排（`theme_edits`），不再使用块编排。
- 没有 `theme_template` 的页面继续由默认 React 架构渲染块编排。
