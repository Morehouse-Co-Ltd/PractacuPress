# 发布流程（GitHub Release + 安装包 + Docker 镜像）

仓库用 [`.github/workflows/release.yml`](../../../workflows/release.yml) 发布：

| 产物 | 架构 | 文件 |
| --- | --- | --- |
| Windows 便携包 | x64、arm64 | `PractacuPress-Windows-{x64,arm64}.zip` |
| Linux 原生包 | x86_64、aarch64 | `PractacuPress-Linux-{x64,arm64}.tar.gz` |
| Debian / Ubuntu | amd64、arm64 | `.deb` |
| RHEL / Fedora / openSUSE | x86_64、aarch64 | `.rpm` |
| macOS | x86_64、arm64 | `PractacuPress-macOS-{x86_64,arm64}.tar.gz` |
| 校验和 | — | `SHA256SUMS` |
| 容器镜像 | linux/amd64、linux/arm64 | `practacupress/press` |

## 触发方式

三种方式等价：

1. 向 `main` 推送提交，**提交信息包含版本号**：
   ```text
   feat: cut v1.2.0
   release: v1.2.1-beta1
   ```
2. 推送版本 tag：`v1.2.0` / `V1.2.0` / `v1.2.1-beta1`。
3. 在 Actions 页面手动运行 **Release**，填写 `version`。

版本格式：`v<major>.<minor>.<patch>[-beta[N]]`，例如 `v1.0.0`、`V1.0.1-beta1`。解析逻辑在
[`scripts/release-version.mjs`](../../../../scripts/release-version.mjs)：

- 大小写 `v` 都接受，内部统一为小写；
- `-beta1`、`-beta.1`、`-Beta1` 都归一化为 `-beta1`；
- 没有识别到版本时，除版本检测外的 job 全部跳过，不会误发；
- 一条提交里出现多个版本时取第一个；不要把版本号写进无关提交。

## 版本号写到哪里

- 仓库根目录的 `VERSION`：唯一手工编辑的版本来源。`node scripts/version.mjs sync` 把它同步进
  `web/public/version.json`、`web/package.json`、`package-lock.json` 与 OpenAPI 的
  `info.version`；`node scripts/version.mjs check` 已接在 `scripts/verify.*` 里当门禁；
- GitHub Release 的 tag / 标题；
- 各安装包内的 `VERSION` 与前端 `web/public/version.json`；
- 前端构建前的源清单（`scripts/stamp-version.mjs --dist public --version …`）；
- Docker tag：正式版 `vX.Y.Z` + `latest`，测试版 `vX.Y.Z-betaN` + `latest`（GitHub prerelease）。

`version.json` 是运行时版本来源（页脚、`/api/v1/system/version` 与更新检查）；发版构建必须
先 stamp 再 build，否则 bundle 会保留仓库里的开发版本号。

## 仓库设置

| 名称 | 用途 |
| --- | --- |
| `DOCKERHUB_USERNAME` / `DOCKERHUB_TOKEN` | 推送 `practacupress/press`；两者都必需 |
| `GITHUB_TOKEN` | GitHub Release 与 GHCR；workflow 已声明 `contents: write`、`packages: write` |

## 本地打包

```powershell
# Windows（构建、生成 zip、解压后再自检，失败会删除候选产物）
node scripts/package-windows.mjs

# Linux / macOS（需在对应系统或 CI runner 上执行）
node scripts/package-linux.mjs --arch amd64
node scripts/package-macos.mjs --arch arm64

# 只校验版本解析
node scripts/release-version.mjs --message "release: v1.0.1-beta1"
```

发布前跑一次 `powershell -ExecutionPolicy Bypass -File scripts/verify.ps1`。安装包内的
`data/`、`data/media/`、`data/backups/` 等空目录必须保留，Windows 打包会在生成 zip 后解压
自检，缺失目录直接失败。

## 部署

- 发布镜像：`PP_IMAGE=practacupress/press:v1.0.0 docker compose pull && docker compose up -d`
- 源码运行、生产 profile 与 TLS 反代见
  [`production-profile.md`](./production-profile.md)。
