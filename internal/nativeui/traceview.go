package nativeui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// traceStatus 是 trace 风格步骤的状态（参考 mygo-native-ui/ui/trace）。
type traceStatus uint8

const (
	tracePending traceStatus = iota
	traceRunning
	traceDone
	traceFailed
)

// traceIcon 绘制步骤状态图标：待定圆圈、运行中旋转弧、完成对勾、失败叉。
func traceIcon(status traceStatus, size float32) ui.Element {
	box := ui.Box().Style(s.Width(size), s.Height(size))
	if status == traceRunning {
		return box.Draw(func(p *ui.Painter, r ui.Rect) {
			p.AnimationFrame()
			cx, cy, rad := r.X+r.W/2, r.Y+r.H/2, r.W*0.34
			if p.ReduceMotion() {
				var circle ui.Path
				circle.Circle(cx, cy, rad)
				p.StrokePath(&circle, 1.5, s.Palette.TextMuted)
				return
			}
			start := float64(p.Now().UnixMilli()%1000) / 1000 * 2 * math.Pi
			pts := make([][2]float32, 0, 17)
			for i := 0; i <= 16; i++ {
				a := start + float64(i)/16*math.Pi*1.5
				pts = append(pts, [2]float32{cx + float32(math.Cos(a))*rad, cy + float32(math.Sin(a))*rad})
			}
			p.StrokePolyline(pts, 1.8, s.Palette.Accent)
		})
	}
	return box.Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy, k := r.X+r.W/2, r.Y+r.H/2, r.W*0.28
		switch status {
		case tracePending:
			var circle ui.Path
			circle.Circle(cx, cy, r.W*0.36)
			p.StrokePath(&circle, 1.5, s.Palette.TextMuted)
		case traceDone:
			p.StrokePolyline([][2]float32{{cx - k, cy}, {cx - k/3, cy + k*0.7}, {cx + k, cy - k*0.7}}, 1.75, s.Palette.Success)
		case traceFailed:
			p.StrokePolyline([][2]float32{{cx - k, cy - k}, {cx + k, cy + k}}, 1.75, s.Palette.Danger)
			p.StrokePolyline([][2]float32{{cx + k, cy - k}, {cx - k, cy + k}}, 1.75, s.Palette.Danger)
		}
	})
}

// traceChevron 绘制折叠箭头（展开时朝下，收起时朝右）。
func traceChevron(open bool) ui.Element {
	size := float32(12)
	return ui.Box().Style(s.Width(size), s.Height(size)).Draw(func(p *ui.Painter, r ui.Rect) {
		cx, cy, k := r.X+r.W/2, r.Y+r.H/2, r.W/5
		points := [][2]float32{{cx - k/2, cy - k}, {cx + k/2, cy}, {cx - k/2, cy + k}}
		if open {
			points = [][2]float32{{cx - k, cy - k/2}, {cx, cy + k/2}, {cx + k, cy - k/2}}
		}
		p.StrokePolyline(points, 1.5, s.Palette.TextMuted)
	})
}

// shimmer 文本动画参数：光带扫过文字一遍的周期（毫秒）与条带数。
const (
	shimmerPeriod = 1800
	shimmerStrips = 12
)

