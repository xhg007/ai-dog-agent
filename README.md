# ai-dog-agent

桌面端多 Agent 编码开发助手（Windows 优先），技术栈：**MyGo 原生 UI（纯 Go，GPU 绘制）** + **Eino ADK** + **SQLite**。

- **GUI**：MyGo 原生 UI（`github.com/egoist/mygo/ui`，纯 Go 视图与信号，无 HTML/JS/WebView）
- **Agent 内核**：Eino ADK 多 Agent 编排；主 Agent（Orchestrator）+ 内置 explorer + 项目级 work agent + 后台 agent-smith
- **模型**：OpenAI 兼容协议自填（DeepSeek / 通义千问 / 智谱 GLM / Kimi / 火山方舟 / 硅基流动 / OpenAI 等），多模型故障切换
- **工具协议**：MCP Go SDK（stdio / HTTP / SSE）
- **持久化**：本地 SQLite（`modernc.org/sqlite`，`%AppData%/ai-dog-agent/stats.db`），无 DuckDB 依赖
- **语言无关**：任何语言/构建系统的项目都可使用；Go 为首个一等支持（devtools 的 Go 文档/概览/检查与 Go 符号索引）
- **需求文档**：见 [docs/REQUIREMENTS.md](docs/REQUIREMENTS.md)；代码导航见 [CODEGRAPH.md](CODEGRAPH.md)

## 特性概览

- **多 Agent 协作**
  - 主 Agent 常驻编排，按项目 Agent 列表动态生成 `dispatch_<name>` 工具，并可用 `update_plan` 展示计划、`ask_user` 向用户提问。
  - 内置 explorer 子 Agent（只读，独立上下文）负责项目探索；项目级 work agent 配置随项目走（`<workspace>/.aidog/agents/*.yml`），独立上下文 / Skill / MCP / 模型 / 预算。
  - `send_message` 支持同会话子 Agent 私聊（带深度限制，防循环）；`run_fix_loop` 提供「验证 → fixer 修复 → 重测」自动修复循环（默认 3 轮）。
- **执行上限与预算控制**（`internal/agent/runtime.go`）
  - 步骤、Token、工具调用、时长、成本、重试六项上限；步骤达到软上限注入收敛提示，硬上限才终止。
  - 子 Agent 单次运行使用独立 `AgentBudget`（默认 12 步 / 30 次工具调用），不占用主 Agent 配额；主 Agent 与子 Agent 的工具调用达到 60% / 85% 时分别注入预算收敛提示。
  - 只读工具结果去重（`toolguard.go`）：相同参数的只读调用直接复用缓存，写操作清空缓存，失败结果不缓存。
  - `search_code` 无命中时返回正则 / glob / `search_symbols` 纠错建议；explorer 提示词内置工具使用纪律（禁止重复检索、优先符号检索、预算过半收敛）。
- **内置工具**
  - 只读：`read_file`、`list_files`、`search_code`、`search_symbols`、`git_diff`、`git_status`。
  - 写操作：`write_file`、`edit_file`（审批门 + 自动备份 + 回滚）。
  - 执行：`run_shell`（Shell 白名单内免审批，白名单外审批）、`run_fix_loop`。
  - devtools：14 个只读工具（Go/Rust/Python 文档查询、目录树、文件检索、Markdown 标题、Go 包概览与静态检查），配置中写 `tools: ["devtools"]` 一次启用整组，主 Agent 默认启用。
- **配置分层与项目信任**
  - 全局 `%AppData%/ai-dog-agent/config.yml` 与项目级 `.aidog/main.yml`、`mcp_servers.yml`、`skills.yml`、`agents/*.yml` 运行时合并，不写回全局；首次使用项目需确认信任。
  - Skill 自动发现 `~/.agents/skills/<name>/SKILL.md` 与 `<项目>/.aidog/skills/<name>/SKILL.md`。
  - 模型预设内置各供应商官方 Base URL 与候选模型，填写 API Key 即可使用；支持「检测模型」刷新模型列表。
- **原生 UI 能力**（`internal/nativeui`）
  - 会话线程（事件流、审批卡片、工具调用展示、排队消息、@引用、图片附件）、任务面板、审查面板（工作区 diff / 任务累计 diff、回滚）、文件面板（懒加载、文件预览、语法高亮、VS Code 图标主题）、集成终端（libghostty-vt）、设置页（模型 / Skills / MCP / 项目 / 外观主题与材质）、观测台窗口（trace / span 层级）。
  - Markdown 扩展：GFM 表格、代码块、mermaid 图表、思维导图、TeX 数学公式。
- **上下文与可观测性**
  - 上下文压缩（超过窗口阈值时摘要早期消息、保留最近轮，压缩计入预算）；会话与工具检查点落盘可恢复。
  - LLM 与工具调用自动生成 span：关闭 / 写入 SQLite / 导出 OTLP/HTTP 三种模式；任务事件、Token 用量与成本按 Agent / 模型归因。
  - 后台 agent-smith：任务失败/中断后分析事件并提议优化项目级子 Agent 配置（写配置走审批 + 自动备份）。
