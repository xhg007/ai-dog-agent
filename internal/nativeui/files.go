package nativeui

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ai-dog-agent/internal/fileicons"
	"ai-dog-agent/internal/service"
	"ai-dog-agent/internal/winproc"
)

// filesState 项目文件浏览器状态：目录按需懒加载，展开与加载状态在主线程维护。
type filesState struct {
	app      *App
	root     string
	expanded map[string]bool
	children map[string][]service.PathEntry
	loading  map[string]bool
	rev      *ui.Signal[int]
	errMsg   *ui.Signal[string]
	selected *ui.Signal[string] // 选中的条目路径（相对路径，空为无）

	lastClickPath string
	lastClickAt   time.Time

	iconTheme *fileicons.Theme // 文件图标主题（内嵌 Material Icon Theme）；加载完成前为 nil
	iconLoad  bool             // 已开始加载，避免重复触发
}

func newFilesState(a *App) *filesState {
	return &filesState{
		app:      a,
		expanded: map[string]bool{},
		children: map[string][]service.PathEntry{},
		loading:  map[string]bool{},
		rev:      ui.NewSignal(0),
		errMsg:   ui.NewSignal(""),
		selected: ui.NewSignal(""),
	}
}

// load 加载目录 dir 的直接子项（空串为根目录）。工作区变化时先重置缓存。
// 只在主线程调用；读取在后台 goroutine 完成，结果通过 post 回主线程更新。
func (f *filesState) load(dir string) {
	root := f.app.wsPath.Peek()
	if f.root != root {
		f.root = root
		f.children = map[string][]service.PathEntry{}
		f.loading = map[string]bool{}
		f.expanded = map[string]bool{}
	}
	if root == "" || f.loading[dir] {
		return
	}
	if _, ok := f.children[dir]; ok {
		return
	}
	f.loading[dir] = true
	go func(root, dir string) {
		entries, err := f.app.deps.Workspace.ListDir(dir)
		f.app.post(func() {
			if f.root != root {
				return
			}
			delete(f.loading, dir)
			if err != nil {
				f.errMsg.Set(err.Error())
			} else {
				f.errMsg.Set("")
				if entries == nil {
					entries = []service.PathEntry{}
				}
				f.children[dir] = entries
			}
			f.rev.Update(func(v int) int { return v + 1 })
		})
	}(root, dir)
}

// reload 清空缓存并重新加载根目录（刷新按钮）。
func (f *filesState) reload() {
	f.root = ""
	f.children = map[string][]service.PathEntry{}
	f.loading = map[string]bool{}
	f.errMsg.Set("")
	f.rev.Update(func(v int) int { return v + 1 })
}

// toggle 展开或折叠目录，首次展开时懒加载子项。
func (f *filesState) toggle(dir string) {
	if f.expanded[dir] {
		delete(f.expanded, dir)
	} else {
		f.expanded[dir] = true
		f.load(dir)
	}
	f.rev.Update(func(v int) int { return v + 1 })
}

// insertAtReference 将 @相对路径 引用追加到输入框，必要时切回对话页并聚焦。
func (a *App) insertAtReference(rel string) {
	t := a.th
	if a.page.Peek() != "chat" {
		a.page.Set("chat")
	}
	cur := t.input.Peek()
	insert := "@" + rel + " "
	if cur != "" && !strings.HasSuffix(cur, " ") && !strings.HasSuffix(cur, "\n") && !strings.HasSuffix(cur, "\t") {
		insert = " " + insert
	}
	next := cur + insert
	t.clearPicker()
	t.input.Set(next)
	a.post(func() { t.focusInputAt(len(next)) })
}

