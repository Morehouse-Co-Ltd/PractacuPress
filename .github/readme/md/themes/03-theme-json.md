# 03 · theme.json 参考

`theme.json` 是主题包**唯一**的清单。服务器只认这一份 JSON：页面、设置、组件、后台页与
后端都从它推导，不再有 `pages/*.json`、`admin/tabs.json`、`plugin.json`。

## 一、完整示例

```json
{
  "kind": "pp-theme",
  "schema": 3,
  "id": "aurora",
  "name": "Aurora",
  "description": "极光渐变与宽栏杂志布局，适合摄影与专题。",
  "primary_color": "#7aa2ff",
  "version": "1.0.0",
  "author": "Acme Studio",
  "homepage": "https://example.com/aurora",
  "license": "MIT",

  "folders": {
    "html": "assets/html",
    "component": "assets/component",
    "admin_page": "assets/admin_page",
    "go": "assets/go"
  },

  "pages": {
    "home": "index.html",
    "article": "article.html",
    "article_edit": "articleEdit.html",
    "page": "page",
    "extra": [
      { "id": "archive", "path": "/articles", "file": "archive.html", "title": "文章" },
      { "id": "tools", "prefix": "/tools", "dir": "tools", "title": "工具" }
    ]
  },

  "settings": [
    {
      "id": "home",
      "label": "首页设置",
      "description": "开屏眉题与强调色。",
      "fields": [
        { "key": "eyebrow", "label": "眉题", "type": "text", "default": "AURORA", "maxLength": 40 },
        { "key": "accent", "label": "强调色", "type": "color", "default": "#7aa2ff" }
      ]
    }
  ],

  "components": [
    {
      "id": "pricing",
      "name": "价格表",
      "description": "三档价格与购买按钮。",
      "group": "营销",
      "file": "pricing.html",
      "schema": [{ "key": "title", "label": "标题", "type": "text", "default": "价格" }]
    }
  ],

  "admin_pages": [
    { "id": "aurora-home", "label": "Aurora 首页", "file": "home.html", "icon": "layers", "order": 20 }
  ],

  "backend": {
    "entry": "theme.wasm",
    "timeout_ms": 500,
    "max_memory_mb": 64,
    "routes": [
      { "method": "GET", "path": "/stats", "auth": "public" },
      { "method": "POST", "path": "/subscribe", "auth": "member" }
    ]
  },

  "variant": "bento",
  "tokens": { "preset": "night", "mode": "dark", "accent": "#7aa2ff" },
  "preview": { "brand": "AURORA", "title": "把光留在页面上" },
  "assets": ["style.css", "cover.jpg"]
}
```

## 二、顶层字段

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `kind` | 是 | 固定 `"pp-theme"`（大小写不敏感） |
| `schema` | 是 | 固定 `3`；`2` 及以下会被拒绝并提示迁移（[10](./10-migration.md)） |
| `id` | 是 | `^[a-z0-9][a-z0-9_-]{1,63}$`；不能占用 `default`/`night`/`custom`/`daylight` |
| `name` | 是 | 主题名，≤40 字符 |
| `description` | 建议 | ≤300 字符；主题库卡片与详情使用 |
| `primary_color` | 建议 | `#RRGGBB`；没有 `tokens` 时只替换站点强调色，并注入 `--pp-primary` |
| `version` | 否 | ≤40 字符；升级说明用，不参与比较 |
| `author` / `license` | 否 | ≤80 / ≤40 字符 |
| `homepage` | 否 | `http://` 或 `https://`，≤300 字符 |
| `variant` | 否 | `classic` / `bento` / `daylight`；激活时写入站点版式 |
| `tokens` | 否 | 现有 `ThemeSettings` 的子集；激活时写入站点配色/排版。写了它就覆盖 `primary_color` 的强调色行为 |
| `preview` | 否 | 主题库的声明式预览（品牌、导航、标题、内容块、配色），不执行代码 |
| `assets` | 否 | 额外资源清单，仅作记录；不参与校验 |

## 三、folders

