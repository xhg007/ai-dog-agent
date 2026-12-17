package nativeui

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ai-dog-agent/internal/eventbus"
	"ai-dog-agent/internal/service"
	"ai-dog-agent/internal/store"
)

const (
	obsKindTool     = "tool"
	obsKindMessage  = "message"
	obsKindApproval = "approval"
	obsKindTask     = "task"
	obsKindModel    = "model"
	obsKindCompress = "compress"
	obsKindSession  = "session"
	obsKindSmith    = "smith"
	obsKindError    = "error"
)

var obsKindLabels = map[string]string{
	"tool": "工具", "message": "私聊", "approval": "审批", "task": "任务",
	"model": "模型", "compress": "压缩", "session": "会话", "smith": "优化", "error": "错误",
}

// obsColCard 观测台分栏面板的卡片样式（背景、边框、内边距与圆角）。
var obsColCard = s.Of(
	s.Padding(10), s.Gap(6), s.Radius(8),
	s.Background(s.Palette.Surface),
	s.BorderWidth(1), s.BorderColor(s.Palette.Border),
)

type obsSession struct {
	ID            string
	Title         string
	Running       bool
	CurrentTaskID string
	LastActive    int64
}

type obsAgent struct {
	Key         string
	SessionID   string
	AgentID     string
	Name        string
	Model       string
	Tool        string // 注册的 dispatch_<name> 工具名（子 Agent 关联用）
	IsMain      bool
	Status      string // idle | running | blocked | done | failed
	CurrentTool string
	Error       string
	TokensIn    int64
	TokensOut   int64
	Cost        float64
	StartedAt   int64
	ElapsedMS   int64
}

type obsTask struct {
	ID        string
	SessionID string
	Title     string
	Status    string
	Error     string
	CreatedAt time.Time
}

type obsEvent struct {
	ID        int
	At        int64
	Kind      string
	Type      string
	Text      string
	SessionID string
}

// observabilityState 观测台窗口的状态（实时协作 + SQLite 追踪视图）。
type observabilityState struct {
	app *App
	ctx atomic.Pointer[ui.Context]

	viewIdx     *ui.Signal[int]    // 0 实时协作 1 追踪
	eventFilter *ui.Signal[string] // 全部 / 工具 / 私聊 / 审批 / 任务 / 其他

	sessions   *ui.Signal[[]obsSession]
	agents     *ui.Signal[[]obsAgent]
	tasks      *ui.Signal[[]obsTask]
	events     *ui.Signal[[]obsEvent]
	lastSynced *ui.Signal[int64]
	syncError  *ui.Signal[string]

	traces        *ui.Signal[[]store.TraceSummary]
	selectedTrace *ui.Signal[string]
	spans         *ui.Signal[[]store.SpanRow]
	traceErr      *ui.Signal[string]
	traceLoaded   bool

	pending        []eventbus.Event
	flushScheduled bool
	nextEventID    int
	loaded         bool

	eventAutoScroll *ui.Signal[bool]
	eventsScroll    ui.Element
	eventsScrollOK  bool
}

func newObservabilityState(a *App) *observabilityState {
	return &observabilityState{
		app:             a,
		viewIdx:         ui.NewSignal(0),
		eventFilter:     ui.NewSignal("全部"),
		eventAutoScroll: ui.NewSignal(true),
		sessions:        ui.NewSignalFunc[[]obsSession](nil, nil),
		agents:          ui.NewSignalFunc[[]obsAgent](nil, nil),
		tasks:           ui.NewSignalFunc[[]obsTask](nil, nil),
		events:          ui.NewSignalFunc[[]obsEvent](nil, nil),
		lastSynced:      ui.NewSignal(int64(0)),
		syncError:       ui.NewSignal(""),
		traces:          ui.NewSignalFunc[[]store.TraceSummary](nil, nil),
		selectedTrace:   ui.NewSignal(""),
		spans:           ui.NewSignalFunc[[]store.SpanRow](nil, nil),
		traceErr:        ui.NewSignal(""),
	}
}

func (o *observabilityState) post(fn func()) {
	if c := o.ctx.Load(); c != nil {
		c.Post(fn)
		return
	}
	o.app.post(fn)
}

// ensureLoaded 首次打开窗口时拉取快照（会话 / Agent / 任务）。
func (o *observabilityState) ensureLoaded() {
	if o.loaded {
		return
	}
	o.loaded = true
	o.refresh()
}

