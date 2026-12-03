# 01 · 总览

## 一、主题的两种形态

主题包只有一份根级清单 `theme.json`（schema 3）。按它声明的文件分为两种形态，可以并存：

| 形态 | 声明 | 公开内容页由谁渲染 | 适合 |
| --- | --- | --- | --- |
| **令牌主题** | 只有 `tokens` / `primary_color` / `variant` | 默认 React 架构 | 换配色、字体、圆角与版式 |
| **HTML 主题** | 提供 `assets/html/` 下的页面 | 服务端渲染命中的页面 | 完全掌控首页 / 文章页的 HTML 结构 |

内置「原版 / 夜航」始终存在，不能被删除。磁盘主题 id 不能与内置 id（`default`、`night`、
`custom`、`daylight`）冲突。

## 二、默认架构与回退

`theme.json` 不写 `folders` 时使用默认目录（见 [02](./02-package.md)）。页面能力**逐页**判断：

```text
请求 / ──────────────► 站点激活的是 HTML 主题？
                         ├─ 是，且有 index.html ─► 服务端渲染 index.html
                         ├─ 是，但没有该页 ─────► 回退 React 默认架构
                         └─ 否 ─────────────────► React 默认架构
```

- 主题声明了但文件缺失的可选页面（首页/文章页/编辑页）**不会让整包失败**，只是该路由回退。
- 显式声明的组件、后台页、额外页面、wasm 后端文件缺失 → 拒绝导入：那是作者明确要求的东西。
- 渲染失败（解析、读文件、注入）一律回退 React，不返回 500 或白屏。

## 三、能力（capabilities）

服务端在导入/启动扫描时按实际文件算出能力，随 `GET /api/v1/themes` 返回：

```json
{
  "home": true,
  "article": true,
  "article_edit": false,
  "page_templates": ["about", "contact"],
  "extra_pages": [{ "id": "archive", "path": "/articles", "file": "archive.html" }],
  "components": true,
  "admin_pages": true,
  "backend": true
}
```

前端据此决定：哪些页面可以编排、选择主题页时给哪些模板、后台导航是否加主题页面。

## 四、安装、选择与权限

- **导入 / 删除主题包：平台管理员**。主题可以带同源 HTML/JS 与后台页，等同安装一段站点代码，
  与「扩展」的信任级别一致。
- **选择 / 激活 / 设置 / 编排：站点管理员（`manage_site`）**。只写站点设计文档里的小字段：
  `active_theme`、`theme`、`theme_settings`、`theme_edits`。
- 主题目录是**部署级**的：同一实例的所有站点共享已安装主题，各自选择。

## 五、存储与数据边界

| 数据 | 位置 |
| --- | --- |
| 主题包（解压后的目录） | `<data>/themes/<id>/` |
| 上传的原始 zip | `<data>/themes/.archives/<id>-<sha256>.zip` |
| 站点选择、设置值、页面覆盖 | SQLite/MySQL/PostgreSQL 的 `customization` 文档 |
| 主题后端编译产物 | 主题包内的 `assets/go/theme.wasm` |

主题包**不写入数据库**，没有主题表。实例备份目前只归档数据库与媒体，整机迁移需要重新导入
主题包或手工复制 `data/themes`（见 [02 第九节](./02-package.md#backup)）。

## 六、页面编排的两种模式

- 令牌主题 / 内置主题：继续使用块编排（`customization.theme_layouts`）。
- HTML 主题：打开页面编排时服务端识别主题源文件的组件与字段，编辑器只保存 op
  （改文字 / 属性 / 图片 / 隐藏 / 排序 / 插入组件），渲染时重新套用
  （`customization.theme_edits`）。识别不到时显示「该主题不支持页面编排」。

详见 [05](./05-page-builder.md)。

## 七、主题后端

`assets/go/theme.wasm` 由服务进程内的 wazero 沙箱运行，路由挂在
`/api/v1/themes/<id>/api/...`。没有文件系统、网络、环境变量与数据库；需要的数据由前端传入
或调用宿主既有 API。简单交互（折叠、主题切换、滚动）应直接用主题 JS + 现有 REST API，
不要为每个按钮写 wasm。详见 [08](./08-backend.md)。
