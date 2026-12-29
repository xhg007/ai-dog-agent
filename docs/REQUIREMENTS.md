# ai-dog-agent 需求与架构说明

> 版本：v0.3（2026-12-30，MyGo 原生 UI 重写后同步）
> 产品定位：**桌面端多 Agent 编码开发助手**（Windows 优先），以 **MyGo 原生 UI（纯 Go，GPU 绘制）** 为界面、**Eino ADK** 为 Agent 内核、**SQLite** 为本地持久层。

> 说明：`docs/superpowers/` 下的设计/计划文档为迁移前（Wails3 + React + DuckDB 时期）的历史归档，不代表当前实现；当前架构以本文、`README.md` 与 `CODEGRAPH.md` 为准。

---

## 1. 产品概述

### 1.1 一句话描述

ai-dog-agent 是一个运行在用户桌面上的 AI 编码 Agent 工具：用户在原生 GUI 中选定一个本地项目（workspace），主 Agent 负责理解意图、制定计划并分派子 Agent，自主完成「理解项目 → 操作代码 → 执行测试 → 自动修复」的闭环，全程事件流可视化、高风险操作人工审批、失败可回滚。

### 1.2 核心用户价值

| 价值 | 说明 |
|---|---|
| 项目理解 | 自动分析目录结构、模块依赖、入口与多语言符号（tree-sitter），快速建立代码上下文 |
| 代码操作 | 受控工具读写/编辑/检索代码，所有改动记录 Git Diff 与任务累计 diff |
| 执行与修复 | Shell 白名单执行构建/测试命令，`run_fix_loop` 自动「验证 → 修复 → 重测」（默认 3 轮） |
| 安全可控 | 文件操作限制在 workspace、Shell 白名单、写操作审批、备份回滚、项目配置信任 |
| 多 Agent | 主 Agent + 内置 explorer + 项目级 work agent + 后台 agent-smith；子 Agent 独立上下文/模型/工具/预算 |
| 可观测性 | 事件流、任务状态机、Token 与成本按 Agent/模型归因、SQLite 或 OTLP 追踪 |
| 桌面体验 | 原生窗口/终端/文件面板/文件预览/主题材质/托盘通知/思维导图与公式渲染 |

### 1.3 用户界面形态（MyGo 原生 UI）

主窗口 + 独立观测台窗口：

1. **侧边栏**：会话列表、项目下拉（最近工作区）、任务面板、文件面板（懒加载目录、VS Code 图标主题、文件预览与语法高亮、右键菜单）、设置入口。
2. **对话线程页**：消息流、工具调用卡片、审批卡片（diff 预览 / 批准 / 记住 / 拒绝）、提问卡片、计划卡片、排队消息、@引用、图片附件、模型选择器。
3. **审查面板**：工作区 diff / status、项目变更文件列表（A/M/D、增删行数、回滚）、任务累计 diff，支持复制与导出 `.diff`。
4. **设置页**：模型与预设（Base URL / API Key / 检测模型）、Skills、MCP Server、项目设置（子 Agent / 主 Agent 覆盖 / 项目专属 MCP 与 Skill / 信任确认）、外观主题与材质、可观测性、帮助。
5. **集成终端**：MyGo terminal 插件 + libghostty-vt。
6. **观测台窗口**：追踪列表与 span 层级、上下文用量等。
7. **Markdown 扩展**：GFM 表格、代码块、mermaid 图表、思维导图、TeX 数学公式。

---

## 2. 技术选型（当前实现）