func (o *observabilityState) refresh() {
	go func() {
		snap, err := o.app.deps.Observability.Snapshot()
		o.post(func() {
			if err != nil {
				o.syncError.Set(err.Error())
				return
			}
			o.applySnapshot(snap)
		})
	}()
}

func (o *observabilityState) applySnapshot(snap service.ObservationSnapshot) {
	sessions := make([]obsSession, 0, len(snap.Sessions))
	for _, sn := range snap.Sessions {
		sessions = append(sessions, obsSession{
			ID: sn.ID, Title: sn.Title, Running: sn.Running,
			CurrentTaskID: sn.CurrentTaskID, LastActive: sn.LastActive,
		})
	}
	o.sessions.Set(sessions)

	prevAgents := o.agents.Peek()
	existing := map[string]obsAgent{}
	for _, a := range prevAgents {
		existing[a.Key] = a
	}
	var agents []obsAgent
	for _, sn := range snap.Sessions {
		aid := sn.AgentID
		var prev *obsAgent
		for i := range prevAgents {
			if prevAgents[i].SessionID == sn.ID && prevAgents[i].IsMain {
				p := prevAgents[i]
				prev = &p
				break
			}
		}
		if aid == "" && prev != nil {
			aid = prev.AgentID
		}
		if aid == "" {
			aid = "main"
		}
		key := sn.ID + "/" + aid
		ag, ok := existing[key]
		if !ok && prev != nil {
			ag = *prev
			ok = true
		}
		if !ok {
			ag = obsAgent{SessionID: sn.ID, AgentID: aid, IsMain: true, Status: "idle"}
		}
		ag.Key = key
		ag.SessionID = sn.ID
		ag.AgentID = aid
		ag.IsMain = true
		ag.Name = "主 Agent（Orchestrator）"
		if sn.Model != "" {
			ag.Model = sn.Model
		}
		if sn.Running && ag.Status == "idle" {
			ag.Status = "running"
		}
		agents = append(agents, ag)
	}
	for _, a := range snap.Agents {
		key := a.SessionID + "/" + a.AgentID
		ag, ok := existing[key]
		if !ok {
			ag = obsAgent{SessionID: a.SessionID, AgentID: a.AgentID, Status: "idle"}
		}
		ag.Key = key
		ag.SessionID = a.SessionID
		ag.AgentID = a.AgentID
		ag.Name = a.Name
		ag.Model = a.Model
		ag.Tool = a.Tool
		ag.IsMain = false
		agents = append(agents, ag)
	}
	o.agents.Set(agents)

	tasks := make([]obsTask, 0, len(snap.Tasks))
	seen := map[string]bool{}
	for _, t := range snap.Tasks {
		seen[t.ID] = true
		tasks = append(tasks, obsTask{
			ID: t.ID, SessionID: t.SessionID, Title: t.Title,
			Status: t.Status, Error: t.Error, CreatedAt: t.CreatedAt,
		})
	}
	for _, t := range o.tasks.Peek() {
		if !seen[t.ID] {
			tasks = append(tasks, t)
		}
	}
	o.tasks.Set(tasks)
	o.lastSynced.Set(time.Now().UnixMilli())
	o.syncError.Set("")
}

// applyEvent 收集事件并按 100ms 批量提交（只读聊天增量等高频事件已在调用方过滤）。
func (o *observabilityState) applyEvent(ev eventbus.Event) {
	if ev.Type == eventbus.EvChatDelta {
		return
	}
	o.pending = append(o.pending, ev)
	if len(o.pending) > 400 {
		o.pending = o.pending[len(o.pending)-400:]
	}
	if !o.flushScheduled {
		o.flushScheduled = true
		time.AfterFunc(100*time.Millisecond, func() {
			o.post(func() { o.flush() })
		})
	}
}

