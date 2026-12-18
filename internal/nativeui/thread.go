package nativeui

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"ai-dog-agent/internal/agent"
	"ai-dog-agent/internal/config"
	"ai-dog-agent/internal/eventbus"
)

// uiMsg 是对话区的一条消息；流式文本与展开状态放在各自信号里，只重绘变化的行。
type uiMsg struct {
	id      int
	role    string // user | assistant | error | tool | system | agent
	content *ui.Signal[string]
	done    *ui.Signal[bool]
	tool    string
	input   string // 工具调用入参（JSON 文本）
	running *ui.Signal[bool]
	open    *ui.Signal[bool]
	agent   *eventbus.AgentMessageData
	// attachments 用户消息附带的本地附件路径（图片或文本文件）。
	attachments []string
	// copied 是复制按钮的「已复制」反馈状态（惰性创建）。
	copied *ui.Signal[bool]
	// 工具调用耗时与失败状态（用于 trace 风格卡片；零值表示未知）。
	startedAt time.Time
	endedAt   time.Time
	failed    bool
	// tcOpen 是正文中文本形式工具调用卡片的展开状态（按调用序号）。
	tcOpen map[int]*ui.Signal[bool]
}

// copiedSignal 返回该消息复制成功的反馈信号（惰性创建）。
func (m *uiMsg) copiedSignal() *ui.Signal[bool] {
	if m.copied == nil {
		m.copied = ui.NewSignal(false)
	}
	return m.copied
}

// toolElapsed 返回工具调用的耗时（开始与结束都已知时）。
func (m *uiMsg) toolElapsed() time.Duration {
	if m.startedAt.IsZero() || m.endedAt.IsZero() {
		return 0
	}
	if d := m.endedAt.Sub(m.startedAt); d > 0 {
		return d
	}
	return 0
}

// toolCallOpen 返回正文第 idx 个文本工具调用卡片的展开信号（惰性创建）。
func (m *uiMsg) toolCallOpen(idx int) *ui.Signal[bool] {
	if m.tcOpen == nil {
		m.tcOpen = map[int]*ui.Signal[bool]{}
	}
	sig, ok := m.tcOpen[idx]
	if !ok {
		sig = ui.NewSignal(false)
		m.tcOpen[idx] = sig
	}
	return sig
}

type usageInfo struct {
	PromptTokens     int64
	CompletionTokens int64
	TotalTokens      int64
}

type agentActivity struct {
	Key   string
	Name  string
	State string
	Since int64 // 开始时间（Unix 毫秒），用于显示耗时
}

type slashCommand struct {
	Name   string
	Desc   string
	Kind   string // action | insert
	Action string // help | new | settings | stop | agents
	Text   string
}

var slashCommands = []slashCommand{
	{Name: "help", Desc: "显示命令与快捷键帮助", Kind: "action", Action: "help"},
	{Name: "new", Desc: "新建会话", Kind: "action", Action: "new"},
	{Name: "clear", Desc: "清空当前对话（新建会话）", Kind: "action", Action: "new"},
	{Name: "settings", Desc: "打开设置", Kind: "action", Action: "settings"},
	{Name: "stop", Desc: "中断当前运行", Kind: "action", Action: "stop"},
	{Name: "explore", Desc: "分析当前项目结构", Kind: "insert", Text: "请分析一下当前项目的结构、依赖、入口与关键模块。"},
	{Name: "fix", Desc: "运行验证并自动修复", Kind: "insert", Text: "请运行项目验证；如果失败，用 run_fix_loop 自动修复并重测。"},
	{Name: "review", Desc: "审查工作区未提交变更", Kind: "insert", Text: "请审查当前工作区的未提交变更，指出风险和需要修改的地方。"},
	{Name: "agents", Desc: "自动配置项目子 Agent（生成/修改 .aidog/agents/*.yml）", Kind: "action", Action: "agents"},
	{Name: "init", Desc: "初始化当前项目的 Agent 配置（.aidog/）", Kind: "action", Action: "init"},
}

const helpText = `可用命令：
  /help      显示本帮助
  /new       新建会话
  /clear     清空当前对话（新建会话）
  /settings  打开设置
  /stop      中断当前运行
  /explore   分析当前项目结构
  /fix       运行验证并自动修复
  /review    审查工作区未提交变更
  /agents    自动配置项目子 Agent（生成/修改 .aidog/agents/*.yml）
  /init      初始化当前项目的 Agent 配置（.aidog/）

输入 @ 可引用工作区文件或目录；输入 / 可执行命令。`

type pickerItem struct {
	Path    string
	IsDir   bool
	Label   string
	Desc    string
	Command *slashCommand
}

// threadState 当前活动会话的对话页状态。
type threadState struct {
	app *App
	id  string

	msgs               *ui.Signal[[]*uiMsg]
	input              *ui.Signal[string]
	running            *ui.Signal[bool]
	awaiting           *ui.Signal[bool]
	streaming          *ui.Signal[bool]
	usage              *ui.Signal[usageInfo]
	cost               *ui.Signal[float64]
	modelName          *ui.Signal[string]
	modelChoice        *ui.Signal[string]
	activeModel        *ui.Signal[string]
	models             *ui.Signal[[]config.ModelConfig]
	agentID            *ui.Signal[string]
	threadTitle        *ui.Signal[string]
	activeAgents       *ui.Signal[[]agentActivity]
	picker             *ui.Signal[[]pickerItem]
	pickerKind         *ui.Signal[string]
	pickerIndex        *ui.Signal[int]
	pendingAttachments *ui.Signal[[]string]

	// 输入区交互状态：模型选择面板开合、搜索词与输入框聚焦。
	modelPickerOpen *ui.Signal[bool]
	modelQuery      *ui.Signal[string]
	composerFocused *ui.Signal[bool]

	// 运行中排队消息与折叠状态。
	queue       *ui.Signal[[]queuedMsg]
	queueFolded *ui.Signal[bool]

	// 当前任务的执行计划（由 update_plan 工具通过 plan_update 事件推送）。
	planTitle    *ui.Signal[string]
	planSteps    *ui.Signal[[]planStep]
	planShowDone *ui.Signal[bool]

	nextID      int
	list        *ui.ListElement[*uiMsg, int]
	inputEl     *ui.TextAreaElement
	md          markdown.Options
	pickerStart int
	pickerQuery string

	atBottom     *ui.Signal[bool]
	bottomGen    int
	agentTick    *ui.Signal[int64]
	agentTicking bool
}

