# 扩展开发与安装

扩展（插件）是可安装的 zip 包，用来给站点增加浏览器端 UI、内容块、后台页，或一个运行在
wazero 沙箱里的 Go/WASM 后端。主题（`theme.json`）与扩展（`plugin.json`）是两套独立机制：
主题负责公开页面与主题包，扩展负责功能模块。

## 包结构

```text
<plugin-id>/
├── plugin.json          # 唯一清单
├── frontend/            # 可选：浏览器端
│   ├── client.js        # 经典脚本 + __PP_PLUGIN_REGISTER__ 工厂
│   └── client.css
├── backend/             # 可选：Go/WASM 后端
│   ├── main.go
│   └── hello.wasm       # 预编译产物；安装器不会执行构建
└── README.md
```

可运行的示例在 [`internal/plugins/examples/`](../../../../internal/plugins/examples/README.md)：

- `hello-admin`：纯前端，注册一个后台页面；
- `hello`：前端插槽 / 内容块 + WASM 后端路由 + `content.render` 钩子。

## 安装与启停

1. **平台管理员**在后台「扩展」页导入 zip；安装会校验清单、路径、大小与 wasm 能否编译。
2. 包解压到 `<data>/extensions/<id>/`，启停决定写入同目录的 `state.json`。
3. 导入时可指定是否立即启用；启用失败（例如清单被改动、完整性不匹配）会保留失败状态，
   不会在重启后被静默重试。
4. 安装、启停、删除都会写审计；普通站点管理员只能查看。

## plugin.json 要点

| 字段 | 说明 |
| --- | --- |
| `manifest_version` | 固定 `1` |
| `id` / `name` / `version` | id 为小写点分标识；version 为 `MAJOR.MINOR.PATCH`（可带预发布后缀） |
| `runtime` | `none`（纯前端）或 `wasm`（带后端） |
| `frontend.entry` | 浏览器 bundle，相对包目录 |
| `frontend.slots` / `blocks` | 允许注入的 UI 插槽 / 注册的内容块类型 |
| `backend.entry` / `abi` | `.wasm` 文件；ABI 目前只支持 `wasi-json-v1` |
| `backend.routes` | `method`、`path`、`auth`（public/member/admin）、`contract`（该路由的 OpenAPI 操作） |
| `permissions` | 能力集合：`ui.inject`、`ui.block`、`ui.style`、`content.render`、`content.read`、`content.write`、`http.route.public`、`http.route.member`、`admin.route` |

清单字段的完整校验以 `internal/plugins/manifest.go` 为准；未知权限、未知钩子或未声明路由都会
被拒绝。

## 前端约定

- `client.js` 必须是**经典脚本**，通过
  `window.__PP_PLUGIN_REGISTER__(id, version, factory)` 注册，不能直接写 `import`。
- `require` 只提供宿主允许的模块（`react`、`react-dom`、`react-dom/client`、
  `react/jsx-runtime`、`react-router-dom` 等）；未注册模块直接抛错。
- 后台页用 `ctx.admin.registerPage(...)` 注册；`path` 会变成 `/admin/ext/<path>`。
- 扩展与宿主同源，运行时拥有页面权限：只安装可信来源的包。

## WASM 后端

```powershell
./scripts/build-plugin-wasm.ps1 -PluginDir internal/plugins/examples/hello
powershell -ExecutionPolicy Bypass -File scripts/package-extension.ps1 -Dir internal/plugins/examples/hello
```

构建使用 `GOOS=wasip1 GOARCH=wasm`。后端没有文件系统、网络、环境变量与数据库；宿主把一次
调用写成 JSON 信封到 stdin，模块从 stdout 返回 JSON。路由挂在
`/api/v1/plugins/<id><route>`，`auth` 由清单声明，宿主在调用前检查权限。

## 安全边界

- 安装需要平台管理员；包一旦启用就是同源浏览器代码。
- 导入不执行包里的脚本；wasm 在独立沙箱中编译/运行，有超时与内存上限。
- 清单完整性由安装时写入的 sidecar 记录，启用时校验；被改动的清单会被拒绝启用。
- 扩展不能替换宿主 OpenAPI 操作，也不能读取其它站点的数据。
