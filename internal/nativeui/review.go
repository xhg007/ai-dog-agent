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
)

type fileChange struct {
	Status string
	Path   string
}

// reviewState 审查相关状态：工作区 diff / status（右侧审查面板 + 侧栏「文件」页变更区）。
type reviewState struct {
	app     *App
	diff    *ui.Signal[string]
	status  *ui.Signal[string]
	loading *ui.Signal[bool]
	errMsg  *ui.Signal[string]

	rollbackOpen *ui.Signal[bool]
	rollbackPath string
}

func newReviewState(a *App) *reviewState {
	return &reviewState{
		app:          a,
		diff:         ui.NewSignal(""),
		status:       ui.NewSignal(""),
		loading:      ui.NewSignal(false),
		errMsg:       ui.NewSignal(""),
		rollbackOpen: ui.NewSignal(false),
	}
}

// refresh 拉取工作区 diff/status（子进程放到后台）。
func (r *reviewState) refresh() {
	ws := r.app.wsPath.Peek()
	if ws == "" {
		r.diff.Set("")
		r.status.Set("")
		r.errMsg.Set("未设置工作区")
		r.loading.Set(false)
		return
	}
	r.loading.Set(true)
	r.errMsg.Set("")
	go func() {
		diff, derr := r.app.deps.Workspace.GitDiff()
		status, serr := r.app.deps.Workspace.GitStatus()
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
		})
	}()
}

// applyEvent 在对话完成或写操作后（防抖 300ms）刷新审查面板与文件变更列表。
func (r *reviewState) applyEvent(ev eventbus.Event) {
	if !r.app.reviewOpen.Peek() && r.app.sideView.Peek() != 3 {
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
		r.app.post(r.app.refreshReview)
	})
}

var gitStatusRe = regexp.MustCompile(`^\s*(\S{1,2})\s+(.*)$`)

func parseGitStatus(out string) []fileChange {
	var res []fileChange
	for line := range strings.SplitSeq(out, "\n") {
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
	for line := range strings.SplitSeq(diff, "\n") {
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

// changesView 渲染侧栏「文件」页顶部的工作区变更区（含加载与错误状态）。
func (r *reviewState) changesView() {
	if r.loading.Get() {
		ui.Text("加载变更中…").Style(smallMuted)
		return
	}
	if e := r.errMsg.Get(); e != "" {
		ui.Text(e).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		return
	}
	r.fileChangesView()
}

// fileChangesView 渲染侧栏「文件」页的变更区：汇总行 + 按目录分组 + A/M/D + 增删行数。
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
				appButton("回滚").Tooltip("回滚到写前备份（仅对本会话中被修改过的文件有效）").OnClick(func() {
					r.rollbackPath = c.Path
					r.rollbackOpen.Set(true)
				})
			})
		}
	}
}

// reviewPanel 右侧审查面板：工作区相对 HEAD 的未提交 diff。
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
			appButton("复制").Tooltip("复制 diff").Disabled(func() bool {
				return r.diff.Get() == "" || r.loading.Get()
			}).OnClick(func() {
				if c := ui.Current(); c != nil {
					c.WriteClipboard(r.diff.Peek())
					c.Toast("已复制 diff")
				}
			})
			appButton("导出").Tooltip("导出 diff 文件").Disabled(func() bool {
				return r.diff.Get() == "" || r.loading.Get()
			}).OnClick(r.exportDiff)
			appButton("刷新").OnClick(r.refresh)
		})
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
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
				d := r.diff.Get()
				if d == "" {
					ui.Text("无未提交变更").Style(smallMuted)
					return
				}
				ui.Text("工作区相对 HEAD 的全部未提交变更").Style(smallMuted)
				diffView(d)
			})
		})
	})
}

// exportDiff 通过系统保存对话框把当前工作区 diff 写入 .diff 文件。
func (r *reviewState) exportDiff() {
	diff := r.diff.Peek()
	if diff == "" {
		return
	}
	name := fmt.Sprintf("ai-dog-agent-workspace-%s.diff", time.Now().Format("20060102-150405"))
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
			appButton("取消").OnClick(func() { r.rollbackOpen.Set(false) })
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