func newThreadState(a *App) *threadState {
	t := &threadState{
		app:                a,
		msgs:               ui.NewSignalFunc[[]*uiMsg](nil, nil),
		input:              ui.NewSignal(""),
		running:            ui.NewSignal(false),
		awaiting:           ui.NewSignal(false),
		streaming:          ui.NewSignal(false),
		usage:              ui.NewSignal(usageInfo{}),
		cost:               ui.NewSignal(0.0),
		modelName:          ui.NewSignal(""),
		modelChoice:        ui.NewSignal(""),
		activeModel:        ui.NewSignal(""),
		models:             ui.NewSignalFunc[[]config.ModelConfig](nil, nil),
		agentID:            ui.NewSignal(""),
		threadTitle:        ui.NewSignal(""),
		activeAgents:       ui.NewSignalFunc[[]agentActivity](nil, nil),
		picker:             ui.NewSignalFunc[[]pickerItem](nil, nil),
		pickerKind:         ui.NewSignal(""),
		pickerIndex:        ui.NewSignal(0),
		pendingAttachments: ui.NewSignalFunc[[]string](nil, nil),
		atBottom:           ui.NewSignal(true),
		agentTick:          ui.NewSignal(time.Now().UnixMilli()),

		modelPickerOpen: ui.NewSignal(false),
		modelQuery:      ui.NewSignal(""),
		composerFocused: ui.NewSignal(false),

		queue:       ui.NewSignalFunc[[]queuedMsg](nil, nil),
		queueFolded: ui.NewSignal(false),

		planTitle:    ui.NewSignal(""),
		planSteps:    ui.NewSignalFunc[[]planStep](nil, nil),
		planShowDone: ui.NewSignal(false),
	}
	t.md.PreserveLineBreaks = true
	enableMath(&t.md)
	enableMindmap(&t.md)
	return t
}

// refreshModels 从配置重新载入模型列表与当前激活模型。
func (t *threadState) refreshModels() {
	c := t.app.deps.Config.GetConfig()
	t.models.Set(c.Models)
	t.activeModel.Set(c.ActiveModelID)
	t.modelName.Set("")
	for _, m := range c.Models {
		if m.ID == c.ActiveModelID {
			t.modelName.Set(m.Name)
			t.modelChoice.Set(modelDisplayLabel(m))
			return
		}
	}
}

func modelDisplayLabel(m config.ModelConfig) string {
	if m.Name == "" || m.Name == m.Model {
		return m.Model
	}
	return m.Name + " · " + m.Model
}

// load 切换当前会话：清空并载入该会话的持久化消息。
func (t *threadState) load(id string) {
	t.id = id
	t.nextID = 0
	t.msgs.Set(nil)
	t.usage.Set(usageInfo{})
	t.cost.Set(0)
	t.modelName.Set("")
	t.agentID.Set("")
	t.threadTitle.Set("")
	t.running.Set(false)
	t.awaiting.Set(false)
	t.streaming.Set(false)
	t.activeAgents.Set(nil)
	t.atBottom.Set(true)
	t.clearPicker()
	t.pendingAttachments.Set(nil)
	t.modelPickerOpen.Set(false)
	t.modelQuery.Set("")
	t.queue.Set(nil)
	t.queueFolded.Set(false)
	t.planTitle.Set("")
	t.planSteps.Set(nil)
	t.planShowDone.Set(false)
	if id == "" {
		return
	}
	// 后端仍在执行该会话时恢复「执行中」状态
	for _, th := range t.app.threads.Peek() {
		if th.ID == id && th.Running {
			t.running.Set(true)
			t.awaiting.Set(true)
		}
	}
	hist := t.app.deps.Chats.GetMessages(id)
	if len(hist) == 0 {
		return
	}
	msgs := make([]*uiMsg, 0, len(hist))
	for _, sm := range hist {
		t.nextID++
		m := &uiMsg{
			id:          t.nextID,
			role:        sm.Role,
			content:     ui.NewSignal(sm.Content),
			done:        ui.NewSignal(true),
			tool:        sm.Tool,
			attachments: append(append([]string(nil), sm.Images...), sm.Attachments...),
		}
		if sm.Role == "tool" {
			m.running = ui.NewSignal(false)
			m.open = ui.NewSignal(false)
		}
		msgs = append(msgs, m)
	}
	t.msgs.Set(msgs)
	t.app.post(func() { t.scrollEnd() })
}

func simpleMsg(role, content string) *uiMsg {
	m := &uiMsg{role: role, content: ui.NewSignal(content), done: ui.NewSignal(true)}
	if role == "tool" {
		m.running = ui.NewSignal(false)
		m.open = ui.NewSignal(false)
	}
	return m
}

// appendMsg 追加一条消息到当前会话。
func (t *threadState) appendMsg(m *uiMsg) {
	t.nextID++
	m.id = t.nextID
	if m.content == nil {
		m.content = ui.NewSignal("")
	}
	if m.done == nil {
		m.done = ui.NewSignal(true)
	}
	if m.open == nil {
		m.open = ui.NewSignal(false)
	}
	t.msgs.Update(func(ms []*uiMsg) []*uiMsg { return append(ms, m) })
	t.scrollEnd()
}

func (t *threadState) scrollEnd() {
	if t.list != nil && t.list.Valid() {
		n := len(t.msgs.Peek())
		if n > 0 {
			t.list.ScrollTo(n-1, s.End)
			t.atBottom.Set(true)
		}
	}
}

// startBottomWatcher 定时检查列表是否在底部，驱动「回到底部」按钮显示。
func (t *threadState) startBottomWatcher() {
	c := t.app.ctx.Load()
	if c == nil {
		return
	}
	t.bottomGen++
	gen := t.bottomGen
	var tick func()
	tick = func() {
		c.After(300*time.Millisecond, func() {
			if gen != t.bottomGen {
				return
			}
			if t.list == nil || !t.list.Valid() {
				return
			}
			atEnd := t.list.AtEnd()
			if t.atBottom.Peek() != atEnd {
				t.atBottom.Set(atEnd)
			}
			tick()
		})
	}
	tick()
}

// startAgentTicker 有子 Agent 活动时每秒刷新耗时显示。
func (t *threadState) startAgentTicker() {
	if t.agentTicking {
		return
	}
	c := t.app.ctx.Load()
	if c == nil {
		return
	}
	t.agentTicking = true
	var tick func()
	tick = func() {
		c.After(time.Second, func() {
			if len(t.activeAgents.Peek()) == 0 {
				t.agentTicking = false
				return
			}
			t.agentTick.Set(time.Now().UnixMilli())
			tick()
		})
	}
	tick()
}

// follow 用户停在底部时跟随新内容滚动。
func (t *threadState) follow() {
	if t.list == nil || !t.list.Valid() {
		return
	}
	n := len(t.msgs.Peek())
	if n == 0 {
		return
	}
	if _, last := t.list.Visible(); last >= n-1 {
		t.list.ScrollTo(n-1, s.End)
	}
}

// send 发送输入框内容（可带附件；允许只发附件）。
func (t *threadState) send() {
	text := strings.TrimSpace(t.input.Peek())
	atts := append([]string(nil), t.pendingAttachments.Peek()...)
	if (text == "" && len(atts) == 0) || t.id == "" {
		return
	}
	t.input.Set("")
	t.pendingAttachments.Set(nil)
	if t.running.Peek() {
		// 运行中发送：放入队列，待当前回复结束后依次发送。
		t.queue.Update(func(q []queuedMsg) []queuedMsg {
			return append(append([]queuedMsg(nil), q...), queuedMsg{text: text, attachments: atts})
		})
		return
	}
	t.submit(text, atts)
}