- **代码索引**：tree-sitter 多语言符号索引（Go / TypeScript / TSX / JavaScript / Python / Rust / Java / C / C++ / C# / Kotlin / Swift / Ruby / PHP / Bash），`search_code` 命中附带所属符号，`search_symbols` 跨语言检索；按文件 mtime 增量刷新。
- **多工作区**：项目下拉保存最近使用的多个工作区；每个线程绑定创建时的项目，切换线程自动切换工作区（同一时刻仍只操作一个项目）。

## 界面截图

### 主界面与侧边栏

| 最近会话 | 项目 |
|---|---|
| ![最近会话](docs/imags/最近.png) | ![项目](docs/imags/项目.png) |

| 文件面板 | 任务面板 |
|---|---|
| ![文件面板](docs/imags/文件.png) | ![任务面板](docs/imags/任务.png) |

### 集成终端

![集成终端](docs/imags/终端.png)

### 设置页

| 模型与预设 | 技能 |
|---|---|
| ![模型设置](docs/imags/设置.png) | ![技能](docs/imags/技能.png) |

| MCP | 项目设置 |
|---|---|
| ![MCP](docs/imags/mcp.png) | ![项目设置](docs/imags/项目设置.png) |

| 安全（Shell 白名单） | 外观 |
|---|---|
| ![安全](docs/imags/安全.png) | ![外观](docs/imags/外观.png) |

| 可观测性 | 用量 |
|---|---|
| ![可观测性](docs/imags/可观测性.png) | ![用量](docs/imags/用量.png) |

### 帮助

![帮助](docs/imags/帮助.png)

### 观测台

| Agent 协作观测台 | 追踪 |
|---|---|
| ![观测](docs/imags/观测.png) | ![追踪](docs/imags/追踪.png) |

## 开发

环境要求：Go 1.27.3（`go.mod` 要求）、C 编译器（go-tree-sitter 需要 cgo；Windows 可用 MSYS2 MinGW gcc）。

```powershell
.\run-dev.ps1        # Windows 开发（go tool mygo dev）
.\build-windows.ps1  # Windows 构建（go tool mygo build -skip-installer）
```

```bash
./run-dev.sh         # Linux/macOS 开发
./build.sh           # Linux/macOS 构建
```

- 构建脚本会设置 `CGO_ENABLED=1`；`mygo build` 输出到 `build/<os>-<arch>/`，MyGo CLI 会打包界面所需本地库（如 libghostty-vt）。
- 运行测试：`CGO_ENABLED=1 go test ./internal/...`。
- 写完代码静态分析：`.\optimize-go.ps1`（gofmt / gopls quickfix / go fix / go vet / staticcheck，只输出建议不改写文件）。
- **不要运行 `go mod vendor`**：vendor 不包含 tree-sitter 的 C 头文件，会导致构建报 `tree_sitter/parser.h: No such file or directory`。若本地存在旧的 `vendor/` 目录，请删除它（或设置 `GOFLAGS=-mod=mod`）。
- 更换应用图标：`.\convert-logo.ps1 -Svg logo.svg`（需 ImageMagick，输出 `resources/icon.png`）。
- 配置 / 资源：`mygo.json`（应用名、标识、版本、输出目录）、`resources/icon.png`、`resources/<os>-<arch>/`（平台共享库）。

## 发布

发布由 GitHub Actions 自动完成（`.github/workflows/release.yml`）：

1. 修改 `mygo.json` 中的 `version`；
2. 推送与版本一致的标签（`v0.2.0` 或 `0.2.0` 均可）：

```bash
git tag v0.2.0
git push origin v0.2.0
```

工作流会并行打包并自动创建 GitHub Release：

| 平台 | 产物 |
|---|---|
| Windows | `ai-dog-agent-setup-<version>-amd64.exe` |
| Linux | `ai-dog-agent-<version>-linux-amd64.tar.gz`、`.deb`、`.rpm` |
| macOS | `ai-dog-agent-<version>-<arch>.dmg`（按 runner 架构） |

也可在 Actions 页面手动触发 `workflow_dispatch` 并填写标签；标签与 `mygo.json` 的 `version` 不一致时发布任务会失败。

## 文档导航

- [docs/REQUIREMENTS.md](docs/REQUIREMENTS.md)：当前需求与架构说明（与实现同步）
- [CODEGRAPH.md](CODEGRAPH.md)：代码导航图（分层依赖、模块职责、关键数据流与速查表）
- [AGENTS.md](AGENTS.md)：协作约定、命令与架构速览
- [docs/README.md](docs/README.md)：文档索引；`docs/superpowers/` 为迁移前的历史设计归档
