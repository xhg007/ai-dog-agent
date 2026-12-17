package nativeui

import (
	"fmt"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ai-dog-agent/internal/eventbus"
	"ai-dog-agent/internal/store"
)

type fileChange struct {
	Status string
	Path   string
}

// reviewState 右侧审查面板的状态：工作区 diff / 最近任务 diff / 文件列表。
type reviewState struct {
	app      *App
	tab      *ui.Signal[int] // 0 diff 1 任务 2 文件
	diff     *ui.Signal[string]
	status   *ui.Signal[string]
	loading  *ui.Signal[bool]
	errMsg   *ui.Signal[string]
	taskInfo *ui.Signal[*store.TaskDiff]
	taskDiff *ui.Signal[string]

	rollbackOpen *ui.Signal[bool]
	rollbackPath string
}

func newReviewState(a *App) *reviewState {
	return &reviewState{
		app:          a,
		tab:          ui.NewSignal(0),
		diff:         ui.NewSignal(""),
		status:       ui.NewSignal(""),
		loading:      ui.NewSignal(false),
		errMsg:       ui.NewSignal(""),
		taskInfo:     ui.NewSignal[*store.TaskDiff](nil),
		taskDiff:     ui.NewSignal(""),
		rollbackOpen: ui.NewSignal(false),
	}
}

func (r *reviewState) activeDiff() string {
	if r.tab.Get() == 1 {
		return r.taskDiff.Get()
	}
	return r.diff.Get()
}

// refresh 拉取工作区 diff/status 与当前会话最近任务的 diff（子进程与查询放到后台）。
func (r *reviewState) refresh() {
	ws := r.app.wsPath.Peek()
	sessionID := r.app.activeID.Peek()
	if ws == "" {
		r.diff.Set("")
		r.status.Set("")
		r.errMsg.Set("未设置工作区")
		r.taskInfo.Set(nil)
		r.taskDiff.Set("")
		r.loading.Set(false)
		return
	}
	r.loading.Set(true)
	r.errMsg.Set("")
	go func() {
		diff, derr := r.app.deps.Workspace.GitDiff()
		status, serr := r.app.deps.Workspace.GitStatus()
		var tinfo *store.TaskDiff
		var tdiff string
		if sessionID != "" {
			if t, err := r.app.deps.Tasks.LatestTaskDiff(sessionID); err == nil && t.TaskID != "" {
				tt := t
				tinfo = &tt
				tdiff = t.Diff
			}
		}
		r.app.post(func() {
			r.loading.Set(false)
			if derr != nil {
				r.errMsg.Set(derr.Error())
			} else if serr != nil {
				r.errMsg.Set(serr.Error())
			} else {
				r.diff.Set(diff)
				r.status.Set(status)
			}
			r.taskInfo.Set(tinfo)
			r.taskDiff.Set(tdiff)
		})
	}()
}

// applyEvent 在对话完成或写操作后（防抖 300ms）刷新审查面板。
func (r *reviewState) applyEvent(ev eventbus.Event) {
	if !r.app.reviewOpen.Peek() {
		return
	}
	schedule := false
	switch ev.Type {
	case eventbus.EvChatDone:
		schedule = true
	case eventbus.EvToolResult:
		if d, ok := ev.Data.(eventbus.ToolResultData); ok {
			switch d.Tool {
			case "write_file", "edit_file", "run_shell":
				schedule = true
			}
		}
	}
	if !schedule {
		return
	}
	time.AfterFunc(300*time.Millisecond, func() {
		r.app.post(func() {
			if r.app.reviewOpen.Peek() {
				r.refresh()
			}
		})
	})
}

var gitStatusRe = regexp.MustCompile(`^\s*(\S{1,2})\s+(.*)$`)

func parseGitStatus(out string) []fileChange {
	var res []fileChange
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if m := gitStatusRe.FindStringSubmatch(line); m != nil {
			res = append(res, fileChange{Status: m[1], Path: m[2]})
		} else {
			res = append(res, fileChange{Status: "?", Path: strings.TrimSpace(line)})
		}
	}
	return res
}

// gitChangeMeta 返回 A/M/D 字母与对应颜色（参考 changes 组件）。
func gitChangeMeta(status string) (string, s.Color) {
	switch {
	case status == "??" || strings.Contains(status, "A"):
		return "A", s.Palette.Success
	case strings.Contains(status, "D"):
		return "D", s.Palette.Danger
	default:
		return "M", s.Palette.Warning
	}
}

// diffStat 是单个文件的增删行数。
type diffStat struct {
	Added   int
	Removed int
}