func (o *observabilityState) flush() {
	o.flushScheduled = false
	batch := o.pending
	o.pending = nil
	if len(batch) == 0 {
		return
	}
	sessions := append([]obsSession(nil), o.sessions.Peek()...)
	agents := append([]obsAgent(nil), o.agents.Peek()...)
	tasks := append([]obsTask(nil), o.tasks.Peek()...)
	events := append([]obsEvent(nil), o.events.Peek()...)
	nextID := o.nextEventID

	addEvent := func(ev eventbus.Event, kind, text string) {
		nextID++
		events = append(events, obsEvent{
			ID: nextID, At: time.Now().UnixMilli(), Kind: kind, Type: ev.Type, Text: text, SessionID: ev.SessionID,
		})
		if len(events) > 500 {
			events = events[len(events)-500:]
		}
	}
	ensureSession := func(id string) {
		if id == "" {
			return
		}
		for i := range sessions {
			if sessions[i].ID == id {
				return
			}
		}
		sessions = append(sessions, obsSession{ID: id, Title: "新线程"})
	}
	findMain := func(sessionID string) int {
		for i := range agents {
			if agents[i].SessionID == sessionID && agents[i].IsMain {
				return i
			}
		}
		return -1
	}
	ensureMain := func(sessionID, agentID, model string) int {
		if i := findMain(sessionID); i >= 0 {
			if agentID != "" && (agents[i].AgentID == "" || agents[i].AgentID == "main") {
				agents[i].AgentID = agentID
				agents[i].Key = sessionID + "/" + agentID
			}
			if model != "" {
				agents[i].Model = model
			}
			return i
		}
		if agentID == "" {
			agentID = "main"
		}
		agents = append(agents, obsAgent{
			Key: sessionID + "/" + agentID, SessionID: sessionID, AgentID: agentID,
			Name: "主 Agent（Orchestrator）", Model: model, IsMain: true, Status: "idle",
		})
		return len(agents) - 1
	}
	agentFor := func(sessionID, agentID string) int {
		if agentID != "" {
			for i := range agents {
				if agents[i].SessionID == sessionID && agents[i].AgentID == agentID {
					return i
				}
			}
		}
		return ensureMain(sessionID, agentID, "")
	}
	childIdx := func(sessionID, agentID, name string) int {
		for i := range agents {
			if agents[i].SessionID != sessionID || agents[i].IsMain {
				continue
			}
			if (agentID != "" && agents[i].AgentID == agentID) || (name != "" && agents[i].Name == name) {
				return i
			}
		}
		keyword := sessionID + "/" + agentID + "/" + name
		agents = append(agents, obsAgent{
			Key: keyword, SessionID: sessionID, AgentID: agentID, Name: name, Status: "idle",
		})
		return len(agents) - 1
	}

	for _, ev := range batch {
		now := time.Now().UnixMilli()
		switch ev.Type {
		case eventbus.EvChatStarted:
			d, _ := ev.Data.(eventbus.ChatStartedData)
			ensureSession(ev.SessionID)
			i := ensureMain(ev.SessionID, d.AgentID, d.Model)
			agents[i].Status = "running"
			agents[i].CurrentTool = ""
			agents[i].Error = ""
			agents[i].StartedAt = now
			agents[i].ElapsedMS = 0
			for j := range sessions {
				if sessions[j].ID == ev.SessionID {
					sessions[j].Running = true
				}
			}
			addEvent(ev, obsKindSession, fmt.Sprintf("开始对话（模型 %s）", d.Model))

		case eventbus.EvToolCall:
			d, _ := ev.Data.(eventbus.ToolCallData)
			ensureSession(ev.SessionID)
			if strings.HasPrefix(d.Tool, "dispatch_") || d.Tool == "send_message" {
				name := ""
				if strings.HasPrefix(d.Tool, "dispatch_") {
					name = strings.TrimPrefix(d.Tool, "dispatch_")
				} else {
					var parsed struct {
						To string `json:"to"`
					}
					if json.Unmarshal([]byte(d.Args), &parsed) == nil {
						name = parsed.To
					}
				}
				if name == "" {
					name = "agent"
				}
				ci := childIdx(ev.SessionID, d.AgentID, name)
				agents[ci].Name = name
				agents[ci].Tool = d.Tool
				agents[ci].CurrentTool = d.Tool
				agents[ci].Status = "running"
				agents[ci].Error = ""
				agents[ci].StartedAt = now
				agents[ci].ElapsedMS = 0
				addEvent(ev, obsKindTool, "分派子 Agent："+name)
			} else {
				ai := agentFor(ev.SessionID, d.AgentID)
				agents[ai].Status = "running"
				agents[ai].CurrentTool = d.Tool
				if agents[ai].StartedAt == 0 {
					agents[ai].StartedAt = now
				}
				addEvent(ev, obsKindTool, "工具 "+d.Tool+" "+truncateOneLine(d.Args, 120))
			}

		case eventbus.EvToolResult:
			d, _ := ev.Data.(eventbus.ToolResultData)
			if strings.HasPrefix(d.Tool, "dispatch_") || d.Tool == "send_message" {
				for i := range agents {
					if agents[i].SessionID == ev.SessionID && !agents[i].IsMain && agents[i].Tool == d.Tool {
						agents[i].Status = "done"
						agents[i].CurrentTool = ""
						if agents[i].StartedAt > 0 {
							agents[i].ElapsedMS = now - agents[i].StartedAt
						}
					}
				}
			} else {
				for i := range agents {
					if agents[i].SessionID == ev.SessionID && agents[i].CurrentTool == d.Tool {
						agents[i].CurrentTool = ""
						break
					}
				}
			}
			addEvent(ev, obsKindTool, "结果 "+d.Tool+"："+truncateOneLine(d.Content, 120))

		case eventbus.EvLLMUsage:
			d, _ := ev.Data.(eventbus.LLMUsageData)
			ai := agentFor(ev.SessionID, d.AgentID)
			if d.Model != "" && agents[ai].Model == "" {
				agents[ai].Model = d.Model
			}
			agents[ai].TokensIn += d.InputTokens
			agents[ai].TokensOut += d.OutputTokens
			agents[ai].Cost += d.CostIn + d.CostOut
			addEvent(ev, obsKindModel, fmt.Sprintf("模型 %s：入 %d / 出 %d tokens（¥%.4f）",
				d.Model, d.InputTokens, d.OutputTokens, d.CostIn+d.CostOut))

		case eventbus.EvChatDone:
			d, _ := ev.Data.(eventbus.ChatDoneData)
			if i := findMain(ev.SessionID); i >= 0 {
				agents[i].Status = "done"
				agents[i].CurrentTool = ""
				if agents[i].StartedAt > 0 {
					agents[i].ElapsedMS = now - agents[i].StartedAt
				}
			}
			for j := range sessions {
				if sessions[j].ID == ev.SessionID {
					sessions[j].Running = false
				}
			}
			addEvent(ev, obsKindSession, fmt.Sprintf("对话完成（总 tokens %d）", d.TotalTokens))

		case eventbus.EvChatError:
			msg := "未知错误"
			if m, ok := ev.Data.(map[string]string); ok && m["message"] != "" {
				msg = m["message"]
			}
			if i := findMain(ev.SessionID); i >= 0 {
				agents[i].Status = "failed"
				agents[i].Error = msg
				agents[i].CurrentTool = ""
				if agents[i].StartedAt > 0 {
					agents[i].ElapsedMS = now - agents[i].StartedAt
				}
			}
			for j := range sessions {
				if sessions[j].ID == ev.SessionID {
					sessions[j].Running = false
				}
			}
			addEvent(ev, obsKindError, "对话出错："+msg)

		case eventbus.EvApprovalRequest:
			d, _ := ev.Data.(eventbus.ApprovalRequestData)
			ai := agentFor(ev.SessionID, d.AgentID)
			agents[ai].Status = "blocked"
			addEvent(ev, obsKindApproval, fmt.Sprintf("需要审批：%s %s", d.Tool, d.Path))

		case eventbus.EvApprovalDecided:
			d, _ := ev.Data.(eventbus.ApprovalDecidedData)
			for i := range agents {
				if agents[i].SessionID == ev.SessionID && agents[i].Status == "blocked" {
					agents[i].Status = "running"
				}
			}
			verdict := "已拒绝"
			if d.Approved {
				verdict = "已批准"
			}
			addEvent(ev, obsKindApproval, "审批"+verdict+"："+shortPlain(d.ID))

		case eventbus.EvModelFallback:
			d, _ := ev.Data.(eventbus.ModelFallbackData)
			ai := agentFor(ev.SessionID, d.AgentID)
			agents[ai].Model = d.To
			addEvent(ev, obsKindModel, fmt.Sprintf("主模型不可用，已切换到「%s」（%s）", d.To, d.Reason))

		case eventbus.EvAgentMessage:
			d, _ := ev.Data.(eventbus.AgentMessageData)
			from := d.FromName
			if from == "" {
				from = d.From
			}
			if from == "" {
				from = "agent"
			}
			to := d.ToName
			if to == "" {
				to = d.To
			}
			if to == "" {
				to = "agent"
			}
			text := fmt.Sprintf("%s → %s：%s", from, to, truncateOneLine(d.Content, 100))
			if d.Error != "" {
				text += "（失败：" + d.Error + "）"
			}
			addEvent(ev, obsKindMessage, text)

		case eventbus.EvAgentSmith:
			d, _ := ev.Data.(eventbus.AgentSmithData)
			if d.Phase == "started" {
				continue
			}
			text := "agent-smith " + d.Phase
			if d.Name != "" {
				text += " " + d.Name
			}
			if d.Reason != "" {
				text += "：" + d.Reason
			}
			if d.Error != "" {
				text += "：" + d.Error
			}
			addEvent(ev, obsKindSmith, text)

		case eventbus.EvContextCompressed:
			d, _ := ev.Data.(eventbus.ContextCompressedData)
			addEvent(ev, obsKindCompress, fmt.Sprintf("上下文压缩：%d → %d tokens（%s）",
				d.BeforeTokens, d.AfterTokens, d.Strategy))

		case eventbus.EvTaskState:
			d, _ := ev.Data.(eventbus.TaskStateData)
			found := -1
			for i := range tasks {
				if tasks[i].ID == d.TaskID {
					found = i
					break
				}
			}
			if found < 0 {
				tasks = append(tasks, obsTask{
					ID: d.TaskID, SessionID: ev.SessionID, Title: d.Title,
					Status: d.Status, Error: d.Error, CreatedAt: time.Now(),
				})
			} else {
				tasks[found].Status = d.Status
				if d.Error != "" {
					tasks[found].Error = d.Error
				}
				if d.Title != "" {
					tasks[found].Title = d.Title
				}
			}
			title := d.Title
			if title == "" {
				title = shortPlain(d.TaskID)
			}
			addEvent(ev, obsKindTask, fmt.Sprintf("任务「%s」：%s", title, d.Status))
		}
	}

	o.nextEventID = nextID
	o.sessions.Set(sessions)
	o.agents.Set(agents)
	o.tasks.Set(tasks)
	o.events.Set(events)
	if o.eventAutoScroll.Peek() && len(batch) > 0 {
		o.post(func() {
			if o.eventAutoScroll.Peek() {
				o.scrollEventsEnd()
			}
		})
	}
}