| 层次 | 选型 | 说明 |
|---|---|---|
| 语言与构建 | Go 1.27.3 + MyGo CLI（`go tool mygo`） | 单二进制桌面应用，无 Node/Bun 前端工具链 |
| GUI | `github.com/egoist/mygo/ui`（MyGo 原生 UI） | 纯 Go 视图与信号，GPU 绘制，无 HTML/JS/WebView |
| Agent 框架 | `github.com/cloudwego/eino` + ADK | ChatModelAgent / Runner / AgentTool / 全局 callbacks |
| 模型适配 | OpenAI 兼容协议（自填 Base URL / API Key / Model） | 一个配置覆盖 DeepSeek / Qwen / GLM / Kimi / OpenAI 等；支持故障切换链与流式旁路 |
| 工具协议 | `github.com/modelcontextprotocol/go-sdk` | 内置工具直接注册；MCP Server（stdio / HTTP / SSE）按配置连接 |
| 代码索引 | go/parser + go/ast + tree-sitter 多语言符号索引 | tree-sitter 绑定需要 cgo；14 种语言，按 mtime 增量刷新 |
| 持久化 | SQLite（`modernc.org/sqlite`，纯 Go） | `stats.db`：任务、事件、Token 用量、检查点、spans；会话历史另存 JSON |
| 可观测性 | Eino Callback + OpenTelemetry | span 可关闭 / 写入 SQLite / OTLP/HTTP 导出 |
| 发布 | GitHub Actions（`.github/workflows/release.yml`） | 标签触发，多平台打包后自动创建 GitHub Release |

---

## 3. 系统架构

### 3.0 多 Agent 架构

| 角色 | 职责 | 配置来源 | 上下文 |
|---|---|---|---|
| **主 Agent（Orchestrator）** | 常驻编排：理解意图、制定计划（`update_plan`）、分派子 Agent、直接操作代码与验证、向用户提问（`ask_user`） | 全局配置 + `.aidog/main.yml` 项目覆盖 + 稳定前缀提示词 | 独立上下文（会话级） |
| **内置 explorer 子 Agent** | 项目探索（目录、依赖、入口、符号）；只读工具集 + `project_summary` | 内置（`explorer.tmpl`） | 独立上下文，每次分派全新运行 |
| **项目级 work agent** | 执行具体工作（探索/编码/修复/自定义）；独立上下文、Skill、MCP、模型、预算 | **随项目走**：`<workspace>/.aidog/agents/*.yml` | 完全独立（不共享主 Agent 历史） |
| **后台 Meta Agent（agent-smith）** | 任务失败/中断后分析事件并优化/新增项目级 work agent；写配置需用户审批并先自动备份 | 应用级固定提示词（`smith_*.tmpl`） | 独立上下文 |
| **fixer 子 Agent** | `run_fix_loop` 内的修复执行者（只读分析 + 写操作审批） | 内置（`fixer.tmpl`） | 独立上下文 |

约束：

- **子 Agent 定义（Schema）**：`{ agent_id, name, description, system_prompt, model(可选), tools[], skills[], mcp_servers[], max_turns, budget, context }`。
- **预算（Budget）**：`max_steps / max_tokens / max_duration_seconds / max_tool_calls / max_cost / max_retries`；零值回退 Runtime 默认值。
- **Skill 来源**：全局 `config.yml` → `~/.agents/skills/<name>/SKILL.md` → 项目 `.aidog/skills.yml` → `<workspace>/.aidog/skills/<name>/SKILL.md`；frontmatter 支持 `name / description / enabled`。
- **上下文前缀稳定**：系统提示词「稳定静态前缀 + 动态尾部」（项目信息、Skills、MCP、子 Agent 列表），保证供应商提示词缓存命中。
- **隔离**：子 Agent 工具调用同样经过统一安全层（workspace 限制、白名单、审批），工具集由自身配置决定；默认只读。
- **私聊**：`send_message` 支持同会话子 Agent 互发消息并等待回复，带嵌套深度限制（`MaxMessageDepth=4`）防循环。

### 3.1 模块划分（当前实际包结构）

