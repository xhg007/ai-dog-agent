// Package nativeui 是 ai-dog-agent 的 MyGo 原生 UI 层（纯 Go，无 HTML/TS/WebView）。
package nativeui

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ai-dog-agent/internal/agent"
	"ai-dog-agent/internal/config"
	"ai-dog-agent/internal/eventbus"
	"ai-dog-agent/internal/service"
)

const (
	appTitle                = "ai-dog-agent"
	observabilityWindowName = "Agent 协作观测台"
)

// Deps 原生 UI 层依赖的服务集合。
type Deps struct {
	Bus           *eventbus.Bus
	Chats         *agent.ChatService
	Config        *service.ConfigService
	Workspace     *service.WorkspaceService
	Approval      *service.ApprovalService
	Question      *service.QuestionService
	Tasks         *service.TaskService
	MCP           *service.MCPService
	Observability *service.ObservabilityService
	// IconPNG 应用图标 PNG 原始数据（用于系统托盘图标）。
	IconPNG []byte
}

// pendingApproval 待审批请求（按会话归集到对话页展示）。
type pendingApproval struct {
	ID        string
	SessionID string
	AgentID   string
	Tool      string
	Path      string
	Preview   string
}

// pendingQuestion 待回答提问（按会话归集到对话页展示）。
type pendingQuestion struct {
	ID        string
	SessionID string
	AgentID   string
	Question  string
	Options   []eventbus.QuestionOptionData
	Multi     bool
}

// App 持有原生 UI 的全部状态与视图。
type App struct {
	deps Deps

	// ctx 主窗口的 ui.Context：后台 goroutine 通过 Post 回到主线程更新状态。
	ctx atomic.Pointer[ui.Context]

	// 全局信号（只在主线程读写）
	page          *ui.Signal[string] // chat | settings | terminal
	sideView      *ui.Signal[int]    // 0 项目 1 最近 2 任务 3 文件
	threads       *ui.Signal[[]agent.SessionInfo]
	activeID      *ui.Signal[string]
	wsPath        *ui.Signal[string]
	workspaces    *ui.Signal[[]string]
	searchQuery   *ui.Signal[string]
	filter        *ui.Signal[string] // 全部 | 运行中
	approvals     *ui.Signal[[]pendingApproval]
	questions     *ui.Signal[[]pendingQuestion]
	reviewOpen    *ui.Signal[bool]
	settingsDirty *ui.Signal[bool]

	sidebarOpen       *ui.Signal[bool]
	collapseRev       *ui.Signal[int]
	collapsedProjects map[string]bool
	searchEl          *ui.TextInputElement

	sidebarWidth *ui.Signal[float32]
	reviewWidth  *ui.Signal[float32]
	theme        *ui.Signal[string] // dark | light | system
	vibrancy     *ui.Signal[string] // "" | mica | acrylic | sidebar | glass
	mainWin      *mygo.Window
	tray         *mygo.Tray
	quitting     bool

	prefsMu      sync.Mutex
	prefsPending uiPrefs
	prefsTimer   *time.Timer

	// 对话框状态
	deleteOpen   *ui.Signal[bool]
	deleteID     string
	leaveOpen    *ui.Signal[bool]
	trustOpen    *ui.Signal[bool]
	trustStatus  *ui.Signal[*config.ProjectStatus]
	trustBusy    *ui.Signal[bool]
	trustConfirm *ui.Signal[bool]
	trustError   *ui.Signal[string]

	// 页面子状态
	th       *threadState
	st       *settingsState
	tk       *tasksState
	rv       *reviewState
	terminal *terminalState
	files    *filesState

	obsMu sync.Mutex
	obs   *observabilityState
}

