package nativeui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"ai-dog-agent/internal/nativeui/texmath"
)

// enableMath 在 Markdown 渲染选项上启用数学公式：解析 $$...$$ / \[...\] 块级公式
// 与 $...$ / \(...\) 行内公式，并用 texmath 按 TeX 排版规则绘制。
func enableMath(o *markdown.Options) {
	if o == nil {
		return
	}
	if o.Extensions == 0 {
		o.Extensions = parser.Default
	}
	o.Extensions |= parser.ExtDollarMath
	o.Math = mathBlockView
	o.InlineMath = mathInlineView
}

// mathBlockView 渲染块级数学公式：居中显示，字号略大于正文（1.2 倍）。
func mathBlockView(tex string) {
	if strings.TrimSpace(tex) == "" {
		return
	}
	size := float32(14)
	if c := ui.Current(); c != nil {
		if t := c.Theme(); t != nil && t.FontSize > 0 {
			size = t.FontSize
		}
	}
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(4, 0)).Children(func() {
		texmath.View(tex, size*1.2)
	})
}

// mathInlineView 把行内公式渲染为与正文同字号的行内对象：随文字换行，
// 复制时还原为 $...$ 源文本（由 markdown 包处理）。
func mathInlineView(tex string, size float32) (markdown.InlineObject, bool) {
	w, h, d, draw, ok := texmath.Inline(tex, size)
	if !ok {
		return markdown.InlineObject{}, false
	}
	return markdown.InlineObject{Width: w, Height: h, Depth: d, Draw: draw}, true
}
