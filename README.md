# ai-dog-agent

桌面端多 Agent 编码开发助手（Windows 优先）。

- **GUI**：MyGo 原生 UI（纯 Go，GPU 绘制，无 HTML/JS/WebView）
- **Agent 内核**：Eino（ADK 多 Agent 编排 / Graph 工作流）
- **模型**：OpenAI 兼容协议自填（DeepSeek / Qwen / GLM / OpenAI 通用）
- **工具协议**：MCP Go SDK（stdio / HTTP / SSE）
- **语言无关**：任何语言/构建系统的项目都可使用；Go 为首个一等支持（devtools 的 Go 文档/概览/检查工具与 Go 符号索引）。非 Go 项目的构建/测试命令需加入 Shell 白名单（或逐次审批）
- **需求文档**：见 [docs/REQUIREMENTS.md](docs/REQUIREMENTS.md)

## 架构要点

- **主 Agent（Orchestrator）**：常驻编排，制定计划、分派子 Agent；按项目 Agent 列表动态生成 `dispatch_<name>` 工具。
- **子 Agent**：配置随项目走（workspace 内 `.aidog/agents/*.yml`），独立上下文 / skill / MCP / function call / 模型；空工具默认只读。
- **执行上限**：步骤、Token、时间、工具次数、预算、重试六项上限，由 Agent Runtime 统一计数。步骤达到软上限（`max_steps`）时向 Agent 注入收敛提示，超过 2× 硬上限才终止；其余上限超限即终止。
- **项目级配置**：`.aidog/main.yml`（主 Agent 覆盖与项目 `agent_id`）、`mcp_servers.yml`、`skills.yml` 与全局配置在运行时合并，不写回全局。
- **Skill 目录**：自动发现 `~/.agents/skills/<name>/SKILL.md` 与 `<项目>/.aidog/skills/<name>/SKILL.md`（项目目录需信任）；frontmatter 支持 `name` / `description` / `enabled`，正文作为指令；目录来源在设置页只读展示，不写回 YAML。
- **后台 Meta Agent（agent-smith）**：根据失败/中断的任务事件与现有配置，优化或新增项目级 work agent（`.aidog/agents/*.yml`），写操作走审批。
- **上下文前缀稳定**：系统提示词静态前缀在前、动态内容追加在后，保证提示词缓存命中。
- **会话持久化**：会话元数据与消息历史按会话落盘 `%AppData%/ai-dog-agent/sessions/*.json`，关闭软件后线程列表与对话记录可恢复，并在后续轮次回放历史。
- **配置**：设置页提供模型（OpenAI 兼容）、Skills、MCP Server 的可视化编辑；「项目设置」tab 统一编辑项目级子 Agent（`.aidog/agents/*.yml`，含预算与压缩）、主 Agent 覆盖、项目专属 MCP/Skill 与 `.aidog` 信任确认；启用项追加到主 Agent 动态上下文。
- **模型预设**：设置页「添加预设」内置 DeepSeek / 通义千问 / 智谱 GLM / Kimi / 火山方舟 / 硅基流动 / OpenAI 的官方 Base URL 与候选模型（2026-11-27 按官方文档核对），添加后只需填写 API Key；模型 ID 仍可用「检测模型」刷新。
- **代码检索**：tree-sitter 多语言符号索引（Go / TypeScript / TSX / JavaScript / Python / Rust / Java / C / C++ / C# / Kotlin / Swift / Ruby / PHP / Bash）；`search_code` 命中附带所属符号，新增 `search_symbols` 工具；按文件 mtime 增量刷新。
- **devtools**：移植自 [go-dev-mcp](https://github.com/fpt/go-dev-mcp) 的 14 个只读工具（Go/Rust/Python 文档查询、目录树、文件检索、Markdown 标题、Go 包概览与代码检查）；配置中写 `tools: ["devtools"]` 一次启用整组，主 Agent 默认启用。
- **审查面板**：展示工作区相对 HEAD 的 diff，或最近一次已完成任务相对其开始基线的累计 diff；支持复制与导出 .diff。
- **自动修复循环**：`run_fix_loop` 在程序内执行「验证 → fixer 子 Agent 修复 → 重测」，默认最多 3 轮；返回每轮摘要与未解决清单。
- **多工作区**：项目下拉保存最近使用的多个工作区；每个线程绑定创建时的项目，切换线程自动切换工作区（同一时刻仍只操作一个项目）。
- **可观测性**：设置页「可观测性」可选三种输出——关闭 / 写入本地 DuckDB（spans 表）/ 导出 OTLP/HTTP；LLM 调用与工具执行自动生成 span（重启生效）。观测台「追踪」视图可查看最近 trace 与 span 层级。
- **Markdown**：助手回复支持 GFM 表格、代码块、列表（remark-gfm）。

## 开发

DuckDB 使用**动态库模式**（`-tags=duckdb_use_lib`），以便加载 vss 等扩展；
静态预构建库下 `INSTALL vss` 会原生崩溃。

`libs/` 目录（不入仓，可从发布包或 `go-duckdb-demo/libs` 复制）：

- `libs/duckdb-shared-libs-windows-amd64/`：`duckdb.dll` / `duckdb.lib` / `duckdb.h`
- `libs/duckdb-shared-libs-linux-amd64/`：`libduckdb.so` + 头文件
- `libs/duckdb-shared-libs-osx-amd64/`：`libduckdb.dylib` + 头文件

界面是 **MyGo 原生 UI**（`internal/nativeui`，纯 Go 在 GPU 上绘制，不加载 HTML/JS/WebView）：
主窗口 + 独立的观测台窗口；配置见 `mygo.json`，图标为 `resources/icon.png`；
MyGo CLI 以 Go tool 方式固定在 `go.mod`（`go tool mygo`），无需 Node/Bun 前端工具链。

开发与构建：

```powershell
.\run-dev.ps1        # Windows 开发（go tool mygo dev）
.\build-windows.ps1  # Windows 构建（go tool mygo build -skip-installer）
```

```bash
./run-dev.sh         # Linux/macOS 开发
./build.sh           # Linux/macOS 构建
```

构建脚本会设置 `CGO_ENABLED=1`、`CGO_CFLAGS` / `CGO_LDFLAGS`、`GOFLAGS=-tags=duckdb_use_lib`，
并把 DuckDB 共享库复制到 `resources/<platform-arch>/`（MyGo 会把平台资源放到可执行文件同目录；
Windows 下加载器要求 `duckdb.dll` 与 exe 同目录）。`mygo build` 输出到 `build/<os>-<arch>/`。

更换应用图标（需 ImageMagick）：

```powershell
.\convert-logo.ps1 -Svg logo.svg
```

脚本会把 SVG 渲染为 `resources/icon.png`（1024×1024），MyGo 构建时据此生成各平台图标。

运行 Go 命令同样要带 `duckdb_use_lib` 标签（已配置 `GOFLAGS` 时可直接运行）；
否则显式加标签，并设置与构建相同的 CGO 环境：

```bash
go test -tags duckdb_use_lib ./internal/...
```

新增依赖后可运行 `go mod tidy`；它会按模块图保留 `go.duckdb.org/libduckdb/*`（正常现象，`-tags=duckdb_use_lib` 下不参与编译），但不要运行 `go mod vendor`。

## 里程碑

| 里程碑 | 状态 |
|---|---|
| M0 骨架（module/包结构/config/日志/前端布局） | 完成 |
| M1 对话内核（llm 工厂 + Eino ADK Runner + 事件流） | 完成 |
| M2 只读工具 + 项目理解（workspace 隔离 / explorer 子 Agent / go-ast 索引） | 完成 |
| M3 写操作 + 审批（write/edit + 审批卡片 + 备份回滚 API） | 完成 |
| M4 执行与修复（run_shell + go_test/vet/build + 白名单 + 回滚 UI） | 完成 |
| M5 生产化（DuckDB 持久化 + 任务面板 + 断点恢复 + Token 统计 + 模型故障切换） | 完成（OTLP tracing 延后，统计走 DuckDB） |
| M6 多 Agent 运行时（阶段 A–F：身份/模型路由/配置分层/Runtime 上限/work agent/动态分派/任务状态机/agent 私聊/agent-smith/上下文压缩/项目配置信任/可靠性收口） | 完成 |