// scrollEventsEnd 将事件流滚动视图滚到底部（自动滚动开启时）。
func (o *observabilityState) scrollEventsEnd() {
	if o.eventsScrollOK && o.eventsScroll.Valid() {
		o.eventsScroll.ScrollTo(0, 1e9)
	}
}

func (o *observabilityState) selectTrace(id string) {
	o.selectedTrace.Set(id)
	o.spans.Set(nil)
	go func() {
		spans, err := o.app.deps.Observability.TraceSpans(id)
		o.post(func() {
			if o.selectedTrace.Peek() != id {
				return
			}
			if err != nil {
				o.traceErr.Set(err.Error())
				return
			}
			o.traceErr.Set("")
			o.spans.Set(spans)
		})
	}()
}

func (o *observabilityState) loadTraces() {
	// 不在调用处（可能是组件渲染期）同步写信号，错误清空放到回调里。
	go func() {
		list, err := o.app.deps.Observability.ListTraces(50)
		o.post(func() {
			if err != nil {
				o.traceErr.Set(err.Error())
				return
			}
			o.traceErr.Set("")
			o.traces.Set(list)
		})
	}()
}

// ---- 视图 ----

func (o *observabilityState) view() {
	o.ctx.Store(ui.Current())
	o.ensureLoaded()
	ui.Column().Style(fillCol, s.MinWidth(820), s.Align(s.Stretch), s.Padding(12), s.Gap(8), s.Background(s.Palette.Background)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(observabilityWindowName).Style(s.FontSize(16), s.FontWeight(s.Bold), s.Grow(1))
			ui.Segmented(o.viewIdx, "实时协作", "追踪").Label("观测视图")
		})
		o.summaryView()
		ui.Box().Style(divider)
		ui.Show(func() bool { return o.viewIdx.Get() == 0 }, func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Align(s.Stretch), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), obsColCard).Children(func() {
					ui.Text("Agent 协作拓扑").Style(s.FontWeight(s.Bold))
					ui.Box().Style(divider)
					ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
						ui.Dynamic(func() { o.topologyView() })
					})
				})
				ui.Column().Style(s.Width(430), s.NoShrink(true), s.Height(s.Fill), obsColCard).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text("事件流").Style(s.FontWeight(s.Bold), s.Grow(1))
						ui.Button(func() string {
							if o.eventAutoScroll.Get() {
								return "⏸"
							}
							return "▶"
						}).Tooltip("暂停/恢复事件流自动滚动").OnClick(func() {
							on := !o.eventAutoScroll.Peek()
							o.eventAutoScroll.Set(on)
							if on {
								o.scrollEventsEnd()
							}
						})
						ui.Select(o.eventFilter, []string{"全部", "工具", "私聊", "审批", "任务", "其他"}).Label("事件过滤").Style(s.Width(110))
					})
					ui.Box().Style(divider)
					sv := ui.ScrollView()
					sv.Style(s.Grow(1), s.MinHeight(0))
					sv.Children(func() {
						ui.Dynamic(func() { o.eventsView() })
					})
					o.eventsScroll = sv
					o.eventsScrollOK = true
				})
			})
			ui.Box().Style(divider)
			ui.Dynamic(func() { o.tasksBarView() })
		}, func() {
			o.tracesView()
		})
	})
}