// submit 立即发送一条消息；调用方需保证当前未在运行。
func (t *threadState) submit(text string, atts []string) {
	id := t.id
	t.usage.Set(usageInfo{})
	if len(t.msgs.Peek()) == 0 {
		title := text
		if title == "" {
			title = "附件消息"
		}
		if r := []rune(title); len(r) > 30 {
			title = string(r[:30])
		}
		t.threadTitle.Set(title)
	}
	um := simpleMsg("user", text)
	um.attachments = atts
	t.appendMsg(um)
	t.running.Set(true)
	t.awaiting.Set(true)
	go func() {
		err := t.app.deps.Chats.SendMessage(id, text, atts...)
		if err != nil {
			t.app.post(func() {
				if t.id != id {
					return
				}
				t.running.Set(false)
				t.awaiting.Set(false)
				if t.input.Peek() == "" {
					t.input.Set(text)
				}
				if len(t.pendingAttachments.Peek()) == 0 && len(atts) > 0 {
					t.pendingAttachments.Set(atts)
				}
				t.appendMsg(simpleMsg("error", err.Error()))
			})
		}
	}()
}

// flushQueue 在当前未运行且队列非空时发送队首消息。
func (t *threadState) flushQueue() {
	if t.running.Peek() || t.id == "" {
		return
	}
	q := t.queue.Peek()
	if len(q) == 0 {
		return
	}
	item := q[0]
	t.queue.Set(append([]queuedMsg(nil), q[1:]...))
	t.submit(item.text, item.attachments)
}

// pickAttachments 打开系统文件选择框，把选中的图片或文本文件加入待发送附件。
func (t *threadState) pickAttachments() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   mygo.FocusedWindow(),
			Title:    "选择附件",
			Multiple: true,
			Filters: []mygo.FileFilter{
				{
					Name:       "附件（图片、文本与代码）",
					MIMETypes:  []string{"image/*", "text/*"},
					Extensions: append([]string{"png", "jpg", "jpeg", "gif", "webp"}, attachmentExts...),
				},
				{
					Name:       "图片",
					MIMETypes:  []string{"image/*"},
					Extensions: []string{"png", "jpg", "jpeg", "gif", "webp"},
				},
				{
					Name:       "文本与文档",
					Extensions: attachmentExts,
				},
				{
					Name:       "所有文件",
					Extensions: []string{"*"},
				},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		t.app.post(func() { t.addPendingAttachments(paths) })
	}()
}

// addPendingAttachments 追加待发送附件：校验格式与大小、去重，并限制总数量。
func (t *threadState) addPendingAttachments(paths []string) {
	cur := append([]string(nil), t.pendingAttachments.Peek()...)
	changed := false
	for _, p := range paths {
		if len(cur) >= maxPendingAttachments {
			break
		}
		if !validAttachmentFile(p) {
			continue
		}
		if slices.Contains(cur, p) {
			continue
		}
		cur = append(cur, p)
		changed = true
	}
	if changed {
		t.pendingAttachments.Set(cur)
	}
}

// removePendingAttachment 移除第 idx 个待发送附件。
func (t *threadState) removePendingAttachment(idx int) {
	cur := t.pendingAttachments.Peek()
	if idx < 0 || idx >= len(cur) {
		return
	}
	next := make([]string, 0, len(cur)-1)
	next = append(next, cur[:idx]...)
	next = append(next, cur[idx+1:]...)
	t.pendingAttachments.Set(next)
}

func (t *threadState) cancel() {
	if t.id != "" {
		_ = t.app.deps.Chats.Cancel(t.id)
	}
}

func (t *threadState) switchModel(id string) {
	if id == "" || id == t.activeModel.Peek() {
		return
	}
	prev := t.activeModel.Peek()
	t.activeModel.Set(id)
	for _, m := range t.models.Peek() {
		if m.ID == id {
			t.modelName.Set(m.Name)
			t.modelChoice.Set(modelDisplayLabel(m))
			break
		}
	}
	go func() {
		if err := t.app.deps.Config.SetActiveModel(id); err != nil {
			t.app.post(func() { t.activeModel.Set(prev) })
		}
	}()
}

// ---- 事件处理 ----