全部可省略，默认值见示例。取值必须是包内**相对路径**，不能是绝对路径、不能含 `\`、`..`、
冒号或控制字符。文件夹缺失时：可选能力关闭；被组件/后台页/后端引用的目录缺失则拒绝导入。

## 四、pages

| 字段 | 默认 | 说明 |
| --- | --- | --- |
| `home` | `index.html` | 首页文件，相对 `folders.html` |
| `article` | `article.html` | 文章/随笔查看页 |
| `article_edit` | `articleEdit.html` | 编辑页槽位（当前保留，见 04） |
| `page` | `page` | 快捷创建页面模板目录；目录下每个 `*.html` 自动成为一个模板 id（文件名去扩展名） |
| `extra` | 无 | 额外页面/目录，最多 10 个 |

`pages.extra[]`：

| 字段 | 说明 |
| --- | --- |
| `id` | 必填，合法 id，站点内唯一 |
| `path` | 单页的公开路径，`/` 开头；与 `file` 配套 |
| `file` | 单页 HTML 文件，相对 `folders.html` |
| `prefix` | 目录挂载的公开前缀，`/` 开头；与 `dir` 配套 |
| `dir` | 目录，相对 `folders.html`；访问 `<prefix>/<文件>.html` |
| `title` | 导航/预览标题，≤80 字符 |

路由不得占用宿主路径：`/api`、`/admin`、`/write`、`/themes`、`/plugins`、`/assets`、
`/healthz`、`/readyz`、`/metrics`、`/setup`、登录/注册/找回密码、`/me`、`/messages`、
`/notifications`、`/a`、`/p`、`/u`、`/category`、`/tag`，以及 sitemap/robots/feed 文件。
路径段必须小写。目录挂载目前只服务 `.html`；其它静态资源请放在 `/themes/<id>/...` 下。

## 五、settings（主题设置注册）

复用旧 `admin/tabs.json` 的字段协议，最多 10 个 tab、每个 24 个字段：

| 字段 | 说明 |
| --- | --- |
| `id` / `label` | tab 标识与标题 |
| `description` | 可选说明，≤240 字符 |
| `fields[].key` | `^[a-z][a-z0-9_]*$`，≤40 字符；同一 tab 内唯一 |
| `fields[].type` | `text` / `textarea` / `number` / `toggle` / `select` / `color` |
| `fields[].default` | 与类型匹配的默认值 |
| `fields[].hint` / `placeholder` | 可选提示 |
| `fields[].rows` | textarea 行数 1–8 |
| `fields[].min` / `max` / `step` | number 范围 |
| `fields[].maxLength` | text/textarea 最大字符数 |
| `fields[].options` | select 的 `[{value,label}]`，1–24 项 |

值保存在 `customization.theme_settings[themeId][tabId][fieldKey]`。页面里用
`data-pp-setting="tab.key"` 读取（[04](./04-pages.md)）。

## 六、components（可添加组件）

| 字段 | 说明 |
| --- | --- |
| `id` / `name` | 必填；id 站点内唯一 |
| `description` / `group` | 可选；编排器展示与分组 |
| `file` | 片段 HTML，相对 `folders.component` |
| `schema` | 可选属性声明，协议与 settings 字段相同 |

组件本身怎么写在 [06](./06-components.md)。

## 七、admin_pages（后台页）

| 字段 | 说明 |
| --- | --- |
| `id` / `label` | 必填；`label` ≤40 字符 |
| `file` | HTML 文件，相对 `folders.admin_page` |
| `icon` | 现有图标名；缺省用 `layers` |
| `order` | 同组排序，数字小的在前 |

最多 20 个。它们作为静态资源在 `/themes/<id>/<admin_page 目录>/...` 提供，后台导航只对
有权限的登录用户显示入口。详见 [07](./07-admin-pages.md)。

## 八、backend（Go/WASM 后端）

| 字段 | 说明 |
| --- | --- |
| `entry` | `.wasm` 文件，相对 `folders.go`；必填 |
| `routes` | 1–40 条；`method` ∈ GET/POST/PUT/PATCH/DELETE；`path` 以 `/` 开头；`auth` ∈ `public`/`member`/`admin`（缺省 public） |
| `timeout_ms` | 1–30000，缺省 500 |
| `max_memory_mb` | 16–512，缺省 128 |

权限由路由的 `auth` 推导，不需要另写 `permissions`。公开地址见 [08](./08-backend.md)。

## 九、校验失败会怎样

导入被拒绝（400，`details.reason=invalid_theme_package`），现有主题与站点不受影响。常见拒绝：

- 根级有第二个 `.json`；
- `schema` 不是 3；
- 缺 `name` / `id` 非法 / 占用内置 id；
- 引用的组件、后台页、额外页面或 wasm 文件不存在；
- 额外页面的路由占用宿主路径；
- 后端入口不是 `.wasm` 或无法编译；
- 包超过大小/文件数限制。