func (o *observabilityState) summaryView() {
	ui.Dynamic(func() {
		agents := o.agents.Get()
		var running, blocked int
		var in, out int64
		var cost float64
		for _, a := range agents {
			switch a.Status {
			case "running":
				running++
			case "blocked":
				blocked++
			}
			in += a.TokensIn
			out += a.TokensOut
			cost += a.Cost
		}
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(10), s.Align(s.Center)).Children(func() {
			ui.Text(fmt.Sprintf("运行中 %d", running)).Style(s.FontSize(12), s.TextColor(s.Palette.Success))
			ui.Text(fmt.Sprintf("阻塞 %d", blocked)).Style(s.FontSize(12), s.TextColor(s.Palette.Warning))
			ui.Text(fmt.Sprintf("Agent %d", len(agents))).Style(s.FontSize(12))
			ui.Text("Token " + formatTokens(in+out)).Style(s.FontSize(12))
			ui.Text("成本 " + formatCost(cost)).Style(s.FontSize(12))
			ui.Show(func() bool { return o.syncError.Get() != "" }, func() {
				ui.Text(o.syncError).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
			})
			ui.Spacer()
			ui.Text(func() string {
				ts := o.lastSynced.Get()
				if ts == 0 {
					return "未同步"
				}
				return "同步于 " + formatClock(ts)
			}).Style(smallMuted)
			ui.Button("刷新").Tooltip("重新同步快照").OnClick(o.refresh)
		})
	})
}

