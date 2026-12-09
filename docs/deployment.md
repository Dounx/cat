# 部署、运维与发布指南

本文档汇总 `catd` 服务配置、Docker 自托管、反向代理、工作区备份迁移、日志排查、本地打包及双通道自动更新机制。

## 目录

- [命令行参数与环境变量](#命令行参数与环境变量)
- [Docker Compose 自托管](#docker-compose-自托管)
- [反向代理与对外地址](#反向代理与对外地址)
- [工作区备份与迁移](#工作区备份与迁移)
- [运行日志与崩溃归档](#运行日志与崩溃归档)
- [发布流程与本地构建](#发布流程与本地构建)
- [双通道自动更新](#双通道自动更新)

---

## 命令行参数与环境变量

无界面服务 `catd` 的所有主要参数均支持命令行标志与环境变量配置：

| 参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `--addr` | `CAT_ADDR` | `127.0.0.1:7788` | HTTP 监听地址 |
| `--data` | `CAT_DATA` | `~/.cat` | 数据、数据库与日志存储目录 |
| `--token` | `CAT_TOKEN` | 空 | 访问令牌；监听非本机回环地址时**必须设置** |
| `--plugins` | `CAT_PLUGINS` | 空 | 额外插件目录（多个路径用系统路径分隔符分隔） |
| `--market` | `CAT_MARKET` | 关闭 | 可选第三方或自建插件市场索引地址（`index.json`）；设为 `off` 显式禁用 |
| `--keep-events` | `CAT_KEEP_EVENTS` | `20000` | 最近事件保留条数上限，裁剪时自动清理孤立运行记录 |
| `--max-concurrent` | `CAT_MAX_CONCURRENT` | `16` | 全局规则最大并发执行数 |
| `--serialize-conversations` | `CAT_SERIALIZE_CONVERSATIONS` | `true` | 是否按到达顺序对同一「规则 + 来源 + 会话」串行执行 |
| `--update-channel` | `CAT_UPDATE_CHANNEL` | 跟随设置 | 固定更新通道：`latest` 或 `stable` |
| `--update` | `CAT_UPDATE` | 官方通道地址 | 自定义 `update.json` 地址；设为 `off` 关闭自动更新 |
| `—` | `CAT_MASTER_KEY` | 空 | 可选主密钥；设置后 `secrets.json` 使用 AES-256-GCM 加密存储，已有明文文件启动时自动迁移 |

---

## Docker Compose 自托管

仓库内置多阶段 `Dockerfile` 与 `docker-compose.yml`：

- 镜像内包含完整 Web 界面与全部官方 Go 插件。
- 运行时默认使用非 root 用户 `cat`，数据持久化挂载到容器内 `/data`。
- 默认监听 `0.0.0.0:7788`，关闭容器内自动更新（`CAT_UPDATE=off`），并内置 `/api/status` 健康检查。

```bash
export CAT_TOKEN="your-strong-api-token"
export CAT_MASTER_KEY="your-optional-secrets-master-key"
docker compose up -d --build
```

启动后访问 `http://localhost:7788` 并输入 `CAT_TOKEN` 登录。

---

## 反向代理与对外地址

当 Cat 部署在 Nginx、Caddy、Cloudflare Tunnel 或其他反向代理 / 内网穿透之后时：

可在「设置 → 对外地址」或支持接收回调的接入配置面板中设置「对外地址」（例如 `https://cat.example.com`）。设置后，Webhook 等接入展示和复制的接收地址将以该地址作为前缀，而不影响 Cat 本身监听的地址和端口。

---

## 工作区备份与迁移

在「接入」页右上角点击「备份与迁移」（或调用 `GET /api/backup` 与 `POST /api/backup/import`），可将整个工作区的全局设置、全部接入配置与全部规则导出为单个 `.cat-backup.json` 文件：

- **密钥自动脱敏**：导出时所有密码与令牌字段均自动替换为 `••••••••` 并在 `masked_secrets` 中标注，避免明文密钥随备份文件泄露。
- **灵活恢复模式**：导入支持「合并（保留已有）」与「覆盖」两种模式，完整保留原有接入 ID 与规则 ID 以维系节点引用关系。
- **渐进补齐**：目标环境尚未安装的插件会在 `warnings` 中提示而不会中断导入；需要重新填写密钥的接入会汇总在 `needs_secrets` 清单中。

---

## 运行日志与崩溃归档

无论是桌面版还是 `catd`，运行日志（含各插件子进程的标准输出/错误）都会写入 `<数据目录>/logs/cat.log`（默认 `~/.cat/logs/cat.log`）：

- **日志轮转**：单个日志文件超过 `10 MB` 时自动轮转为 `cat.log.1`，最多保留 3 个历史文件。
- **崩溃现场**：发生 `panic` 时，完整堆栈会记录在同目录的 `crash.log`；下次启动会自动归档为 `crash-<崩溃时间>.log`，并在 `cat.log` 中留下一行提示记录。

---

## 发布流程与本地构建

CI 与发布流水线定义在 [`.github/workflows/ci.yml`](../.github/workflows/ci.yml) 和 [`.github/workflows/release.yml`](../.github/workflows/release.yml)：

- **Pull Request**：自动触发 CI（格式检查、前端构建与测试、全部插件与 `catd` 构建、Go 测试、Node SDK 与 Discord 插件类型检查、三端桌面外壳构建验证）。
- **最新版通道（`latest`）**：每次推送到 `main` 分支通过 CI 后自动打包，并原子更新滚动预发布 `main-latest`（版本号形如 `0.2.0-main.<提交数>.<短SHA>`；新的提交会自动取消旧的进行中构建）。
- **稳定版通道（`stable`）**：推送 `v*` 标签触发正式 GitHub Release：

```bash
git tag v0.2.0 && git push origin v0.2.0
```

### 发布产物清单

| 目标 | 产物格式 | 说明 |
| --- | --- | --- |
| 服务端 `catd` | `catd-<版本>-<系统>-<架构>.tar.gz`（Windows 为 `.zip`） | 包含 `catd`、全部官方插件与 `SHA256SUMS` 校验文件 |
| macOS 桌面版 | `cat-<版本>-macos-arm64.dmg` / `.zip` | `.dmg` 拖拽安装，`.zip` 供自动更新；未签名，首次启动需在「系统设置 → 隐私与安全性」放行 |
| Linux 桌面版 | `.deb` / `.rpm` / `.AppImage` / `.tar.gz`（`amd64`、`arm64`） | `.rpm` 安装至 `/opt/cat`，`.tar.gz` 支持自动更新；运行时依赖 GTK 4 与 WebKitGTK 6.0 |
| Windows 桌面版 | `cat-<版本>-windows-amd64-setup.exe` / `.zip` | 单用户安装器装至 `%LOCALAPPDATA%\Programs\Cat`，免管理员权限且支持自动更新；SmartScreen 提示时选「仍要运行」 |
| 更新清单 | `update.json` | 记录版本号、通道及各平台包下载地址与 SHA-256 校验值 |

在 GitHub Actions 页面手动触发 Release 工作流仅执行打包并上传构建产物附件，不会正式发布。本地也可用相同脚本构建发布包：

```bash
make frontend
python3 scripts/build-release.py v0.2.0
python3 scripts/build-update.py v0.2.0 <release-base-url> dist/release --channel stable
```

---

## 双通道自动更新

官方发布的桌面应用与 `catd` 均内置安全自更新机制：

- **检查与下载**：默认开启自动检查更新，启动后不久及之后每 6 小时检查当前通道的 `update.json`；发现新版本后在后台下载、校验 SHA-256 并解压准备。
- **安装与重启**：默认关闭「自动重启」，新版本就绪后需手动点击更新才会替换文件并重启（`catd` 原地替换进程，`PID` 不变；桌面版退出后自动拉起）。开启「自动重启」后，会在当前正在执行的规则全部结束后自动应用更新。
- **通道切换**：默认跟随 **最新版（`latest`）**（`releases/download/main-latest/update.json`），可在「设置 → 版本与更新」随时切换至 **稳定版（`stable`）**（`releases/latest/download/update.json`）。从最新版切回稳定版不会触发降级，而是保持当前版本直到更高的稳定版发布。
- **安全边界**：更新仅覆盖安装包内包含的文件，不影响旁路安装的第三方插件或用户数据；若安装目录无写权限（如 `/opt/cat`）或当前平台无匹配包，则仅提示新版本并提供下载链接。未注入版本号的本地源码构建版本为 `dev`，不会执行自动更新（可通过 `CAT_VERSION=0.2.0 make app` 注入版本）。
