# ai-dog-agent

桌面端多 Agent 编码开发助手（Windows 优先），技术栈为 MyGo 原生 UI（纯 Go，GPU 绘制）、Eino ADK 与 SQLite。

## Project

- Go module：`ai-dog-agent`（`go.mod` 要求 Go 1.27.3；MyGo CLI 通过 `go tool mygo` 使用）
- 入口：`main.go`（MyGo 原生窗口与各 Service 装配，`mygo.App.WhenReady` 启动原生 UI）
- 界面：`internal/nativeui`，MyGo 原生 UI（`github.com/egoist/mygo/ui`，纯 Go 视图与信号，无 HTML/TS/WebView）
- 配置与资源：`mygo.json`（应用名/版本/输出目录），`resources/icon.png`（图标），`resources/<os>-<arch>/`（平台共享库）
- 详细架构见 `README.md`、`docs/REQUIREMENTS.md` 与 `CODEGRAPH.md`；`docs/superpowers/` 为迁移前历史归档（Wails / React / DuckDB 描述不代表现状）
- 代码导航索引：`CODEGRAPH.md`（分层依赖、模块职责、关键数据流与速查表；包结构或职责变化时同步更新）

## Commands

- Windows 开发：`.\run-dev.ps1`（内部 `go tool mygo dev`）
- Windows 构建：`.\build-windows.ps1`（`go tool mygo build -skip-installer`）
- Linux/macOS 开发：`./run-dev.sh`；构建：`./build.sh`
- Go 测试：`CGO_ENABLED=1 go test ./internal/...`
- 数据持久化为本地 SQLite（`modernc.org/sqlite`，统计库 `stats.db`），无需 `-tags=duckdb_use_lib`；go-tree-sitter 依赖 cgo，构建/测试需 `CGO_ENABLED=1` 与 C 编译器；不要运行 `go mod vendor`
- 构建脚本会设置 `CGO_ENABLED=1`；MyGo CLI 会把界面所需的本地库（如 libghostty-vt）随应用打包
- 更换应用图标：`.\convert-logo.ps1 -Svg logo.svg`（需 ImageMagick，输出 `resources/icon.png`）
- 写完代码静态分析：`.\optimize-go.ps1`（gofmt / gopls quickfix / go fix / go vet / staticcheck，只输出建议不改写文件）
- 发布：推送与 `mygo.json` 中 `version` 一致的标签（`v0.2.0` 或 `0.2.0`），GitHub Actions 自动多平台打包并创建 Release（`.github/workflows/release.yml`）

## Architecture

- `main.go`：装配 config / workspace / eventbus / approval / task / store / telemetry / mcp 与各 Service，在 `WhenReady` 中启动原生 UI
- `internal/nativeui`：原生 UI 应用层（`App` 状态 / 事件桥 / Split 布局 / 侧边栏 / 对话框 / `ui.json` 界面偏好），`thread.go` 对话与审批、`tasks.go` 任务面板、`review.go` 审查面板、`settings.go` 设置页（含外观主题/材质）、`observability.go` 观测台窗口、`terminal.go` 集成终端（MyGo terminal 插件，libghostty-vt）、`presets.go` 模型预设；子包 `mindmap`（思维导图）、`texmath`（TeX 公式排版）
- `internal/agent`：`ChatService` 会话与事件流、Eino ADK 多 Agent 编排、runtime 执行上限、子 Agent 分派（`dispatch_*`），以及 `registry` / `smith` / `compress` / `recovery` / `fixer`
- `internal/agentspec`：读写项目级子 Agent 配置（`<workspace>/.aidog/agents/*.yml`）
- `internal/tools`：内置工具集（fs、fs_write、shell、search、git、devtools、taskdiff）；`internal/approval` 负责写操作审批
- `internal/config` / `internal/workspace` / `internal/skills` / `internal/mcp`：配置分层与项目级合并、工作区路径安全、SKILL.md 发现、外部 MCP Server 连接
- `internal/task` / `internal/store`（SQLite 持久化、spans）/ `internal/telemetry`：任务状态机、用量与追踪、OTLP 导出
- `internal/service`：UI ↔ 业务桥接层（config / workspace / approval / question / mcp / task / observability），UI 只经它调用业务
- `internal/eventbus`：Agent → UI 唯一事件通道（流式增量、任务状态、审批/提问卡片等事件集中定义）；`internal/question`：Agent 向用户提问（`ask_user` 工具后端）
- `internal/indexer`（含 `treesitter`）/ `internal/devtools` / `internal/llm` / `internal/prompts`：代码符号索引、只读开发工具、OpenAI 兼容模型工厂、提示词模板
- `internal/fileicons`（VS Code 图标主题）/ `internal/logging` / `internal/winproc`（Windows 子进程无控制台窗口）

## Conventions

- 注释、日志与错误信息使用中文；日志用 `log/slog`；错误用 `fmt.Errorf("...: %w", err)` 包装
- `main` 中仅调用 `run()` 并集中 `log.Fatal`；其余逻辑通过返回 error 处理，避免 `os.Exit` 跳过 defer 导致 DB / MCP 子进程未关闭
- 测试使用标准库 `testing`，与源码同包（`*_test.go`，多个包含 `regression_test.go`），测试名与注释多为中文并描述意图
- 原生 UI 信号只在主线程读写：后台 goroutine 通过 `a.post(fn)`（`ui.Context.Post`）回到主线程更新状态；事件由 `eventbus.Bus.SetSink` 注入 UI 接收器
- 项目级配置写入 `<workspace>/.aidog/`（`.aidog/main.yml`、`mcp_servers.yml`、`skills.yml`、`agents/*.yml`），不写回全局配置
- 子 Agent 默认只读；写操作与 Shell 经统一安全层与审批
- 包结构或模块职责变化后，同步更新 `CODEGRAPH.md` 的导航与速查表

## Notes

- 全局数据目录：`%AppData%/ai-dog-agent/`（`config.yml`、`logs/`、`sessions/`、`backups/`、`stats.db`、`ui.json`）
- 每个线程绑定创建时的项目，切换线程自动切换工作区（同一时刻仍只操作一个项目）
- 事件类型与任务状态枚举集中定义在 `internal/eventbus/eventbus.go` 与 `internal/store/store.go`；新增事件需同步 `nativeui/app.go` 的 `applyEvent` 接收器
