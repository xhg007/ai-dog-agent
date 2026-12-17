package nativeui

import (
	"slices"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// questionCard 渲染 Agent 向用户提问的卡片（参考 question 组件）：
// 题目、可选项（单选/多选切换）、其他文本输入与跳过/提交按钮。
func (t *threadState) questionCard(q pendingQuestion) {
	chosen := ui.NewSignalFunc[[]int](nil, nil)
	other := ui.NewSignal("")
	busy := ui.NewSignal(false)
	errMsg := ui.NewSignal("")

	answer := func(picked []int, text string) {
		if busy.Peek() {
			return
		}
		svc := t.app.deps.Question
		if svc == nil {
			errMsg.Set("提问服务不可用")
			return
		}
		busy.Set(true)
		errMsg.Set("")
		go func() {
			err := svc.Answer(q.ID, picked, text)
			t.app.post(func() {
				busy.Set(false)
				if err != nil {
					errMsg.Set(err.Error())
					return
				}
				t.app.removeQuestion(q.ID)
			})
		}()
	}
	submit := func() {
		picked := chosen.Peek()
		if !q.Multi && len(picked) > 1 {
			picked = picked[:1]
		}
		answer(append([]int(nil), picked...), strings.TrimSpace(other.Peek()))
	}

	ui.Column().Style(cardStyle, s.Padding(12), s.Gap(8),
		s.BorderColor(s.Palette.Accent.Alpha(0.6)),
	).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Badge("需要回答").Style(s.TextColor(s.Palette.Accent))
			if q.AgentID != "" {
				ui.Text(shortID(q.AgentID)).Style(smallMuted)
			}
			if q.Multi {
				ui.Text("可多选").Style(smallMuted)
			}
		})
		ui.Text(q.Question).Style(s.FontSize(13), s.FontWeight(s.Bold))
		for i, opt := range q.Options {
			i, opt := i, opt
			ui.Dynamic(func() {
				selected := slices.Contains(chosen.Get(), i)
				bg := s.Background(s.Palette.Surface)
				if selected {
					bg = s.Background(s.Palette.SurfaceHover)
				}
				ui.Row().Style(
					s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center),
					s.Padding(6, 10), s.Radius(8), bg, s.Cursor(s.CursorPointer),
				).OnClick(func() {
					if q.Multi {
						chosen.Update(func(cur []int) []int {
							out := make([]int, 0, len(cur)+1)
							found := false
							for _, x := range cur {
								if x == i {
									found = true
									continue
								}
								out = append(out, x)
							}
							if !found {
								out = append(out, i)
							}
							slices.Sort(out)
							return out
						})
					} else {
						chosen.Set([]int{i})
					}
				}).Children(func() {
					choiceDot(selected)
					ui.Text(opt.Label).Style(s.FontSize(12), s.FontWeight(s.Bold))
					if opt.Description != "" {
						ui.Text(opt.Description).Style(smallMuted, s.Grow(1))
					}
				})
			})
		}
		in := ui.TextInput(other)
		in.Placeholder(func() string {
			if len(q.Options) > 0 {
				return "其他（可选）"
			}
			return "输入回答…"
		})
		in.Label("回答")
		in.Style(s.Width(s.Fill))
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("选择选项后点提交，或直接输入回答").
				Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
			ui.Button("跳过").Disabled(busy).OnClick(func() { answer(nil, "") })
			ui.PrimaryButton("提交").Disabled(busy).OnClick(submit)
			ui.Show(busy, func() {
				ui.Text("提交中…").Style(smallMuted)
			})
		})
		ui.Show(func() bool { return errMsg.Get() != "" }, func() {
			ui.Text(func() string { return "提交失败：" + errMsg.Get() }).
				Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
		})
	})
}

// choiceDot 绘制单选/多选标记（选中时填充强调色）。
func choiceDot(selected bool) ui.Element {
	size := float32(14)
	color := s.Palette.TextMuted
	if selected {
		color = s.Palette.Accent
	}
	return ui.Box().Style(s.Width(size), s.Height(size)).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		var circle ui.Path
		circle.Circle(cx, cy, r.W/2-1)
		p.StrokePath(&circle, 1.25, color)
		if selected {
			var dot ui.Path
			dot.Circle(cx, cy, r.W/4)
			p.FillPath(&dot, color)
		}
	})
}
