<div align="center">
  <img src="desktop/assets/appicon.png" alt="Cat Logo" width="96" height="96" />

  <h1>Cat 事件中心</h1>

  <p><strong>本地优先的事件驱动自动化与 AI 编排引擎</strong></p>
  <p>把聊天软件、网站与接口监控、定时任务、Webhook 和各类 AI 连接到一起，用可视化规则自动流转并触发动作。</p>

  <p>
    <a href="https://github.com/Dounx/cat/releases">
      <img src="https://img.shields.io/github/v/release/Dounx/cat?include_prereleases&style=flat-square&color=4f46e5" alt="Release" />
    </a>
    <a href="https://github.com/Dounx/cat/actions/workflows/release.yml">
      <img src="https://img.shields.io/github/actions/workflow/status/Dounx/cat/release.yml?branch=main&style=flat-square&label=CI%20%26%20Release" alt="CI & Release" />
    </a>
    <a href="go.mod">
      <img src="https://img.shields.io/github/go-mod/go-version/Dounx/cat?style=flat-square" alt="Go Version" />
    </a>
    <a href="LICENSE">
      <img src="https://img.shields.io/github/license/Dounx/cat?style=flat-square&color=189a58" alt="License" />
    </a>
    <img src="https://img.shields.io/badge/Platform-macOS%20%7C%20Linux%20%7C%20Windows%20%7C%20Docker-18181d?style=flat-square" alt="Platform" />
    <a href="#mcp-集成">
      <img src="https://img.shields.io/badge/MCP-Streamable%20HTTP-0ea5e9?style=flat-square" alt="MCP Ready" />
    </a>
  </p>

  <p>
    <a href="#核心特性">核心特性</a> ·
    <a href="#快速开始">快速开始</a> ·
    <a href="#接入与插件生态">接入生态</a> ·
    <a href="#规则引擎">规则引擎</a> ·
    <a href="#mcp-集成">MCP 集成</a> ·
    <a href="#配置与安全">配置与安全</a> ·
    <a href="#开发与文档">开发与文档</a>
  </p>
</div>

---

## 概览

