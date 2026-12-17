package nativeui

import (
	"fmt"
	"math"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ai-dog-agent/internal/config"
)

// 上下文用量告警阈值（与参考组件 contextmeter 一致）。
const (
	contextWarning  = 0.8
	contextCritical = 0.95
)

// contextMeter 展示当前会话的上下文窗口占用：小环形进度 + 百分比，悬停显示详情。
func (t *threadState) contextMeter() {
	ui.Dynamic(func() {
		u := t.usage.Get()
		cost := t.cost.Get()
		if u.TotalTokens == 0 && cost <= 0 {
			return
		}
		window := t.contextWindow()
		used := u.PromptTokens
		if used == 0 {
			used = u.TotalTokens
		}
		f := 0.0
		if window > 0 {
			f = float64(used) / float64(window)
		}
		color := s.Palette.TextMuted
		switch {
		case f >= contextCritical:
			color = s.Palette.Danger
		case f >= contextWarning:
			color = s.Palette.Warning
		}
		pct := fmt.Sprintf("%.0f%%", 100*f)
		summary := fmt.Sprintf("上下文 %s / %s tokens", formatTokens(used), formatTokens(int64(window)))
		meter := ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Align(s.Center)).Label("上下文用量")
		meter.Children(func() {
			contextRing(f, 14, color)
			ui.Text(pct).Style(s.FontSize(11), s.TextColor(color))
		})
		ui.TooltipBase(meter, summary, func(tip ui.Element) {
			tip.Style(s.Padding(8, 10), s.Radius(8), s.Gap(4),
				s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
			tip.Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(pct).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(color))
					ui.Text(summary).Style(smallMuted)
				})
				if u.PromptTokens > 0 {
					usageDetailLine("输入", formatTokens(u.PromptTokens))
				}
				if u.CompletionTokens > 0 {
					usageDetailLine("输出", formatTokens(u.CompletionTokens))
				}
				if cost > 0 {
					usageDetailLine("成本", formatCost(cost))
				}
			})
		})
	})
}

// contextWindow 返回当前激活模型的上下文窗口大小（未配置时用默认估算）。
func (t *threadState) contextWindow() int {
	id := t.activeModel.Get()
	for _, m := range t.models.Get() {
		if m.ID == id {
			return m.EffectiveContextWindow()
		}
	}
	return config.DefaultContextWindow
}

// usageDetailLine 渲染悬浮详情中的一行（名称在左，值在右）。
func usageDetailLine(name, value string) {
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(name).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1))
		ui.Text(value).Style(s.FontSize(11))
	})
}

// contextRing 绘制环形进度：底环 + 从顶部顺时针的进度弧。
func contextRing(f float64, size float32, color s.Color) ui.Element {
	if f < 0 {
		f = 0
	}
	if f > 1 {
		f = 1
	}
	return ui.Box().Style(s.Width(size), s.Height(size)).Draw(func(p *ui.Painter, r ui.Rect) {
		d := r.W
		if r.H < d {
			d = r.H
		}
		w := d / 8
		if w < 1.5 {
			w = 1.5
		}
		cx, cy := r.X+r.W/2, r.Y+r.H/2
		rad := (d - w) / 2
		var track ui.Path
		track.Circle(cx, cy, rad)
		p.StrokePath(&track, w, color.Alpha(0.25))
		if f <= 0 {
			return
		}
		const steps = 32
		n := int(math.Ceil(f * steps))
		if n < 1 {
			n = 1
		}
		pts := make([][2]float32, 0, n+1)
		for i := 0; i <= n; i++ {
			a := -math.Pi/2 + 2*math.Pi*f*float64(i)/float64(n)
			pts = append(pts, [2]float32{cx + float32(math.Cos(a))*rad, cy + float32(math.Sin(a))*rad})
		}
		p.StrokePolyline(pts, w, color)
	})
}