// New 创建原生 UI 应用层。
func New(deps Deps) *App {
	prefs := loadUIPrefs()
	sidebarOpen := true
	if prefs.SidebarOpen != nil {
		sidebarOpen = *prefs.SidebarOpen
	}
	reviewOpen := false
	if prefs.ReviewOpen != nil {
		reviewOpen = *prefs.ReviewOpen
	}
	a := &App{
		deps:              deps,
		page:              ui.NewSignal("chat"),
		sideView:          ui.NewSignal(0),
		threads:           ui.NewSignalFunc[[]agent.SessionInfo](nil, nil),
		activeID:          ui.NewSignal(""),
		wsPath:            ui.NewSignal(""),
		workspaces:        ui.NewSignalFunc[[]string](nil, nil),
		searchQuery:       ui.NewSignal(""),
		filter:            ui.NewSignal("全部"),
		approvals:         ui.NewSignalFunc[[]pendingApproval](nil, nil),
		questions:         ui.NewSignalFunc[[]pendingQuestion](nil, nil),
		reviewOpen:        ui.NewSignal(reviewOpen),
		settingsDirty:     ui.NewSignal(false),
		sidebarOpen:       ui.NewSignal(sidebarOpen),
		sidebarWidth:      ui.NewSignal(prefs.SidebarWidth),
		reviewWidth:       ui.NewSignal(prefs.ReviewWidth),
		theme:             ui.NewSignal(prefs.Theme),
		vibrancy:          ui.NewSignal(prefs.Vibrancy),
		collapseRev:       ui.NewSignal(0),
		collapsedProjects: map[string]bool{},
		deleteOpen:        ui.NewSignal(false),
		leaveOpen:         ui.NewSignal(false),
		trustOpen:         ui.NewSignal(false),
		trustStatus:       ui.NewSignal[*config.ProjectStatus](nil),
		trustBusy:         ui.NewSignal(false),
		trustConfirm:      ui.NewSignal(false),
		trustError:        ui.NewSignal(""),
	}
	a.th = newThreadState(a)
	a.st = newSettingsState(a)
	a.tk = newTasksState(a)
	a.rv = newReviewState(a)
	a.terminal = newTerminalState(a)
	a.files = newFilesState(a)
	return a
}

// Start 在应用就绪后调用：加载初始状态、接入事件总线并创建主窗口。
func (a *App) Start() {
	a.initState()
	a.startBusSink()
	a.applyTheme()
	opts := mygo.WindowOptions{
		Title:           appTitle,
		Width:           1400,
		Height:          900,
		MinWidth:        1120,
		MinHeight:       700,
		BackgroundColor: backgroundColorForTheme(a.theme.Peek()),
		Content:         ui.View(a.view),
	}
	if vib := vibrancyOf(a.vibrancy.Peek()); vib != mygo.VibrancyNone {
		// 系统材质需要透明窗口背景才能透出；主内容区在启用材质时使用透明背景。
		opts.Transparent = true
		opts.Vibrancy = vib
		opts.BackgroundColor = ""
	}
	a.mainWin = mygo.NewWindow(opts)
	// 关闭主窗口时隐藏到系统托盘（真正退出走托盘菜单或应用退出流程）。
	a.mainWin.OnClose(func(e *mygo.CloseEvent) {
		if a.quitting || a.tray == nil {
			return
		}
		e.PreventDefault()
		a.mainWin.Hide()
	})
	mygo.App.OnBeforeQuit(func(_ *mygo.QuitEvent) {
		a.quitting = true
		a.terminal.close()
	})
	// 回到窗口时清掉已看过的系统通知。
	mygo.App.OnDidBecomeActive(func() { mygo.ClearNotifications() })
	a.setupTray()
}

// initState 载入会话/工作区/待审批等初始状态（主线程）。
func (a *App) initState() {
	a.threads.Set(a.deps.Chats.ListSessions())
	a.workspaces.Set(a.deps.Workspace.ListWorkspaces())
	a.wsPath.Set(a.deps.Workspace.GetWorkspace())
	a.loadPendingApprovals()
	a.loadPendingQuestions()

	if ts := a.threads.Peek(); len(ts) > 0 {
		a.activeID.Set(ts[0].ID)
	} else if id := a.deps.Chats.NewSession(); id != "" {
		a.activeID.Set(id)
		a.refreshThreads()
	}
	a.th.load(a.activeID.Peek())
	a.th.refreshModels()
	a.checkTrust()
}