func (t *threadState) applyEvent(ev eventbus.Event) {
	if t == nil || ev.SessionID == "" || ev.SessionID != t.id {
		return
	}
	switch ev.Type {
	case eventbus.EvChatStarted:
		d, _ := ev.Data.(eventbus.ChatStartedData)
		t.streaming.Set(true)
		t.awaiting.Set(true)
		t.cost.Set(0)
		t.activeAgents.Set(nil)
		if d.AgentID != "" {
			t.agentID.Set(d.AgentID)
		}
		if d.Model != "" {
			t.modelName.Set(d.Model)
		}

	case eventbus.EvChatDelta:
		d, _ := ev.Data.(eventbus.ChatDeltaData)
		t.streaming.Set(true)
		t.awaiting.Set(false)
		ms := t.msgs.Peek()
		if len(ms) > 0 && ms[len(ms)-1].role == "assistant" && ms[len(ms)-1].done != nil && !ms[len(ms)-1].done.Peek() {
			last := ms[len(ms)-1]
			last.content.Set(last.content.Peek() + d.Delta)
		} else if len(ms) > 0 && ms[len(ms)-1].role == "assistant" {
			// 已完成的助手消息后又收到增量：新建一条流式消息
			t.appendMsg(&uiMsg{role: "assistant", content: ui.NewSignal(d.Delta), done: ui.NewSignal(false)})
		} else {
			t.appendMsg(&uiMsg{role: "assistant", content: ui.NewSignal(d.Delta), done: ui.NewSignal(false)})
		}
		t.follow()

	case eventbus.EvToolCall:
		d, _ := ev.Data.(eventbus.ToolCallData)
		if strings.HasPrefix(d.Tool, "dispatch_") || d.Tool == "send_message" {
			name := ""
			state := "执行中"
			if after, ok := strings.CutPrefix(d.Tool, "dispatch_"); ok {
				name = after
			} else {
				state = "私聊中"
				var parsed struct {
					To string `json:"to"`
				}
				if json.Unmarshal([]byte(d.Args), &parsed) == nil && parsed.To != "" {
					name = parsed.To
				} else {
					name = "agent"
				}
			}
			if name == "" {
				name = "agent"
			}
			t.setActiveAgent(d.Tool, name, state)
		}
		t.appendMsg(&uiMsg{
			role:      "tool",
			tool:      d.Tool,
			input:     d.Args,
			content:   ui.NewSignal(d.Args),
			done:      ui.NewSignal(false),
			running:   ui.NewSignal(true),
			open:      ui.NewSignal(false),
			startedAt: time.Now(),
		})

	case eventbus.EvToolResult:
		d, _ := ev.Data.(eventbus.ToolResultData)
		if strings.HasPrefix(d.Tool, "dispatch_") || d.Tool == "send_message" {
			t.removeActiveAgent(d.Tool)
		}
		t.streaming.Set(false)
		ms := t.msgs.Peek()
		for _, m := range slices.Backward(ms) {

			if m.role == "tool" && m.running != nil && m.running.Peek() && m.tool == d.Tool {
				m.endedAt = time.Now()
				m.content.Set(d.Content)
				m.running.Set(false)
				return
			}
		}
		now := time.Now()
		t.appendMsg(&uiMsg{
			role:      "tool",
			tool:      d.Tool,
			content:   ui.NewSignal(d.Content),
			done:      ui.NewSignal(true),
			running:   ui.NewSignal(false),
			open:      ui.NewSignal(false),
			startedAt: now,
			endedAt:   now,
		})

	case eventbus.EvLLMUsage:
		d, _ := ev.Data.(eventbus.LLMUsageData)
		t.cost.Update(func(v float64) float64 { return v + d.CostIn + d.CostOut })

	case eventbus.EvChatDone:
		d, _ := ev.Data.(eventbus.ChatDoneData)
		t.streaming.Set(false)
		t.awaiting.Set(false)
		t.running.Set(false)
		t.activeAgents.Set(nil)
		t.settleRunningCards()
		ms := t.msgs.Peek()
		if len(ms) > 0 && ms[len(ms)-1].role == "assistant" {
			last := ms[len(ms)-1]
			last.content.Set(d.Content)
			last.done.Set(true)
		} else {
			t.appendMsg(&uiMsg{role: "assistant", content: ui.NewSignal(d.Content), done: ui.NewSignal(true)})
		}
		if d.TotalTokens > 0 {
			t.usage.Set(usageInfo{
				PromptTokens:     d.PromptTokens,
				CompletionTokens: d.CompletionTokens,
				TotalTokens:      d.TotalTokens,
			})
		}
		t.flushQueue()

	case eventbus.EvChatError:
		t.streaming.Set(false)
		t.awaiting.Set(false)
		t.running.Set(false)
		t.activeAgents.Set(nil)
		t.settleRunningCards()
		msg := "未知错误"
		if m, ok := ev.Data.(map[string]string); ok && m["message"] != "" {
			msg = m["message"]
		}
		t.appendMsg(simpleMsg("error", msg))
		t.flushQueue()

	case eventbus.EvAgentMessage:
		d, ok := ev.Data.(eventbus.AgentMessageData)
		if !ok {
			return
		}
		cp := d
		t.appendMsg(&uiMsg{
			role:    "agent",
			content: ui.NewSignal(""),
			done:    ui.NewSignal(true),
			agent:   &cp,
			open:    ui.NewSignal(d.Error != ""),
		})

	case eventbus.EvAgentSmith:
		d, _ := ev.Data.(eventbus.AgentSmithData)
		if d.Phase == "started" {
			return
		}
		name := d.Name
		if name == "" {
			name = "Agent"
		}
		var text string
		switch d.Phase {
		case "applied":
			text = fmt.Sprintf("✓ agent-smith 已更新「%s」", name)
			if d.Reason != "" {
				text += "：" + d.Reason
			}
		case "rejected":
			text = "agent-smith 的修改未通过审批"
			if d.Error != "" {
				text += "：" + d.Error
			}
		case "skipped":
			text = "agent-smith 跳过修改"
			if d.Reason != "" {
				text += "：" + d.Reason
			}
		default:
			text = "agent-smith 执行失败"
			if d.Error != "" {
				text += "：" + d.Error
			}
		}
		t.appendMsg(simpleMsg("system", text))

	case eventbus.EvContextCompressed:
		d, _ := ev.Data.(eventbus.ContextCompressedData)
		strategy := "规则截断"
		if d.Strategy == "summary" {
			strategy = "模型摘要"
		}
		summarized := ""
		if d.Summarized > 0 {
			summarized = fmt.Sprintf("，压缩 %d 条早期消息", d.Summarized)
		}
		t.appendMsg(simpleMsg("system", fmt.Sprintf("上下文已压缩：%d → %d tokens（%s%s）", d.BeforeTokens, d.AfterTokens, strategy, summarized)))

	case eventbus.EvModelFallback:
		d, _ := ev.Data.(eventbus.ModelFallbackData)
		if d.To != "" {
			t.modelName.Set(d.To)
		}
		t.appendMsg(simpleMsg("system", fmt.Sprintf("⚠ 主模型不可用，已切换到「%s」（%s）", d.To, d.Reason)))

	case eventbus.EvPlanUpdate:
		d, _ := ev.Data.(eventbus.PlanUpdateData)
		t.planTitle.Set(d.Title)
		steps := make([]planStep, 0, len(d.Steps))
		for _, st := range d.Steps {
			steps = append(steps, planStep{Title: st.Title, Status: planStatus(st.Status)})
		}
		t.planSteps.Set(steps)
	}
}

func (t *threadState) settleRunningCards() {
	now := time.Now()
	for _, m := range t.msgs.Peek() {
		if m.running == nil || !m.running.Peek() {
			continue
		}
		m.failed = true
		m.endedAt = now
		c := m.content.Peek()
		if c == "" {
			m.content.Set("（未返回结果）")
		} else {
			m.content.Set(c + "\n（未返回结果）")
		}
		m.running.Set(false)
	}
}

func (t *threadState) setActiveAgent(key, name, state string) {
	cur := t.activeAgents.Peek()
	next := make([]agentActivity, 0, len(cur)+1)
	found := false
	for _, a := range cur {
		if a.Key == key {
			a.Name = name
			a.State = state
			found = true
		}
		next = append(next, a)
	}
	if !found {
		next = append(next, agentActivity{Key: key, Name: name, State: state, Since: time.Now().UnixMilli()})
	}
	t.activeAgents.Set(next)
	t.startAgentTicker()
}

func (t *threadState) removeActiveAgent(key string) {
	cur := t.activeAgents.Peek()
	next := make([]agentActivity, 0, len(cur))
	for _, a := range cur {
		if a.Key != key {
			next = append(next, a)
		}
	}
	t.activeAgents.Set(next)
}

// ---- 输入 @ / 斜杠补全 ----

var triggerRe = regexp.MustCompile(`(^|\s)([@/])([^\s@/]*)$`)

func currentTrigger(value string, caret int) (kind string, start int, query string) {
	if caret < 0 || caret > len(value) {
		caret = len(value)
	}
	before := value[:caret]
	loc := triggerRe.FindStringSubmatchIndex(before)
	if loc == nil {
		return "", 0, ""
	}
	// group 2 是触发符，group 3 是查询词
	kind = before[loc[4]:loc[5]]
	start = loc[4]
	query = before[loc[6]:loc[7]]
	return kind, start, query
}

func (t *threadState) clearPicker() {
	t.pickerKind.Set("")
	t.pickerQuery = ""
	t.pickerStart = 0
	t.pickerIndex.Set(0)
	t.picker.Set(nil)
}

