# 主题开发文档（schema 3）

> 主题 = **服务器上的一个文件包**：根级唯一的 `theme.json` + HTML 页面 + 可添加组件 +
> 后台页 + 可选的 Go/WASM 后端。主题包保存在 `<data>/themes/<id>/`，数据库只存站点选中
> 的 id、主题设置值与页面编排覆盖，不存主题包本身。

## 文档索引

| 文档 | 回答的问题 |
| --- | --- |
| [01 总览](../../../../docs/themes/01-overview.md) | 令牌主题 / HTML 主题、默认架构、能力与回退 |
| [02 主题包](../../../../docs/themes/02-package.md) | 目录结构、zip、导入导出、存储、限制与安全 |
| [03 theme.json](../../../../docs/themes/03-theme-json.md) | 唯一清单的所有字段、默认值与校验 |
| [04 页面](../../../../docs/themes/04-pages.md) | HTML 页面、注入区域、启动数据、SEO、自定义页 |
| [05 页面编排](../../../../docs/themes/05-page-builder.md) | 编排器如何识别、标记规范、op 与限制 |
| [06 组件](../../../../docs/themes/06-components.md) | `component/` 的声明、片段与插入 |
| [07 后台页](../../../../docs/themes/07-admin-pages.md) | `admin_page/` 的注册、路由与鉴权 |
| [08 Go 后端](../../../../docs/themes/08-backend.md) | `go/`、wasm 构建、路由与调用协议 |
| [09 开发规范](../../../../docs/themes/09-development-standards.md) | 推荐写法、安全与测试清单 |
| [10 迁移](../../../../docs/themes/10-migration.md) | 从旧 JSON 主题 / v2 zip 迁移 |

外部参考：

- [扩展开发手册](../../../../docs/extensions/README.md)：扩展与后端 ABI、权限、安装
- [前端说明](../../../../web/README.md)：路由、组件与构建

## 一分钟速查

```text
my-theme/
├── theme.json                 # 必须，根级唯一 JSON
└── assets/
    ├── html/                  # 可选：公开页面
    │   ├── index.html
    │   ├── article.html
    │   ├── articleEdit.html   # 槽位保留，编辑页仍由宿主 React 提供
    │   └── page/              # 快捷创建页面的模板
    ├── component/             # 可选：可添加组件
    ├── admin_page/            # 可选：后台页
    └── go/                    # 可选：Go 源码 + theme.wasm
```

1. `theme.json` 写 `kind: "pp-theme"`、`schema: 3`、`id`、`name`、`description`、
   `primary_color`；不写 `folders` 就用上表默认目录。
2. 页面用 `data-pp-zone` 留出宿主区域：`nav`、`announce`、`title`、`meta`、`content`、
   `footer`、`components`、`editor`。
3. 组件与字段用 `data-pp-component` / `data-pp-field` 标记；没有标记时编排器按语义
   section + 标题/正文/图片/链接识别。
4. 本地资源用根绝对路径 `/themes/<id>/...`；脚本必须是包内外链文件（CSP 禁止内联脚本）。
5. 打 zip 时 `theme.json` 必须在根级；**导入 / 删除需要平台管理员**，选择、设置与编排
   由站点管理员完成。
6. Go 后端：`GOOS=wasip1 GOARCH=wasm go build -o theme.wasm .`，在 `theme.json` 的
   `backend.routes` 声明路由；公开地址 `/api/v1/themes/<id>/api/...`。

## 能力与回退

- 页面能力逐页判断：有 HTML 就服务端渲染，缺失/解析失败/成员专属内容一律回退默认 React，
  不会返回 500 或白屏。
- 渲染失败、主题包被删除、站点未选择主题：回退默认架构。
- 显式声明的组件、后台页、额外页面或 wasm 缺失：拒绝导入（作者明确要求的东西不能悄悄没有）。

## 页面编排（自动识别）

服务端读取主题源文件，返回组件与字段；编辑器只保存 op：

| op | 用途 |
| --- | --- |
| `set_text` | 改文字（纯文本，服务端转义） |
| `set_attr` | 改 `href`/`src`/`alt`/`title`/`poster`/`class`/`role`/`aria-label` |
| `set_image` | 换图片 URL 与 alt |
| `hide` | 隐藏/显示组件 |
| `move` | 调整顺序 |
| `insert_component` | 插入 `theme.json` 声明的组件 |

覆盖存 `customization.theme_edits[themeId][pageKey]`。识别不到时页面编排器显示
**「该主题不支持此功能」**；按 [05](../../../../docs/themes/05-page-builder.md) /
[09](../../../../docs/themes/09-development-standards.md) 加标记即可恢复。
推荐每个组件写稳定的 `data-pp-id`：路径目标会随主题改版漂移。

## 主题设置与后台页

- `settings[]` 复用旧 `admin/tabs.json` 的 tab/field 协议，页面用
  `data-pp-setting="tab.key"`（可配 `data-pp-setting-attr`）读取。
- `admin_pages[]` 注册后台页；页面文件作为 `/themes/<id>/<admin_page 目录>/...` 提供，
  后台路由 `/admin/theme-pages/<id>/<pageId>`，同源 iframe，数据走现有 API 鉴权。
- `components[]` 在编排器里提供「添加组件」，片段插入页面的 `data-pp-zone="components"`。

## 兼容与迁移

- **旧版单 JSON 令牌主题**仍可导入/导出，保存在站点设计文档里，不占服务器目录。
- **v2 zip**（`pages/*.json` 块编排）会被拒绝：块 JSON 无法自动变成有意义的 HTML。
  按 [10 迁移](../../../../docs/themes/10-migration.md) 改成 schema 3 包。
- `articleEdit.html` 槽位保留；当前 `/write/...` 仍由宿主 React 编辑器处理。
- 实例备份暂不包含 `<data>/themes`；整机迁移需重新导入主题包或复制目录。

## 安全边界（摘要）

- 安装主题 = 安装同源代码（HTML/JS/后台页/wasm），所以只有平台管理员能安装/删除。
- 导入不执行包里的代码；wasm 在独立 wazero 沙箱中运行，有超时与内存上限。
- 页面注入的站点数据全部转义；文章正文使用已清洗的 HTML。
- 页面编排只存 op，不接受 HTML 片段；设置里的 URL 属性做协议检查。
- 主题页面渲染失败回退 SPA；主题包缺失不阻塞站点。