Cat 将来自多平台的实时事件统一为标准信封格式，经由可视化规则图进行过滤、分支、语义判断与流程控制，再驱动 AI、跨平台通知或自定义动作。同时内置双向 [MCP](https://modelcontextprotocol.io) 服务，让外部 AI 客户端也能直接查看事件、管理规则与触发动作。

```mermaid
flowchart LR
    subgraph Sources["事件来源（20+ 官方与内置插件）"]
        S1["聊天渠道：飞书 / 钉钉 / 企微 / QQ / Telegram / Discord / 邮件 / GitHub"]
        S2["监控与触发：RSS / RSSHub / 网页变动 / 接口变动 / 定时 / Webhook / WebSocket"]
    end

    subgraph Engine["Cat 规则引擎（本地 SQLite 持久化）"]
        E1["触发器"] --> E2["条件与路由：字段 / expr / LLM / Jev"]
        E2 --> E3["流程控制：分支 / 循环 / 延时 / 人工确认 / 攒一批 / 限流"]
    end

    subgraph Actions["执行动作"]
        A1["AI 编排：Claude Desktop / ChatGPT Desktop / Antigravity / DeepSeek / LLM / Magpie"]
        A2["消息与系统：原路回复 / 跨平台转发 / HTTP 请求 / 脚本 / 本机通知"]
    end

    MCP["外部 AI 客户端（MCP）：Claude / Cursor / Windsurf / Antigravity / Codex"]

    Sources --> Engine --> Actions
    MCP <-->|"Streamable HTTP /api/mcp"| Engine
```

## 核心特性

- **独立进程插件化**：每个平台与 AI 接入都以独立进程运行，通过标准输入输出通信，任何语言皆可编写插件；官方内置 Go 与 TypeScript SDK。
- **一键接入向导**：自动完成扫码建应用（飞书 / QQ）、OAuth 登录（GitHub）、凭证校验及依赖托管（如一键拉起 RSSHub），配置表单由插件声明自动渲染。
- **从用途出发 + AI 规则助手**：内置常见场景模板，缺接入可就地补齐；编辑器内置流式 AI 规则助手，支持自然语言生成、修改与排错。
- **强大的图编排与持久流控**：支持多分支、条件循环、大模型 / Jev 语义路由，以及重启不丢的**延时等待**、**人工确认**、**攒一批汇总**、**冷却限流**与**状态记忆**。
- **全链路可调试**：未保存的规则即可用真实历史事件「试运行」；每次触发完整留痕，支持画布路径回放与历史事件一键重放。
- **双向 MCP 集成**：不仅能在规则里调用 AI，还能一键将 Cat 安装到 Claude Desktop / Claude Code、Cursor、Windsurf、Antigravity、ChatGPT Desktop / Codex 与 DeepSeek Harness。
- **桌面应用 + 无界面服务双形态**：提供 macOS / Linux / Windows 托盘常驻桌面端（Wails v3）以及轻量单二进制 `catd` / Docker 自托管方案，共用同一引擎与 Web 界面。

## 快速开始

### 方式一：下载安装包（推荐）

前往 [GitHub Releases](https://github.com/Dounx/cat/releases) 下载对应平台的预编译包（已内置全部官方插件，支持双通道自动更新）：

| 平台 | 推荐产物 | 说明 |
| --- | --- | --- |
| **macOS (Apple Silicon)** | `cat-<版本>-macos-arm64.dmg` | 拖入「应用程序」即可；未签名，首次打开需在「系统设置 → 隐私与安全性」放行 |
| **Linux (`amd64` / `arm64`)** | `.deb` / `.rpm` / `.AppImage` / `.tar.gz` | 运行时需 GTK 4 与 WebKitGTK 6.0；`.tar.gz` 支持自动更新 |
| **Windows (`amd64`)** | `cat-<版本>-windows-amd64-setup.exe` / `.zip` | 单用户安装免管理员权限，需系统自带 WebView2；SmartScreen 提示时选「仍要运行」 |
| **无界面服务端 (`catd`)** | `catd-<版本>-<系统>-<架构>.tar.gz`（`.zip`） | 解压即用，包含 `catd` 与全部官方插件，附 `SHA256SUMS` |

### 方式二：Docker Compose 自托管

仓库内置多阶段 `Dockerfile` 与 `docker-compose.yml`，包含完整 Web 界面与全部官方 Go 插件，默认以非 root 用户运行并持久化到 `/data`：

```bash
export CAT_TOKEN="your-strong-api-token"
export CAT_MASTER_KEY="your-optional-secrets-master-key"
docker compose up -d --build
```

启动后访问 `http://localhost:7788`（内置 `/api/status` 健康检查）。

### 方式三：从源码构建运行

需要 **Go 1.27+**、**Node.js + pnpm**（构建前端界面）以及 **Bun**（构建 TypeScript 插件）：

```bash
git clone https://github.com/Dounx/cat.git
cd cat
make run
```

常用构建目标：

| 命令 | 说明 |
| --- | --- |
| `make run` | 构建前端、插件与桌面端 `bin/cat-desktop` 并直接启动 |
| `make run-web` | 构建前端、插件与无界面服务端 `bin/catd` 并启动（访问 `http://127.0.0.1:7788`） |
| `make app` | 打包当前操作系统的桌面发布包（内置插件） |

<details>
<summary>查看各平台本地打包 <code>make app</code> 依赖与产物</summary>

| 系统 | 产物 | 构建前依赖 |
| --- | --- | --- |
| macOS | `bin/Cat.app` | Xcode 命令行工具 |
| Linux | `bin/Cat-linux/`（含 `install.sh`）；存在 `dpkg-deb` 时附带 `.deb` | `libgtk-4-dev`、`libwebkitgtk-6.0-dev`（Ubuntu 24.04+ / Debian 13+） |
| Windows | `bin/Cat-windows/` | 在 Git Bash 中运行 `make`；运行时需 WebView2 |

</details>

### 5 分钟上手第一条规则

1. 打开 Cat，在「规则」页选择一个用途起点（如**聊天机器人**、**有变化就通知我**、**定时让 AI 干活**或**收到 Webhook 就做点什么**）。
2. 按向导补齐所需接入（缺什么当场接入），点击「下一步」自动生成完整规则草稿。
3. 在节点参数中用「插入变量」引用事件字段或上游输出，点击工具栏「试运行」用真实事件验证每一步结果。
4. 确认无误后保存启用；前往「记录」页可随时查看每次触发的画布路径，或一键重放历史事件。

更多内置场景起点、详细操作及进阶技巧请参阅 [使用指南](docs/user-guide.md)。

## 接入与插件生态

官方内置 **11 项核心能力** 与 **21 个独立插件**，开箱即用：

### 聊天与协作渠道

| 插件 | 接入方式与核心能力 |
| --- | --- |
| **飞书 / Lark** | 手机扫码现场创建自建应用（也支持 App ID / Secret），长连接免公网地址，收发单聊与群聊 |
| **钉钉** | 企业内部应用 Stream 模式免公网地址，支持快捷回复与主动推送 |
| **企业微信** | 自建应用消息回调，收发企业内部消息 |
| **QQ（官方机器人）** | 手机 QQ 扫码接入，WebSocket 长连接免公网地址，收发群聊与单聊 |
| **QQ（OneBot）** | 连接自建 OneBot 11 正向 WebSocket 服务 |
| **Telegram** | Bot 长轮询接入，无需配置 Webhook 公网证书 |
| **Discord** | 基于 Gateway 长连接的 Bot 接入（TypeScript 插件） |
| **邮件** | IMAP 收信 / SMTP 发信，内置常见邮箱预设，自动识别机器发信（`payload.automatic`）防循环 |
| **GitHub** | 浏览器 OAuth 登录或 Token 接入，监听 Issue / PR / 评论 / 审查，支持轮询与 Webhook 无缝去重 |

### 信息源与监控触发

| 插件 | 核心能力 |
| --- | --- |
| **RSS** | 开箱即用，支持多订阅源去重、独立检查间隔与已读状态持久化 |
| **RSSHub** | 支持连接已有实例，或由 Cat 自动通过 Docker / 本机 Node.js 托管运行 |
| **网页变动** | 定时抓取静态网页可见文本，支持 CSS 选择器精准定位与正则去噪 |
| **接口变动** | 定时请求 HTTP 接口，对 JSON 进行结构化字段级 diff 与忽略路径配置 |
| **定时触发** | 支持每日定点、Cron 表达式、固定间隔、指定时区、错过补发与跨规则手动立即触发 |

### AI 与判断模型

| 插件 | 核心能力 |
| --- | --- |
| **Claude Desktop / ChatGPT Desktop / Antigravity / DeepSeek Harness** | 本地 AI 编排接入（均通过各自官方 CLI / 无头接口运行），默认只读并按会话续接上下文，支持单次重置对话 |
| **大模型对话** | 接入任意 OpenAI 兼容 API，支持对话生成与条件节点语义判断 |
| **Magpie** | 自动发现本机 [Magpie](https://usemagpie.ai) 网关，直接选用其模型与路由组 |
| **Jev** | [TypeSafe](https://typesafe.ai) System One 专用高速判断模型，返回概率与置信度供精细分流 |

### 内置核心能力

| 能力 | 类别 | 说明 |
| --- | --- | --- |
| **Webhook** | 触发 / 动作 | 将任意 HTTP 请求转为事件，支持密钥与 HMAC 签名、同步「回复请求」自定义状态码与内容 |
| **WebSocket** | 触发 / 动作 | 连接外部 WebSocket 收发消息，支持断线自动重连 |
| **HTTP 请求 / 运行脚本 / 本机通知** | 动作 | 发起自定义 HTTP 请求、执行本机 Shell 命令、弹出桌面系统通知 |
| **攒一批** | 流控动作 | 按条数、每日定时或时间窗口持久化收集事件，成批交由下游汇总处理 |
| **延时等待** | 流控动作 | 暂停当前分支并在指定时长后自动恢复，支持重启持久化 |
| **人工确认** | 流控动作 | 暂停高风险分支并在「记录」页生成待审批卡片，支持超时策略与拒绝分支 |
| **冷却限流 / 状态记忆** | 流控动作 | 冷却期去重防刷屏；提供 KV 读写、计数器及 `once` 全局去重 |
| **Cat 自身事件** | 触发 | 规则重试耗尽或异常中断时发出 `run.failed`，便于构建自我监控告警 |

想接入更多平台？只需 10 分钟即可用 Go 或 TypeScript 编写自己的插件，参见 [插件开发指南](docs/plugin-development.md) 与 [插件协议规范](docs/plugin-protocol.md)。

## 规则引擎

- **三类核心节点**：**触发**（支持多触发器与按需订阅）→ **条件**（可视化字段比对、[expr](https://expr-lang.org) 表达式、大模型 / Jev 二分支与多路选项路由）→ **动作**（支持并发分叉、汇合去重与带 `loop` 计数的可控循环）。
- **AI 规则助手**：在编辑器侧边抽屉直接用自然语言描述需求，流式生成合法规则图，并可结合试运行报错持续迭代修复。
- **模板与容错**：支持 `{{ payload.text }}` / `{{ steps.<id>.text }}` 变量标签、指数退避失败重试、异常中断检测以及 `.cat-rule.json` 一键导出导入（自动引导映射目标机器接入）。

关于 RSS/RSSHub、网页与接口监控、定时触发、攒一批、循环与导出导入的完整说明，请查阅 [使用指南](docs/user-guide.md)。

## MCP 集成

Cat 内置 Streamable HTTP 模式的 [MCP](https://modelcontextprotocol.io) 服务（默认端点 `http://127.0.0.1:7788/api/mcp`）。在「设置 → 让 AI 用 Cat（MCP）」中可一键安装到常用 AI 客户端，让 AI 直接帮你发消息、查记录、写规则和试运行：

| 支持客户端 | 自动写入位置 |
| --- | --- |
| **Claude Desktop / Claude Code** | `claude` CLI 用户级 MCP 配置（`claude mcp add --scope user`） |
| **Claude Desktop 应用配置** | `claude_desktop_config.json`（对话页可用） |
| **Cursor** | `~/.cursor/mcp.json` |
| **Windsurf** | `~/.codeium/windsurf/mcp_config.json` |
| **Antigravity** | `~/.gemini/config/mcp_config.json`（应用、CLI 与 IDE 扩展共用） |
| **ChatGPT Desktop / Codex** | `~/.codex/config.toml` 的 `[mcp_servers.cat]` |
| **DeepSeek Harness** | 各档案的 `cordis.patch.yml` 中的 `cat-mcp` 条目 |

其他兼容 MCP 的客户端直接填写页面提供的端点地址即可（配置 `--token` 后地址自动携带令牌）。

<details>
<summary>查看 Cat 暴露的 14 个 MCP 工具</summary>

| 工具 | 说明 |
| --- | --- |
| `list_connections` | 列出所有接入实例及其支持的动作与参数定义 |
| `invoke_action` | 调用指定接入执行动作（如向某会话发送消息） |
| `get_instance_logs` | 查看指定接入实例的运行日志 |
| `list_events` / `get_event` | 检索最近收到的事件列表或单条事件详情 |
| `list_rules` / `save_rule` / `set_rule_enabled` / `delete_rule` | 查询、创建、修改、启停与删除规则 |
| `try_rule` / `replay_event` | 使用历史事件试运行草稿或已有规则、重放历史事件 |
| `list_runs` / `get_run` / `cancel_run` | 查看规则运行记录、节点输出与错误，或取消执行中的运行 |

</details>

## 配置与安全

### 常用配置（`catd`）

| 参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `--addr` | `CAT_ADDR` | `127.0.0.1:7788` | 监听地址 |
| `--data` | `CAT_DATA` | `~/.cat` | 数据、数据库与日志目录 |
| `--token` | `CAT_TOKEN` | 空 | 访问令牌（监听非本机地址时必须设置） |
| `--plugins` | `CAT_PLUGINS` | 空 | 额外的插件搜索目录 |
| `--keep-events` | `CAT_KEEP_EVENTS` | `20000` | 最近事件保留上限 |
| `--max-concurrent` | `CAT_MAX_CONCURRENT` | `16` | 全局规则最大并发数 |
| `--serialize-conversations` | `CAT_SERIALIZE_CONVERSATIONS` | `true` | 同一「规则 + 来源 + 会话」是否按序串行 |
| `—` | `CAT_MASTER_KEY` | 空 | 设置后使用 AES-256-GCM 加密 `secrets.json` |

反向代理「对外地址」、工作区一键脱敏备份与迁移、日志轮转与崩溃归档、以及 `latest` / `stable` 双通道自动更新详解见 [部署、运维与发布指南](docs/deployment.md)。

### 安全说明

> [!IMPORTANT]
> Cat 直接连接外部消息源、本机工具与 AI 模型，开放访问权限前请务必了解以下安全边界：

- **提示词注入防护**：聊天消息会直接成为 AI 的输入指令，因此规则中的 AI 插件默认仅开放只读权限（`Read,Glob,Grep`）。放宽工具权限前请先在规则中通过条件节点限制允许触发的发送者。
- **MCP 权限边界**：接入 MCP 的外部 AI 具备你在 Cat 中的全部操作权限（包括创建持久化规则与执行脚本）。除非明确信任，切勿在由外部聊天触发的 AI 节点中开放 `mcp__cat__*` 工具。
- **插件运行权限**：插件与 Cat 共享当前操作系统用户权限，无额外沙箱隔离；请仅安装可信来源的插件（从插件市场安装时会自动校验 SHA-256）。
- **网络与密钥保护**：默认仅监听本机回环地址，对外暴露时强制要求设置 `--token` 并建议为 Webhook 配置签名密钥；敏感凭证在桌面端存入系统钥匙串，在无界面端可借助 `CAT_MASTER_KEY` 启用 AES-256-GCM 落盘加密。

## 开发与文档

### 项目结构

```text
cat/
├── core/         事件引擎、规则图执行器、内置插件、SQLite 存储、MCP 服务与自更新
├── app/          应用组装层（HTTP API、WebSocket 推送、备份迁移）
├── cmd/catd/     无界面服务端入口
├── desktop/      跨平台桌面应用外壳（独立 Go 模块，Wails v3 + 系统托盘）
├── frontend/     Web 管理界面（Vue 3 + TypeScript + Tailwind CSS v4 + Pinia）
├── sdk/          官方插件 SDK（Go / Node & TypeScript）
├── plugins/      21 个官方插件源码
├── templates/    Go / TypeScript 插件开发脚手架
└── docs/         使用指南、部署运维手册与插件开发文档
```

### 本地开发

```bash
make dev
```

| 命令 | 说明 |
| --- | --- |
| `make dev` | 桌面端热重载开发模式（前端即时刷新，Go 与插件改动自动重编译重启） |
| `make dev-web` | 无界面服务端热重载模式（浏览器访问 `http://127.0.0.1:7788`） |
| `make test` | 运行 Go、SDK、桌面外壳、前端 Vitest 与 TypeScript 类型检查 |
| `make fmt` / `make fmt-check` | 使用 `gofmt` 与 Prettier 格式化或校验代码 |

调试邮件插件时无需真实邮箱，可运行 `go run ./plugins/internal/mailtest/cmd/mailtest` 启动本地测试服务器（IMAP `1143` / SMTP `1025`，无加密）。

### 文档索引

| 文档 | 内容 |
| --- | --- |
| [使用指南](docs/user-guide.md) | 规则编排、AI 规则助手、延时与人工确认、攒一批、RSS/网页/接口监控、定时触发、导出导入 |
| [部署、运维与发布指南](docs/deployment.md) | 全量 CLI/环境变量、Docker Compose、反向代理、工作区备份迁移、日志与崩溃归档、发布与双通道自动更新 |
| [插件开发指南](docs/plugin-development.md) | 10 分钟使用 Go / TypeScript SDK 开发自定义插件 |
| [插件协议规范](docs/plugin-protocol.md) | Cat 插件协议 v1 完整规范（事件信封、生命周期、向导、托管依赖） |

### 技术栈

Go · Wails v3 · SQLite (`modernc.org/sqlite`) · expr · Vue 3 · TypeScript · Tailwind CSS v4 · Pinia · Vite · Bun · Model Context Protocol (MCP)

## 参与贡献

欢迎通过 Issue 反馈问题、提出新插件建议，或直接提交 Pull Request：

1. Fork 本仓库并从 `main` 创建特性分支。
2. 遵循仓库约定（提交前请运行 `make fmt-check` 与 `make test`）。
3. 提交 PR，GitHub Actions 将自动运行跨平台构建与测试校验。

## 许可证

本项目基于 [MIT License](LICENSE) 开源。