func (o *observabilityState) topologyView() {
	sessions := o.sessions.Get()
	agents := o.agents.Get()
	if len(sessions) == 0 {
		ui.Text("暂无会话活动。在主窗口发起一轮对话后，这里会显示 Agent 协作状态。").Style(smallMuted)
		return
	}
	for i := range sessions {
		sess := sessions[i]
		ui.Column().Style(cardStyle).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
				title := sess.Title
				if title == "" {
					title = "新线程"
				}
				ui.Text(title).Style(s.FontWeight(s.Bold), s.Grow(1))
				label := "空闲"
				if sess.Running {
					label = "运行中"
				}
				ui.Text(label).Style(smallMuted)
			})
			var mainAg *obsAgent
			var children []obsAgent
			for j := range agents {
				if agents[j].SessionID != sess.ID {
					continue
				}
				if agents[j].IsMain {
					if mainAg == nil {
						a := agents[j]
						mainAg = &a
					}
				} else {
					children = append(children, agents[j])
				}
			}
			if mainAg != nil {
				o.agentCard(*mainAg)
			}
			for _, c := range children {
				o.agentCard(c)
			}
			if mainAg == nil && len(children) == 0 {
				ui.Text("暂无 Agent 活动").Style(smallMuted)
			}
		})
	}
}

func (o *observabilityState) agentCard(a obsAgent) {
	ui.Column().Style(cardStyle, s.Padding(8), s.Gap(3)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
			name := a.Name
			if a.IsMain {
				name = "主 Agent（Orchestrator）"
			}
			if name == "" {
				name = "Agent"
			}
			ui.Text(name).Style(s.FontSize(12), s.FontWeight(s.Bold), s.Grow(1))
			model := a.Model
			if model == "" && !a.IsMain {
				model = "跟随主模型"
			}
			ui.Text(model).Style(smallMuted)
		})
		ui.Text(obsAgentDetail(a)).Style(s.FontSize(12))
		ui.Text(fmt.Sprintf("%s · %s / %s tokens · %s",
			obsStatusLabel(a.Status), formatTokens(a.TokensIn), formatTokens(a.TokensOut), formatCost(a.Cost))).Style(smallMuted)
	})
}