// shimmerText 绘制带流光带扫过的文字（参考 mygo-native-ui/ui/shimmer）。
func shimmerText(text string) ui.Element {
	attr := s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	w, h := float32(len([]rune(text)))*12, float32(16)
	if c := ui.Current(); c != nil {
		if l := c.ShapeText(text, attr, 0); l != nil && l.Width > 0 {
			w, h = l.Width, l.Height
		}
	}
	span := ui.Span{Text: text, Style: attr}
	return ui.Box().Style(s.Width(w), s.Height(h)).Label(text).Draw(func(p *ui.Painter, r ui.Rect) {
		p.RichText(r.X, r.Y, 0, span)
		if p.ReduceMotion() || r.W <= 0 || r.H <= 0 {
			return
		}
		p.AnimationFrame()
		band := max(3*r.H, 0.4*r.W)
		f := float32(p.Now().UnixMilli()%shimmerPeriod) / float32(shimmerPeriod)
		center := r.X - band/2 + f*(r.W+band)
		sw := band / shimmerStrips
		for k := 0; k < shimmerStrips; k++ {
			x := center - band/2 + float32(k)*sw
			a := max(0, 1-absF(x+sw/2-center)/(band/2))
			alpha := a * a * (3 - 2*a)
			shine := ui.Span{
				Text:  text,
				Style: s.Of(s.FontSize(12), s.TextColor(s.Palette.Text.Alpha(alpha))),
			}
			p.Clip(ui.Rect{X: x, Y: r.Y, W: sw, H: r.H}, 0, func() {
				p.RichText(r.X, r.Y, 0, shine)
			})
		}
	})
}

func absF(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// traceStep 渲染一条可折叠步骤：状态图标、标题、可选详情，以及展开后的内容。
// open 与 body 任一为空时该步骤不可展开。
func traceStep(status traceStatus, title, detail string, open *ui.Signal[bool], body func()) {
	expandable := open != nil && body != nil
	ui.Column().Style(s.Gap(2)).Children(func() {
		head := ui.Row().Style(
			s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Padding(2, 0),
		)
		if expandable {
			head = head.Style(s.Cursor(s.CursorPointer)).OnClick(func() {
				open.Update(func(v bool) bool { return !v })
			})
		}
		head.Children(func() {
			traceIcon(status, 14)
			if status == traceRunning {
				shimmerText(title)
			} else {
				ui.Text(title).Style(s.FontSize(12), s.FontWeight(s.Bold))
			}
			if detail != "" {
				ui.Text(detail).Style(smallMuted)
			}
			if expandable {
				ui.Dynamic(func() { traceChevron(open.Get()) })
			}
		})
		if expandable {
			ui.Show(open, func() {
				ui.Column().Style(s.Gap(4), s.Padding(2, 0, 2, 20)).Children(body)
			})
		}
	})
}

// traceBlock 渲染带标签的文本块（JSON 自动缩进、可选中、可滚动）。
func traceBlock(label, text string, danger bool) {
	if strings.TrimSpace(text) == "" {
		return
	}
	if pretty := prettyJSON(text); pretty != "" {
		text = pretty
	}
	text = truncateText(text, 2000)
	ui.Text(label).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
	st := s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	if danger {
		st = s.Of(s.FontSize(12), s.TextColor(s.Palette.Danger))
	}
	ui.ScrollView().Style(s.MaxHeight(220), s.Width(s.Fill)).Children(func() {
		ui.Text(text).Selectable().Style(st)
	})
}

func prettyJSON(text string) string {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[") {
		return ""
	}
	var buf bytes.Buffer
	if json.Indent(&buf, []byte(trimmed), "", "  ") != nil {
		return ""
	}
	return buf.String()
}

// traceInputSummary 提取工具入参 JSON 的首个字符串值（第一行），作为步骤的摘要。
func traceInputSummary(input string) string {
	dec := json.NewDecoder(strings.NewReader(input))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return ""
	}
	for dec.More() {
		if _, err := dec.Token(); err != nil {
			return ""
		}
		var v any
		if dec.Decode(&v) != nil {
			return ""
		}
		if sv, ok := v.(string); ok {
			first, _, _ := strings.Cut(sv, "\n")
			return truncateOneLine(strings.TrimSpace(first), 60)
		}
	}
	return ""
}

func formatElapsed(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	sec := int(d.Seconds())
	if sec < 60 {
		return fmt.Sprintf("%ds", sec)
	}
	return fmt.Sprintf("%dm %ds", sec/60, sec%60)
}

func joinDetail(parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}