func (t *threadState) onInputChange() {
	v := t.input.Peek()
	caret := len(v)
	if t.inputEl != nil {
		if start, _ := t.inputEl.TextSelection(); start >= 0 && start <= len(v) {
			caret = start
		}
	}
	kind, start, query := currentTrigger(v, caret)
	if kind == "" {
		t.clearPicker()
		return
	}
	if kind == "/" {
		q := strings.ToLower(query)
		var items []pickerItem
		for i := range slashCommands {
			if strings.HasPrefix(slashCommands[i].Name, q) {
				items = append(items, pickerItem{
					Command: &slashCommands[i],
					Label:   "/" + slashCommands[i].Name,
					Desc:    slashCommands[i].Desc,
				})
			}
		}
		if len(items) == 0 {
			t.clearPicker()
			return
		}
		t.pickerKind.Set("slash")
		t.pickerStart = start
		t.pickerQuery = query
		t.pickerIndex.Set(0)
		t.picker.Set(items)
		return
	}
	// @ 文件/目录补全：防抖查询工作区路径
	t.pickerKind.Set("at")
	t.pickerStart = start
	t.pickerQuery = query
	t.pickerIndex.Set(0)
	t.picker.Set(nil)
	go func(q string) {
		time.Sleep(120 * time.Millisecond)
		list, err := t.app.deps.Workspace.SearchPaths(q, 50)
		if err != nil {
			list = nil
		}
		items := make([]pickerItem, 0, len(list))
		for _, p := range list {
			items = append(items, pickerItem{Path: p.Path, IsDir: p.IsDir})
		}
		t.app.post(func() {
			if t.pickerKind.Peek() != "at" || t.pickerQuery != q {
				return
			}
			t.picker.Set(items)
		})
	}(query)
}

func (t *threadState) movePicker(delta int) {
	items := t.picker.Peek()
	if len(items) == 0 {
		return
	}
	idx := t.pickerIndex.Peek() + delta
	for idx < 0 {
		idx += len(items)
	}
	idx %= len(items)
	t.pickerIndex.Set(idx)
}

func (t *threadState) choosePicker() {
	items := t.picker.Peek()
	if len(items) == 0 {
		return
	}
	idx := t.pickerIndex.Peek()
	if idx < 0 || idx >= len(items) {
		idx = 0
	}
	t.applyPicker(items[idx])
}

func (t *threadState) focusInputAt(pos int) {
	if t.inputEl == nil {
		return
	}
	if pos < 0 {
		pos = 0
	}
	t.inputEl.Focus()
	t.inputEl.SetTextSelection(pos, pos)
}

func (t *threadState) applyPicker(item pickerItem) {
	kind := t.pickerKind.Peek()
	val := t.input.Peek()
	start := min(max(t.pickerStart, 0), len(val))
	end := len(val)
	if t.inputEl != nil {
		if _, e := t.inputEl.TextSelection(); e >= start && e <= len(val) {
			end = e
		}
	}
	base := val[:start] + val[end:]
	if kind == "at" {
		insert := "@" + item.Path
		if item.IsDir {
			insert += "/"
		}
		insert += " "
		next := val[:start] + insert + val[end:]
		t.clearPicker()
		t.input.Set(next)
		t.focusInputAt(start + len(insert))
		return
	}
	t.clearPicker()
	cmd := item.Command
	if cmd == nil {
		return
	}
	if cmd.Kind == "insert" {
		next := base + cmd.Text
		t.input.Set(next)
		t.focusInputAt(len(next))
		return
	}
	t.input.Set(base)
	switch cmd.Action {
	case "help":
		t.appendMsg(simpleMsg("system", helpText))
	case "new":
		t.app.newThread()
	case "settings":
		t.app.openSettings()
	case "stop":
		if t.running.Peek() {
			t.cancel()
		}
	case "agents":
		if t.id == "" {
			t.appendMsg(simpleMsg("error", "自动配置失败：未选择会话"))
			return
		}
		t.appendMsg(simpleMsg("system", "正在分析当前会话与项目配置，生成/更新项目子 Agent…完成后会提示结果。"))
		id := t.id
		go func() {
			if err := t.app.deps.Chats.OptimizeAgents(id); err != nil {
				t.app.post(func() {
					if t.id == id {
						t.appendMsg(simpleMsg("error", "自动配置失败："+err.Error()))
					}
				})
			}
		}()
	case "init":
		if t.app.wsPath.Peek() == "" {
			t.appendMsg(simpleMsg("error", "初始化失败：未打开项目，请先在左侧选择项目目录"))
			return
		}
		t.appendMsg(simpleMsg("system", "正在初始化项目 Agent 配置（.aidog/）…"))
		go func() {
			created, err := t.app.deps.Config.InitProject()
			t.app.post(func() {
				if err != nil {
					t.appendMsg(simpleMsg("error", "初始化失败："+err.Error()))
					return
				}
				if len(created) == 0 {
					t.appendMsg(simpleMsg("system", "项目 Agent 配置已存在，无需初始化；可在「设置 → 项目设置」中编辑。"))
				} else {
					t.appendMsg(simpleMsg("system", "已初始化项目 Agent 配置：\n"+strings.Join(created, "\n")+
						"\n可在「设置 → 项目设置」中确认信任并编辑。"))
				}
				// .aidog 出现后按常规流程引导确认信任
				t.app.checkTrust()
			})
		}()
	}
}

// onTextKey 处理文本输入区按键：补全导航与 Enter 发送 / Shift+Enter 换行。
func (t *threadState) onTextKey(k ui.TextKey) bool {
	if t.inputEl != nil && t.inputEl.Composing() {
		return false
	}
	if len(t.picker.Peek()) > 0 {
		switch k.Key {
		case ui.KeyDown:
			t.movePicker(1)
			return true
		case ui.KeyUp:
			t.movePicker(-1)
			return true
		case ui.KeyEnter, ui.KeyTab:
			t.choosePicker()
			return true
		case ui.KeyEscape:
			t.clearPicker()
			return true
		}
	}
	if k.Key == ui.KeyEnter && k.Mods == 0 {
		t.input.Set(k.Text())
		t.send()
		return true
	}
	return false
}

// ---- 视图 ----

func (a *App) threadPage() {
	t := a.th
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(560)).Children(func() {
		t.headerView()
		ui.Box().Style(divider)
		ui.Show(func() bool { return len(t.planSteps.Get()) > 0 }, func() {
			t.planView()
		})
		ui.Show(func() bool { return len(t.activeAgents.Get()) > 0 }, func() {
			t.agentActivityView()
		})
		ui.Column().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Show(func() bool {
				return len(t.msgs.Get()) == 0 && len(a.approvals.Get()) == 0 && len(a.questions.Get()) == 0 && !t.awaiting.Get()
			}, func() {
				t.emptyView()
			}, func() {
				t.list = ui.List(t.msgs, func(m *uiMsg) int { return m.id }, func(m *uiMsg, _ ui.ListRow) {
					t.messageRow(m)
				}).RowStyle(s.Padding(6, 16)).Style(s.Grow(1), s.MinHeight(0))
				// 历史消息载入后滚动到底部（与原界面一致）。
				t.app.post(func() { t.scrollEnd() })
				t.startBottomWatcher()
			})
			// 用户向上翻阅时显示「回到底部」按钮。
			ui.Show(func() bool { return !t.atBottom.Get() && len(t.msgs.Get()) > 0 }, func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Justify(s.End), s.Padding(2, 16)).Children(func() {
					ui.Button("↓ 回到底部").OnClick(func() { t.scrollEnd() })
				})
			})
			ui.Show(t.awaiting, func() { t.thinkingRow() })
			ui.Dynamic(func() {
				active := a.activeID.Get()
				var list []pendingApproval
				for _, p := range a.approvals.Get() {
					if p.SessionID == active {
						list = append(list, p)
					}
				}
				for i, p := range list {
					t.approvalCard(p, i == len(list)-1)
				}
			})
			ui.Dynamic(func() {
				active := a.activeID.Get()
				for _, q := range a.questions.Get() {
					if q.SessionID != active {
						continue
					}
					t.questionCard(q)
				}
			})
		})
		ui.Box().Style(divider)
		t.composerView()
	})
}

