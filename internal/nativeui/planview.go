package nativeui

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// planStep 是计划中的一步：标题与状态（参考 plan 组件的 Step）。
type planStep struct {
	Title  string
	Status traceStatus
}

// planStatus 把事件里的步骤状态字符串映射为 traceStatus。
func planStatus(status string) traceStatus {
	switch status {
	case "in_progress", "in-progress", "running", "doing", "active":
		return traceRunning
	case "done", "complete", "completed", "finished":
		return traceDone
	case "failed", "error":
		return traceFailed
	default:
		return tracePending
	}
}

// planView 渲染计划卡片：标题与完成数、进度条、已完成折叠与步骤列表（参考 plan 组件）。
func (t *threadState) planView() {
	ui.Column().Style(s.Padding(4, 16)).Children(func() {
		ui.Dynamic(func() {
			steps := t.planSteps.Get()
			if len(steps) == 0 {
				return
			}
			title := t.planTitle.Get()
			if title == "" {
				title = "执行计划"
			}
			done := 0
			for _, st := range steps {
				if st.Status == traceDone {
					done++
				}
			}
			showDone := t.planShowDone.Get()
			ui.Column().Style(
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
				s.Radius(10), s.Padding(8), s.Gap(5),
			).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
					ui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Bold), s.Grow(1), s.MaxLines(1))
					ui.Text(fmt.Sprintf("%d/%d", done, len(steps))).
						Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				})
				f := float32(0)
				if len(steps) > 0 {
					f = float32(done) / float32(len(steps)) * 100
				}
				ui.Box().Style(
					s.Width(s.Fill), s.Height(3), s.Radius(2), s.Background(s.Palette.Border),
				).Children(func() {
					if f > 0 {
						ui.Box().Style(
							s.Width(s.Percent(f)), s.Height(3), s.Radius(2), s.Background(s.Palette.Success),
						)
					}
				})
				if done > 0 {
					label := fmt.Sprintf("显示已完成（%d）", done)
					if showDone {
						label = "隐藏已完成"
					}
					ui.Text(label).Style(
						s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Cursor(s.CursorPointer),
					).OnClick(func() {
						t.planShowDone.Update(func(v bool) bool { return !v })
					})
				}
				for _, st := range steps {
					if st.Status == traceDone && !showDone {
						continue
					}
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
						traceIcon(st.Status, 14)
						switch st.Status {
						case traceRunning:
							shimmerText(st.Title)
						case traceDone:
							ui.Text(st.Title).Style(
								s.FontSize(12), s.TextColor(s.Palette.TextMuted),
								s.Strikethrough(true), s.MaxLines(2),
							)
						default:
							ui.Text(st.Title).Style(s.FontSize(12), s.MaxLines(2))
						}
					})
				}
			})
		})
	})
}
