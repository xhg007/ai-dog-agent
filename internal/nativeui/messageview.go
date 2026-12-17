package nativeui

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// messageActions 渲染一条消息下方的操作行（参考 message 组件的 Copy 图标按钮与已复制对勾）。
func (m *uiMsg) messageActions(tip string) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(2), s.Align(s.Center)).Children(func() {
		sig := m.copiedSignal()
		ui.Dynamic(func() {
			label, tooltip := "复制", tip
			color := s.Palette.TextMuted
			draw := copyIcon
			if sig.Get() {
				label, tooltip = "已复制", "已复制"
				color = s.Palette.Success
				draw = checkIcon
			}
			ui.Box().Style(
				s.Width(26), s.Height(26), s.Radius(6), s.Cursor(s.CursorPointer),
			).Label(label).Tooltip(tooltip).OnClick(func() {
				if c := ui.Current(); c != nil && m.content != nil {
					c.WriteClipboard(m.content.Peek())
					sig.Set(true)
					c.After(2*time.Second, func() { sig.Set(false) })
				}
			}).Draw(func(p *ui.Painter, r ui.Rect) {
				draw(p, r, color)
			})
		})
	})
}

// copyIcon 绘制淡色的剪贴板图标。
func copyIcon(p *ui.Painter, r ui.Rect, color s.Color) {
	cx, cy, k := r.X+r.W/2, r.Y+r.H/2, r.W/5
	p.Border(ui.Rect{X: cx - k*0.55, Y: cy - k*0.55, W: k * 1.55, H: k * 1.55}, color, 1.25, 2)
	p.StrokePolyline([][2]float32{{cx + k*0.3, cy - k}, {cx - k, cy - k}, {cx - k, cy + k*0.3}}, 1.25, color)
}

// checkIcon 绘制成功色的对勾图标。
func checkIcon(p *ui.Painter, r ui.Rect, color s.Color) {
	cx, cy, k := r.X+r.W/2, r.Y+r.H/2, r.W/5
	p.StrokePolyline([][2]float32{{cx - k, cy}, {cx - k/3, cy + k*0.7}, {cx + k, cy - k*0.7}}, 1.5, color)
}
