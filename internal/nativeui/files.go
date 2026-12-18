package nativeui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ai-dog-agent/internal/service"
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
}

func newFilesState(a *App) *filesState {
	return &filesState{
		app:      a,
		expanded: map[string]bool{},
		children: map[string][]service.PathEntry{},
		loading:  map[string]bool{},
		rev:      ui.NewSignal(0),
		errMsg:   ui.NewSignal(""),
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
	icon := "📄"
	if e.IsDir {
		if f.expanded[e.Path] {
			icon = "📂"
		} else {
			icon = "📁"
		}
	}
	pad := float32(4 + depth*12)
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center),
		s.Padding(4, 6, 4, pad), s.Radius(6),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Palette.SurfaceHover)),
	).Tooltip(e.Path).OnClick(func() {
		if e.IsDir {
			f.toggle(e.Path)
			return
		}
		f.app.insertAtReference(e.Path)
	}).Children(func() {
		ui.Text(icon).Style(s.FontSize(12))
		ui.Text(name).Style(s.FontSize(12), s.Grow(1), s.MaxLines(1), s.TextColor(s.Palette.Text))
	})
}
