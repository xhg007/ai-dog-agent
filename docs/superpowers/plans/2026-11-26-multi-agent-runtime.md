# 多 Agent 运行时实施计划（阶段 A–E）

> ⚠️ 历史归档（迁移前文档）：文中 Wails3 / React / DuckDB / frontend 等描述已不代表当前实现；现状见 `README.md`、`docs/REQUIREMENTS.md`、`CODEGRAPH.md`。

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 按设计文档阶段 A 落地 work agent 运行时与 Agent Runtime：身份分离、模型路由、配置分层、六项执行上限、独立工具/MCP/Skill/上下文、主 Agent 动态分派。阶段 B–E 留待后续批次。

**Architecture:** 在现有 Eino ADK `ChatModelAgent` 外增加 `Execution` 计数器与超时上下文（`internal/agent/runtime.go`），通过全局 callbacks 采集步骤/工具/Token/成本；`agentspec.Spec` 由 `BuildWorkAgent` 消费为独立 Agent；项目级配置（`.aidog`）在内存中与全局配置合并；主 Agent 依据项目 Agent 列表生成 `dispatch_<sanitized>` 工具。

**Tech Stack:** Go 1.26 + Eino ADK + Wails3 + React/TS。

**Spec:** `docs/superpowers/specs/2026-11-26-multi-agent-architecture-design.md` §3.1–3.6、§6 阶段 A。

**Status:** 阶段 A–E 已完成（2026-11-26）。

## Global Constraints

- 提示词稳定前缀不可插入动态内容：`Spec.SystemPrompt` / 主 Agent 静态前缀在前，Skills 与项目上下文追加在后。
- 所有文件/命令操作仍以 workspace 为边界；work agent 的写/执行审批归属调用方 session。
- work agent 的 `Spec.Tools` 为空时默认只读；未声明的 MCP 不暴露。
- `Spec.Model` 找不到时回退主 Agent 激活模型并 `slog.Warn`，不直接不可用。
- 用量与成本以 API `usage` 为准；实际模型单价折算，缺失 usage 时不静默当 0。
- 不改变现有主 Agent 事件契约与消息持久化格式；超限按现有 `failed` 状态落库（B 阶段再迁移状态机）。
- 验证命令：`go test ./internal/...`、`go vet ./...`、`npm --prefix frontend run build`。

## 已完成任务

### Task A1: 身份拆分与模型路由

**Files:** `internal/llm/factory.go`、`fallback.go`、`route.go`、`internal/agent/chat.go`、`callback.go`、`internal/eventbus/eventbus.go`、`internal/store/{store,duckdb}.go`

- [x] `BuildModel` / `BuildModelChain` 增加 `userID`，`extra_fields` 拆分 `agent_id` / `user_id`；`DisableExtraFields` 整体关闭。
- [x] `ResolveModel` 按 ID → Name → Model 唯一命中；`BuildWorkModelChain` 以 `Spec.Model` 为主、其余全局模型兜底，未命中回退主激活模型。
- [x] 用量按实际模型归因：`obsInfo` 携带 AgentID/ModelID/单价，`llm_usage` 事件与 `token_usage` 表增加 `agentId`/`model_id`（DuckDB 旧库迁移）。
- [x] `model_fallback` 事件增加 `agentId`。
- [x] 测试：httptest 断言身份字段、`ResolveModel` 表驱动、work 链顺序/回退、实际模型成本。
- [x] 提交：`7985557 feat: 拆分 agent_id/user_id 并支持 work agent 模型路由`

### Task A2: 配置分层与运行时配置模型

**Files:** `internal/config/config.go`、`project.go`、`internal/agentspec/agentspec.go`、`internal/service/config_service.go`

- [x] `ModelConfig` 增加 `ContextWindow`（0 → 32000）与 `IncludeUsage`（显式注入 `stream_options.include_usage`）。
- [x] `agentspec.Spec` 增加 `Budget`（steps/tokens/duration/tool_calls/cost/retries）与 `Context`（compress_threshold/keep_recent），含非负与阈值校验。
- [x] `LoadProject` / `SaveProject` 读写 `.aidog/main.json`、`mcp_servers.json`、`skills.json`；`.aidog` 存在时记录信任告警。
- [x] `MergeProject` 项目级同 ID/Name 覆盖全局、其余追加；悬空引用返回 warning。
- [x] `config.Manager.Effective(projectRoot)` 合并视图，`Config.Project` 带 `json:"-"`，项目配置不写回全局。
- [x] `ConfigService` 增加项目配置与项目 MCP/Skill 读写 RPC。
- [x] 测试：覆盖优先级、悬空引用、原子读写、ContextWindow 序列化、Spec 校验。
- [x] 提交：`8ba3388 feat: 项目级配置分层与 Agent 预算/压缩配置`

### Task A3: Agent Runtime 执行引擎

**Files:** `internal/agent/runtime.go`、`chat.go`、`callback.go`、`assembly.go`

