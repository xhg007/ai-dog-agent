package nativeui

import (
	"fmt"
	"strings"
	"time"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ai-dog-agent/internal/eventbus"
	"ai-dog-agent/internal/store"
)

// tasksState 侧栏任务面板的状态。
type tasksState struct {
	app        *App
	tasks      *ui.Signal[[]store.Task]
	openTaskID *ui.Signal[string]
	openEvents *ui.Signal[[]store.TaskEvent]
	openDiffID *ui.Signal[string]
	openDiff   *ui.Signal[string]
	msg        *ui.Signal[string]
	busyID     *ui.Signal[string]
	smithBusy  *ui.Signal[string]

	recoverOpen *ui.Signal[bool]
	recoverTask store.Task
	loaded      bool
}

func newTasksState(a *App) *tasksState {
	return &tasksState{
		app:         a,
		tasks:       ui.NewSignalFunc[[]store.Task](nil, nil),
		openTaskID:  ui.NewSignal(""),
		openEvents:  ui.NewSignalFunc[[]store.TaskEvent](nil, nil),
		openDiffID:  ui.NewSignal(""),
		openDiff:    ui.NewSignal(""),
		msg:         ui.NewSignal(""),
		busyID:      ui.NewSignal(""),
		smithBusy:   ui.NewSignal(""),
		recoverOpen: ui.NewSignal(false),
	}
}

func (s *tasksState) refresh() {
	go func() {
		list, err := s.app.deps.Tasks.ListTasks(100)
		if err != nil {
			return
		}
		s.app.post(func() { s.tasks.Set(list) })
	}()
}

// applyEvent 把 task_state 事件实时合并进任务列表；未知任务触发一次刷新。
func (s *tasksState) applyEvent(ev eventbus.Event) {
	if ev.Type != eventbus.EvTaskState {
		return
	}
	d, ok := ev.Data.(eventbus.TaskStateData)
	if !ok {
		return
	}
	cur := s.tasks.Peek()
	idx := -1
	for i := range cur {
		if cur[i].ID == d.TaskID {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.refresh()
		return
	}
	next := make([]store.Task, len(cur))
	copy(next, cur)
	next[idx].Status = d.Status
	if d.Error != "" {
		next[idx].Error = d.Error
	}
	s.tasks.Set(next)
}

// tasksPanel 侧栏的任务视图。
func (a *App) tasksPanel() {
	s := a.tk
	if !s.loaded {
		s.loaded = true
		s.refresh()
	}
	ui.Column().Style(sty.Gap(6)).Children(func() {
		ui.Show(func() bool { return s.msg.Get() != "" }, func() {
			ui.Text(s.msg).Style(smallMuted)
		})
		ui.Show(func() bool { return len(s.tasks.Get()) == 0 }, func() {
			ui.Text("暂无任务").Style(smallMuted)
		}, func() {
			ui.Dynamic(func() {
				tasks := s.tasks.Get()
				openID := s.openTaskID.Get()
				for _, task := range tasks {
					s.taskItem(task, openID == task.ID)
				}
			})
		})
	})
}

func (s *tasksState) taskItem(task store.Task, expanded bool) {
	label, color := taskStatusMeta(task.Status)
	title := taskTitleOrID(task)
	ui.Column().Style(cardStyle, sty.Padding(8), sty.Gap(4)).Children(func() {
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(6), sty.Align(sty.Center)).Children(func() {
			ui.Text(label).Style(sty.FontSize(11), sty.FontWeight(sty.Bold), sty.TextColor(color))
			ui.Text(title).Style(sty.FontSize(12), sty.Grow(1), sty.Cursor(sty.CursorPointer)).
				Tooltip(task.Error).OnClick(func() { s.app.selectThread(task.SessionID) })
			ui.Text(taskTimeLabel(task.CreatedAt)).Style(smallMuted)
		})
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(6)).Children(func() {
			appButton("事件").OnClick(func() { s.toggleEvents(task) })
			appButton("变更").Tooltip("查看该任务的累计 diff").OnClick(func() { s.toggleDiff(task) })
			if isRecoverable(task.Status) {
				appButton("恢复").Disabled(func() bool { return s.busyID.Get() == task.ID }).OnClick(func() {
					s.recoverTask = task
					s.recoverOpen.Set(true)
				})
				appButton("优化").Disabled(func() bool { return s.smithBusy.Get() == task.ID }).OnClick(func() {
					s.optimize(task)
				})
			}
		})
		if expanded {
			ui.Dynamic(func() {
				evs := s.openEvents.Get()
				if len(evs) == 0 {
					ui.Text("暂无事件记录").Style(smallMuted)
					return
				}
				var sb strings.Builder
				for _, ev := range evs {
					sb.WriteString(formatTaskEvent(ev))
					sb.WriteByte('\n')
				}
				ui.Text(sb.String()).Selectable().Style(sty.FontSize(11), sty.TextColor(sty.Palette.TextMuted))
			})
		}
		if s.openDiffID.Get() == task.ID {
			if d := s.openDiff.Get(); d == "" {
				ui.Text("该任务没有累计变更").Style(smallMuted)
			} else {
				ui.Column().Style(sty.Gap(4)).Children(func() {
					ui.Text("任务累计变更（相对任务开始基线）").Style(smallMuted)
					diffView(d)
				})
			}
		}
	})
}