```
ai-dog-agent/
├── main.go                     # 装配 config/workspace/eventbus/approval/question/task/store/telemetry/mcp/agent/service
│                               # mygo.App.WhenReady 启动 nativeui
├── mygo.json                   # 应用名/标识/版本/输出目录
├── internal/
│   ├── nativeui/               # MyGo 原生 UI 应用层（app/thread/tasks/review/files/settings/
│   │                           # observability/terminal/presets/prefs + mindmap、texmath 子包）
│   ├── service/                # UI ↔ 业务桥接（config/provider/workspace/approval/question/mcp/task/observability）
│   ├── agent/                  # ChatService、主/子 Agent 装配、runtime 上限、分派、registry、smith、
│   │                           # fixer、compress、recovery、plan、question、toolguard、budget、prompts
│   ├── agentspec/              # 项目级子 Agent 配置读写（.aidog/agents/*.yml）
│   ├── tools/                  # fs、fs_write、search、git、shell、devtools、taskdiff、catalog（选工具）
│   ├── devtools/               # 移植自 go-dev-mcp 的 14 个只读开发工具
│   ├── indexer/                # go/ast 索引 + treesitter/ 多语言符号索引
│   ├── approval/               # 写操作审批与备份回滚
│   ├── question/               # ask_user 提问后端
│   ├── config/                 # 全局/项目配置分层、信任状态机、审计
│   ├── workspace/              # 工作区路径安全
│   ├── skills/                 # SKILL.md 发现
│   ├── mcp/                    # 外部 MCP Server 管理
│   ├── llm/                    # OpenAI 兼容模型工厂、故障切换、流式旁路
│   ├── prompts/                # 提示词模板（orchestrator/explorer/fixer/smith_*）
│   ├── task/                   # 任务状态机
│   ├── store/                  # SQLite 持久层、异步写、spans
│   ├── telemetry/              # SQLite / OTLP span 导出
│   ├── eventbus/               # Agent → UI 唯一事件通道
│   ├── fileicons/              # VS Code 图标主题
│   ├── logging/                # slog 控制台 + 文件双写
│   └── winproc/                # Windows 子进程无控制台窗口
└── .github/workflows/release.yml  # 多平台打包并发布 GitHub Release
```

### 3.1.1 Agent 唯一标识与请求体

- 主 Agent 与每个子 Agent 拥有全局唯一 `agent_id`（项目级固化：同一项目恒定，便于供应商侧缓存与归因）。
- 构建 LLM 请求时把 `agent_id` / `user_id` 注入请求体自定义字段（OpenAI 兼容协议扩展字段）。
- 用途：供应商侧限流归因、调用链追踪、按 Agent 维度的 Token/成本核算。

### 3.1.2 限流、重试与故障切换

- 模型调用启用 ADK `ModelRetryConfig`：最多重试 3 次，指数退避，用户取消不重试。
- 主模型与子 Agent 模型均按配置顺序构建故障切换链：网络错误/429/5xx 等瞬态错误自动切换并上报 `model_fallback` 事件；流式调用带重试与旁路输出。

### 3.1.3 执行上限与预算控制

| 机制 | 说明 |
|---|---|
| 六项上限 | 步骤、Token、工具调用、时长、成本、重试；Runtime 统一计数，超限取消执行上下文并结构化报错 `LimitError` |
| 步骤软/硬上限 | `max_steps` 为软上限，超限仅注入收敛提示；`hardSteps = max(2×, +10)` 才终止 |
| 子 Agent 独立预算 | 每次 dispatch / 私聊运行创建 `AgentBudget`：工具调用按子 Agent 自身 `Limits.MaxToolCalls` 计数并终止（错误带 `子 Agent <id>`），不占用主 Agent 配额；Tokens/成本仍计入全局预算 |
| 预算软提示 | 工具调用达到 60% / 85% 各提示一次，引导 Agent 收敛；主 Agent 与 work agent 模型均注入（`stepHintModel` / `stepHintToolModel`） |
| 只读工具去重 | 同参数只读调用复用首次结果并提示，不重复执行；写操作（写文件/Shell/分派等）清空缓存；失败结果不缓存 |
| 迭代硬上限 | ADK `MaxIterations`：`Spec.MaxTurns` 优先，其次 `max_steps`；内置 explorer 默认 12 步 / 30 次工具调用 |
| 模型层工具纪律 | explorer 提示词要求：优先 `search_symbols`、禁止重复相同检索、空结果立即换策略、独立调用并行、预算过半收敛输出 |

### 3.2 关键数据流

```
用户输入 → ChatService.SendMessage → 任务状态机 → 上下文压缩（超阈值）
   → Eino ADK Runner（主 Agent）
       → 模型决策 → 工具调用 → 安全检查（workspace / 白名单 / 审批）
           → 需审批：approval.Manager → EvApprovalRequest → 原生 UI 卡片 → 决定 → 继续/拒绝
           → 免审批：直接执行（只读工具经去重缓存）→ 结果回给模型
       → 子 Agent 分派：dispatch_<name> / dispatch_explorer → 独立上下文/模型/工具/预算 → 结果回传
   → 事件（tool_call / tool_result / llm_usage / task_state / plan_update / question_request ...）
       → eventbus → nativeui.applyEvent（主线程 post 更新）+ SQLite 落库
   → 结束：任务累计 diff 落库、任务终态、用量统计；失败/中断时异步触发 agent-smith
```