- [x] `Limits` / `WorkLimits` / `MainLimits`：Budget 覆盖 + work/主 Agent 默认值。
- [x] `Execution`：步骤、工具次数、Token、成本原子计数；超限 `trip` 并 cancel。
- [x] `StartExecution` 用 `context.WithTimeout` 承担最大执行时间。
- [x] 全局 callbacks 在 ChatModel（流式/非流式）累加使用量，在 Tool OnStart 累加工具次数。
- [x] `LimitError` 携带 Kind/Limit/Used 并可 `errors.Is` 判定 `ErrMaxSteps` / `ErrMaxTokens` / `ErrBudgetExceeded` / `ErrMaxToolCalls` / `ErrTimeout`。
- [x] `runTurn` 统一走 `exec.Run`；超限保留已产出助手文本、emit `chat_error`、按现有 `failed` 落库；用户中断优先判为 `interrupted`。
- [x] 主 Agent `MaxIterations = limits.MaxSteps`，`retryConfig(limits.MaxRetries)`；`HardIterationLimit` 支持 `Spec.MaxTurns` 优先。
- [x] 测试：六项上限、默认值、HardIterationLimit、超时与用户取消区分。
- [x] 提交：`8d84603 feat: Agent Runtime 执行上限与结构化终止`

### Task A4: work agent 运行时

**Files:** `internal/tools/catalog.go`、`internal/agent/workagent.go`、`assembly.go`

- [x] `tools.Catalog`：按名选择工具；空列表默认只读；写工具需审批；未知工具名报错；`run_shell` 构造抽到 tools 包。
- [x] `BuildWorkAgent`：独立模型链（`Spec.AgentID` + 主 ID）、`Spec.SystemPrompt → Skills → 项目上下文`、按 `Spec.Tools`/`Spec.MCPServers` 过滤、`MaxIterations`、WorkLimits。
- [x] `DispatchToolName` 合法化（`[a-z0-9-]`，中文回退 agent_id 前缀，≤64 字符）。
- [x] 测试：指令顺序、MCP/Skill 过滤、工具名、模型回退、缺 agent_id/workspace 报错、Catalog 行为。
- [x] 提交：`8a79e5f feat: work agent 独立运行时与工具目录`

### Task A5: 主 Agent 动态分派

**Files:** `internal/agent/chat.go`、`assembly.go`、`prompts.go`、`internal/prompts/orchestrator.tmpl`

- [x] `ChatService.buildDispatchTools`：每个 Spec 构建 work agent 并包装为 `adk.NewAgentTool`，工具名即 `dispatch_<name>`，重名跳过。
- [x] `OrchestratorTools` 检测 `dispatch_explorer`：项目配置存在时覆盖内置 explorer。
- [x] `BuildExplorer` 名称统一为 `dispatch_explorer`（与模板一致）。
- [x] `PromptData.Dispatches` 与模板更新：instruction 列出实际可用工具；无工具时明确提示。
- [x] 测试：命名/去重、instruction 工具名、explorer 覆盖/默认、会话装配一致。
- [x] 提交：`e4a07e3 feat: 主 Agent 动态分派项目 Agent`

### Task A6: 回归与收口

- [x] `go test ./internal/...` 全绿。
- [x] `go vet ./...` 无输出。
- [x] `npm --prefix frontend run build` 成功。
- [x] 计划文档（本文件）。
- [ ] 设计文档状态与 README 更新（Task A6 收口提交）。

## 验收结果

| 验收项 | 结果 |
|---|---|
| 主/work agent 请求体 `agent_id`/`user_id` 正确 | ✅ httptest |
| `Spec.Model` 路由、回退与备用链 | ✅ route_test |
| 项目级配置合并且不污染全局 | ✅ project_test |
| work agent 工具/MCP/Skill/上下文隔离 | ✅ workagent_test |
| 六项执行上限终止与结构化原因 | ✅ runtime_test |
| 主 Agent 分派工具与提示词一致 | ✅ dispatch_test |
| 全量 Go 测试 / vet / 前端构建 | ✅ |

## 阶段 B–E（全部完成）

### 阶段 B：任务状态机（已完成 2026-11-26）

- [x] `store` 状态扩展为 PENDING/READY/ASSIGNED/RUNNING/BLOCKED/REVIEW/REJECTED/COMPLETED/CANCELLED/FAILED，新增 `NormalizeStatus`/`IsTerminal`。
- [x] `task.Manager` 合法迁移表与 `Transition`；`Start` 内联 PENDING→READY→ASSIGNED→RUNNING；正常完成经 REVIEW→COMPLETED。
- [x] 旧库 `interrupted` 启动时迁移为 `cancelled`（幂等）。
- [x] 审批请求 → BLOCKED、决策/取消 → RUNNING（approval 状态钩子，锁外执行）。
- [x] TaskPanel 覆盖全部状态，恢复按钮扩展到 cancelled/rejected。
- [x] 测试：迁移表、非法迁移、BLOCKED 往返、终态幂等、旧库迁移、审批钩子。

### 阶段 C：agent-to-agent 私聊（已完成 2026-11-26）

