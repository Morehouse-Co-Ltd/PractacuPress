# 08 · 主题 Go 后端（`go/`）

主题的 `go/` 目录存放后端源码与**编译好的 wasm**。服务进程启动时扫描主题目录，把每个声明
了后端的主题装进独立的 wazero 沙箱；前端通过真实 API 调用：

```text
/api/v1/themes/<theme-id>/api/<route>
```

## 一、为什么是 wasm

- 主题由平台管理员安装，但后端仍按不可信代码对待：没有文件系统、网络、环境变量与数据库；
- 每次调用有超时与线性内存上限，崩溃不会带走服务进程；
- 不需要在服务器上安装 Go 工具链，也不需要为 Windows/Linux/macOS 分别打包可执行文件。

**简单功能不要写 wasm**：折叠、滚动、主题切换、表单提示、调用既有 REST API 列表/评论/搜索，
直接用主题 JS 即可。只有「需要在服务端计算或提供额外端点」时才用 `go/`。

## 二、目录与构建

```text
assets/go/
├── main.go       # 源码（随包一起发布，便于审计/二次开发）
├── go.mod
└── theme.wasm    # 构建产物，backend.entry 指向它
```

```bash
cd assets/go
GOOS=wasip1 GOARCH=wasm go build -trimpath -ldflags="-s -w" -o theme.wasm .
```

`theme.wasm` ≤16 MiB。改了 Go 源码后要重新构建并重新导入主题（或重启服务触发扫描）。

## 三、清单

```json
"backend": {
  "entry": "theme.wasm",
  "timeout_ms": 500,
  "max_memory_mb": 64,
  "routes": [
    { "method": "GET",  "path": "/stats",     "auth": "public" },
    { "method": "POST", "path": "/subscribe", "auth": "member" }
  ]
}
```

- `routes[].path` 是相对主题后端的路径，公开地址是 `/api/v1/themes/<id>/api<path>`；
- `auth`：`public` / `member`（需要登录）/ `admin`（需要站点管理员）；由宿主在调用前检查；
- 权限不需要另写 `permissions`，宿主按路由推导；
- `timeout_ms` 达到上限会被强制终止（模块实例不会复用脏状态）；
- 所有路由的前缀固定，不能占用 `/api` 之外的宿主路径。

## 四、调用协议（wasi-json-v1）

宿主每次调用启动一次模块实例：把一个 JSON 信封写到 stdin，从 stdout 读一个 JSON 信封。

请求（宿主 → 模块）：

```json
{
  "abi": "wasi-json-v1",
  "plugin_id": "theme.aurora",
  "version": "1.0.0",
  "route": "/stats",
  "handler": "",
  "capabilities": ["http.route.public"],
  "payload": {
    "method": "GET",
    "path": "/stats",
    "query": { "range": ["7d"] },
    "headers": { "accept": "application/json" },
    "body": "",
    "site_id": "site_1",
    "user_id": "u1",
    "role": "site_admin"
  }
}
```

`plugin_id` 是宿主 id（`theme.` + 主题 id 的小写安全形式），不是主题 id；请按 `route` 分发。

响应（模块 → 宿主）：

```json
{
  "ok": true,
  "result": {
    "status": 200,
    "headers": { "Content-Type": "application/json" },
    "body": "{\"views\":42}"
  }
}
```

失败：

```json
{ "ok": false, "error": { "code": "bad_request", "message": "verbose admin only" } }
```

约束：

- 请求体 ≤1 MiB；响应体 ≤4 MiB；响应必须是合法 JSON 信封；
- 只能返回 `Content-Type`、`Location`（站内路径）等允许的响应头；
- 运行在 wasip1，没有网络/文件/环境变量；需要持久化时由前端把数据带进请求，或调用宿主
  既有 API；
- 不要把 secret 写进 wasm 或主题 JS：两者都是可下载的。

## 五、最小示例

```go
package main

import (
	"encoding/json"
	"io"
	"os"
)

type envelope struct {
	ABI   string          `json:"abi"`
	Route string          `json:"route"`
	Payload struct {
		Method string              `json:"method"`
		Query  map[string][]string `json:"query"`
		SiteID string              `json:"site_id"`
	} `json:"payload"`
}

func main() {
	raw, _ := io.ReadAll(os.Stdin)
	var request envelope
	if err := json.Unmarshal(raw, &request); err != nil {
		respond(map[string]any{"ok": false, "error": map[string]string{"code": "bad_request"}})
		return
	}
	switch request.Route {
	case "/stats":
		body, _ := json.Marshal(map[string]any{
			"site_id": request.Payload.SiteID,
			"range":   request.Payload.Query["range"],
		})
		respond(map[string]any{"ok": true, "result": map[string]any{
			"status": 200, "headers": map[string]string{"Content-Type": "application/json"},
			"body": string(body),
		}})
	default:
		respond(map[string]any{"ok": true, "result": map[string]any{
			"status": 404, "headers": map[string]string{"Content-Type": "application/json"},
			"body": `{"error":"not found"}`,
		}})
	}
}

func respond(value any) {
	encoded, _ := json.Marshal(value)
	os.Stdout.Write(encoded)
}
```

## 六、错误与排查

| 现象 | 原因 |
| --- | --- |
| 404 | 主题未安装/后端未声明该 method+path/模块未启用 |
| 502 | 模块崩溃、超时、返回非法 JSON 或超过响应上限 |
| 401/403 | 路由 `auth` 与调用者身份不匹配 |
| 导入时报错 | wasm 无法编译（检查 `GOOS=wasip1 GOARCH=wasm`）或入口路径不在包内 |

日志在服务进程日志里按 `plugin` 字段记录（`theme.<id>`）；不要在响应里回传内部路径。