### 3.3 安全模型

- **路径安全**：所有文件工具入参经 workspace 校验，禁止绝对路径越界、`..` 逃逸与符号链接逃逸。
- **Shell 白名单**：默认仅允许 `go`（build/test/vet/fmt 等）、`git`（status/diff/log 等）、`dir/ls`；首 token + 子命令匹配；白名单外触发审批。
- **审批分级**：
  - `write_file` / `edit_file`：默认需审批（展示 diff 预览），覆盖前自动备份到 `%AppData%/ai-dog-agent/backups/`，支持回滚；
  - 只读工具（read/list/search/search_symbols/git_diff/git_status）与 devtools：免审批；
  - 白名单内 Shell：免审批；白名单外：必须审批（不支持「记住」绕过）；
  - agent-smith 写项目级 Agent 配置：必须审批并先备份旧配置。
- **项目信任**：项目级 `.aidog/` 配置需用户确认信任后才加载；支持拉黑/取消信任；配置审计发现可疑 MCP URL / Agent 引用。
- **修复循环上限**：`run_fix_loop` 默认 3 轮（可调，上限 10），超限返回未解决清单。

### 3.4 持久化与数据目录

- 全局数据目录：`%AppData%/ai-dog-agent/`
  - `config.yml`（全局配置）、`ui.json`（界面偏好：主题/材质/布局等）、`stats.db`（SQLite：tasks / task_events / token_usage / checkpoints / spans）、`sessions/`（会话历史 JSON）、`backups/`（写操作备份）、`logs/`。
- 项目级目录：`<workspace>/.aidog/`（`main.yml`、`mcp_servers.yml`、`skills.yml`、`agents/*.yml`、`skills/<name>/SKILL.md`）。

---

## 4. 功能需求（当前实现状态）

### 阶段一：项目理解（FR-1）

| ID | 需求 | 验收标准 |
|---|---|---|
| FR-1.1 | 目录与文件结构 | ✅ `list_files`（递归/上限/大小）；忽略 `.git/node_modules/dist/vendor` 等 |
| FR-1.2 | README / AGENTS.md 摘要 | ✅ `BuildProjectContext` 注入项目上下文尾部 |
| FR-1.3 | 模块依赖与入口识别 | ✅ go.mod 解析（module/go/require/replace）；`package main` + `func main` 入口识别；多语言项目文件线索 |
| FR-1.4 | 代码符号与引用检索 | ✅ tree-sitter 14 语言符号索引 + `search_symbols`；`search_code` 命中附所属符号；go/ast 引用分析 |
| FR-1.5 | 理解项目工作流 | ✅ `dispatch_explorer` 分派内置 explorer（独立上下文、只读工具、`project_summary`），内部事件实时转发到前端 |

### 阶段二：代码操作（FR-2）

| ID | 需求 | 验收标准 |
|---|---|---|
| FR-2.1 | `read_file(path, offset?, limit?)` | 返回带行号内容；大文件分页；二进制拒绝；同参数重复读取复用缓存 |
| FR-2.2 | `write_file(path, content)` | 全量写入；自动建父目录；覆盖前备份；审批门；拒绝返回 ErrDenied |
| FR-2.3 | `edit_file(path, old_str, new_str, replace_all?)` | 精确串替换（必须恰好匹配一次）；替换前备份；审批门 |
| FR-2.4 | `search_code(pattern, glob?, is_regex?, ignore_case?, max_results?)` | 自动选择后端（ripgrep → grep → 内置）；glob 支持相对路径与 `**`；无命中返回正则/glob/`search_symbols` 纠错建议 |
| FR-2.5 | `list_files(dir?, recursive?, max?)` | 目录列出，递归可配置，结果上限 |
| FR-2.6 | `git_diff()` / `git_status()` | 只读；返回 workspace 相对 HEAD 的 diff / porcelain 状态 |
| FR-2.7 | 写操作与任务累计变更 | ✅ 任务基线 + 任务累计 diff；写操作前后事件/checkpoint 落库；审查面板展示与回滚 |

