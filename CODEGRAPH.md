# CODEGRAPH — 代码导航图

本文档是 ai-dog-agent 的代码导航索引，描述入口装配、分层依赖与关键数据流，与当前代码保持一致。需求与设计背景见 `docs/REQUIREMENTS.md`，构建约定见 `AGENTS.md`。

## 1. 入口与装配

入口 `main.go`：`main()` 仅调用 `run()` 并集中 `log.Fatal`；`run()` 返回 error，按顺序装配各组件后交给 MyGo 原生 UI。

装配顺序（`main.go:run`）：

```
mygo.App.SetLanguages("zh-Hans")
  → config.NewManager / config.Dir / logging.Setup
  → workspace.New（恢复上次 workspace）
  → eventbus.New
  → store.Open(stats.db) → store.NewAsyncWriter
  → telemetry.Setup（span 落库走 sqliteSpanSink → store.AppendSpans）
  → approval.New(bus) / question.New(bus) / task.New(statDB, writer, bus)
  → mcp.NewManager(appr)
  → agent.NewChatService(...)（内部 NewRegistry / NewSmith）
  → service.New{Config,Workspace,Approval,Question,MCP,Task,Observability}Service
  → nativeui.New(Deps{...}) → appUI.Start()
  → mygo.App.WhenReady(appUI.Start) → mygo.App.Run()
```

### 根目录与工程文件

| 文件 | 作用 |
|---|---|
| `mygo.json` | 应用名 / 标识 / 版本 / 输出目录（`build/`） |
| `run-dev.ps1` / `build-windows.ps1` / `run-dev.sh` / `build.sh` | 开发与构建脚本（内部 `go tool mygo dev` / `build`，设置 `CGO_ENABLED=1`） |
| `optimize-go.ps1` | 写码后的静态分析：gofmt / gopls quickfix / go fix / go vet / staticcheck（只建议不改写） |
| `convert-logo.ps1` / `logo.svg` | SVG 转 `resources/icon.png`（需 ImageMagick） |
| `resources/` | 应用图标与 `<os>-<arch>/` 平台共享库（构建时随包打包） |
| `skills-lock.json` | 技能源锁定清单（来源仓库 / commit / 哈希 / 安装模式） |
| `docs/REQUIREMENTS.md` | 当前需求与架构说明（同步实现）；`docs/README.md` 为文档索引；`docs/superpowers/` 为迁移前历史归档 |
| `.github/workflows/release.yml` | 推送标签（`v*` / `[0-9]*`）或手动触发：三平台打包并自动发布 GitHub Release |
| `vendor/` | 历史残留（不完整，缺 tree-sitter 头文件）：构建前应删除或设 `GOFLAGS=-mod=mod`；不要运行 `go mod vendor` |

测试约定：标准库 `testing`、与源码同包的 `*_test.go`，多个包含 `regression_test.go`（中文测试名描述意图）；运行 `CGO_ENABLED=1 go test ./internal/...`。

## 2. 分层与依赖

```mermaid
graph TD
  main[main.go 装配] --> ui[internal/nativeui]
  main --> svc[internal/service]
  main --> agent[internal/agent]
  ui --> svc
  svc --> agent
  svc --> config[internal/config]
  svc --> workspace[internal/workspace]
  svc --> task[internal/task]
  svc --> store[internal/store]
  svc --> mcp[internal/mcp]
  agent --> config
  agent --> workspace
  agent --> agentspec[internal/agentspec]
  agent --> skills[internal/skills]
  agent --> mcp
  agent --> llm[internal/llm]
  agent --> prompts[internal/prompts]
  agent --> tools[internal/tools]
  agent --> indexer[internal/indexer]
  agent --> devtools[internal/devtools]
  agent --> approval[internal/approval]
  agent --> question[internal/question]
  agent --> task
  agent --> store
  agent --> eventbus[internal/eventbus]
  task --> store
  task --> eventbus
  approval --> eventbus
  question --> eventbus
  tools --> indexer
  tools --> approval
  tools --> workspace
  ui --> eventbus
  ui --> fileicons[internal/fileicons]
  tools --> winproc[internal/winproc]
```