// filesPanel 侧栏「文件」视图：工作区变更（原审查面板「文件」页）与当前项目目录树。
func (a *App) filesPanel() {
	f := a.files
	// 进入「文件」视图时刷新工作区 git 状态与 diff（变更列表、增删行数、回滚）；
	// post 到下一帧执行，避免渲染期间修改信号。
	a.post(func() { a.rv.refresh() })
	f.loadIconTheme()
	ui.Dynamic(func() {
		root := a.wsPath.Get()
		_ = f.rev.Get()
		if root == "" {
			ui.Text("尚未选择项目").Style(smallMuted)
			return
		}
		f.load("")
		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			ui.Text(shortPath(root)).Style(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
			// 工作区变更区：A/M/D、增删行数与回滚。
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				a.rv.changesView()
			})
			ui.Box().Style(divider)
			if err := f.errMsg.Get(); err != "" {
				ui.Text("读取目录失败：" + err).Style(smallMuted)
			}
			ui.Column().Style(s.Width(s.Fill), s.Gap(1)).Children(func() {
				f.rows("", 0)
			})
		})
	})
}

// rows 递归渲染目录 dir 下的可见行（已展开的目录继续展开子项）。
func (f *filesState) rows(dir string, depth int) {
	entries := f.children[dir]
	if f.loading[dir] && len(entries) == 0 {
		ui.Text("加载中…").Style(smallMuted)
		return
	}
	if len(entries) == 0 {
		if dir == "" {
			ui.Text("目录为空").Style(smallMuted)
		}
		return
	}
	for _, e := range entries {
		f.row(e, depth)
		if e.IsDir && f.expanded[e.Path] {
			f.load(e.Path)
			f.rows(e.Path, depth+1)
		}
	}
}

func (f *filesState) row(e service.PathEntry, depth int) {
	name := e.Path
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	open := f.expanded[e.Path]
	pad := float32(4 + depth*12)
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center),
		s.Padding(4, 6, 4, pad), s.Radius(6),
		s.Cursor(s.CursorPointer),
		s.Dynamic(func() s.Attr {
			if f.selected.Get() == e.Path {
				return s.Background(s.Palette.SurfaceHover)
			}
			return s.Background(s.Transparent)
		}),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	).Tooltip(e.Path).
		OnClick(func() { f.clickRow(e) }).
		ContextMenu(func(m *ui.Menu) { f.rowMenu(m, e) }).
		Children(func() {
			f.fileIcon(name, e.IsDir, open, false)
			ui.Text(name).Style(s.FontSize(12), s.Grow(1), s.MaxLines(1), s.TextColor(s.Palette.Text))
		})
}

// doubleClickWindow 同一行两次左键点击间隔小于该值时视为双击。
const doubleClickWindow = 500 * time.Millisecond

// clickRow 处理文件行左键点击：单击选中（目录同时展开/折叠）；
// 双击文件打开独立预览窗口。
func (f *filesState) clickRow(e service.PathEntry) {
	now := time.Now()
	double := f.lastClickPath == e.Path && now.Sub(f.lastClickAt) < doubleClickWindow
	f.lastClickPath = e.Path
	f.lastClickAt = now
	if double {
		f.lastClickPath = "" // 防止三击再次触发
		if !e.IsDir {
			f.app.OpenFilePreview(e.Path)
		}
		return
	}
	f.selected.Set(e.Path)
	if e.IsDir {
		f.toggle(e.Path)
	}
}

// rowMenu 构建文件条目的右键菜单：复制路径、打开系统文件管理器、加入 AI 对话框。
func (f *filesState) rowMenu(m *ui.Menu, e service.PathEntry) {
	abs := f.absPath(e.Path)
	m.Item("复制路径").Tooltip(abs).OnClick(func() {
		f.app.copyToClipboard(abs, "已复制路径："+abs)
	})
	m.Item("打开系统文件管理器").OnClick(func() {
		if err := openInFileManager(abs, e.IsDir); err != nil {
			f.app.toast("打开系统文件管理器失败：" + err.Error())
		}
	})
	m.Separator()
	rel := e.Path
	if e.IsDir {
		rel += "/"
	}
	m.Item("加入 AI 对话框").OnClick(func() {
		f.app.insertAtReference(rel)
	})
}

