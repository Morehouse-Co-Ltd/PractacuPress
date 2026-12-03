# 10 · 从旧主题迁移

## 一、旧版 JSON 主题（v1，单文件 `.json`）

**继续可用。** 这类主题没有 zip、没有目录，只是配色/排版/版式的快照：

- 导入入口仍由浏览器解析，写入 `customization.themes`；
- 选择、切换、主题设置、块编排行为不变；
- 与文件主题共享 `active_theme` 与 `theme_settings`；一个站点可以同时拥有旧 JSON 主题和
  已安装的文件主题。
- 它们不占用服务器的 `<data>/themes`，也不会出现在 `GET /api/v1/themes` 目录里。

如果你希望主题拥有 HTML 页面、组件、后台页或后端，请按下面改成 v3 包。

## 二、旧版主题包（v2 zip）

v2 zip 的布局是 `theme.json` + `pages/*.json` + `components/plugin.json` +
`admin/tabs.json` + `backend/plugin.json`。v3 只保留根级一个 JSON，页面从 JSON 编排改为
HTML，所以 **v2 zip 会被拒绝**：

```text
schema 2 is not accepted; see docs/themes/10-migration.md
```

不会猜测转换：块 JSON 无法自动变成有意义的 HTML 结构。

## 三、字段映射

| v2 | v3 |
| --- | --- |
| `kind: "pp-theme"` | 保留 |
| `version: 2` | `schema: 3` |
| `id` / `name` | 保留；新增 `description`、`primary_color` |
| `note` | `description` |
| `theme` | `tokens`（可选；不写则只换强调色） |
| `variant` | 保留 |
| `appearance.sections` | 移除：主题设置分区由 `settings` / HTML 自己决定 |
| `preview` | 保留 |
| `assets[]` | 保留（仅记录） |
| `pages[].file` + `pages/*.json` | 改成 `assets/html/*.html`；页面编排改为 `data-pp-*` |
| `components/plugin.json` | `assets/component/*.html` + `theme.json` 的 `components[]` |
| `admin/tabs.json` | `theme.json` 的 `settings[]` |
| `admin/pages/*.html` | `assets/admin_page/*.html` + `admin_pages[]` |
| `backend/plugin.json` + `theme.wasm` | `assets/go/theme.wasm` + `backend` 声明 |
| `README.md` | 保留，建议引用新版本文档 |

## 四、迁移步骤

1. **决定形态**：只换配色 → 令牌主题（`tokens`/`primary_color`）；要控制结构 → HTML 主题。
2. 新建目录，写 `theme.json`（`schema: 3`，`id` 保持不变以复用站点设置）。
3. 把 v2 的令牌复制到 `tokens`；把 `note` 复制到 `description`。
4. 用 HTML 重写页面：
   - `<nav data-pp-zone="nav">`、`<footer data-pp-zone="footer">`、正文 `<article data-pp-zone="content">`；
   - 原先的块 JSON 内容按视觉重写成语义 HTML，给希望可编排的区块加 `data-pp-component` / `data-pp-field`；
   - 所有本地资源改成 `/themes/<id>/...` 绝对路径；
   - 脚本改为外链文件。
5. 组件：把 `components/` 里每个可添加块写成 `component/*.html`，在 `components[]` 注册。
6. 设置：把 `admin/tabs.json` 的 tabs/fields 原样搬进 `settings[]`。
7. 后台页：把 `admin/pages/*.html` 搬到 `admin_page/`，在 `admin_pages[]` 注册。
8. 后端：把 `backend/` 的 Go 源码与 wasm 放进 `go/`；把 `plugin.json` 的 routes 搬进
   `backend.routes`，`auth` 保持 `public`/`member`/`admin`；重新编译 wasm：
   `GOOS=wasip1 GOARCH=wasm go build -o theme.wasm .`
9. 打 zip（`theme.json` 在根级），在「选择主题 → 导入主题」上传。
10. 激活新主题，按 [09 测试清单](./09-development-standards.md) 验证；旧站点设置
    （`theme_settings[themeId]`）沿用同一主题 id 时会保留。

## 五、站点数据

- `customization.active_theme` 不变；主题包缺失时公开页回退默认架构。
- `customization.themes` 里的旧 JSON 主题不会被删除；可以在主题库继续使用/导出。
- `customization.theme_layouts` 对 HTML 主题不生效；HTML 主题的修改在
  `customization.theme_edits`。
- `customization.theme_settings` 按主题 id 保存，迁移时保持 id 即可复用。
- 站点设计文档没有 schema 迁移；新增字段都是可选的。

## 六、回滚

1. 在「选择主题」切回内置主题，公开页面立即回到默认架构。
2. 需要时删除磁盘主题；被站点使用时服务端会拒绝删除，先切换。
3. 旧 JSON 主题仍在 `customization.themes`，切回即可。
4. 数据库里没有主题包，回滚不涉及数据迁移。

## 七、已知限制

- `articleEdit.html` 槽位保留，编辑页仍由宿主 React 编辑器提供（见 [04](./04-pages.md)）。
- 实例备份暂不包含 `<data>/themes`；整机迁移需要重新导入主题包或复制目录。
- HTML 主题只接管公开内容页；搜索、归档、登录、后台等仍由默认架构渲染。
- members-only 站点/成员文章回退默认架构，主题不处理解锁与登录流程。