依赖方向自上而下：`nativeui` 只经 `service` 层调用业务；`agent` 是核心编排层；`eventbus` 是 Agent → UI 的唯一事件通道；`store` 是唯一持久层（SQLite）。

## 3. 模块导航

### 3.1 `internal/agent` — Agent 内核（Eino ADK）

| 文件 | 职责 |
|---|---|
| `chat.go` | `ChatService`：会话生命周期（`NewSession` / `ListSessions` / `DeleteSession` / `SendMessage` / `Cancel`）、`initAgentLocked` 装配主 Agent（模型链、`buildDispatchTools`、`send_message` / `update_plan` / `ask_user` 工具）、任务基线（`beginTaskBaseline` / `finalizeTaskDiff`）、`maybeRunSmith` 后台优化触发 |
| `assembly.go` | 主 Agent 装配：`BuildProjectContext`、`BuildExplorer`（内置 explorer 子 Agent）、`OrchestratorTools`、`BuildOrchestrator`、`newPlainOrchestrator`（无 workspace 纯对话） |
| `workagent.go` | `BuildWorkAgent` 按 `agentspec.Spec` 构建项目子 Agent；`DispatchToolName` 生成 `dispatch_<name>` 工具名；MCP/Skill 按引用筛选 |
| `runtime.go` | 执行上限引擎：`Limits` / `StartExecution` / `Usage`；`MainLimits` / `WorkLimits` / `HardIterationLimit`；`AgentBudget`（子 Agent 单次运行独立工具预算）；工具调用 60%/85% 软提示；`ClassifyModelError`；默认值 `DefaultWorkMaxSteps=12` 等 |
| `messaging.go` | agent-to-agent 私聊：`send_message` 工具，嵌套深度限制（`MaxMessageDepth=4`），防 A→B→A 循环 |
| `registry.go` | `Registry` / `Session`：同会话各 Agent 实例注册与并发串行化 |
| `smith.go` | 后台 Meta Agent（agent-smith）：`NewSmith` / `SmithTrigger`，根据失败/中断任务优化 `.aidog/agents/*.yml`（写操作走审批） |
| `fixer.go` | 自动修复循环：`BuildFixer` / `FixLoopTool`（`run_fix_loop`，默认最多 3 轮） |
| `recovery.go` | `RecoverTask`：中断任务恢复 |
| `compress.go` | 上下文压缩：`EstimateTokens` / `ShouldCompress` / `CompressHistory` |
| `plan.go` | `UpdatePlanTool`：`update_plan` 工具（计划卡片，事件 `EvPlanUpdate`） |
| `question.go` | `AskUserTool`：`ask_user` 工具（经 `question.Manager`，事件 `EvQuestionRequest`） |
| `callback.go` | Eino 全局 callbacks：用量/成本计数与落库（`RegisterObsHandler`）；主 Agent 与子 Agent（`AgentBudget`）工具调用分别计数 |
| `identity.go` / `identityctx.go` | Agent 唯一 ID（项目级固化）与请求上下文注入（`agent_id` 字段归因；子 Agent 每次运行注入独立预算与去重缓存） |
| `delta_tap.go` / `budget.go` | 流式增量旁路；步骤/工具预算软上限收敛提示模型（`stepHintModel` / `stepHintToolModel`，60%/85% 阈值） |
| `toolguard.go` | 只读工具结果去重中间件 `toolGuardMiddleware`：相同参数的只读调用复用缓存结果，写操作清空缓存；失败结果不缓存 |
| `prompts.go` | `PromptData` / `DispatchInfo`：稳定前缀 + 动态尾部（Skills / MCP / 子 Agent 文本） |
| `store.go` / `agentchat_store.go` | 会话落盘（`%AppData%/ai-dog-agent/sessions/`）与子 Agent 私聊历史 |
| `builderrors.go` / `toolerror.go` / `waiter.go` | 构建错误解析（`ParseBuildErrors`）、工具错误分类、异步等待 |