// loadPendingApprovals 对账当前待审批请求（恢复重启前遗留的审批卡片）。
func (a *App) loadPendingApprovals() {
	pending := a.deps.Approval.ListPending()
	if len(pending) == 0 {
		return
	}
	cur := a.approvals.Peek()
	for _, p := range pending {
		if p.SessionID == "" {
			continue
		}
		exists := false
		for _, x := range cur {
			if x.ID == p.ID {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		cur = append(cur, pendingApproval{
			ID: p.ID, SessionID: p.SessionID, AgentID: p.AgentID,
			Tool: p.Tool, Path: p.Path, Preview: p.Preview,
		})
	}
	a.approvals.Set(cur)
}

// loadPendingQuestions 对账当前待回答的提问（恢复重启前遗留的提问卡片）。
func (a *App) loadPendingQuestions() {
	if a.deps.Question == nil {
		return
	}
	pending := a.deps.Question.ListPending()
	if len(pending) == 0 {
		return
	}
	cur := a.questions.Peek()
	for _, p := range pending {
		if p.SessionID == "" {
			continue
		}
		exists := false
		for _, x := range cur {
			if x.ID == p.ID {
				exists = true
				break
			}
		}
		if exists {
			continue
		}
		cur = append(cur, pendingQuestion{
			ID: p.ID, SessionID: p.SessionID, AgentID: p.AgentID,
			Question: p.Question, Options: p.Options, Multi: p.Multi,
		})
	}
	a.questions.Set(cur)
}

// post 把 fn 投递到主线程（从后台 goroutine 调用）。
func (a *App) post(fn func()) {
	if c := a.ctx.Load(); c != nil {
		c.Post(fn)
	}
}

// startBusSink 接入事件总线：每条事件都投递回主线程处理。
func (a *App) startBusSink() {
	a.deps.Bus.SetSink(func(ev eventbus.Event) {
		c := a.ctx.Load()
		if c == nil {
			return
		}
		c.Post(func() { a.applyEvent(ev) })
	})
}

// applyEvent 在主线程处理事件总线推送。
func (a *App) applyEvent(ev eventbus.Event) {
	switch ev.Type {
	case eventbus.EvApprovalRequest:
		if d, ok := ev.Data.(eventbus.ApprovalRequestData); ok {
			a.addApproval(pendingApproval{
				ID: d.ID, SessionID: d.SessionID, AgentID: d.AgentID,
				Tool: d.Tool, Path: d.Path, Preview: d.Preview,
			})
		}
	case eventbus.EvApprovalDecided:
		if d, ok := ev.Data.(eventbus.ApprovalDecidedData); ok {
			a.removeApproval(d.ID)
		}
	case eventbus.EvQuestionRequest:
		if d, ok := ev.Data.(eventbus.QuestionRequestData); ok {
			a.addQuestion(pendingQuestion{
				ID: d.ID, SessionID: d.SessionID, AgentID: d.AgentID,
				Question: d.Question, Options: d.Options, Multi: d.Multi,
			})
		}
	case eventbus.EvQuestionAnswered:
		if d, ok := ev.Data.(eventbus.QuestionAnsweredData); ok {
			a.removeQuestion(d.ID)
		}
	case eventbus.EvChatStarted, eventbus.EvChatDone, eventbus.EvChatError, eventbus.EvTaskState:
		// chat_delta 每个 token 都会来，绝不能在这里刷新会话列表。
		a.refreshThreads()
		switch ev.Type {
		case eventbus.EvChatDone:
			if d, ok := ev.Data.(eventbus.ChatDoneData); ok {
				a.notifyTaskFinished(ev.SessionID, true, d.Content)
			}
		case eventbus.EvChatError:
			msg := ""
			if m, ok := ev.Data.(map[string]string); ok {
				msg = m["message"]
			}
			a.notifyTaskFinished(ev.SessionID, false, msg)
		}
	}
	a.th.applyEvent(ev)
	a.tk.applyEvent(ev)
	a.rv.applyEvent(ev)
	if o := a.getObs(); o != nil && ev.Type != eventbus.EvChatDelta {
		o.applyEvent(ev)
	}
}

func (a *App) addApproval(p pendingApproval) {
	cur := a.approvals.Peek()
	for _, x := range cur {
		if x.ID == p.ID {
			return
		}
	}
	next := make([]pendingApproval, 0, len(cur)+1)
	next = append(next, cur...)
	next = append(next, p)
	a.approvals.Set(next)
}

func (a *App) removeApproval(id string) {
	cur := a.approvals.Peek()
	next := make([]pendingApproval, 0, len(cur))
	for _, x := range cur {
		if x.ID != id {
			next = append(next, x)
		}
	}
	a.approvals.Set(next)
}

func (a *App) addQuestion(q pendingQuestion) {
	cur := a.questions.Peek()
	for _, x := range cur {
		if x.ID == q.ID {
			return
		}
	}
	next := make([]pendingQuestion, 0, len(cur)+1)
	next = append(next, cur...)
	next = append(next, q)
	a.questions.Set(next)
}

func (a *App) removeQuestion(id string) {
	cur := a.questions.Peek()
	next := make([]pendingQuestion, 0, len(cur))
	for _, x := range cur {
		if x.ID != id {
			next = append(next, x)
		}
	}
	a.questions.Set(next)
}

// refreshThreads 刷新会话列表（只读内存与磁盘元数据，主线程同步完成）。
func (a *App) refreshThreads() {
	a.threads.Set(a.deps.Chats.ListSessions())
}

func (a *App) refreshWorkspaces() {
	a.workspaces.Set(a.deps.Workspace.ListWorkspaces())
}

// newThread 新建会话并切换过去。
func (a *App) newThread() {
	id := a.deps.Chats.NewSession()
	if id == "" {
		return
	}
	a.activeID.Set(id)
	a.page.Set("chat")
	a.refreshThreads()
	a.th.load(id)
	a.refreshReview()
}

// selectThread 切换活动会话；旧会话绑定的项目与当前不同时同步切换工作区。
func (a *App) selectThread(id string) {
	target := ""
	for _, t := range a.threads.Peek() {
		if t.ID == id {
			target = t.WorkspacePath
			break
		}
	}
	if target != "" && target != a.wsPath.Peek() {
		if err := a.deps.Workspace.SetWorkspace(target); err == nil {
			a.wsPath.Set(target)
			a.refreshWorkspaces()
			a.checkTrust()
			a.terminal.resetForWorkspace()
		}
	}
	a.activeID.Set(id)
	a.page.Set("chat")
	a.th.load(id)
	a.refreshReview()
}

// deleteThread 删除会话；若删除的是当前会话则切到剩余首个（或新建）。
func (a *App) deleteThread(id string) {
	a.deps.Chats.DeleteSession(id)
	a.refreshThreads()
	if id == a.activeID.Peek() {
		if ts := a.threads.Peek(); len(ts) > 0 {
			a.selectThread(ts[0].ID)
		} else {
			a.newThread()
		}
	}
}

// browseWorkspace 打开系统目录选择框并把选中的目录设为工作区。
func (a *App) browseWorkspace() {
	go func() {
		p, err := a.deps.Workspace.BrowseWorkspace()
		if err != nil || p == "" {
			return
		}
		a.post(func() {
			a.wsPath.Set(p)
			a.refreshWorkspaces()
			a.checkTrust()
			a.terminal.resetForWorkspace()
			a.refreshReview()
		})
	}()
}

// checkTrust 检查 .aidog 项目配置是否可信；untrusted/blocked 时弹出确认框。
func (a *App) checkTrust() {
	if a.wsPath.Peek() == "" {
		return
	}
	st, err := a.deps.Config.GetProjectStatus()
	if err != nil {
		return
	}
	if st.Status == config.ProjectUntrusted || st.Status == config.ProjectBlocked {
		s := st
		a.trustError.Set("")
		a.trustConfirm.Set(false)
		a.trustStatus.Set(&s)
		a.trustOpen.Set(true)
	}
}

func (a *App) trustProject() {
	if a.trustBusy.Peek() {
		return
	}
	a.trustBusy.Set(true)
	a.trustError.Set("")
	go func() {
		err := a.deps.Config.TrustProject()
		a.post(func() {
			a.trustBusy.Set(false)
			if err != nil {
				a.trustError.Set(err.Error())
				return
			}
			a.trustOpen.Set(false)
			a.trustStatus.Set(nil)
			a.trustConfirm.Set(false)
			a.refreshThreads()
		})
	}()
}

func (a *App) unblockTrustProject() {
	if a.trustBusy.Peek() {
		return
	}
	a.trustBusy.Set(true)
	a.trustError.Set("")
	go func() {
		err := a.deps.Config.UnblockProject()
		if err == nil {
			err = a.deps.Config.TrustProject()
		}
		a.post(func() {
			a.trustBusy.Set(false)
			if err != nil {
				a.trustError.Set(err.Error())
				return
			}
			a.trustOpen.Set(false)
			a.trustStatus.Set(nil)
			a.trustConfirm.Set(false)
			a.refreshThreads()
		})
	}()
}

func (a *App) dismissTrust() {
	a.trustOpen.Set(false)
	a.trustStatus.Set(nil)
	a.trustConfirm.Set(false)
}

// openSettings 打开/关闭设置页（返回前检查未保存修改）。
func (a *App) openSettings() {
	if a.page.Peek() == "settings" {
		a.requestCloseSettings()
		return
	}
	a.page.Set("settings")
	a.onOpenSettings()
}

func (a *App) requestCloseSettings() {
	if a.settingsDirty.Peek() {
		a.leaveOpen.Set(true)
		return
	}
	a.page.Set("chat")
}

// toggleReview 显示/隐藏右侧审查面板；打开时刷新 diff。
func (a *App) toggleReview() {
	open := !a.reviewOpen.Peek()
	a.reviewOpen.Set(open)
	a.scheduleSavePrefs()
	if open {
		a.rv.refresh()
	}
}

// refreshReview 在右侧审查面板或侧栏「文件」页可见时刷新工作区 diff 与变更列表。
func (a *App) refreshReview() {
	if a.reviewOpen.Peek() || a.sideView.Peek() == 3 {
		a.rv.refresh()
	}
}

// toggleSidebar 显示/隐藏左侧栏。
func (a *App) toggleSidebar() {
	a.sidebarOpen.Set(!a.sidebarOpen.Peek())
	a.scheduleSavePrefs()
}

// rootBg 主内容区背景：启用窗口材质时透明以露出系统材质，否则使用主题背景色。
func (a *App) rootBg() s.Attr {
	return s.Dynamic(func() s.Attr {
		if a.vibrancy.Get() != "" {
			return s.Background(s.Transparent)
		}
		return s.Background(s.Palette.Background)
	})
}

// focusSearch 聚焦侧栏会话搜索框（必要时先展开侧栏）。
func (a *App) focusSearch() {
	if !a.sidebarOpen.Peek() {
		a.sidebarOpen.Set(true)
	}
	if c := ui.Current(); c != nil {
		c.Post(func() {
			if a.searchEl != nil {
				a.searchEl.Focus()
			}
		})
		return
	}
	if a.searchEl != nil {
		a.searchEl.Focus()
	}
}

// toast 显示一条轻提示（需在主线程调用；后台 goroutine 先经 post 投递）。
func (a *App) toast(msg string) {
	if c := a.ctx.Load(); c != nil {
		c.Toast(msg)
	}
}

// OpenObservabilityWindow 打开或聚焦观测台窗口（单例）。
func (a *App) OpenObservabilityWindow() error {
	for _, w := range mygo.Windows() {
		if w.Title() == observabilityWindowName {
			if w.IsMinimized() {
				w.Restore()
			}
			w.Show()
			w.Focus()
			return nil
		}
	}
	o := newObservabilityState(a)
	a.obsMu.Lock()
	a.obs = o
	a.obsMu.Unlock()
	w := mygo.NewWindow(mygo.WindowOptions{
		Title:           observabilityWindowName,
		Width:           1100,
		Height:          760,
		MinWidth:        960,
		MinHeight:       640,
		BackgroundColor: "#0d1117",
		Content:         ui.View(o.view),
	})
	// 窗口重新获得焦点时对账一次快照（主窗口可能新建了会话或 Agent）。
	w.OnFocus(func() { o.refresh() })
	return nil
}

func (a *App) getObs() *observabilityState {
	a.obsMu.Lock()
	defer a.obsMu.Unlock()
	return a.obs
}

// ---- 样式常量 ----

var (
	fillCol    = s.Of(s.Width(s.Fill), s.Height(s.Fill))
	mutedText  = s.TextColor(s.Palette.TextMuted)
	smallMuted = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	rowGap8    = s.Of(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center))
	divider    = s.Of(s.Height(1), s.Width(s.Fill), s.Background(s.Palette.Border))
	cardStyle  = s.Of(s.Padding(10), s.Gap(6), s.Radius(8), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	sidebarStyle = s.Of(
		s.Width(s.Fill), s.Height(s.Fill),
		s.MinWidth(220),
		s.Padding(10), s.Gap(8),
	)
	itemRow = s.Of(
		s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center),
		s.Padding(6, 8), s.Radius(6),
	)
	// composerPill 输入区模型选择 / 附件按钮共用的胶囊样式，保证两者高度一致。
	composerPill = s.Of(
		s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center),
		s.Padding(4, 8), s.Radius(8), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Cursor(s.CursorPointer),
	)
	projectHeader = s.Of(
		s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center),
		s.Padding(8, 10), s.Radius(8),
		s.Background(s.Palette.Background),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	)
)