### 阶段三：执行与修复（FR-3）

| ID | 需求 | 验收标准 |
|---|---|---|
| FR-3.1 | 命令执行 | `run_shell`：白名单内免审批；超时（默认 120s）与输出截断（默认 64KB）；并发限制 |
| FR-3.2 | 静态检查 | `dev_validate_go_code` 执行 go vet / go build -n / gofmt -l / go mod tidy -diff 并汇总 |
| FR-3.3 | 错误分析 | ✅ `run_fix_loop` 解析构建输出「文件:行[:列]: 信息」，交给 fixer 子 Agent 定位修复 |
| FR-3.4 | 自动修复循环 | ✅ 程序化「验证 → 修复 → 重测」；`max_rounds` 默认 3（上限 10），超限返回未解决清单 |
| FR-3.5 | 输出保护 | ✅ 超时、截断、并发保护；Shell 子进程无控制台窗口（Windows） |

### 阶段四：安全与审批（FR-4）

| ID | 需求 | 验收标准 |
|---|---|---|
| FR-4.1 | workspace 隔离 | 文件/Shell 工具强制 cwd=workspace；越界返回安全错误 |
| FR-4.2 | Shell 白名单 | 默认见 3.3；设置页可编辑；执行前校验 |
| FR-4.3 | 高风险人工审批 | ✅ `approval.Manager`：阻塞等待决策；审批卡片（工具/路径/diff 预览：批准 / 批准并记住 / 拒绝）；`ListPending` 对账恢复 |
| FR-4.4 | Git Diff 记录 | ✅ 任务基线 + 任务累计 diff；审查面板可在「工作区 diff / 任务 diff」间切换，复制/导出 |
| FR-4.5 | 失败回滚 | ✅ 备份文件回滚与 Git 恢复；回滚需审批 |
| FR-4.6 | 项目配置信任 | ✅ 首次加载项目 `.aidog/` 需信任确认；支持拉黑/取消信任；配置审计 |

### 阶段五：生产化与可观测性（FR-5）

| ID | 需求 | 验收标准 |
|---|---|---|
| FR-5.1 | Agent 事件流 | ✅ 事件类型集中定义于 `eventbus`：`chat_started / chat_delta / chat_done / chat_error / tool_call / tool_result / approval_request / approval_decided / task_state / llm_usage / model_fallback / agent_message / agent_smith / context_compressed / plan_update / question_request / question_answered`；UI 实时渲染 |
| FR-5.2 | 持久化 | ✅ SQLite（tasks / task_events / token_usage / checkpoints / spans）+ 会话历史 JSON（重启恢复） |
| FR-5.3 | 中断与恢复 | ✅ 用户取消；上下文压缩；工具检查点与任务恢复（`RecoverTask`） |
| FR-5.4 | Token / 成本统计 | ✅ Eino Callback 按 Agent / 模型归因采集，折算成本；任务/日维度统计；设置页可编辑单价 |
| FR-5.5 | 日志与追踪 | ✅ slog 结构化日志；span 三模式（关闭 / SQLite / OTLP/HTTP）；观测台追踪视图 |
| FR-5.6 | 模型故障切换 | ✅ 主模型与子 Agent 模型链按顺序切换；切换事件上报 |
| FR-5.7 | 后台 agent-smith | ✅ 失败/中断任务自动（或手动）触发，分析事件与现有配置，提议/更新 `.aidog/agents/*.yml`（审批 + 备份） |

### 阶段六：多 Agent 运行时（FR-6）

| ID | 需求 | 验收标准 |
|---|---|---|
| FR-6.1 | 项目级子 Agent | ✅ `.aidog/agents/*.yml` 读写、校验、备份；`dispatch_<name>` 动态生成 |
| FR-6.2 | 独立运行域 | ✅ 子 Agent 独立上下文 / 模型 / 工具集 / Skill / MCP / 预算；同会话同 Agent 串行 |
| FR-6.3 | 执行上限引擎 | ✅ 六项上限 + 步骤软/硬上限 + 子 Agent 独立 `AgentBudget` + 工具预算 60%/85% 提示 |
| FR-6.4 | 模型层防退化 | ✅ 只读工具结果去重（`toolguard`）；`search_code` 无命中纠错建议；explorer 工具使用纪律提示 |
| FR-6.5 | Agent 私聊 | ✅ `send_message`（深度限制、私聊历史持久化、压缩） |
| FR-6.6 | 运行时交互工具 | ✅ `update_plan`（计划卡片）、`ask_user`（提问卡片）、`run_fix_loop` |