// parseDiffStats 统计 unified diff 中每个文件的增删行数（键为仓库相对路径）。
func parseDiffStats(diff string) map[string]diffStat {
	stats := map[string]diffStat{}
	cur := ""
	inHunk := false
	for _, line := range strings.Split(diff, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "diff --git "):
			cur = ""
			inHunk = false
		case !inHunk && strings.HasPrefix(line, "+++ "):
			if p := cleanDiffPath(strings.TrimPrefix(line, "+++ ")); p != "" {
				cur = p
			}
		case !inHunk && strings.HasPrefix(line, "--- "):
			if cur == "" {
				if p := cleanDiffPath(strings.TrimPrefix(line, "--- ")); p != "" {
					cur = p
				}
			}
		case strings.HasPrefix(line, "@@"):
			inHunk = true
		case !inHunk || cur == "":
			// 跳过 diff 头部与 hunk 头等非内容行
		case strings.HasPrefix(line, "+"):
			st := stats[cur]
			st.Added++
			stats[cur] = st
		case strings.HasPrefix(line, "-"):
			st := stats[cur]
			st.Removed++
			stats[cur] = st
		}
	}
	return stats
}

// cleanDiffPath 从 ---/+++ 行提取仓库相对路径；/dev/null 返回空。
func cleanDiffPath(rest string) string {
	rest = strings.TrimSpace(rest)
	if i := strings.IndexByte(rest, '\t'); i >= 0 {
		rest = rest[:i]
	}
	rest = strings.Trim(rest, `"`)
	if rest == "/dev/null" {
		return ""
	}
	rest = strings.TrimPrefix(rest, "a/")
	rest = strings.TrimPrefix(rest, "b/")
	return rest
}

// fileChangeGroup 是审查面板「文件」页的一个目录分组。
type fileChangeGroup struct {
	Dir   string
	Files []fileChange
}

// groupFileChanges 按目录分组（根目录在前，其余目录按名称排序；组内保持原有顺序）。
func groupFileChanges(files []fileChange) []fileChangeGroup {
	byDir := make(map[string][]fileChange)
	var dirs []string
	for _, f := range files {
		dir := path.Dir(f.Path)
		if dir == "." {
			dir = ""
		}
		if _, ok := byDir[dir]; !ok {
			dirs = append(dirs, dir)
		}
		byDir[dir] = append(byDir[dir], f)
	}
	sort.Slice(dirs, func(i, j int) bool {
		if (dirs[i] == "") != (dirs[j] == "") {
			return dirs[i] == ""
		}
		return dirs[i] < dirs[j]
	})
	out := make([]fileChangeGroup, 0, len(dirs))
	for _, d := range dirs {
		out = append(out, fileChangeGroup{Dir: d, Files: byDir[d]})
	}
	return out
}

// fileChangesView 渲染审查面板「文件」页：汇总行 + 按目录分组 + A/M/D + 增删行数。
func (r *reviewState) fileChangesView() {
	files := parseGitStatus(r.status.Get())
	if len(files) == 0 {
		ui.Text("工作区干净").Style(smallMuted)
		return
	}
	stats := parseDiffStats(r.diff.Get())
	added, removed := 0, 0
	for _, f := range files {
		st := stats[f.Path]
		added += st.Added
		removed += st.Removed
	}
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
		ui.Text(fmt.Sprintf("%d 个文件变更", len(files))).Style(s.FontSize(12), s.FontWeight(s.Bold), s.Grow(1))
		if added > 0 {
			ui.Text(fmt.Sprintf("+%d", added)).Style(s.FontSize(11), s.TextColor(s.Palette.Success))
		}
		if removed > 0 {
			ui.Text(fmt.Sprintf("−%d", removed)).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
		}
	})
	ui.Box().Style(divider)
	for _, g := range groupFileChanges(files) {
		if g.Dir != "" {
			ui.Text(g.Dir+"/").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
		}
		for _, c := range g.Files {
			c := c
			st := stats[c.Path]
			letter, color := gitChangeMeta(c.Status)
			ui.Row().Style(
				s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Padding(2, 0, 2, 10),
			).Children(func() {
				ui.Text(letter).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(color))
				ui.Text(path.Base(c.Path)).Style(s.FontSize(12), s.Grow(1)).Tooltip(c.Path)
				if st.Added > 0 {
					ui.Text(fmt.Sprintf("+%d", st.Added)).Style(s.FontSize(11), s.TextColor(s.Palette.Success))
				}
				if st.Removed > 0 {
					ui.Text(fmt.Sprintf("−%d", st.Removed)).Style(s.FontSize(11), s.TextColor(s.Palette.Danger))
				}
				ui.Button("回滚").Tooltip("回滚到写前备份（仅对本会话中被修改过的文件有效）").OnClick(func() {
					r.rollbackPath = c.Path
					r.rollbackOpen.Set(true)
				})
			})
		}
	}
}