// ---- 主视图 ----

// view 主窗口视图：左侧栏 + 主内容区（对话/设置）+ 对话框。
func (a *App) view() {
	a.ctx.Store(ui.Current())
	ui.Shortcut(ui.Cmd, ui.KeyN, a.newThread)
	ui.Shortcut(ui.Alt, ui.KeyN, a.newThread)
	ui.Shortcut(ui.Cmd, ui.KeyComma, a.openSettings)
	ui.Shortcut(ui.Cmd, ui.KeyK, a.focusSearch)
	ui.Shortcut(0, ui.KeyEscape, func() {
		if a.page.Peek() != "settings" || a.leaveOpen.Peek() || a.deleteOpen.Peek() || a.trustOpen.Peek() {
			return
		}
		a.requestCloseSettings()
	})

	ui.Split(a.sidebarWidth, func() {
		a.sidebarView()
	}, func() {
		ui.Split(a.reviewWidth, func() {
			ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), a.rootBg()).Children(func() {
				ui.Show(func() bool { return a.page.Get() == "settings" }, func() {
					a.settingsPage()
				}, func() {
					ui.Show(func() bool { return a.page.Get() == "terminal" }, func() {
						a.terminalPage()
					}, func() {
						a.threadPage()
					})
				})
			})
		}, func() {
			a.reviewPanel()
		}).Second().
			Collapsed(func() bool { return a.page.Get() != "chat" || !a.reviewOpen.Get() }).
			Limits(ui.SplitLimits{FirstMin: 560, SecondMin: 300, SecondMax: 640}).
			Reset(380).
			Style(s.Width(s.Fill), s.Height(s.Fill))
	}).Collapsed(a.sidebarOpen).
		Limits(ui.SplitLimits{FirstMin: 220, FirstMax: 420}).
		Reset(250).
		Style(s.Width(s.Fill), s.Height(s.Fill))
	// 拖拽分隔条后防抖保存布局偏好。
	ui.Watch(a.sidebarWidth.Get, func(_, _ float32) { a.scheduleSavePrefs() })
	ui.Watch(a.reviewWidth.Get, func(_, _ float32) { a.scheduleSavePrefs() })
	a.dialogs()
}

