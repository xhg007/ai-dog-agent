package nativeui

import (
	"strings"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// helpMarkdown 是设置页「帮助」分区的使用说明书（Markdown 文档）。
var helpMarkdown = strings.Join([]string{
	"# 帮助 · 使用说明",
	"",
	"本页为 ai-dog-agent 的使用说明书；设置页各分区只保留操作项，详细说明集中在这里。",
	"",
	"## 快速开始",
	"",
	"- 左侧栏可在「项目 / 最近 / 任务 / 文件」四个视图间切换。",
	"- 顶部「＋ 新建会话」（或 `Ctrl/Cmd+N`、`Alt+N`）开始新会话；输入需求后按 `Enter` 发送。",
	"- Agent 会读取、编辑当前工作区文件；写操作与需要执行的命令会弹出审批卡片，可选择「批准」「批准并记住」或「拒绝」。",
	"- 运行中可随时点击「中断」或输入 `/stop` 停止当前运行。",
	"- 右侧「审查」面板展示工作区相对 HEAD 的未提交 diff，支持复制与导出 `.diff`。",
	"- 左侧栏「任务」页可查看各任务的累计变更（Diff）、事件流，并对失败/取消任务断点恢复或触发优化；「文件」页顶部展示工作区变更文件（A/M/D、增删行数与回滚），下方为项目目录树。",
	"- **文件面板交互**：条目右键菜单提供「复制路径」「打开系统文件管理器」「加入 AI 对话框」（插入 `@相对路径` 引用）；左键单击选中（目录同时展开/折叠），左键双击文件打开独立预览窗口，支持关键词搜索过滤（空格分隔多词，全部匹配）。",
	"- 切换会话线程时会自动切换到该线程绑定的项目；工作区可在左侧「＋」选择新项目目录。",
	"",
	"## 对话输入",
	"",
	"- **@ 引用**：输入 `@` 后按名称搜索工作区文件与目录，选中后插入 `@相对路径`，可让 Agent 读取对应内容。",
	"- **斜杠命令**：`/help` 显示命令帮助，`/new` 或 `/clear` 新建会话，`/settings` 打开设置，`/stop` 中断运行，`/explore` 分析当前项目结构，`/fix` 运行验证并自动修复，`/review` 审查未提交变更，`/agents` 自动配置项目子 Agent，`/init` 初始化当前项目的 Agent 配置（`.aidog/`）。输入 `/` 可弹出补全。",
	"- **附件**：输入区「附件」按钮可选择本地图片（png / jpg / jpeg / gif / webp）或文本/代码文档（txt、md、json、go 等常见文本格式），单条消息最多 10 个附件；图片单张不超过 10 MB，随消息以多模态输入传给模型（需要模型支持视觉输入）；文本单文件不超过 256 KB，内容随用户消息附带送入模型（超长自动截断）。",
	"- **模型切换**：输入框下方模型下拉可切换当前模型（下一轮生效）；Agent 执行中发送按钮变为「中断」。",
	"- **文本工具调用**：模型正文里直接输出的 `<tool_call>…</tool_call>` 文本会被解析为可折叠的「文本调用 · 未执行」卡片，仅作展示、不会被执行。",
	"- **数学公式**：Markdown 支持 `$...$` / `\\(...\\)` 行内公式与 `$$...$$` / `\\[...\\]` 块级公式（TeX 语法，按系统数学字体排版，如 `\\frac`、`\\sqrt`、上下标、矩阵与 `aligned` 环境）。",
	"- **图表与思维导图**：`mermaid` 代码块按首行关键字渲染为图：`pie` 饼图、`erDiagram` ER 图、`mindmap` 思维导图；`mindmap` 代码块也可直接写缩进大纲（首行为中心主题，缩进或列表层级为分支，也可写 Mermaid `mindmap` 文本）；分支可折叠、节点可点击选中。",
	"",
	"## 模型与供应商",
	"",
	"- 一个供应商 = 一个 OpenAI 兼容端点（Base URL / API Key），其下可挂多个模型，密钥只需填写一次。",
	"- **添加预设**：内置 DeepSeek、阿里云百炼（通义千问）、智谱 GLM、Kimi、火山方舟（豆包）、硅基流动、OpenAI 的官方 Base URL 与候选模型（2026-11-27 按官方文档核对）；添加后填写 API Key 并保存即可。",
	"- **检测模型**：请求供应商的 `/models` 接口，勾选后批量添加可用模型。",
	"- **设为当前**：立即切换当前模型；其它字段修改需点右下角「保存」，保存后对当前会话下一轮生效。",
	"- 模型字段：显示名、Model ID、输入/输出单价（元/1M tokens，用于成本统计）、上下文窗口（0 = 未配置，按 32k 估算）、超时（秒，0 = 默认 300 秒）、发送 agent_id（部分严格端点可关闭）。",
	"- 旧式「未归属供应商的模型」自带 Base URL / API Key，仍可使用，建议归入某个供应商统一管理。",
	"",
	"## Skills（可复用指令包）",
	"",
	"- 启用的 Skill 会追加到主 Agent 的动态上下文尾部（不破坏提示词缓存前缀）；保存后对当前会话下一轮生效。",
	"- 来自目录（如用户级 skills 目录）的 Skill 为只读来源，不能在界面中编辑，仅可启用或停用。",
	"",
	"## MCP Server（外部工具）",
	"",
	"- 支持 stdio 与 HTTP/SSE 远程连接；已启用的 Server 在新建会话或配置变更后连接。",
	"- 工具以 `mcp_<server>_<tool>` 暴露给主 Agent；默认每次调用需审批（可「批准并记住」）。",
	"- 「只读工具免审批」仅对服务器声明 `readOnlyHint=true` 的工具跳过审批，默认关闭——该注解来自服务器，不可完全信任。",
	"",
	"## 项目设置（.aidog）",
	"",
	"- 项目级配置位于 `<项目>/.aidog`（`main.yml`、`mcp_servers.yml`、`skills.yml`、`agents/*.yml`）；加载前需要确认信任，高危配置会被自动拉黑。",
	"- 输入 `/init` 可为当前已打开的项目初始化 `.aidog/` 配置骨架（`main.yml` 含项目 agent_id、`mcp_servers.yml`、`skills.yml` 与 `agents/` 目录）；已有文件不会被覆盖。",
	"- 每个项目 Agent 对应 `.aidog/agents/` 下的一个 `.yml` 文件，字段：agent_id（自动生成固化，唯一不变）、name、description、system_prompt、model、tools、skills、mcp_servers、max_turns、budget、context。",
	"- **主 Agent 覆盖**（`.aidog/main.yml`）可覆盖模型、工具、Skills、MCP Servers 与执行预算（0 = 按模型上下文窗口自动）。",
	"- **自动优化 Agent**（agent-smith）在任务失败/取消后自动运行以优化项目 Agent 配置，写配置仍需审批；也可点击「优化 Agent」手动触发。",
	"- 项目设置页的「保存」会一并提交项目配置、project agent 定义与全局「自动优化 Agent」开关。",
	"",
	"## 安全与白名单",
	"",
	"- `run_shell` 白名单内的命令免审批直接执行；白名单外命令需用户批准。",
	"- 其他语言（如 node / python / cargo / mvn）把对应构建、测试命令加入白名单即可免审批；未加入则逐次审批。",
	"- `go` 仅放行 `build` / `test` / `vet` / `fmt` / `version`；`git` 仅放行 `status` / `diff` / `log` / `show` 与 `branch` 的列分支形式（如 `branch -a`）；`branch -D/-m`、`push`、`commit`、`reset` 等写操作一律需审批（不受白名单影响）。",
	"- 白名单为空时所有 `run_shell` 命令都需审批；保存后对当前会话下一轮生效。",
	"",
	"## 可观测性与用量",
	"",
	"- LLM 调用与工具执行会生成 span：可写入本地 SQLite（`stats.db` 的 `spans` 表）、导出到 OTLP/HTTP collector，或关闭；修改后需重启应用生效。",
	"- 左侧栏「观测台」打开 Agent 协作观测台：实时协作拓扑、事件流（支持暂停/恢复自动滚动）、任务栏与追踪视图（trace / span 层级）。",
	"- 「用量」按日汇总近 30 天每次 LLM 调用的输入/输出 tokens 与成本（元/1M tokens 单价折算）；成本随模型设置中的单价实时折算，历史记录不改写。",
	"",
	"## 外观与界面",
	"",
	"- **主题**（深色 / 浅色 / 跟随系统）立即生效并保存到界面偏好。",
	"- **窗口材质**（Mica、亚克力、侧栏玻璃、Liquid Glass）需要桌面环境支持（Windows 11 Mica/Acrylic、macOS 材质）；部分场景从「关闭」切换到材质需重启应用生效。",
	"- 界面为原生 GPU 绘制：启用窗口材质时主内容区背景变透明以透出系统模糊材质；未启用时使用主题背景色。",
	"- 窗口最小尺寸 1120×700；侧栏宽度可拖拽（220–420）、主内容区最小 560、审查栏 300–640；拖拽后的分隔栏宽度与侧栏/审查栏开合状态保存在 `ui.json`。",
	"",
	"## 集成终端",
	"",
	"- 对话页标题栏「终端」打开集成终端（MyGo terminal 插件，Ghostty libghostty-vt 模拟器），启动系统默认 shell（Windows 为 PowerShell），工作目录跟随当前工作区。",
	"- 「重启终端」重新启动 shell；切换工作区时会自动在新目录重启终端会话。",
	"",
	"## 系统托盘与任务通知",
	"",
	"- 关闭主窗口时隐藏到系统托盘；点击托盘图标可重新显示并聚焦主窗口，右键菜单包含显示主窗口、新建会话、设置、退出。",
	"- 任务完成或失败时，如果主窗口未聚焦（或不可见 / 最小化），会发送系统通知；点击通知恢复主窗口并切换到对应会话；回到窗口时会清除已看过的通知。用户主动中断不发送通知。",
	"",
	"## 文件浏览器",
	"",
	"- 左侧栏「文件」视图浏览当前项目目录树（按需懒加载，自动跳过 `.git` / `node_modules` / `dist` / `vendor` 等忽略目录）。",
	"- 点击目录可展开/折叠；点击文件将 `@相对路径` 插入对话输入框；点击「刷新」重新加载根目录。",
	"",
	"## 快捷键",
	"",
	"| 快捷键 | 功能 |",
	"| --- | --- |",
	"| Ctrl/Cmd+N 或 Alt+N | 新建会话 |",
	"| Ctrl/Cmd+, | 打开/关闭设置 |",
	"| Ctrl/Cmd+K | 聚焦搜索框（自动展开侧栏） |",
	"| Esc | 关闭设置页（有未保存修改时确认） |",
	"| ↑ / ↓ | 补全面板选择 |",
	"| Enter / Tab | 确认补全（对话输入框中 Enter 发送） |",
	"| Shift+Enter | 输入框内换行 |",
	"",
	"## 数据与日志",
	"",
	"- 配置目录：`%AppData%/ai-dog-agent`（Windows）或系统用户配置目录下的 `ai-dog-agent`。",
	"- 主要文件：`config.yml`（全局配置：供应商 / 模型 / Skills / MCP / 白名单 / 可观测性等）、`ui.json`（界面偏好）、`stats.db`（SQLite 统计与追踪库）、`sessions/`（会话历史）、`logs/app.log`（运行日志）。",
}, "\n")

// helpMarkdownOptions 帮助页 Markdown 渲染选项。
var helpMarkdownOptions = markdown.Options{PreserveLineBreaks: true}

func init() {
	enableMath(&helpMarkdownOptions)
	enableMindmap(&helpMarkdownOptions)
}

// helpTab 设置页「帮助」：以 Markdown 文档展示使用说明书。
func (s *settingsState) helpTab() {
	ui.Column().Style(sty.Gap(8)).Children(func() {
		markdown.View(helpMarkdown, &helpMarkdownOptions)
	})
}