### 阶段七：原生桌面体验（FR-7）

| ID | 需求 | 验收标准 |
|---|---|---|
| FR-7.1 | 主窗口与面板 | ✅ 线程 / 任务 / 审查 / 文件与预览 / 设置 / 集成终端；Split 布局与 `ui.json` 偏好 |
| FR-7.2 | 文件面板 | ✅ 懒加载目录、VS Code 文件图标主题、文件预览与语法高亮、右键菜单 |
| FR-7.3 | 设置与主题 | ✅ 模型与预设、Skills、MCP、项目设置、外观主题/材质、可观测性、帮助 |
| FR-7.4 | 观测台 | ✅ 独立窗口：追踪与 span 层级、用量快照 |
| FR-7.5 | 富文本渲染 | ✅ Markdown（GFM / 代码块 / mermaid / 思维导图 / TeX 公式） |
| FR-7.6 | 桌面集成 | ✅ 系统托盘、系统通知、图片附件、模型选择器 |
| FR-7.7 | CI 发布 | ✅ GitHub Actions：标签触发多平台打包并自动发布 GitHub Release |

---

## 5. 非功能需求

- **性能**：tree-sitter 索引按 mtime 增量刷新；只读工具结果去重避免重复检索；事件通过流式旁路实时推送。
- **可靠性**：SQLite 持久化任务/用量/span；异步写队列；会话与私聊历史可恢复；MCP 子进程随主进程退出关闭。
- **安全**：API Key 存于本地配置；日志不落 API Key；workspace 隔离；写操作审批与备份回滚；项目配置信任机制。
- **可配置**：全局 `config.yml` + 项目 `.aidog/*.yml` 分层合并，项目级不写回全局。
- **平台**：Windows 优先；Linux/macOS 构建脚本与 CI 打包均支持（路径使用 `filepath`；cgo 需 C 编译器）。
- **文档同步**：包结构或模块职责变化时同步更新 `CODEGRAPH.md` 与本文；`docs/superpowers/` 仅作历史归档。

---

## 6. 里程碑与当前状态

| 阶段 | 内容 | 状态 |
|---|---|---|
| M0–M2 | 骨架、对话内核、只读工具与项目理解 | ✅ 完成（存量已迁移至 MyGo 原生 UI + tree-sitter 索引） |
| M3–M4 | 写操作审批、执行与自动修复循环 | ✅ 完成 |
| M5 | 生产化：SQLite、任务面板、恢复、统计、故障切换、OTLP | ✅ 完成 |
| M6 | 多 Agent 运行时（A–F）、上下文压缩、项目信任、agent-smith | ✅ 完成 |
| MyGo 迁移 | 原生 UI 重写（替换 Wails3 + React）、文件面板/预览/图标、终端、思维导图/公式、主题材质 | ✅ 完成 |
| 预算与工具治理 | 子 Agent 独立工具预算、工具预算软提示、只读工具去重、search_code 纠错建议 | ✅ 完成（2026-12-30） |
| CI 发布 | GitHub Actions 多平台打包并自动发布 GitHub Release | ✅ 完成（2026-12-30） |

---

## 7. 后续方向（未承诺）

1. **向量检索**：曾评估 DuckDB VSS（见历史归档），当前未接入；后续如需可基于独立索引存储实现。
2. **代码签名**：Windows 安装包签名、macOS Developer ID 签名与公证尚未配置。
3. **多工作区并行**：当前每个线程绑定创建时的项目，切换线程自动切换工作区；同一时刻仍只操作一个项目。
4. **多平台验证**：CI 已产出 Linux/macOS 包，实机运行验证以 Windows 为主。
5. **静态检查**：`go test ./internal/...` 需 `CGO_ENABLED=1`；tree-sitter 绑定依赖本地 C 编译器。