// sidebarView 左侧栏：品牌、新建/搜索、视图切换、会话列表或任务列表、底部入口。
func (a *App) sidebarView() {
	ui.Column().Style(sidebarStyle, s.Dynamic(func() s.Attr {
		if a.vibrancy.Get() != "" {
			return s.Background(s.Palette.Surface.Alpha(0.86))
		}
		return s.Background(s.Palette.Surface)
	})).Children(func() {
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text(appTitle).Style(s.FontWeight(s.Bold), s.FontSize(16))
			ui.Text("多 Agent 编码助手").Style(smallMuted)
		})
		appButton("＋ 新建会话").Style(s.Width(s.Fill)).Tooltip("快捷键 Ctrl+N").OnClick(a.newThread)
		search := ui.TextInput(a.searchQuery)
		search.Placeholder("搜索会话")
		search.Label("搜索会话")
		a.searchEl = search
		ui.Segmented(a.sideView, "项目", "最近", "任务", "文件").Label("侧栏视图")
		ui.Row().Style(rowGap8).Children(func() {
			ui.Show(func() bool { return a.sideView.Get() != 2 && a.sideView.Get() != 3 }, func() {
				ui.Select(a.filter, []string{"全部", "运行中"}).Style(s.Grow(1)).Label("筛选会话")
			})
			ui.Show(func() bool { return a.sideView.Get() == 3 }, func() {
				appButton("刷新").Style(s.Grow(1)).Tooltip("刷新文件列表").OnClick(func() { a.files.reload() })
			})
			appButton("＋").Tooltip("添加项目目录").OnClick(a.browseWorkspace)
		})
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				switch a.sideView.Get() {
				case 2:
					a.tasksPanel()
				case 3:
					a.filesPanel()
				default:
					a.threadList()
				}
			})
		})
		ui.Box().Style(divider)
		ui.Row().Style(rowGap8).Children(func() {
			appButton("观测台").Style(s.Grow(1)).Tooltip("打开 Agent 协作观测台").OnClick(func() {
				go func() { _ = a.deps.Observability.OpenWindow() }()
			})
			appButton("设置").Style(s.Grow(1)).OnClick(a.openSettings)
		})
		ui.Text("v0.2").Style(smallMuted)
	})
}