- [x] `AgentRegistry` 按 `(session, agent)` 保存常驻会话（Runner/历史/串行锁）；dispatch 构建时注册，会话删除/配置重建时清理。
- [x] `send_message{to, content}`：主 Agent 与 work agent 均可调用；同步等待、120s 超时、历史保留 40 条、同一 Agent 串行。
- [x] 防递归：深度上限 4，A→B→A 循环与自我调用拒绝；不同 Agent 可并行。
- [x] `agent_message` 事件与前端可折叠卡片；卡片仅展示当前运行事件，不写入会话历史。
- [x] 测试：主→work、work→work、历史连续性/截断、并发串行、超时、递归、事件载荷、未知目标。

### 阶段 D：agent-smith（已完成 2026-11-26）

- [x] `Smith` 运行器：固定 smith ID、读取失败/取消任务最近 30 条事件、当前 Agent 配置与 Skills/MCP。
- [x] 主模型非流式生成 JSON 建议（120s / 60k / 0.4 元），解析并校验 Name/SystemPrompt/Tools/Model/Skill/MCP/Budget/Context。
- [x] 写配置经审批；批准后先备份再 `agentspec.Save`，拒绝丢弃；`.aidog/agents/.backup` 保留 10 份。
- [x] 自动触发开关（默认关闭，失败/取消后触发，同一任务去重）与手动 `OptimizeAgents` RPC。
- [x] 前端：设置页优化/撤销/开关、任务面板优化按钮、ThreadPanel system 行。
- [x] 测试：解析/校验/skip/审批拒绝/批准保存/备份/事件/锁/开关/去重/忙碌。

### 阶段 E：上下文压缩 + 配置页（已完成 2026-11-26）

- [x] token 估算（rune/3）+ 阈值触发；保留最近轮，早期消息由 Agent 模型摘要，失败降级规则截断。
- [x] 主 Agent 会话与 work agent 私聊历史压缩；摘要 usage 计入预算；30s 冷却；`context_compressed` 事件。
- [x] 配置页新增「项目设置」tab：信任/审计、主 Agent 覆盖、项目专属 MCP/Skill、work agent 完整编辑（预算/压缩）。
- [x] `.aidog` 首次信任确认 + 持久化；审计规则自动拉黑高危；解除拉黑需二次确认。
- [x] 测试：估算/阈值/摘要/降级/事件/冷却、审计规则、拉黑/信任/持久化。

### 阶段 F：可靠性收口（已完成 2026-11-26）

- [x] 私聊历史持久化：`sessions/<id>/agent-chats/<agentID>.jsonl` + 配置指纹；重启恢复，提示词/工具/Skill/MCP/模型变化或配置重建时丢弃。
- [x] MCP 连接上限：默认 16（`DefaultMaxConnections`），超限回收最久未用且空闲的连接（`inflight` 保护）；全部在用时本次放行。
- [x] ErrMaxRetries 独立触发：ADK `RetryExhaustedError` 归一为 `ErrMaxRetries`（含重试次数与最后错误），接入主 Agent 与私聊错误路径。
- [x] dispatch 与私聊串行化：dispatch 工具与私聊共用 `agentSession.mu`，锁覆盖整个事件流；explorer 保持无锁并行。
- [x] 测试：历史恢复/指纹丢弃/上限截断/会话清理、LRU 选择与在用保护、重试错误判定、共享锁串行。

## 已知限制与风险

- **ErrMaxRetries**：ADK 重试用尽错误经 `ClassifyModelError` 归一为 `ErrMaxRetries`（含重试次数与最后错误），主 Agent 与私聊均按此上报。
- **超限边界**：ADK `MaxIterations` 与 Runtime 外层计数可能相差一次调用；两者同时存在，超限原因以 Runtime 计数为准。
- **项目配置信任**：已实现首次确认 + 持久化 + 自动审计；审计为启发式规则，不保证查杀所有后门；强制信任后不再自动拉黑。
- **MCP 连接数**：默认上限 16，超限回收最久未用的空闲连接；全部连接都在执行工具时本次放行（临时超限），下次再回收。
- **usage 缺失**：端点不返回 usage 时预算无法判定，仅记录日志，不静默通过。
- **配置页**：已完成全局/项目分组；「项目设置」tab 承载 work agent 完整编辑、主 Agent 覆盖与项目专属 MCP/Skill。
- **上下文压缩**：摘要可能丢失关键约束；失败时降级规则截断并保留最近轮；压缩本身消耗预算并计入上限。
- **agent-smith 自动触发**：默认关闭；开启后失败/取消会自动消耗一次主模型调用。
- **smith 修改范围**：每次只处理一个 work agent 的一次修改，不批量；不改主 Agent/全局配置。
- **smith 备份**：`.aidog/agents/.backup` 保留最近 10 份；跨项目各自独立。
- **私聊历史**：最近 40 条落盘到 `sessions/<id>/agent-chats/`，重启后按配置指纹恢复；提示词/工具/Skill/MCP/模型变化会丢弃旧历史。
- **dispatch 与私聊并发**：dispatch 仍走 `adk.NewAgentTool`，不读写私聊历史；与私聊共用 `agentSession.mu`，同一 Agent 串行执行。
- **私聊目标**：主 Agent 不作为私聊目标（避免与主运行冲突）；work→主会返回明确错误。