func (t *threadState) headerView() {
	a := t.app
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Padding(10, 16)).Children(func() {
		ui.Button("☰").Tooltip("显示/隐藏侧栏").OnClick(a.toggleSidebar)
		ui.Button("终端").Tooltip("打开集成终端").OnClick(a.openTerminal)
		ui.Text(func() string {
			id := a.activeID.Get()
			for _, th := range a.threads.Get() {
				if th.ID == id {
					return threadTitle(th)
				}
			}
			if v := t.threadTitle.Get(); v != "" {
				return v
			}
			return "新会话"
		}).Style(s.FontSize(15), s.FontWeight(s.Bold), s.MaxWidth(360), s.MaxLines(1))
		ui.Show(func() bool { return t.agentID.Get() != "" }, func() {
			ui.Text(func() string {
				id := t.agentID.Get()
				if len(id) > 8 {
					id = id[:8]
				}
				return "Agent " + id
			}).Style(smallMuted)
		})
		ui.Show(func() bool { return t.modelName.Get() != "" }, func() {
			ui.Text(t.modelName).Style(smallMuted).Tooltip("当前主模型")
		})
		ui.Spacer()
		t.contextMeter()
		ui.Button("审查").Tooltip("显示/隐藏审查面板").OnClick(a.toggleReview)
		ui.Button("设置").OnClick(a.openSettings)
	})
}

func (t *threadState) emptyView() {
	ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6), s.Padding(24)).Children(func() {
		ui.Text("ai-dog-agent").Style(s.FontSize(22), s.FontWeight(s.Bold))
		ui.Text("多 Agent 编码开发助手 · 主 Agent 已就绪").Style(mutedText)
		ui.Text(func() string {
			if t.app.wsPath.Get() == "" {
				return "在左侧「项目」中选择目录后，即可进行项目理解与代码探索。"
			}
			return "工作区已就绪。试试：「理解一下这个项目」—— 主 Agent 会分派 explorer 子 Agent 分析语言与构建方式、依赖、入口与关键模块。"
		}).Style(mutedText)
	})
}

func (t *threadState) agentActivityView() {
	ui.Dynamic(func() {
		items := t.activeAgents.Get()
		if len(items) == 0 {
			return
		}
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(10), s.Padding(4, 16)).Children(func() {
			for _, ag := range items {
				ui.Text(func() string {
					t.agentTick.Get()
					secs := max((time.Now().UnixMilli()-ag.Since)/1000, 1)
					return fmt.Sprintf("● %s · %s %ds", ag.Name, ag.State, secs)
				}).Style(s.FontSize(12), s.TextColor(s.Palette.Success))
			}
		})
	})
}

func (t *threadState) thinkingRow() {
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Padding(6, 16)).Children(func() {
		ui.Text("AI").Style(s.FontSize(12), s.FontWeight(s.Bold))
		shimmerText("思考中…")
	})
}

func (t *threadState) messageRow(m *uiMsg) {
	switch m.role {
	case "assistant":
		ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
			ui.Show(func() bool { return strings.Contains(m.content.Get(), textToolOpenTag) }, func() {
				ui.Dynamic(func() { t.assistantToolCallView(m) })
			}, func() {
				markdown.Stream(m.content, m.done, &t.md)
			})
			ui.Show(m.done, func() {
				m.messageActions("复制回复")
			})
		})
	case "user":
		ui.Row().Style(s.Direction(s.Horizontal), s.Justify(s.End), s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Gap(4), s.Width(s.Fill), s.Align(s.End)).Children(func() {
				ui.Show(func() bool { return strings.TrimSpace(m.content.Get()) != "" }, func() {
					ui.Text(m.content).Selectable().Style(
						s.Padding(8, 12), s.Radius(12), s.Background(s.Palette.Surface), s.MaxWidth(640),
					)
				})
				if len(m.attachments) > 0 {
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
						for _, p := range m.attachments {
							if isImagePath(p) {
								if bmp := loadImageThumb(p, 320); bmp != nil {
									ui.Image(bmp).Style(s.Width(140), s.Height(140), s.Radius(8))
									continue
								}
							}
							ui.Text("[" + attachmentKindLabel(p) + "] " + filepath.Base(p)).Style(smallMuted)
						}
					})
				}
				ui.Show(func() bool { return strings.TrimSpace(m.content.Get()) != "" }, func() {
					m.messageActions("复制消息")
				})
			})
		})
	case "tool":
		t.toolCard(m)
	case "agent":
		t.agentCard(m)
	case "error":
		ui.Text(m.content).Selectable().Style(s.TextColor(s.Palette.Danger))
	case "system":
		ui.Text(m.content).Selectable().Style(smallMuted)
	default:
		ui.Text(m.content).Selectable()
	}
}

const (
	textToolOpenTag  = "<tool_call>"
	textToolCloseTag = "</tool_call>"
)

// assistantPart 是助手正文解析后的一段：普通 Markdown 文本或文本形式的工具调用。
type assistantPart struct {
	text string
	tool *textToolCall
}

// textToolCall 是模型直接写在正文里的工具调用（不是 OpenAI 原生 tool_calls）。
type textToolCall struct {
	name      string
	arguments string // 格式化后的参数 JSON（用于展示）
}

// splitAssistantText 把助手正文按 <tool_call>…</tool_call> 拆成文本段与工具调用段。
// 围栏代码块中的标签、未闭合标签以及不合法 JSON 都按普通文本保留，避免误解析。
func splitAssistantText(content string) []assistantPart {
	if !strings.Contains(content, textToolOpenTag) {
		return []assistantPart{{text: content}}
	}
	fences := fencedRanges(content)
	pos, textStart := 0, 0
	var parts []assistantPart
	for {
		i := strings.Index(content[pos:], textToolOpenTag)
		if i < 0 {
			break
		}
		openAt := pos + i
		if inRanges(fences, openAt) {
			pos = openAt + len(textToolOpenTag)
			continue
		}
		afterOpen := openAt + len(textToolOpenTag)
		j := strings.Index(content[afterOpen:], textToolCloseTag)
		if j < 0 {
			// 未闭合：剩余内容原样保留为文本
			break
		}
		closeAt := afterOpen + j
		if inRanges(fences, closeAt) {
			pos = afterOpen
			continue
		}
		tc, ok := parseTextToolCall(content[afterOpen:closeAt])
		if !ok {
			pos = afterOpen
			continue
		}
		if openAt > textStart {
			parts = append(parts, assistantPart{text: content[textStart:openAt]})
		}
		parts = append(parts, assistantPart{tool: tc})
		pos = closeAt + len(textToolCloseTag)
		textStart = pos
	}
	if textStart < len(content) {
		parts = append(parts, assistantPart{text: content[textStart:]})
	}
	if len(parts) == 0 {
		parts = append(parts, assistantPart{text: content})
	}
	return parts
}