// threadList 会话列表：按项目分组（项目视图）或平铺（最近视图）。
func (a *App) threadList() {
	ui.Dynamic(func() {
		_ = a.collapseRev.Get()
		threads := a.threads.Get()
		q := strings.ToLower(strings.TrimSpace(a.searchQuery.Get()))
		filter := a.filter.Get()
		ws := a.wsPath.Get()
		workspacesList := a.workspaces.Get()
		activeID := a.activeID.Get()
		view := a.sideView.Get()

		var list []agent.SessionInfo
		for _, t := range threads {
			if filter == "运行中" && !t.Running {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(threadTitle(t)), q) {
				continue
			}
			list = append(list, t)
		}
		if len(list) == 0 {
			msg := "还没有会话"
			if q != "" {
				msg = "没有匹配的会话"
			} else if filter == "运行中" {
				msg = "没有运行中的会话"
			}
			ui.Text(msg).Style(smallMuted)
			return
		}

		if view == 0 {
			var order []string
			add := func(p string) {
				if p == "" {
					return
				}
				if slices.Contains(order, p) {
					return
				}
				order = append(order, p)
			}
			add(ws)
			for _, w := range workspacesList {
				add(w)
			}
			for _, t := range list {
				add(projectOf(t, ws))
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
				for _, p := range order {
					var group []agent.SessionInfo
					for _, t := range list {
						if projectOf(t, ws) == p {
							group = append(group, t)
						}
					}
					if len(group) == 0 {
						continue
					}
					a.projectGroup(p, group, activeID, ws)
				}
			})
			return
		}
		for _, g := range groupThreadsByTime(list, time.Now()) {
			ui.Text(g.Label).Style(
				s.FontSize(11), s.FontWeight(s.Bold),
				s.TextColor(s.Palette.TextMuted), s.Padding(4, 6, 2, 6),
			)
			for _, t := range g.Threads {
				a.threadItem(t, activeID == t.ID, true, ws)
			}
		}
	})
}