一次轮次流程（`runTurn`）：回放持久化历史 → `StartExecution` 计上限 → 超阈值时 `ShouldCompress` / `compressSession` 压缩（轮次开头，压缩计入预算）→ ADK 执行 → 收尾 `finishTask`：`finalizeTaskDiff` 写任务累计 diff → `tasks.Finish` 状态落库 → `maybeRunSmith` 后台优化触发。

### 3.2 `internal/nativeui` — MyGo 原生 UI

| 文件 | 职责 |
|---|---|
| `app.go` | `App` / `Deps`：状态与窗口装配、`post()` 主线程投递、`eventbus.SetSink` → `applyEvent`、侧边栏 / 会话列表 / 对话框 / 信任流程（`checkTrust` / `trustProject`）、`OpenObservabilityWindow` |
| `thread.go` | 对话线程页：消息流渲染、审批卡片、工具调用展示 |
| `tasks.go` | 侧栏任务面板（任务状态、每日用量、任务 diff） |
| `review.go` | 审查面板：工作区 diff / status、变更文件列表与回滚 |
| `files.go` | 项目文件浏览器（懒加载目录） |
| `settings.go` | 设置页：模型 / Skills / MCP / 项目设置 / 帮助 |
| `observability.go` | 观测台窗口（`observabilityState`：追踪列表与 span 层级） |
| `terminal.go` | 集成终端（MyGo terminal 插件，libghostty-vt） |
| `presets.go` / `prefs.go` | 模型供应商预设；`ui.json` 界面偏好持久化 |
| `queueview.go` / `planview.go` / `questionview.go` / `usageview.go` / `traceview.go` | 排队消息、计划卡片、提问卡片、上下文用量、trace 步骤视图 |
| `messageview.go` / `mentionview.go` / `modelpickerview.go` | 消息操作行、@引用、模型选择器 |
| `diffview.go` / `filepreview.go` | unified diff 渲染、文件预览 |
| `mindmapview.go` / `mermaidview.go` / `mathview.go` | Markdown 扩展：思维导图、mermaid 图表、数学公式 |
| `help.go` / `notify.go` / `tray.go` / `images.go` / `button.go` | 帮助文档、系统通知、托盘图标、图片附件、通用按钮样式 |
| `mindmap/` / `texmath/` | 子包：思维导图数据模型与布局；TeX 数学公式排版（移植自 mygo-native-ui `ui/tex`，含解析/布局/字体/符号与 LRU 缓存） |

约定：UI 信号只在主线程读写，后台 goroutine 经 `a.post(fn)`（`ui.Context.Post`）回到主线程。

### 3.3 `internal/service` — UI ↔ 业务桥接层

| 文件 | 职责 |
|---|---|
| `config_service.go` / `provider_service.go` | 配置读写、模型检测（`DetectProviderModels`） |
| `workspace_service.go` | 工作区切换 / 最近列表 / 信任状态 |
| `approval_service.go` | 待审批列表、`Decide`、`RollbackFile`（备份回滚） |
| `question_service.go` | 提问列表与作答 |
| `mcp_service.go` | MCP 连接测试 |
| `task_service.go` | 任务列表、事件、每日用量、任务 diff |
| `observability_service.go` | 观测快照（`Snapshot`）、trace/span 查询、开窗闭包注入 |

### 3.4 `internal/config` — 配置分层

| 文件 | 职责 |
|---|---|
| `config.go` | `Manager` / `Config`（模型、Skills、MCP、Telemetry）；`Effective(projectRoot)` 运行时合并项目级覆盖；`Dir()` 全局配置目录 |
| `project.go` | `ProjectConfig` / `ProjectMain`：`<workspace>/.aidog/main.yml`（主 Agent 覆盖与项目 `agent_id`） |
| `trust.go` | 项目信任状态机（`TrustProject` / `BlockProject` / `UntrustProject`） |
| `audit.go` | `AuditReport`：项目级配置审计（MCP URL / Agent 引用发现） |
| `fileio.go` | 配置落盘 |

