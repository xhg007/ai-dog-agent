package nativeui

import (
	"os"

	"github.com/egoist/mygo/plugins/terminal"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// terminalState 集成终端状态：MyGo terminal 插件（Ghostty libghostty-vt 模拟器）
// 启动用户 shell（Windows 为 PowerShell），工作目录跟随当前工作区。
type terminalState struct {
	app    *App
	term   *terminal.Terminal
	rev    *ui.Signal[int]
	title  *ui.Signal[string]
	errMsg *ui.Signal[string]
	exited *ui.Signal[bool]
	dir    string
}

func newTerminalState(a *App) *terminalState {
	return &terminalState{
		app:    a,
		rev:    ui.NewSignal(0),
		title:  ui.NewSignal(""),
		errMsg: ui.NewSignal(""),
		exited: ui.NewSignal(false),
	}
}

// openTerminal 切换到终端页（首次进入时创建终端会话）。
func (a *App) openTerminal() {
	if a.page.Peek() != "terminal" {
		a.page.Set("terminal")
	}
	a.terminal.ensure()
}

// ensure 确保终端已创建（工作目录取当前工作区，未设置则用户主目录）。
func (t *terminalState) ensure() {
	if t.term != nil {
		return
	}
	dir := t.app.wsPath.Peek()
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	t.dir = dir
	t.errMsg.Set("")
	t.exited.Set(false)
	term, err := terminal.New(terminal.Options{
		Dir: dir,
		OnTitle: func(title string) {
			t.app.post(func() { t.title.Set(title) })
		},
		OnExit: func(code int) {
			t.app.post(func() {
				t.exited.Set(true)
				t.bump()
			})
		},
	})
	if err != nil {
		t.errMsg.Set(err.Error())
		t.bump()
		return
	}
	t.term = term
	t.bump()
}

func (t *terminalState) bump() {
	t.rev.Update(func(v int) int { return v + 1 })
}

// restart 关闭旧终端会话并在当前工作目录重新启动。
func (t *terminalState) restart() {
	if t.term != nil {
		t.term.Close()
		t.term = nil
	}
	t.ensure()
}

// close 关闭终端会话。
func (t *terminalState) close() {
	if t.term != nil {
		t.term.Close()
		t.term = nil
	}
}

// resetForWorkspace 工作区切换后关闭旧终端；若正在终端页则立即在新目录重启。
func (t *terminalState) resetForWorkspace() {
	if t.term == nil {
		return
	}
	t.term.Close()
	t.term = nil
	if t.app.page.Peek() == "terminal" {
		t.ensure()
	}
}

// terminalPage 集成终端页面。
func (a *App) terminalPage() {
	t := a.terminal
	t.ensure()
	ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.MinWidth(560)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Padding(10, 16)).Children(func() {
			ui.Button("☰").Tooltip("显示/隐藏侧栏").OnClick(a.toggleSidebar)
			ui.Text("终端").Style(s.FontSize(15), s.FontWeight(s.Bold))
			ui.Text(func() string {
				if title := t.title.Get(); title != "" {
					return title
				}
				return t.dir
			}).Style(smallMuted)
			ui.Spacer()
			ui.Button("重启终端").OnClick(t.restart)
			ui.Button("← 返回对话").OnClick(func() {
				a.page.Set("chat")
			})
		})
		ui.Box().Style(divider)
		ui.DynamicOn(func() int { return t.rev.Get() }, func(_ int) {
			ui.Column().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill)).Children(func() {
				if msg := t.errMsg.Peek(); msg != "" {
					ui.Text("终端启动失败："+msg).Style(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Padding(12))
					return
				}
				if t.exited.Peek() {
					ui.Text("终端已退出（点击上方「重启终端」重新启动）").Style(smallMuted, s.Padding(12))
					return
				}
				if t.term == nil {
					ui.Text("正在启动终端…").Style(smallMuted, s.Padding(12))
					return
				}
				view := terminal.View(t.term)
				view.Style(s.Width(s.Fill), s.Height(s.Fill))
				view.Focus()
			})
		})
	})
}