// projectGroup 项目分组：卡片式标题（折叠箭头、项目名、会话数徽章）与缩进的会话列表。
func (a *App) projectGroup(p string, group []agent.SessionInfo, activeID, ws string) {
	collapsed := a.collapsedProjects[p]
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		ui.Row().Style(projectHeader).Tooltip(p).OnClick(func() {
			a.collapsedProjects[p] = !a.collapsedProjects[p]
			a.collapseRev.Update(func(v int) int { return v + 1 })
		}).Children(func() {
			caret := "▾"
			if collapsed {
				caret = "▸"
			}
			ui.Text(caret).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			ui.Text(shortPath(p)).Style(
				s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text), s.Grow(1),
			)
			ui.Text(fmt.Sprintf("%d", len(group))).Style(
				s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted),
				s.Padding(2, 8), s.Radius(10), s.Background(s.Palette.SurfaceHover),
			)
		})
		if collapsed {
			return
		}
		ui.Column().Style(s.Width(s.Fill), s.Gap(1), s.PaddingLeft(6), s.MarginTop(2)).Children(func() {
			for _, t := range group {
				a.threadItem(t, activeID == t.ID, false, ws)
			}
		})
	})
}

func (a *App) threadItem(t agent.SessionInfo, active bool, showProject bool, ws string) {
	bg := s.Background(s.Transparent)
	if active {
		bg = s.Background(s.Palette.SurfaceHover)
	}
	ui.Row().Style(itemRow, bg).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Cursor(s.CursorPointer), s.Gap(1)).
			OnClick(func() { a.selectThread(t.ID) }).Children(func() {
			ui.Text(threadTitle(t)).Style(s.FontSize(13))
			meta := timeLabel(t.LastActive)
			if t.Running {
				meta = "● 运行中 · " + meta
			}
			if showProject {
				if p := shortPath(projectOf(t, ws)); p != "" {
					meta = p + " · " + meta
				}
			}
			ui.Text(meta).Style(smallMuted)
		})
		appButton("×").Style(s.Padding(2, 6), s.MinWidth(24), s.Height(24)).Tooltip("删除会话").OnClick(func() {
			a.deleteID = t.ID
			a.deleteOpen.Set(true)
		})
	})
}