// toggleDiff 展开/收起任务累计 diff（原右侧审查的「任务」tab）。
func (s *tasksState) toggleDiff(task store.Task) {
	if s.openDiffID.Peek() == task.ID {
		s.openDiffID.Set("")
		s.openDiff.Set("")
		return
	}
	s.msg.Set("")
	s.openDiffID.Set("")
	s.openDiff.Set("")
	id := task.ID
	go func() {
		d, err := s.app.deps.Tasks.GetTaskDiff(id)
		s.app.post(func() {
			if err != nil {
				s.msg.Set(err.Error())
				return
			}
			s.openDiffID.Set(id)
			s.openDiff.Set(d.Diff)
		})
	}()
}

func (s *tasksState) toggleEvents(task store.Task) {
	if s.openTaskID.Peek() == task.ID {
		s.openTaskID.Set("")
		s.openEvents.Set(nil)
		return
	}
	s.msg.Set("")
	id := task.ID
	go func() {
		evs, err := s.app.deps.Tasks.GetTaskEvents(id, 200)
		s.app.post(func() {
			if err != nil {
				s.msg.Set(err.Error())
				return
			}
			s.openEvents.Set(evs)
			s.openTaskID.Set(id)
		})
	}()
}

func (s *tasksState) recover(task store.Task) {
	s.msg.Set("")
	s.busyID.Set(task.ID)
	go func() {
		err := s.app.deps.Chats.RecoverTask(task.ID)
		s.app.post(func() {
			s.busyID.Set("")
			if err != nil {
				s.msg.Set(err.Error())
				return
			}
			s.app.selectThread(task.SessionID)
			s.msg.Set("正在从断点恢复：" + taskTitleOrID(task))
		})
	}()
}

func (s *tasksState) optimize(task store.Task) {
	s.msg.Set("")
	s.smithBusy.Set(task.ID)
	title := taskTitleOrID(task)
	go func() {
		err := s.app.deps.Chats.OptimizeAgents(task.SessionID)
		s.app.post(func() {
			s.smithBusy.Set("")
			if err != nil {
				s.msg.Set(err.Error())
				return
			}
			s.msg.Set("agent-smith 已启动：" + title + "（结果见对话事件流）")
		})
	}()
}

// dialogs 任务面板的恢复确认对话框。
func (s *tasksState) dialogs() {
	ui.Dialog(s.recoverOpen, func(panel ui.Element) {
		panel.Style(sty.Width(480), sty.Padding(20), sty.Gap(12))
		ui.Text("从断点恢复任务？").Style(sty.FontSize(16), sty.FontWeight(sty.Bold))
		ui.Text(func() string {
			return fmt.Sprintf("将从「%s」的最后一个工具检查点续跑。为保证上下文一致，该会话的消息历史会回滚到断点之前，断点之后的对话记录不会保留。", taskTitleOrID(s.recoverTask))
		}).Style(mutedText)
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Justify(sty.End)).Children(func() {
			appButton("取消").OnClick(func() { s.recoverOpen.Set(false) })
			ui.PrimaryButton("恢复").OnClick(func() {
				s.recoverOpen.Set(false)
				task := s.recoverTask
				if task.ID != "" {
					s.recover(task)
				}
			})
		})
	})
}

func taskTitleOrID(t store.Task) string {
	if strings.TrimSpace(t.Title) != "" {
		return t.Title
	}
	id := t.ID
	if len(id) > 8 {
		id = id[:8]
	}
	return id
}

func isRecoverable(status string) bool {
	switch status {
	case "interrupted", "cancelled", "failed", "rejected":
		return true
	}
	return false
}

func taskStatusMeta(status string) (string, sty.Color) {
	switch status {
	case "pending":
		return "待调度", sty.Palette.TextMuted
	case "ready":
		return "就绪", sty.Palette.TextMuted
	case "assigned":
		return "已分配", sty.Palette.TextMuted
	case "running":
		return "运行", sty.Palette.Success
	case "blocked":
		return "等待审批", sty.Palette.Warning
	case "review":
		return "校验中", sty.Palette.Success
	case "rejected":
		return "已拒绝", sty.Palette.Danger
	case "completed":
		return "完成", sty.Palette.Success
	case "cancelled":
		return "已取消", sty.Palette.TextMuted
	case "failed":
		return "失败", sty.Palette.Danger
	case "interrupted":
		return "中断", sty.Palette.TextMuted
	default:
		if status == "" {
			return "未知", sty.Palette.TextMuted
		}
		return status, sty.Palette.Danger
	}
}

func taskTimeLabel(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	return fmt.Sprintf("%d/%d", int(t.Month()), t.Day())
}

func formatTaskEvent(ev store.TaskEvent) string {
	t := taskTimeLabel(ev.CreatedAt)
	payload := ev.Payload
	if r := []rune(payload); len(r) > 300 {
		payload = string(r[:300]) + "…"
	}
	prefix := ""
	if t != "" {
		prefix = t + "  "
	}
	if payload != "" {
		payload = "  " + payload
	}
	return prefix + ev.Type + payload
}
