# Cat 插件协议（v1）

插件是一个可执行程序。Cat 为每个配置好的实例启动一个插件进程，通过标准输入输出与它通信。任何语言都可以写插件；官方提供 Go 和 Node / TypeScript 两个 SDK，它们只是对本协议的封装。

- [事件信封](#事件信封)
- [plugin.json](#pluginjson)
- [传输](#传输)
- [生命周期](#生命周期)
- [方法一览](#方法一览)
- [触发参数](#触发参数)
- [聊天平台约定](#聊天平台约定)
- [Harness 约定](#harness-约定)
- [接入向导](#接入向导)
- [托管依赖](#托管依赖)

## 事件信封

所有来源的事件都被规范成同一个结构，规则和模板看到的就是它：

```jsonc
{
  "id": "…",                // Cat 分配
  "source": "telegram-1a2b", // 实例 ID，Cat 填写
  "plugin": "telegram",      // Cat 填写
  "type": "message.created",
  "time": "2026-11-10T09:00:00Z",
  "conversation": { "id": "-1001", "kind": "group", "name": "Ops" }, // kind: private | group | channel
  "actor": { "id": "42", "name": "Ann", "is_bot": false },
  "payload": { "text": "…", "message_id": "7" },
  "raw": { },                // 平台原始数据，原样保留
  "triggers": [ "9f2c…" ]    // 可选：这个事件是为哪些触发发的，见「触发参数」
}
```

插件只需要填 `type`，以及有意义时的 `conversation`、`actor`、`payload`、`raw`、`time`、`triggers`。`id`、`source`、`plugin` 由 Cat 决定，插件填了也会被覆盖。

## plugin.json

放在插件目录根部。Cat 在这些位置查找插件（每个含 `plugin.json` 的子目录是一个插件）：`--plugins` 指定的目录、`<数据目录>/plugins`、可执行文件旁的 `plugins`。

```jsonc
{
  "id": "telegram",            // 唯一标识，不含 / \ . 和空格
  "name": "Telegram",
  "version": "0.1.0",
  "protocol": 1,
  "description": "…",
  "command": ["./cat-plugin-telegram"], // 以 ./ 开头相对插件目录解析，否则走 PATH
  "category": "channel",       // "channel"（默认）、"monitor" 或 "processor"，见下
  "capabilities": ["source", "action"],
  "default_instance": false,   // true：不用配置就能用，Cat 自动建好一个实例，见下
  "ingress": false,            // true：接收 /ingress/<实例 ID> 的 HTTP 请求
  "ingress_when": "",          // 可选：仅当该配置项非空（或为 true）时在界面展示接收地址
  "setup": true,               // true：提供接入向导
  "config_schema": { },        // JSON Schema，界面据此渲染配置表单
  "events": [ { "type": "message.created", "title": "收到消息" } ],
  "trigger_params": { },       // JSON Schema，可选：规则的触发节点里要填的东西，见「触发参数」
  "actions": [
    { "name": "reply", "title": "回复", "description": "…", "params": { /* JSON Schema */ } }
  ],
  "dependencies": [ ]          // 见「托管依赖」
}
```

`category` 说明插件在用户眼里扮演的角色，只影响界面上的分组和图标（「接入」页的分区、规则编辑器里选动作时的标签），不限制它在规则里怎么用：

- `channel`（渠道，默认）：和外部世界的双向连接，消息从这里来、回复和通知发到这里去。例如 Telegram、QQ、Webhook。
- `monitor`（监控）：盯着某样东西，有变化时发出事件，自己没有地方可以“发消息”。例如 RSS 订阅、网页变动、接口变动。要把变化通知给人，由规则把事件交给某个渠道的动作。
- `processor`（界面上叫「AI」）：收到事件后负责处理并给出结果。例如 Claude Desktop、大模型对话，也可以是关键词自动回复、转人工这类不用大模型的实现。

填其它值插件会加载失败。

`default_instance` 用于不需要任何配置就能工作的插件，典型的是盯什么、怎么盯全由规则来说（见「触发参数」）的监控。Cat 第一次见到这样的插件时替用户建好一个实例（ID 等于插件 ID），用户直接在规则里用它。这样的插件不出现在「接入」页：自带的实例不在那里列出，也不能再添加别的，所以用户要填的东西请都放进 `trigger_params`，不要放在 `config_schema` 里。（早先自己添加过的实例仍然列在「接入」页，配置照旧生效。）配置为空时 `start` 必须能成功，所以不要和 `setup` 或必填的配置项一起用。

这几项会直接显示在规则编辑器里，请写给用户看：

- `events`：触发节点按来源列出它声明的事件，用 `title` 当名字让用户勾选。没声明的事件用户只能手写类型名去匹配，所以插件会发出的事件都应该列上。
- `actions` 的 `title` 是动作节点上显示的操作名，`description` 显示在节点的配置面板里。
- 插件的 `description` 显示在添加动作时的选择列表里。

表单渲染支持的 Schema 子集：`type` 为 `string` / `number` / `integer` / `boolean` / `object`，以及 `title`、`description`、`default`、`enum`、`required`；`format: "password"` 和 `format: "textarea"`；`x-order` 数组指定字段顺序（JSON 对象本身无序）。

几个让表单更好填的扩展：

- `"x-enum-titles": ["只读（推荐）", "不做任何限制（危险）"]`：和 `enum` 等长、同序，是每个选项显示给人看的名字。存下来的仍是 `enum` 里的值。请总是给出，不要让用户面对 `read-only` 这样的内部值。
- `"x-enum-notes": ["…", "…"]`：和 `enum` 等长、同序，是每个选项下面的一句说明。给了它，选项就不再是下拉框，而是一列单选项，每项带着自己的说明；适合选项不多、又需要解释各自适用场合的时候（比如接入向导里选登录方式）。
- `"x-pick": "conversation"` 或 `"actor"`：这个字段要填的是会话 ID 或发送者 ID。界面会在旁边提供「从最近的里选」，列出最近事件里出现过的会话（`conversation.id`，限这个动作所属的接入）或发送者（`actor.id`，多选时用逗号连接）。用在动作参数和配置里都可以。
- `"x-pick": "option"`：这个字段的可选值由插件自己给出，比如一个网关里现有的模型。界面会在旁边提供「从现有的里选」，打开表单时向实例发 `options.list` 取列表。字段仍然是文本框，用户可以手写列表之外的值，也可以写 `{{ }}` 模板。用在动作参数、触发参数里，或已有接入的配置里（接入向导里请直接给 `enum`）。
- `"x-multi": true`：这个字段要填好几个值（比如几个仓库）。界面把它显示成带搜索的下拉多选：选中的显示成标签，输入几个字就筛出匹配的，列表里没有的值也可以直接输入后回车添加。存下来的是一个字符串，每行一个值。可选项和 `"x-pick": "option"` 一起用时由插件通过 `options.list` 给出。

## 传输

- 标准输入输出上的 **JSON-RPC 2.0**，每条消息占一行（以 `\n` 结尾，消息内不得有换行）。
- 双向：Cat 和插件都可以发请求和通知。
- **标准输出只属于协议**，日志请用 `log` 通知或写标准错误（标准错误的每一行会被记为该实例的日志）。
- 取消：发起方放弃一个请求时发送通知 `$/cancel`，参数 `{ "id": <请求 id> }`，接收方应尽快中止对应处理。
- 错误对象可带 `data`。动作失败但有部分输出时，把输出放进 `error.data`，它会被记入运行记录。
- 错误码 `-32800` 表示用户取消（用于接入向导）。

## 生命周期

```
Cat                                   插件
 │ ── initialize ───────────────────▶ │  保存配置
 │ ◀─────────────── { protocol: 1 } ─ │
 │ ── triggers.set ─────────────────▶ │  仅当声明了 trigger_params；之后规则一变就再发
 │ ── start ────────────────────────▶ │  连接平台；就绪后才返回
 │ ◀──────────────────────── null ─── │  （返回错误 = 启动失败，Cat 不重试）
 │ ◀── event.emit / log / status ──── │  运行期间
 │ ── action.invoke ────────────────▶ │
 │ ── stop ─────────────────────────▶ │  随后 Cat 关闭标准输入；3 秒后强制结束进程
```

- `start` 返回错误（例如 Token 无效）时，实例显示为出错，等用户改配置。
- 进程在运行中意外退出时，Cat 以退避间隔（1 秒起，最长 1 分钟）自动重启它。
- 插件进程运行在独立的进程组里；停止实例时，它启动的子进程会被一并结束。

## 方法一览

### Cat → 插件

| 方法 | 参数 | 返回 |
|---|---|---|
| `initialize` | `{ protocol, mode: "run" \| "setup", instance: { id }, config, data_dir }` | `{ protocol }` |
| `start` | — | — |
| `stop` | — | — |
| `action.invoke` | `{ action, params, context: { event?, rule_id?, run_id?, step_id?, call_id? } }` | 一个对象，成为该动作的输出 |
| `triggers.set` | `{ triggers: [{ id, params }] }`：启用的规则要这个实例盯的全部东西，每次都是完整列表 | `{ errors?: { "<id>": "原因" } }`：看不懂的触发各自的原因。见「触发参数」 |
| `options.list` | `{ action, field }`：`action` 是动作名，问的是配置字段时为空串，问的是触发参数的字段时为 `@trigger` | `{ options: [{ value, title?, note? }] }`。`title` 是给人看的名字，`note` 是旁边的一小段补充。只在实例启动后调用；没有实现这个方法等于没有可选项 |
| `ingress.request` | `{ method, path, query, headers, body }`（`body` 为 base64） | `{ status, headers?, body? }`（`body` 为 base64） |
| `setup.run` | `{ existing }`（已有配置，新建时为空对象） | `{ config }` |

`data_dir` 是该实例私有的持久目录。`context.event` 是触发规则的那个事件。

### 插件 → Cat

| 方法 | 类型 | 参数 | 返回 |
|---|---|---|---|
| `event.emit` | 请求 | 事件 | `{ id }` |
| `log` | 通知 | `{ level, message }`，level 为 debug / info / warn / error | |
| `status` | 通知 | `{ status: "running" \| "error", message }`，`start` 返回后连接状态变化时用 | |
| `state.get` | 请求 | `{ key }` | `{ value, found }` |
| `state.set` | 请求 | `{ key, value }`（字符串；重启后仍在，实例删除时清除） | |
| `setup.show` | 请求 | 一个向导步骤 | 立即返回 |
| `setup.ask` | 请求 | 一个 `form` 或 `confirm` 步骤 | 用户的回答；用户关闭向导时返回错误 `-32800` |
| `action.progress` | 通知 | `{ call_id, text?, delta?, ... }`，动作执行期间增量上报进度（`call_id` 取自 `action.invoke` 的 `context.call_id`） | |
| `host.dependency` | 请求 | `{ name }` | `{ path }` |

## 触发参数

有些来源盯什么要由用户说：订阅哪个 RSS 源、盯哪个页面。这些可以写在实例的配置里，但那样用户要先去接入里填一遍，再回规则里按会话筛一遍。更顺手的做法是让规则自己说：插件在 `plugin.json` 里用 `trigger_params`（一个 JSON Schema，和 `config_schema` 同样的写法）声明触发节点里要填什么，用户在规则的触发节点里选中这个接入后，界面就把表单显示出来。

```jsonc
"trigger_params": {
  "type": "object",
  "properties": {
    "feeds": { "type": "string", "title": "订阅源", "format": "textarea", "description": "每行一个地址" }
  }
}
```

Cat 把所有**启用的**规则里指向这个实例的触发参数汇总起来，通过 `triggers.set` 交给插件：

```jsonc
{ "triggers": [ { "id": "9f2c41d07a3e", "params": { "feeds": "https://go.dev/blog/feed.atom" } } ] }
```

- 每次都是完整列表，替换上一次的。第一次在 `initialize` 之后、`start` 之前发，所以 `start` 时插件已经知道要盯什么；之后规则保存、启用、停用、删除，只要列表变了就再发一次。进程重启后也会重新发。
- `id` 只由参数决定：字符串去掉首尾空白、空值丢掉之后，同样的参数在任何规则里、重启前后都是同一个 `id`。几条规则填了一样的参数，插件只会看到一项。
- 插件为某个触发发事件时，把它的 `id` 写进事件的 `triggers`。填了参数的触发节点只接收 `triggers` 里有自己 `id` 的事件；没填参数的触发节点照旧接收这个实例的所有事件。两个触发要的是同一样东西时（比如各自的列表里有同一个源），只抓取一次、只发一个事件，`triggers` 里写上两个 `id`。
- 看不懂某个触发的参数时不要让整个调用失败，在返回的 `errors` 里按 `id` 写明原因，其余的照常生效。原因会显示在提出这个触发的规则上。
- 列表为空是正常情况：还没有规则用到这个实例。此时 `start` 不应该报错。
- 触发参数不限于「盯什么」，怎么盯（多久看一次、忽略什么、带什么请求头）也可以放进来，各条规则就能各用各的。两个触发要的是同一样东西、盯法却不同时，按不同的东西对待：各自抓取、各自发事件。
- 记住看过什么（`state.set`）请按盯的东西本身来记，不要按 `id` 或规则来记，这样用户改规则时不会把旧内容再收到一遍。

没有声明 `trigger_params` 的插件不会收到 `triggers.set`。

## 聊天平台约定

为了让一条规则能在不同平台间通用，聊天类插件应遵守：

- 收到消息发出 `message.created`（编辑为 `message.edited`），`payload` 至少包含 `text` 和 `message_id`（字符串），并尽量提供 `mentioned`（布尔：私聊，或消息提到了机器人）。
- 提供动作 `reply`，参数至少有 `text`：在 `context.event.conversation` 里回复。规则里的动作选「原路回复」时调用的就是它。
- 提供动作 `send`，向指定会话主动发消息。
- 可选动作 `typing`：显示「正在输入」。
- 超过平台长度上限的文本由插件自己分段发送。

## Harness 约定

对话类动作插件（Claude Desktop、LLM 等）提供动作 `chat`：

| 参数 | 说明 |
|---|---|
| `prompt` | 必填。本轮输入 |
| `session_key` | 相同的 key 续接同一段对话；默认取触发事件的 `conversation.id`，没有事件时每次都是新对话 |
| `system_prompt` | 可选 |
| `new_session` | 布尔。为真时丢弃该 key 之前的对话，重新开始 |

输出至少包含 `text`（回复文本）和 `session_id`。插件用 `state.get/set` 自行维护 `session_key → 会话` 的映射。

AI 插件的 `config_schema` 与接入向导只保留连接与鉴权所需参数（如接口地址、API Key、CLI 路径、运行方式）；模型、工作目录、权限模式、沙箱、系统提示、历史消息数等运行时参数统一声明在动作的 `params` 中，由规则节点按需配置。

## 接入向导

`setup: true` 的插件在用户点「添加」时不显示配置表单，而是由 Cat 以 `mode: "setup"` 启动一个临时进程并调用 `setup.run`。插件通过 `setup.show` / `setup.ask` 展示步骤，全部由 Cat 的界面渲染，插件不需要写前端。`setup.run` 返回的 `config` 被保存为实例配置，随后实例正常启动。

步骤对象：

| 字段 | 说明 |
|---|---|
| `kind` | `info` / `progress` / `qrcode` / `link` / `form` / `confirm` |
| `title`、`description` | 标题与说明（说明里的换行会保留） |
| `url` | 任何步骤都可带，界面显示「打开链接」按钮 |
| `progress` | 0 到 1；负数表示进度未知 |
| `text` | `qrcode`：要编码成二维码的文本 |
| `image` | `qrcode`：直接显示的图片（`data:` URL），优先于 `text` |
| `schema`、`values` | `form`：表单的 JSON Schema 与初始值 |
| `danger` | `confirm`：确认按钮显示为危险操作 |
| `notice` | 任何步骤都可带：这一步出现时在界面上闪一下的短提示，用来告诉用户刚替他做了什么（比如「验证码已复制到剪贴板」）。只提示一次，不要放必须看到的内容 |

`setup.ask` 的回答：`form` 返回各字段的值；`confirm` 返回 `{ "confirmed": true | false }`。

向导期间的 `data_dir` 就是最终实例的目录，所以向导里产生的登录态等文件，实例启动后可以直接使用。重新运行已有实例的向导时，Cat 会先停止该实例；向导失败或取消时恢复原配置。

## 托管依赖

插件需要外部程序时，在 `plugin.json` 里声明，由 Cat 下载、校验、解压，插件不需要自己实现：

```jsonc
"dependencies": [{
  "name": "rsshub",
  "title": "RSSHub 源码",
  "version": "bbc351a",
  "notice": "向用户展示的补充说明",
  "platforms": {                       // 键：os/arch（Go 的命名）、os 或 any
    "any": {
      "url": "https://…/rsshub.tar.gz", // 必须是 HTTPS
      "sha256": "…",                   // 必填，64 位十六进制
      "format": "tar.gz",              // zip | tar.gz | file，省略时按 URL 后缀判断
      "strip": 0                       // 解压时去掉的前导目录层数
    }
  }
}]
```

插件调用 `host.dependency { name }` 得到安装目录。规则：

- 没有有效 SHA-256 的依赖不会被安装；校验不符的文件会被丢弃。
- 首次下载前 Cat 会向用户展示来源地址并征得同意。同意按「插件 + 依赖 + 版本 + 校验值」记录，升级版本会再次询问。
- 询问只能发生在接入向导里。运行期间需要下载而用户尚未同意时，`host.dependency` 返回错误，提示用户重新运行向导。因此请在 `setup.run` 里调用一次 `host.dependency`。
- 压缩包中的符号链接会被忽略，越出目标目录的路径会导致安装失败。

## 安全须知

- 插件以用户身份运行，没有沙箱，能做用户能做的任何事。只安装你信任的插件。
- 不要把密钥写进日志。配置里 `format: "password"` 的字段只是界面上遮挡显示。
- 处理 `ingress.request` 时自行校验调用方（签名或密钥）；Cat 不替插件做鉴权。

## Media Attachments & Blobs (`blobs_dir`)

Cat allocates a per-instance (or shared hub) blobs directory and passes its path in `initialize` params as `blobs_dir` (`Host.BlobsDir` in the Go SDK, `Host.blobsDir` in the Node SDK).

- **Inbound plugins** should download inbound images/audio/files into `blobs_dir` (via `Host.SaveBlob`, enforcing size limits) and include them in `payload.attachments` as an array of attachment objects:
  - `kind`: `"image" | "audio" | "video" | "file"`
  - `name`: original filename (sanitized)
  - `mime` (and `type`): MIME type
  - `size`: size in bytes
  - `path`: absolute path on the host inside `blobs_dir`
  - `rel`: slash-separated relative path under `blobs_dir` (served by Cat at `/api/blobs/<rel>`)
- **Outbound / AI actions** should accept a `files` param (JSON array or comma/newline-separated string of attachment objects or paths, parsed by `cat.Files(params["files"])` in Go), attach/upload local files when sending messages, or include images/text files in LLM prompts.
