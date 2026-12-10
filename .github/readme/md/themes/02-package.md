# 02 · 主题包、导入导出与存储

## 一、目录结构（默认架构）

```text
my-theme/
├── theme.json                    # 必须，唯一根级 JSON
├── README.md                     # 建议
└── assets/
    ├── html/                     # 可选：HTML 页面
    │   ├── index.html            # 首页
    │   ├── article.html          # 文章查看页
    │   ├── articleEdit.html      # 文章编辑页（槽位保留，见 04）
    │   ├── page/                 # 快捷创建页面的模板，每个 *.html 一个 id
    │   │   ├── about.html
    │   │   └── contact.html
    │   ├── style.css             # 主题自己的样式/脚本/图片
    │   └── script.js
    ├── component/                # 可选：可添加组件（清单可改绑定）
    │   └── pricing.html
    ├── admin_page/               # 可选：后台页
    │   └── home.html
    └── go/                       # 可选：Go/WASM 后端
        ├── main.go
        └── theme.wasm
```

`theme.json` 的 `folders` 可以改这四类目录的位置；不写就是上表。**根级只允许一个 JSON**：
`theme.json`。其它 `.json` 只能出现在子目录里（作为主题数据），根级多一个就直接拒绝导入。

## 二、zip 要求

- `theme.json` 必须在 zip **根级**，不能包一层目录（Windows「发送到 → 压缩文件夹」默认会包一层，
  需要进目录全选再压缩）。
- 所有路径使用 `/`。Windows PowerShell 写入的 `\` 会在导入时规范化为 `/`。
- 不允许符号链接、绝对路径、`..`、以点或空格结尾的文件名、Windows 设备名（CON/NUL 等）、
  带冒号的备用数据流名字。
- 主题包上传 ≤32 MiB；解压后 ≤64 MiB；文件数 ≤500。单页 HTML ≤1 MiB；`theme.json` ≤256 KiB；
  `theme.wasm` ≤16 MiB。

## 三、导入流程（服务器）

1. 平台管理员上传 zip（`POST /api/v1/themes/import`，multipart 字段 `package`，兼容 `file`）。
2. 服务器解压到 `<data>/themes/.incoming-*`，校验路径、根级 JSON、清单字段、引用文件。
3. 编译 `theme.wasm`（如果声明了后端）。编译失败整包拒绝。
4. 原子替换 `<data>/themes/<id>/`；旧版本先移动到 `.replaced-*`，失败可回滚。
5. 原始 zip 保存到 `<data>/themes/.archives/<id>-<sha256>.zip`（升级时替换旧归档）。
6. 注册主题后端并审计 `theme.installed`。

同 id 重复导入 = 升级：保留站点选择与设置，替换目录与归档。主题 id 不可变；要换 id 请当作
新主题导入。

## 四、导出

`GET /api/v1/themes/<id>/archive`（平台管理员）返回当初上传的 zip；如果是手工放进目录、
没有归档的包，服务器按目录即时生成 zip。导出的是**主题包**，不是当前站点的设计快照。

## 五、删除

`DELETE /api/v1/themes/<id>`（平台管理员）。如果仍有站点把它选为 `active_theme`，服务端返回
409 与 `details.used_by`（站点 id 列表）；先让这些站点切换主题再删。删除会卸载后端模块并
删除目录与归档；站点设计里的 `theme_settings` / `theme_edits` 不主动清除（切回同一 id 的新包
时仍可复用）。

## 六、存储位置

```text
<data>/themes/
├── aurora/                    # 解压后的主题包
│   ├── theme.json
│   └── assets/...
├── .archives/
│   └── aurora-<sha256>.zip
└── .incoming-* / .replaced-*  # 导入/升级的临时目录，启动扫描会跳过
```

`<data>` 与扩展包共用数据根（`extensionDataDir(cfg)`）。主题内容不进数据库；`data/` 是运行时
状态，不要提交进 git。

## 七、安全边界

- 只有**平台管理员**能安装/删除主题；主题里的脚本、后台页和 wasm 都按同源代码对待。
- 导入不会执行包里的代码；wasm 在 wazero 沙箱中运行，路由与权限由清单声明。
- 页面注入的站点数据全部转义；文章正文使用内容模块已清洗的 `rendered_html`。
- 页面编排只存 `set_text` / `set_attr` / `set_image` / `hide` / `move` / `insert_component`，
  不接受 HTML 片段。
- CSP 保持 `script-src 'self'`：主题不能写内联 `<script>`，脚本必须是包内文件。
- 主题页面渲染失败一律回退 SPA。

## 八、本地开发

```powershell
# 1. 直接把目录放进数据根，重启即出现在主题库（无需打 zip）
Copy-Item -Recurse .\my-theme "$env:PP_DATA\themes\my-theme"

# 2. 或打成 zip 走导入
Compress-Archive -Path .\my-theme\* -DestinationPath .\my-theme.zip
```

开发时建议保留 `data/themes/<id>/` 的结构，方便改完 HTML 后刷新页面即生效（主题页面
`Cache-Control: no-cache`）。后端 wasm 改动需要重新导入（或重启服务触发扫描）。

<a id="backup"></a>

## 九、备份与迁移

实例备份目前包含数据库与媒体文件，**不包含** `<data>/themes`。整机迁移时：

- 站点导出只写 `active_theme` id，不携带主题包；
- 迁移后需要在目标实例重新安装同一主题包，或手工复制整个 `data/themes`；
- 同一站点迁移到另一实例时，若主题包缺失，公开页面会回退默认 React 架构而不是报错。

把主题目录纳入备份格式是后续独立任务。