// parseTextToolCall 解析工具调用标签内的 JSON（name + arguments）。
func parseTextToolCall(body string) (*textToolCall, bool) {
	var raw struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &raw); err != nil {
		return nil, false
	}
	name := strings.TrimSpace(raw.Name)
	if name == "" {
		return nil, false
	}
	args := "{}"
	if len(raw.Arguments) > 0 && string(raw.Arguments) != "null" {
		var v any
		if err := json.Unmarshal(raw.Arguments, &v); err == nil {
			if s, ok := v.(string); ok {
				var inner any
				if json.Unmarshal([]byte(s), &inner) == nil {
					v = inner
				}
			}
			if b, err := json.MarshalIndent(v, "", "  "); err == nil {
				args = string(b)
			}
		} else {
			args = strings.TrimSpace(string(raw.Arguments))
		}
	}
	return &textToolCall{name: name, arguments: args}, true
}

// fencedRanges 返回 Markdown 围栏代码块（``` 或 ~~~）所在的行范围 [start, end)。
func fencedRanges(s string) [][2]int {
	var ranges [][2]int
	off := 0
	open := false
	start := 0
	for off < len(s) {
		nl := strings.IndexByte(s[off:], '\n')
		lineEnd := len(s)
		if nl >= 0 {
			lineEnd = off + nl
		}
		trimmed := strings.TrimLeft(s[off:lineEnd], " \t")
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			if open {
				open = false
				ranges = append(ranges, [2]int{start, lineEnd})
			} else {
				open = true
				start = off
			}
		}
		if nl < 0 {
			break
		}
		off = lineEnd + 1
	}
	if open {
		ranges = append(ranges, [2]int{start, len(s)})
	}
	return ranges
}

func inRanges(ranges [][2]int, pos int) bool {
	for _, r := range ranges {
		if pos >= r[0] && pos < r[1] {
			return true
		}
	}
	return false
}

// assistantToolCallView 渲染含文本形式工具调用的助手正文：文本走 Markdown，调用渲染为折叠卡片。
func (t *threadState) assistantToolCallView(m *uiMsg) {
	parts := splitAssistantText(m.content.Get())
	idx := 0
	for _, p := range parts {
		if p.tool != nil {
			t.textToolCallCard(m, idx, p.tool)
			idx++
			continue
		}
		if strings.TrimSpace(p.text) == "" {
			continue
		}
		markdown.View(p.text, &t.md)
	}
}

// textToolCallCard 渲染一条正文里的文本工具调用卡片（仅展示，不会执行）。
func (t *threadState) textToolCallCard(m *uiMsg, idx int, tc *textToolCall) {
	open := m.toolCallOpen(idx)
	traceStep(tracePending, tc.name, "文本调用 · 未执行", open, func() {
		traceBlock("参数", tc.arguments, false)
	})
}

func (t *threadState) toolCard(m *uiMsg) {
	ui.Dynamic(func() {
		running := m.running != nil && m.running.Get()
		status := traceDone
		switch {
		case running:
			status = traceRunning
		case m.failed:
			status = traceFailed
		}
		detail := traceInputSummary(m.input)
		if running {
			detail = joinDetail(detail, "执行中")
		} else if d := m.toolElapsed(); d > 0 {
			detail = joinDetail(detail, formatElapsed(d))
		}
		traceStep(status, m.tool, detail, m.open, func() {
			traceBlock("输入", m.input, false)
			if !running {
				traceBlock("输出", m.content.Get(), m.failed)
			}
		})
	})
}

func (t *threadState) agentCard(m *uiMsg) {
	am := m.agent
	from := am.FromName
	if from == "" {
		from = am.From
	}
	if from == "" {
		from = "agent"
	}
	to := am.ToName
	if to == "" {
		to = am.To
	}
	if to == "" {
		to = "agent"
	}
	status := traceDone
	if am.Error != "" {
		status = traceFailed
	}
	detail := ""
	if am.Depth > 1 {
		detail = fmt.Sprintf("#%d", am.Depth)
	}
	traceStep(status, from+" → "+to, detail, m.open, func() {
		traceBlock("请求", am.Content, false)
		traceBlock("回复", am.Reply, false)
		traceBlock("错误", am.Error, true)
	})
}

func (t *threadState) approvalCard(p pendingApproval, top bool) {
	busy := ui.NewSignal(false)
	errMsg := ui.NewSignal("")
	// 最新一张审批卡片响应 Enter 允许 / Esc 拒绝（参考 confirm 组件）。
	// 输入框聚焦时按键由输入框先消费（Enter 发送消息），不会误触发审批。
	if top {
		ui.Shortcut(0, ui.KeyEnter, func() {
			t.decideApproval(p.ID, true, false, busy, errMsg)
		})
		ui.Shortcut(0, ui.KeyEscape, func() {
			t.decideApproval(p.ID, false, false, busy, errMsg)
		})
	}
	ui.Column().Style(cardStyle, s.Padding(12), s.Gap(8),
		s.BorderColor(s.Palette.Accent.Alpha(0.6)),
	).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Badge("需要审批").Style(s.TextColor(s.Palette.Warning))
			ui.Text(p.Tool).Style(s.FontSize(12), s.FontWeight(s.Bold))
			if p.AgentID != "" {
				ui.Text(shortID(p.AgentID)).Style(smallMuted)
			}
			ui.Text(p.Path).Style(smallMuted)
		})
		ui.ScrollView().Style(s.MaxHeight(180), s.Width(s.Fill)).Children(func() {
			ui.Text(p.Preview).Selectable().Style(s.FontSize(12))
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
			if top {
				ui.Text("Enter 允许 · Esc 拒绝").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			} else {
				ui.Spacer()
			}
			ui.Button("拒绝").Disabled(busy).OnClick(func() {
				t.decideApproval(p.ID, false, false, busy, errMsg)
			})
			ui.Button("批准并记住").Disabled(busy).OnClick(func() {
				t.decideApproval(p.ID, true, true, busy, errMsg)
			})
			ui.PrimaryButton("批准").Disabled(busy).OnClick(func() {
				t.decideApproval(p.ID, true, false, busy, errMsg)
			})
			ui.Show(busy, func() {
				ui.Text("提交中…").Style(smallMuted)
			})
		})
		ui.Show(func() bool { return errMsg.Get() != "" }, func() {
			ui.Text(func() string { return "审批提交失败：" + errMsg.Get() }).
				Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		})
		ui.Text("批准并记住：本次会话内对同一文件不再询问。拒绝后 Agent 将收到拒绝原因。").Style(smallMuted)
	})
}

func (t *threadState) decideApproval(id string, approved, remember bool, busy *ui.Signal[bool], errMsg *ui.Signal[string]) {
	if busy.Peek() {
		return
	}
	busy.Set(true)
	errMsg.Set("")
	go func() {
		err := t.app.deps.Approval.Decide(id, approved, remember)
		t.app.post(func() {
			busy.Set(false)
			if err != nil {
				errMsg.Set(err.Error())
				return
			}
			t.app.removeApproval(id)
		})
	}()
}