func (o *observabilityState) eventsView() {
	evs := o.events.Get()
	filter := o.eventFilter.Get()
	if len(evs) == 0 {
		ui.Text("暂无事件").Style(smallMuted)
		return
	}
	start := 0
	if len(evs) > 200 {
		start = len(evs) - 200
	}
	shown := 0
	for _, ev := range evs[start:] {
		if !obsEventMatches(ev.Kind, filter) {
			continue
		}
		shown++
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(formatClock(ev.At)).Style(smallMuted)
			ui.Text(obsKindLabels[ev.Kind]).Style(s.FontSize(11), s.FontWeight(s.Bold), s.Width(34))
			ui.Text(ev.Text).Style(s.FontSize(12), s.Grow(1))
		})
	}
	if shown == 0 {
		ui.Text("暂无匹配事件").Style(smallMuted)
	}
}

func (o *observabilityState) tasksBarView() {
	tasks := o.tasks.Get()
	if len(tasks) == 0 {
		ui.Text("暂无任务").Style(smallMuted)
		return
	}
	var active []obsTask
	for _, t := range tasks {
		if t.Status == "running" || t.Status == "blocked" {
			active = append(active, t)
		}
	}
	list := active
	if len(list) == 0 {
		sorted := append([]obsTask(nil), tasks...)
		sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].CreatedAt.After(sorted[j].CreatedAt) })
		if len(sorted) > 4 {
			sorted = sorted[:4]
		}
		list = sorted
	} else if len(list) > 8 {
		list = list[:8]
	}
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(10), s.Align(s.Center)).Children(func() {
		for _, t := range list {
			title := t.Title
			if title == "" {
				title = shortPlain(t.ID)
			}
			label, color := taskStatusMeta(t.Status)
			ui.Text(label+" · "+title).Style(s.FontSize(12), s.TextColor(color))
		}
	})
}

func (o *observabilityState) tracesView() {
	if !o.traceLoaded {
		o.traceLoaded = true
		o.loadTraces()
	}
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Grow(1), s.Width(s.Fill), s.MinHeight(0),
		s.Align(s.Stretch), s.Gap(8),
	).Children(func() {
		// 左列：追踪列表
		ui.Column().Style(s.Width(320), s.NoShrink(true), s.Height(s.Fill), obsColCard).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				ui.Text("追踪").Style(s.FontWeight(s.Bold), s.Grow(1))
				ui.Button("刷新").Tooltip("刷新追踪").OnClick(o.loadTraces)
			})
			ui.Box().Style(divider)
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Dynamic(func() {
					if e := o.traceErr.Get(); e != "" {
						ui.Text(e).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
						return
					}
					traces := o.traces.Get()
					if len(traces) == 0 {
						ui.Text("暂无追踪数据。请在设置 → 可观测性中选择「写入 SQLite」并重启应用。").Style(smallMuted)
						return
					}
					sel := o.selectedTrace.Get()
					for _, tr := range traces {
						tr := tr
						bg := s.Background(s.Transparent)
						if tr.TraceID == sel {
							bg = s.Background(s.Palette.SurfaceHover)
						}
						ui.Column().Style(s.Padding(4, 6), s.Radius(4), bg, s.Cursor(s.CursorPointer)).
							OnClick(func() { o.selectTrace(tr.TraceID) }).Children(func() {
							name := tr.RootName
							if name == "" {
								name = shortPlain(tr.TraceID)
							}
							ui.Text(name).Style(s.FontSize(12), s.FontWeight(s.Bold))
							ui.Text(fmt.Sprintf("%d span · %s · %s", tr.SpanCount,
								formatDuration(tr.DurationMS), formatClock(tr.StartedAt.UnixMilli()))).Style(smallMuted)
						})
					}
				})
			})
		})
		// 右列：span 详情
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Height(s.Fill), obsColCard).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				ui.Text(func() string {
					sel := o.selectedTrace.Get()
					if sel == "" {
						return "Span 详情"
					}
					return "Trace " + shortPlain(sel)
				}).Style(s.FontWeight(s.Bold), s.Grow(1))
				ui.Text(func() string {
					if o.selectedTrace.Get() == "" {
						return ""
					}
					return fmt.Sprintf("%d span", len(o.spans.Get()))
				}).Style(smallMuted)
			})
			ui.Box().Style(divider)
			ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				ui.Dynamic(func() {
					sel := o.selectedTrace.Get()
					if e := o.traceErr.Get(); e != "" {
						ui.Text(e).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
						return
					}
					if sel == "" {
						ui.Text("从左侧选择一条追踪查看 span 详情。").Style(smallMuted)
						return
					}
					spans := o.spans.Get()
					if len(spans) == 0 {
						ui.Text("加载中…").Style(smallMuted)
						return
					}
					byID := make(map[string]store.SpanRow, len(spans))
					for _, sp := range spans {
						byID[sp.SpanID] = sp
					}
					for _, sp := range spans {
						depth := obsSpanDepth(sp, byID)
						indent := ""
						if depth > 0 {
							indent = strings.Repeat("    ", depth)
						}
						ui.Text(fmt.Sprintf("%s%s  ·  %s · %s", indent, sp.Name, sp.Kind, formatDuration(sp.DurationMS))).
							Style(s.FontSize(12), s.TextColor(obsSpanColor(sp.Status)))
					}
				})
			})
		})
	})
}

