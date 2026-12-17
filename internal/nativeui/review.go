package nativeui

import (
	"fmt"
	"os"
	"regexp"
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

func gitStatusColor(status string) s.Color {
	if status == "" {
		return s.Palette.TextMuted
	}
	switch status[0] {
	case 'M':
		return s.Palette.Warning
	case 'A':
		return s.Palette.Success
	case 'D':
		return s.Palette.Danger
	default:
		return s.Palette.TextMuted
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
					changes := parseGitStatus(r.status.Get())
					if len(changes) == 0 {
						ui.Text("工作区干净").Style(smallMuted)
						return
					}
					for _, c := range changes {
						c := c
						ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
							ui.Text(c.Status).Style(s.FontSize(11), s.FontWeight(s.Bold), s.TextColor(gitStatusColor(c.Status)))
							ui.Text(c.Path).Style(s.FontSize(12), s.Grow(1))
							ui.Button("回滚").Tooltip("回滚到写前备份（仅对本会话中被修改过的文件有效）").OnClick(func() {
								r.rollbackPath = c.Path
								r.rollbackOpen.Set(true)
							})
						})
					}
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
