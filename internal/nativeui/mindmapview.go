package nativeui

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"ai-dog-agent/internal/nativeui/mindmap"
)

// enableMindmap 在 Markdown 渲染选项上启用图表渲染：
// - ```mindmap 代码块按缩进大纲渲染为思维导图
// - ```mermaid 代码块按其首行关键字渲染为对应图表（mindmap / pie / erDiagram 等）
func enableMindmap(o *markdown.Options) {
	if o == nil {
		return
	}
	if o.Code == nil {
		o.Code = map[string]func(b *markdown.CodeBlockView){}
	}
	o.Code["mindmap"] = mindmapBlockView
	o.Code["mermaid"] = mermaidBlockView
}

// mindmapBlockView 把 ```mindmap 代码块渲染为思维导图；代码块尚未闭合或内容
// 无法解析出标题时退回默认代码块显示。
func mindmapBlockView(b *markdown.CodeBlockView) {
	var st mindmap.State
	ui.Dynamic(func() {
		if b.Open() {
			markdown.DefaultCodeBlock(b)
			return
		}
		title, items := parseMindmapOutline(b.Code())
		if title == "" {
			markdown.DefaultCodeBlock(b)
			return
		}
		ui.Box().Style(
			s.Width(s.Fill), s.MaxHeight(420), s.Overflow(s.ScrollBoth),
			s.Padding(8), s.Radius(10),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		).Children(func() {
			mindmap.View(&st, title, items)
		})
	})
}

// parseMindmapOutline 解析 ```mindmap 代码块：
// 首个非空行为中心主题（可带 # 标题或列表符号），其余行按缩进层级生成分支，
// 兼容 Mermaid mindmap 的 mindmap 头部与节点形状（如 root((标题))、id[文本]）。
func parseMindmapOutline(src string) (string, []mindmap.Item) {
	var title string
	var items []mindmap.Item
	var indents []int
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "%%") || strings.HasPrefix(trimmed, "::") {
			continue
		}
		if title == "" && len(items) == 0 && strings.EqualFold(trimmed, "mindmap") {
			continue
		}
		text := mindmapNodeText(trimmed)
		if text == "" {
			continue
		}
		if title == "" {
			title = text
			continue
		}
		indent := mindmapIndent(line)
		for len(indents) > 0 && indent <= indents[len(indents)-1] {
			indents = indents[:len(indents)-1]
		}
		items = append(items, mindmap.Item{Text: text, Depth: len(indents)})
		indents = append(indents, indent)
	}
	return title, items
}

// mindmapIndent 计算行首缩进（空格计数，Tab 视为 4 个空格）。
func mindmapIndent(line string) int {
	n := 0
	for _, r := range line {
		switch r {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

// mindmapNodeText 去掉列表符号、Markdown 标题前缀与 Mermaid 节点形状包裹，
// 返回节点显示文本。
func mindmapNodeText(s string) string {
	s = strings.TrimSpace(s)
	for _, marker := range []string{"- ", "* ", "+ ", "• "} {
		if strings.HasPrefix(s, marker) {
			s = strings.TrimSpace(s[len(marker):])
			break
		}
	}
	if i := numberedListPrefix(s); i > 0 {
		s = strings.TrimSpace(s[i:])
	}
	for strings.HasPrefix(s, "#") {
		s = strings.TrimSpace(strings.TrimPrefix(s, "#"))
	}
	type shape struct{ open, close string }
	for _, sh := range []shape{{"((", "))"}, {"{{", "}}"}, {"[[", "]]"}, {"[", "]"}, {"(", ")"}, {"{", "}"}} {
		i := strings.Index(s, sh.open)
		if i < 0 || !strings.HasSuffix(s, sh.close) {
			continue
		}
		if prefix := s[:i]; strings.ContainsAny(prefix, " \t") {
			continue // 普通文本中的括号不当作 Mermaid 节点形状
		}
		inner := strings.TrimSpace(s[i+len(sh.open) : len(s)-len(sh.close)])
		if inner != "" {
			return inner
		}
	}
	return s
}

// numberedListPrefix 返回「1. 」这类有序列表前缀长度，没有则返回 0。
func numberedListPrefix(s string) int {
	i := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	if i == 0 || i+1 >= len(s) || (s[i] != '.' && s[i] != ')') || s[i+1] != ' ' {
		return 0
	}
	return i + 2
}