项目级文件：`.aidog/main.yml`、`mcp_servers.yml`、`skills.yml`、`agents/*.yml`，运行时与全局配置合并、不写回全局。

### 3.5 持久化：`internal/store` / `internal/task` / `internal/telemetry`

- `store/store.go`：`Store` 接口、`Task` / `TaskEvent` / `TokenUsage` / `Checkpoint`（checkpoints 表，FR-5.3 断点恢复）/ `TaskDiff` / `DailyUsageRow`；状态常量（`pending/ready/assigned/running/blocked/review/rejected/completed/cancelled/failed`，`NormalizeStatus` / `IsTerminal`）。
- `store/sqlite.go`：`SQLiteStore`（`modernc.org/sqlite`，`stats.db`）与建表迁移。
- `store/writer.go`：`AsyncWriter` 异步写队列。
- `store/spans.go`：span 落库与查询（`AppendSpans` / `ListTraces` / `TraceSpans`）。
- `task/manager.go`：任务状态机（`Start` / `Transition` / `Finish`），事件同时落 `task_events`。
- `telemetry/telemetry.go`：`Setup` 三种模式——关闭 / 写 SQLite / OTLP 导出（`sqliteExporter`）。

### 3.6 事件总线 `internal/eventbus`

`Bus`（`Emit` / `Subscribe` / `SetSink`）与统一 `Event{Type, SessionID, Data}`。事件类型：`chat_started / chat_delta / chat_done / chat_error / tool_result / approval_request / approval_decided / task_state / tool_call / llm_usage / model_fallback / agent_message / agent_smith / context_compressed / plan_update / question_request / question_answered`。

### 3.7 工具与安全层

- `internal/tools/catalog.go`：工具目录与名称常量（`read_file / list_files / search_code / search_symbols / git_diff / git_status / write_file / edit_file / run_shell`）；`Catalog` 按 Spec.Tools 选择，空列表默认只读。
- `internal/tools/registry.go`：`ReadOnlyToolset` 与工具实现（fs、search）。
- `internal/tools/fs_write.go` / `shell.go` / `git.go` / `devtools.go` / `taskdiff.go`：写文件（审批）、Shell（白名单 + 审批）、Git、devtools 整组启用、任务 diff（`CaptureGitBaseline` / `TaskDiff`）。
- `internal/approval/approval.go`：`Manager.Request` / `StateHooks`；写操作统一过审批门，备份目录用于回滚。
- `internal/question/question.go`：`Ask` / `Answer` / `ListPending` / `CancelSession`。
- `internal/workspace/workspace.go`：`SetRoot` / `Resolve`（路径安全，限制在 workspace 内）。
- `internal/winproc`：`HideConsole`（Windows `CREATE_NO_WINDOW`，跨平台封装）。

### 3.8 模型与提示词

- `internal/llm/factory.go`：`BuildModel`（OpenAI 兼容 ChatModel，注入 `agent_id` / `user_id` 请求字段）。
- `internal/llm/route.go`：`ResolveModel` / `BuildWorkModelChain`（模型解析与子 Agent 模型链）。
- `internal/llm/fallback.go` / `streamretry.go` / `tap.go`：主模型故障切换链（`BuildModelChain`，触发 `model_fallback` 事件）、流式重试、流式旁路（`WithTapModel`）。
- `internal/prompts/prompts.go`：`Render(name, data)`；模板 `explorer.tmpl / orchestrator.tmpl / fixer.tmpl / smith_system.tmpl / smith_user.tmpl`。

### 3.9 子 Agent 配置与技能

