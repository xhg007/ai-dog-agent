package nativeui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// queuedMsg 是运行中排队等待发送的一条消息（文本与图片附件路径）。
type queuedMsg struct {
	text   string
	images []string
}

// queueView 渲染运行中排队消息的卡片（参考 queue 组件）：可折叠、可移除、可提前发送。
func (t *threadState) queueView() {
	ui.Dynamic(func() {
		q := t.queue.Get()
		if len(q) == 0 {
			return
		}
		folded := t.queueFolded.Get()
		ui.Column().Style(
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
			s.Radius(10), s.Padding(6), s.Gap(4),
		).Children(func() {
			ui.Row().Style(
				s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center),
				s.Padding(2, 4), s.Radius(6), s.Cursor(s.CursorPointer),
			).OnClick(func() {
				t.queueFolded.Update(func(v bool) bool { return !v })
			}).Children(func() {
				caret := "▾"
				if folded {
					caret = "▸"
				}
				ui.Text(caret).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				ui.Text(fmt.Sprintf("%d 条排队消息", len(q))).
					Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
			})
			if folded {
				return
			}
			ui.Column().Style(s.Gap(2)).Children(func() {
				for i, item := range q {
					i, item := i, item
					t.queueItemView(i, item)
				}
			})
		})
	})
}

// queueItemView 渲染一条排队消息及其「提前发送 / 移除」操作。
func (t *threadState) queueItemView(idx int, item queuedMsg) {
	text := strings.TrimSpace(item.text)
	if text == "" {
		text = "图片消息"
	}
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center),
		s.Padding(3, 6), s.Radius(6),
	).Children(func() {
		ui.Text(text).Style(s.FontSize(12), s.Grow(1), s.MaxLines(1)).Tooltip(text)
		if len(item.images) > 0 {
			ui.Text(fmt.Sprintf("+%d 张图片", len(item.images))).Style(smallMuted)
		}
		ui.Box().Style(
			s.Width(22), s.Height(22), s.Radius(4), s.Cursor(s.CursorPointer),
		).Label("提前发送").Tooltip("中断当前回复并优先发送这条").OnClick(func() {
			t.sendQueuedNow(idx)
		}).Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy, k := r.X+r.W/2, r.Y+r.H/2, r.W/5
			p.StrokePolyline([][2]float32{{cx, cy + k}, {cx, cy - k}}, 1.5, s.Palette.TextMuted)
			p.StrokePolyline([][2]float32{{cx - k*0.8, cy - k*0.2}, {cx, cy - k}, {cx + k*0.8, cy - k*0.2}}, 1.5, s.Palette.TextMuted)
		})
		ui.Box().Style(
			s.Width(22), s.Height(22), s.Radius(4), s.Cursor(s.CursorPointer),
		).Label("移除").Tooltip("移除这条排队消息").OnClick(func() {
			t.queue.Update(func(q []queuedMsg) []queuedMsg { return queueDelete(q, idx) })
		}).Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy, k := r.X+r.W/2, r.Y+r.H/2, r.W/6
			p.StrokePolyline([][2]float32{{cx - k, cy - k}, {cx + k, cy + k}}, 1.5, s.Palette.TextMuted)
			p.StrokePolyline([][2]float32{{cx + k, cy - k}, {cx - k, cy + k}}, 1.5, s.Palette.TextMuted)
		})
	})
}

// sendQueuedNow 把第 idx 条排队消息移到队首；若正在运行则中断当前回复，
// 待结束事件触发 flushQueue 时发送它。
func (t *threadState) sendQueuedNow(idx int) {
	t.queue.Update(func(q []queuedMsg) []queuedMsg { return queueMoveFront(q, idx) })
	if t.running.Peek() {
		t.cancel()
		return
	}
	t.flushQueue()
}

// queueDelete 返回删除第 idx 项后的队列（越界时原样返回）。
func queueDelete(q []queuedMsg, idx int) []queuedMsg {
	if idx < 0 || idx >= len(q) {
		return q
	}
	out := make([]queuedMsg, 0, len(q)-1)
	out = append(out, q[:idx]...)
	out = append(out, q[idx+1:]...)
	return out
}

// queueMoveFront 返回把第 idx 项移到队首后的队列（越界或已是队首时原样返回）。
func queueMoveFront(q []queuedMsg, idx int) []queuedMsg {
	if idx <= 0 || idx >= len(q) {
		return q
	}
	out := make([]queuedMsg, 0, len(q))
	out = append(out, q[idx])
	out = append(out, q[:idx]...)
	out = append(out, q[idx+1:]...)
	return out
}
