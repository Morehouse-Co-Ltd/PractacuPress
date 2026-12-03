# 07 · 后台页（`admin_page/`）

主题可以在后台左侧「主题设置」分组下增加自己的页面。页面是主题包里的一段 HTML（可以带
外链 JS/CSS），宿主用同源 iframe 打开；数据请求走现有 API，按当前登录身份鉴权。

## 一、目录与注册

默认目录 `assets/admin_page/`（`folders.admin_page` 可改），文件在 `theme.json` 里注册：

```json
"admin_pages": [
  { "id": "aurora-home", "label": "Aurora 首页", "file": "home.html", "icon": "layers", "order": 20 }
]
```

| 字段 | 说明 |
| --- | --- |
| `id` | 必填，主题内唯一；出现在地址里 |
| `label` | 必填，后台导航显示名，≤40 字符 |
| `file` | 必填，相对 `folders.admin_page` 的 `.html` |
| `icon` | 现有图标名；缺省 `layers` |
| `order` | 同组排序，小的在前 |

最多 20 个页面。声明的文件缺失会在导入时拒绝。

## 二、路由与访问

```text
静态资源：/themes/<id>/<admin_page 目录>/<file>
后台外壳：/admin/theme-pages/<id>/<pageId>      # 仅 manage_site 的登录用户可见
```

- 目录清单接口（`GET /api/v1/themes`）给每个主题返回 `admin_page_base`
  （例如 `/themes/aurora/assets/admin_page`），后台导航用它拼出 iframe 地址。
- 后台导航只在主题已安装、站点正使用它、且当前用户有 `manage_site` 时显示入口。
- 页面 HTML 是主题代码，本身不包含站点数据；真正敏感的内容必须由 API 返回并鉴权。
- iframe 与后台同源，CSP `frame-ancestors 'self'` 允许；`X-Frame-Options: SAMEORIGIN`。

## 三、在页面里调用 API

后台页是**独立文档**，没有 SPA 的内存访问令牌。浏览器带着 HttpOnly 刷新 Cookie 与
`pp_csrf` Cookie；先用双提交 CSRF 换一枚访问令牌，再调用其它接口：

```js
const csrf = document.cookie
  .split('; ')
  .find((row) => row.startsWith('pp_csrf='))
  ?.split('=')[1] ?? '';

const session = await fetch('/api/v1/auth/token/refresh', {
  method: 'POST',
  credentials: 'include',
  headers: { 'X-CSRF-Token': csrf, Accept: 'application/json' },
}).then((response) => response.json());

fetch('/api/v1/setup/status')
  .then((response) => response.json())
  .then((status) => {
    // status.site_id 是当前站点 id
  });

fetch('/api/v1/sites/' + siteId + '/site-config', {
  credentials: 'include',
  headers: { Authorization: 'Bearer ' + session.access_token },
});
```

写请求同时带 `Authorization` 与 `X-CSRF-Token`（值从 `pp_csrf` Cookie 读，刷新后可能轮换）。
令牌只保存在页面内存里，不要写 `localStorage`。

## 四、样式与脚本

- 写请求头 `X-Request-ID` 可选；建议加一个随机 UUID，便于日志排查。
- 脚本只能外链（CSP `script-src 'self'`）；内联 `<script>` 会被浏览器拒绝。
- 样式可以直接内联 `<style>`（`style-src 'unsafe-inline'` 允许），也可以外链包内 CSS。
- 不要假设后台的 CSS 类可用：iframe 是独立文档，需要自己的样式。可以复用站点字体/颜色的
  CSS 变量，但不要依赖宿主页面结构。
- 不要从主题页读取/缓存其他站点的数据；所有跨站点读取都会被 API 拒绝。

## 五、从后台页跳到前台

```js
window.open('/admin/theme-pages/' + themeId + '/' + pageId, '_self');
window.open('/', '_blank');
```

宿主不提供内部路由前缀；需要站内跳转时用普通 `<a href>` 或 `location.assign`。由于 iframe
在后台外壳里，整页跳转会离开后台；需要留在后台时优先用 API + 本页渲染。

## 六、测试清单

1. 平台管理员导入主题，确认后台导航出现入口。
2. 站点管理员打开页面，刷新 iframe 后状态保留。
3. 未登录时直接访问 `/admin/theme-pages/...` 被路由守卫拦回登录页。
4. API 请求在无令牌/错误 CSRF 时返回 401/403，页面显示明确错误。
5. 删除主题后入口消失，页面提示不可用。