- `internal/agentspec/agentspec.go`：`Spec`（`agent_id / name / description / system_prompt / model / tools / skills / mcp_servers / max_turns / budget / context`），读写 `.aidog/agents/*.yml`。
- `internal/skills/skills.go`：发现 `~/.agents/skills/<name>/SKILL.md` 与 `<项目>/.aidog/skills/<name>/SKILL.md`（frontmatter `name/description/enabled`）。

### 3.10 检索与开发工具

- `internal/indexer/indexer.go`：`ParseGoMod` / `FindEntryPoints` / `ScanSymbols` / `FindReferences`（go/parser + go/ast）。
- `internal/indexer/treesitter/`：多语言符号索引（`Index`：`New` / `ForWorkspace` / `Release`），按 mtime 增量刷新。
- `internal/devtools/`：14 个只读工具（godoc / gooutline / govalidate / pydoc / rustdoc / localsearch / contentsearch / markdown / tree / http / dq / doc / paging / cache），经 `tools.DevToolset` 整组启用。

### 3.11 其它

- `internal/mcp/manager.go`：外部 MCP Server（stdio 子进程、懒连接、`Tools` 发现、失败跳过不阻塞会话）。
- `internal/fileicons/`：VS Code 文件图标主题（内置 Material Icon Theme 与 Seti），供文件浏览器使用。
- `internal/logging/logging.go`：`Setup` 控制台 + 文件双写（`app.log`）。

## 4. 关键数据流

1. **对话轮次**：UI → `ConfigService`/`WorkspaceService` → `ChatService.SendMessage` → 主 Agent（`BuildOrchestrator` + `dispatch_<name>` + MCP + 审批工具）→ ADK Runner → 事件（`eventbus`）→ UI 渲染 + `task.Manager` 落库。
2. **子 Agent 分派**：主 Agent 调用 `dispatch_<name>`（`workagent.go`，按 `.aidog/agents/*.yml` 动态生成）→ 独立上下文/模型/工具/上限（`WorkLimits`）→ 结果回传主 Agent。
3. **写操作审批**：`write_file` / `edit_file` / `run_shell` → `approval.Manager.Request` → `EvApprovalRequest` → UI 卡片 → `ApprovalService.Decide` → 通过后执行；回滚用 `backupRoot` 备份。
4. **后台优化**：任务失败/中断 → `maybeRunSmith` → agent-smith 读任务事件与现有配置 → 提议修改 `.aidog/agents/*.yml`（走审批）→ `OptimizeAgents`。
5. **可观测性**：LLM/工具自动生成 span → `telemetry` 三种输出 → 观测台窗口查询 `ListTraces` / `TraceSpans`。

## 5. 常见导航速查

| 想找/想改 | 去这里 |
|---|---|
| 应用装配顺序 | `main.go:run` |
| 主 Agent 提示词与工具 | `internal/agent/chat.go`、`internal/agent/assembly.go`、`internal/prompts/orchestrator.tmpl` |
| 子 Agent 构建与分派工具名 | `internal/agent/workagent.go` |
| 执行上限（步骤/Token/时间/工具/预算/重试） | `internal/agent/runtime.go` |
| 项目级 Agent 配置 Schema | `internal/agentspec/agentspec.go` |
| 工具清单与只读默认 | `internal/tools/catalog.go` |
| 写操作审批与回滚 | `internal/approval/approval.go`、`internal/service/approval_service.go` |
| 任务状态机与落库 | `internal/task/manager.go`、`internal/store/sqlite.go` |
| 事件类型与载荷 | `internal/eventbus/eventbus.go` |
| UI 事件接收与主线程更新 | `internal/nativeui/app.go`（`applyEvent` / `post`） |
| 会话落盘路径 | `internal/agent/store.go` |
| 模型构建与故障切换 | `internal/llm/factory.go`、`internal/llm/fallback.go` |
| 代码检索（符号/引用） | `internal/indexer/indexer.go`、`internal/indexer/treesitter/` |
| 全局与项目配置合并 | `internal/config/config.go`（`Effective`）、`internal/config/project.go` |