// absPath 返回条目相对路径对应的绝对路径。
func (f *filesState) absPath(rel string) string {
	root := f.root
	if root == "" {
		root = f.app.wsPath.Peek()
	}
	return filepath.Join(root, filepath.FromSlash(rel))
}

// copyToClipboard 通过主窗口写入剪贴板并提示。
func (a *App) copyToClipboard(text, msg string) {
	if c := a.ctx.Load(); c != nil {
		c.WriteClipboard(text)
	}
	if msg != "" {
		a.toast(msg)
	}
}

// fileManagerCommand 按系统返回在文件管理器中显示路径的命令。
func fileManagerCommand(goos, absPath string, isDir bool) (string, []string) {
	switch goos {
	case "windows":
		if isDir {
			return "explorer.exe", []string{absPath}
		}
		return "explorer.exe", []string{"/select,", absPath}
	case "darwin":
		if isDir {
			return "open", []string{absPath}
		}
		return "open", []string{"-R", absPath}
	default:
		dir := absPath
		if !isDir {
			dir = filepath.Dir(absPath)
		}
		return "xdg-open", []string{dir}
	}
}

// openInFileManager 在系统文件管理器中打开目录，或定位并选中文件。
func openInFileManager(absPath string, isDir bool) error {
	name, args := fileManagerCommand(runtime.GOOS, absPath, isDir)
	cmd := exec.Command(name, args...)
	winproc.HideConsole(cmd)
	return cmd.Start()
}

// loadIconTheme 首次渲染文件树时异步加载内嵌的 Material Icon Theme：
// 后台读取 VSIX 与主题后在主线程注册图标字体，再缓存主题并重绘文件树。
func (f *filesState) loadIconTheme() {
	if f.iconLoad {
		return
	}
	f.iconLoad = true
	go func() {
		var th *fileicons.Theme
		if list := fileicons.BundledThemes(); len(list) > 0 {
			th, _ = list[0].Load()
		}
		f.app.post(func() {
			if th != nil {
				_ = th.RegisterFonts()
			}
			f.iconTheme = th
			f.rev.Update(func(v int) int { return v + 1 })
		})
	}()
}

// iconOf 返回条目的文件图标（按当前明暗主题选择外观）；主题未加载或无匹配时返回 nil。
func (f *filesState) iconOf(name string, dir, open, root bool) *fileicons.Icon {
	th := f.iconTheme
	if th == nil {
		return nil
	}
	dark := false
	if c := ui.Current(); c != nil {
		if t := c.Theme(); t != nil {
			dark = t.Dark
		}
	}
	th = th.Appearance(dark)
	if dir {
		return th.Folder(name, open, root)
	}
	return th.File(name)
}

// fileIcon 绘制 16×16 的文件/目录图标：主题图片或字体字形；无主题时回退为 emoji。
func (f *filesState) fileIcon(name string, dir, open, root bool) {
	ui.Box().Style(
		s.Width(16), s.Height(16), s.NoShrink(true),
		s.Align(s.Center), s.Justify(s.Center),
	).Children(func() {
		if ic := f.iconOf(name, dir, open, root); ic != nil {
			if ic.Image != nil {
				switch src := ic.Image.(type) {
				case *ui.Bitmap:
					ui.Image(src).Style(s.Width(16), s.Height(16))
					return
				case *ui.SVG:
					ui.Image(src).Style(s.Width(16), s.Height(16))
					return
				}
			} else if ic.Glyph != 0 {
				st := s.Of(s.Font(ic.Font), s.FontSize(13*ic.Scale), s.LineHeight(1), s.MaxLines(1))
				if ic.HasColor {
					st = s.Of(st, s.TextColor(ic.Color))
				}
				ui.Text(string(ic.Glyph)).Style(st)
				return
			}
		}
		fallback := "📄"
		if dir {
			if open {
				fallback = "📂"
			} else {
				fallback = "📁"
			}
		}
		ui.Text(fallback).Style(s.FontSize(12))
	})
}