// dialogs 全局对话框：删除会话确认、放弃未保存设置确认、项目信任确认。
func (a *App) dialogs() {
	ui.Dialog(a.deleteOpen, func(panel ui.Element) {
		panel.Style(s.Width(420), s.Padding(20), s.Gap(12))
		ui.Text("删除会话？").Style(s.FontSize(16), s.FontWeight(s.Bold))
		ui.Text(deleteDescription(a)).Style(mutedText)
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.End)).Children(func() {
			appButton("取消").OnClick(func() { a.deleteOpen.Set(false) })
			ui.PrimaryButton("删除").OnClick(func() {
				id := a.deleteID
				a.deleteOpen.Set(false)
				a.deleteThread(id)
			})
		})
	})

	ui.Dialog(a.leaveOpen, func(panel ui.Element) {
		panel.Style(s.Width(420), s.Padding(20), s.Gap(12))
		ui.Text("放弃未保存的设置？").Style(s.FontSize(16), s.FontWeight(s.Bold))
		ui.Text("设置页还有未保存的修改，返回对话后这些修改会丢失。").Style(mutedText)
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.End)).Children(func() {
			appButton("取消").OnClick(func() { a.leaveOpen.Set(false) })
			ui.PrimaryButton("放弃并返回").OnClick(func() {
				a.leaveOpen.Set(false)
				a.settingsDirty.Set(false)
				a.page.Set("chat")
			})
		})
	})

	ui.Dialog(a.trustOpen, func(panel ui.Element) {
		panel.Style(s.Width(560), s.Padding(20), s.Gap(12))
		ui.Dynamic(func() {
			st := a.trustStatus.Get()
			if st == nil {
				return
			}
			blocked := st.Status == config.ProjectBlocked
			if blocked {
				ui.Text("项目配置已被审计拉黑").Style(s.FontSize(16), s.FontWeight(s.Bold))
			} else {
				ui.Text("是否信任此项目配置？").Style(s.FontSize(16), s.FontWeight(s.Bold))
			}
			ui.Text("项目根：" + st.Root).Style(mutedText)
			ui.Text("`.aidog` 中的 Agent / MCP / Skill 等同可执行配置，加载前需要确认来源可信。高危配置会被自动拉黑并禁止加载。").Style(mutedText)
			ui.Text(fmt.Sprintf("高危 %d · 中危 %d · 低危 %d", st.Audit.HighCount, st.Audit.MediumCount, st.Audit.LowCount)).Style(smallMuted)
			if len(st.Audit.Findings) > 0 {
				ui.ScrollView().Style(s.MaxHeight(180)).Children(func() {
					for _, f := range st.Audit.Findings {
						ui.Text(fmt.Sprintf("[%s] %s · %s · %s", f.Severity, f.Rule, f.File, f.Evidence)).Style(smallMuted)
					}
				})
			}
			if msg := a.trustError.Get(); msg != "" {
				ui.Text("操作失败："+msg).Style(s.TextColor(s.Palette.Danger), s.FontSize(12))
			}
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.End)).Children(func() {
				appButton("暂不信任").Disabled(a.trustBusy).OnClick(a.dismissTrust)
				if blocked {
					ui.Show(a.trustConfirm, func() {
						ui.PrimaryButton("确认解除拉黑并信任").Disabled(a.trustBusy).OnClick(a.unblockTrustProject)
					}, func() {
						ui.PrimaryButton("解除拉黑并信任…").Disabled(a.trustBusy).OnClick(func() { a.trustConfirm.Set(true) })
					})
				} else {
					ui.PrimaryButton("信任并加载").Disabled(a.trustBusy).OnClick(a.trustProject)
				}
			})
		})
	})
	a.tk.dialogs()
	a.rv.dialogs()
}

// deleteDescription 删除确认框的描述文本。
func deleteDescription(a *App) string {
	for _, t := range a.threads.Peek() {
		if t.ID == a.deleteID {
			return fmt.Sprintf("「%s」的对话记录将被删除，且无法恢复。", threadTitle(t))
		}
	}
	return "该会话的对话记录将被删除，且无法恢复。"
}

// ---- 辅助函数 ----

func threadTitle(t agent.SessionInfo) string {
	if strings.TrimSpace(t.Title) == "" {
		return "新会话"
	}
	return t.Title
}

func projectOf(t agent.SessionInfo, current string) string {
	if t.WorkspacePath != "" {
		return t.WorkspacePath
	}
	return current
}

func shortPath(p string) string {
	if p == "" {
		return ""
	}
	trimmed := strings.TrimRight(p, `\/`)
	parts := strings.FieldsFunc(trimmed, func(r rune) bool { return r == '/' || r == '\\' })
	if len(parts) <= 1 {
		return p
	}
	return parts[len(parts)-1]
}

func timeLabel(ms int64) string {
	if ms == 0 {
		return ""
	}
	t := time.UnixMilli(ms)
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return fmt.Sprintf("%d/%d", int(t.Month()), t.Day())
}