// reviewPanel 右侧审查面板。
func (a *App) reviewPanel() {
	r := a.rv
	ui.Column().Style(
		s.Width(s.Fill), s.Height(s.Fill),
		s.Padding(10), s.Gap(8),
		s.Dynamic(func() s.Attr {
			if a.vibrancy.Get() != "" {
				return s.Background(s.Palette.Surface.Alpha(0.86))
			}
			return s.Background(s.Palette.Surface)
		}),
	).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text("审查").Style(s.FontWeight(s.Bold), s.Grow(1))
			ui.Button("复制").Tooltip("复制 diff").Disabled(func() bool {
				return r.activeDiff() == "" || r.loading.Get()
			}).OnClick(func() {
				if c := ui.Current(); c != nil {
					c.WriteClipboard(r.activeDiff())
					c.Toast("已复制 diff")
				}
			})
			ui.Button("导出").Tooltip("导出 diff 文件").Disabled(func() bool {
				return r.activeDiff() == "" || r.loading.Get()
			}).OnClick(r.exportDiff)
			ui.Button("刷新").OnClick(r.refresh)
		})
		ui.Segmented(r.tab, "Diff", "任务", "文件").Label("审查视图")
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				tab := r.tab.Get()
				if a.wsPath.Get() == "" {
					ui.Text("未设置工作区").Style(smallMuted)
					return
				}
				if r.loading.Get() {
					ui.Text("加载中…").Style(smallMuted)
					return
				}
				if e := r.errMsg.Get(); e != "" {
					ui.Text(e).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
					return
				}
				switch tab {
				case 0:
					d := r.diff.Get()
					if d == "" {
						ui.Text("无未提交变更").Style(smallMuted)
						return
					}
					ui.Text("工作区相对 HEAD 的全部未提交变更").Style(smallMuted)
					ui.Text(d).Selectable().Style(s.FontSize(12))
				case 1:
					ti := r.taskInfo.Get()
					if ti == nil {
						if a.activeID.Get() == "" {
							ui.Text("未选择会话").Style(smallMuted)
						} else {
							ui.Text("当前会话还没有已完成的任务").Style(smallMuted)
						}
						return
					}
					td := r.taskDiff.Get()
					if td == "" {
						ui.Text("该任务没有文件变更").Style(smallMuted)
						return
					}
					ui.Text("最近一次已完成任务相对其开始基线的累计变更").Style(smallMuted)
					ui.Text(td).Selectable().Style(s.FontSize(12))
				case 2:
					r.fileChangesView()
				}
			})
		})
	})
}

// exportDiff 通过系统保存对话框把当前 diff 写入 .diff 文件。
func (r *reviewState) exportDiff() {
	diff := r.activeDiff()
	if diff == "" {
		return
	}
	kind := "workspace"
	if r.tab.Peek() == 1 {
		kind = "task"
	}
	name := fmt.Sprintf("ai-dog-agent-%s-%s.diff", kind, time.Now().Format("20060102-150405"))
	go func() {
		path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      mygo.FocusedWindow(),
			Title:       "导出 diff 文件",
			DefaultPath: name,
		})
		if err != nil || path == "" {
			return
		}
		if werr := os.WriteFile(path, []byte(diff), 0o644); werr != nil {
			r.app.post(func() { r.app.toast("导出失败：" + werr.Error()) })
			return
		}
		r.app.post(func() { r.app.toast("已导出 diff：" + path) })
	}()
}

// dialogs 审查面板的回滚确认对话框。
func (r *reviewState) dialogs() {
	ui.Dialog(r.rollbackOpen, func(panel ui.Element) {
		panel.Style(s.Width(460), s.Padding(20), s.Gap(12))
		ui.Text("回滚文件？").Style(s.FontSize(16), s.FontWeight(s.Bold))
		ui.Text(func() string {
			return fmt.Sprintf("将 %s 回滚到本次会话的写前备份。该文件必须在本会话中被 Agent 修改过，否则会失败。", r.rollbackPath)
		}).Style(mutedText)
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.End)).Children(func() {
			ui.Button("取消").OnClick(func() { r.rollbackOpen.Set(false) })
			ui.PrimaryButton("回滚").OnClick(func() {
				r.rollbackOpen.Set(false)
				path := r.rollbackPath
				if path == "" {
					return
				}
				go func() {
					err := r.app.deps.Approval.RollbackFile(path)
					r.app.post(func() {
						if err != nil {
							r.errMsg.Set(err.Error())
							return
						}
						r.refresh()
					})
				}()
			})
		})
	})
}