func obsSpanColor(status string) s.Color {
	st := strings.ToLower(status)
	if strings.Contains(st, "error") {
		return s.Palette.Danger
	}
	if strings.Contains(st, "ok") {
		return s.Palette.Text
	}
	return s.Palette.TextMuted
}

// ---- 格式化与辅助 ----

func obsStatusLabel(status string) string {
	switch status {
	case "running":
		return "运行中"
	case "blocked":
		return "等待审批"
	case "done":
		return "完成"
	case "failed":
		return "失败"
	default:
		return "空闲"
	}
}

func obsAgentDetail(a obsAgent) string {
	switch {
	case a.Status == "blocked":
		return "等待审批…"
	case a.CurrentTool != "":
		return "当前工具：" + a.CurrentTool
	case a.Status == "running":
		return "思考中…"
	case a.Status == "failed" && a.Error != "":
		return "错误：" + a.Error
	case a.Status == "done" && a.ElapsedMS > 0:
		return "最近耗时 " + formatDuration(float64(a.ElapsedMS))
	default:
		return "空闲"
	}
}

func obsEventMatches(kind, filter string) bool {
	switch filter {
	case "", "全部":
		return true
	case "工具":
		return kind == obsKindTool
	case "私聊":
		return kind == obsKindMessage
	case "审批":
		return kind == obsKindApproval
	case "任务":
		return kind == obsKindTask
	case "其他":
		switch kind {
		case obsKindModel, obsKindCompress, obsKindSession, obsKindSmith, obsKindError:
			return true
		}
		return false
	}
	return true
}

func obsSpanDepth(sp store.SpanRow, byID map[string]store.SpanRow) int {
	depth := 0
	cur := sp
	seen := map[string]bool{}
	for cur.ParentSpanID != "" && !seen[cur.ParentSpanID] {
		seen[cur.ParentSpanID] = true
		parent, ok := byID[cur.ParentSpanID]
		if !ok {
			break
		}
		depth++
		cur = parent
		if depth > 20 {
			break
		}
	}
	return depth
}

func shortPlain(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func truncateOneLine(text string, max int) string {
	text = strings.ReplaceAll(text, "\n", " ")
	text = strings.ReplaceAll(text, "\r", "")
	text = strings.TrimSpace(text)
	if r := []rune(text); len(r) > max {
		return string(r[:max]) + "…"
	}
	return text
}

func formatClock(ms int64) string {
	if ms == 0 {
		return ""
	}
	return time.UnixMilli(ms).Format("15:04:05")
}

func formatDuration(ms float64) string {
	if ms <= 0 {
		return "0ms"
	}
	if ms < 1000 {
		return fmt.Sprintf("%.0fms", ms)
	}
	if ms < 60000 {
		return fmt.Sprintf("%.1fs", ms/1000)
	}
	return fmt.Sprintf("%.1fm", ms/60000)
}

func formatTokens(n int64) string {
	if n >= 1000000 {
		return fmt.Sprintf("%.1fM", float64(n)/1000000)
	}
	if n >= 1000 {
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%d", n)
}

func formatCost(v float64) string {
	return fmt.Sprintf("¥%.4f", v)
}