func (t *threadState) composerView() {
	ui.Column().Style(s.Padding(10, 16), s.Gap(6)).Children(func() {
		// @ / 命令补全面板
		ui.Show(func() bool { return len(t.picker.Get()) > 0 }, func() {
			ui.Dynamic(func() {
				items := t.picker.Get()
				idx := t.pickerIndex.Get()
				if len(items) == 0 {
					return
				}
				ui.Column().Style(cardStyle, s.Padding(4), s.Gap(2)).Children(func() {
					for i := range items {
						item := items[i]
						bg := s.Background(s.Transparent)
						if i == idx {
							bg = s.Background(s.Palette.SurfaceHover)
						}
						ui.Row().Style(
							s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center),
							s.Padding(4, 8), s.Radius(4), bg, s.Cursor(s.CursorPointer),
						).OnClick(func() { t.applyPicker(item) }).Children(func() {
							if item.Command != nil {
								ui.Text(item.Label).Style(s.FontSize(12), s.FontWeight(s.Bold))
								ui.Text(item.Desc).Style(smallMuted)
							} else {
								label := item.Path
								if item.IsDir {
									label += "/"
								}
								ui.Text(label).Style(s.FontSize(12))
								if item.IsDir {
									ui.Text("目录").Style(smallMuted)
								}
							}
						})
					}
				})
			})
		})

		// 运行中排队消息（当前回复结束后依次发送）。
		ui.Show(func() bool { return len(t.queue.Get()) > 0 }, func() {
			t.queueView()
		})

		ui.Column().Style(
			s.Background(s.Palette.Background), s.BorderWidth(1),
			s.Dynamic(func() s.Attr {
				if t.composerFocused.Get() {
					return s.BorderColor(s.Palette.Accent.Alpha(0.5))
				}
				return s.BorderColor(s.Palette.Border)
			}),
			s.Radius(14), s.Padding(10), s.Gap(8),
		).Children(func() {
			// 待发送附件（chips，可逐一移除）。
			ui.Show(func() bool { return len(t.pendingAttachments.Get()) > 0 }, func() {
				ui.Dynamic(func() {
					atts := t.pendingAttachments.Get()
					if len(atts) == 0 {
						return
					}
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
						for i, p := range atts {
							t.composerAttachmentChip(i, p)
						}
					})
				})
			})
			// @ 引用文件的 token 芯片（可点击移除，参考 mention 组件）。
			ui.Show(func() bool { return len(parseMentionRefs(t.input.Get())) > 0 }, func() {
				ui.Dynamic(func() {
					refs := parseMentionRefs(t.input.Get())
					if len(refs) == 0 {
						return
					}
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
						for _, ref := range refs {
							t.mentionChip(ref)
						}
					})
				})
			})
			in := ui.TextArea(t.input)
			in.Placeholder(func() string {
				if t.running.Get() {
					return "Agent 执行中…（Enter 将消息排入队列）"
				}
				return "输入需求，Enter 发送，Shift+Enter 换行"
			})
			in.OnChange(func() { t.onInputChange() })
			in.OnTextKey(func(k ui.TextKey) bool { return t.onTextKey(k) })
			in.Lines(1, 8)
			in.OnFocus(func(focused bool) { t.composerFocused.Set(focused) })
			in.Style(
				s.Width(s.Fill), s.MinHeight(36), s.MaxHeight(200),
				s.Background(s.Transparent), s.BorderWidth(0), s.Padding(2, 4),
			)
			t.inputEl = in

			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Show(func() bool { return len(t.models.Get()) > 0 }, func() {
					t.modelPickerView()
				})
				ui.Row().Style(composerPill).Label("附件").Tooltip("添加附件：图片或文本文件（可多选）").OnClick(t.pickAttachments).Children(func() {
					ui.Text("附件").Style(s.FontSize(12), s.MaxLines(1))
				})
				ui.Spacer()
				ui.Dynamic(func() {
					empty := strings.TrimSpace(t.input.Get()) == "" && len(t.pendingAttachments.Get()) == 0
					// 运行中仅输入为空时显示停止按钮；输入了内容则按钮仍是发送（进入排队）。
					busy := t.running.Get() && empty
					t.composerSendButton(busy, empty)
				})
			})
		})
	})
}

// composerAttachmentChip 渲染待发送附件芯片：图片显示缩略图，文本文件显示类型标签、文件名与移除按钮。
func (t *threadState) composerAttachmentChip(idx int, attachPath string) {
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center),
		s.Padding(3, 6), s.Radius(8), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(func() {
		if isImagePath(attachPath) {
			if bmp := loadImageThumb(attachPath, 64); bmp != nil {
				ui.Image(bmp).Style(s.Width(28), s.Height(28), s.Radius(4))
			}
		} else {
			ui.Text("["+attachmentKindLabel(attachPath)+"]").Style(s.FontSize(10), s.TextColor(s.Palette.TextMuted))
		}
		ui.Text(filepath.Base(attachPath)).Style(s.FontSize(11), s.MaxWidth(140), s.MaxLines(1))
		ui.Box().Style(
			s.Width(18), s.Height(18), s.Radius(4), s.Cursor(s.CursorPointer),
		).Label("移除附件").Tooltip("移除附件").OnClick(func() {
			t.removePendingAttachment(idx)
		}).Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy, k := r.X+r.W/2, r.Y+r.H/2, r.W/4
			p.StrokePolyline([][2]float32{{cx - k, cy - k}, {cx + k, cy + k}}, 1.25, s.Palette.TextMuted)
			p.StrokePolyline([][2]float32{{cx + k, cy - k}, {cx - k, cy + k}}, 1.25, s.Palette.TextMuted)
		})
	})
}

// composerSendButton 绘制圆形发送/停止按钮（参考 promptinput 的发送按钮）。
func (t *threadState) composerSendButton(busy, empty bool) {
	d := float32(30)
	bg := s.Palette.Text
	if empty && !busy {
		bg = s.Palette.Text.Alpha(0.25)
	}
	label := "发送"
	if busy {
		label = "中断"
	}
	ui.Box().Style(
		s.Width(d), s.Height(d), s.Radius(d/2), s.Background(bg), s.Cursor(s.CursorPointer),
	).Label(label).Tooltip(label).OnClick(func() {
		if busy {
			t.cancel()
			return
		}
		if empty {
			return
		}
		t.send()
	}).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy, k := r.X+r.W/2, r.Y+r.H/2, r.W/5
		if busy {
			p.Fill(ui.Rect{X: cx - k*0.8, Y: cy - k*0.8, W: k * 1.6, H: k * 1.6}, s.Palette.Background, 2)
			return
		}
		p.StrokePolyline([][2]float32{{cx, cy + k*1.2}, {cx, cy - k*1.2}}, 2, s.Palette.Background)
		p.StrokePolyline([][2]float32{{cx - k, cy - k*0.2}, {cx, cy - k*1.2}, {cx + k, cy - k*0.2}}, 2, s.Palette.Background)
	})
}

func shortID(id string) string {
	if len(id) > 8 {
		id = id[:8]
	}
	return "Agent " + id
}

func truncateText(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n… (已截断)"
}

// 保留引用以避免未使用导入（agent 包类型在 load/threads 中使用）。
var _ = agent.SessionInfo{}
