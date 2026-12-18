package nativeui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/egoist/mygo/ui/syntax"
)

const (
	// previewWindowPrefix 文件预览窗口的标题前缀。
	previewWindowPrefix = "文件预览 - "
	// maxPreviewFileBytes 预览读取的文件大小上限（超出截断）。
	maxPreviewFileBytes = 2 << 20
	// maxPreviewLines 预览渲染的最大行数（超出截断提示）。
	maxPreviewLines = 1500
)

// previewLine 预览中的一行文本（行号从 1 起）。
type previewLine struct {
	No   int
	Text string
}

// filterPreviewLines 按查询词过滤预览行并截断到 max 行：
// 查询为空返回所有行（带行号）；否则返回包含全部关键词（空格分隔、忽略大小写）的行；
// total 为匹配总数（截断前）。
func filterPreviewLines(lines []string, query string, max int) (out []previewLine, total int) {
	if max <= 0 {
		max = maxPreviewLines
	}
	words := strings.Fields(strings.ToLower(query))
	for i, line := range lines {
		if len(words) > 0 {
			lower := strings.ToLower(line)
			matched := true
			for _, w := range words {
				if !strings.Contains(lower, w) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
		}
		total++
		if len(out) < max {
			out = append(out, previewLine{No: i + 1, Text: line})
		}
	}
	return out, total
}

// filePreviewState 独立文件预览窗口状态：异步读取文件、按搜索词过滤。
type filePreviewState struct {
	app     *App
	rel     string
	abs     string
	ctx     atomic.Pointer[ui.Context]
	query   *ui.Signal[string]
	lines   *ui.Signal[[]string]
	tokens  *ui.Signal[[][]syntax.Token]
	note    *ui.Signal[string]
	errMsg  *ui.Signal[string]
	loading *ui.Signal[bool]
}

func newFilePreviewState(a *App, rel, abs string) *filePreviewState {
	return &filePreviewState{
		app:     a,
		rel:     rel,
		abs:     abs,
		query:   ui.NewSignal(""),
		lines:   ui.NewSignalFunc[[]string](nil, nil),
		tokens:  ui.NewSignalFunc[[][]syntax.Token](nil, nil),
		note:    ui.NewSignal(""),
		errMsg:  ui.NewSignal(""),
		loading: ui.NewSignal(true),
	}
}

// post 把 fn 投递到预览窗口主线程；窗口尚未渲染时退回应用主线程。
func (p *filePreviewState) post(fn func()) {
	if c := p.ctx.Load(); c != nil {
		c.Post(fn)
		return
	}
	p.app.post(fn)
}

// load 后台读取文件内容：二进制文件不预览，超大文件给出截断提示。
func (p *filePreviewState) load() {
	go func() {
		data, err := os.ReadFile(p.abs)
		if err != nil {
			p.post(func() {
				p.loading.Set(false)
				p.errMsg.Set("读取文件失败：" + err.Error())
			})
			return
		}
		if bytes.IndexByte(data, 0) >= 0 {
			p.post(func() {
				p.loading.Set(false)
				p.errMsg.Set("二进制文件，无法预览")
			})
			return
		}
		note := ""
		if len(data) > maxPreviewFileBytes {
			data = data[:maxPreviewFileBytes]
			note = fmt.Sprintf("文件超过 %d KB，仅预览前 %d KB", maxPreviewFileBytes>>10, maxPreviewFileBytes>>10)
		}
		lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		toks := tokenizePreviewLines(lines, syntax.LanguageFor(filepath.Base(p.rel)))
		p.post(func() {
			p.loading.Set(false)
			p.note.Set(note)
			p.lines.Set(lines)
			p.tokens.Set(toks)
		})
	}()
}

// tokenizePreviewLines 用语言的分词器逐行切分 token（行间状态连续传递）；
// 语言未知或没有分词器时返回 nil。
func tokenizePreviewLines(lines []string, lang *syntax.Language) [][]syntax.Token {
	if lang == nil || lang.Tokenizer == nil {
		return nil
	}
	toks := make([][]syntax.Token, len(lines))
	var state uint64
	for i, line := range lines {
		toks[i], state = lang.Tokenizer.Tokenize(line, state, nil)
	}
	return toks
}

// previewLineSpans 把一行文本按语法 token 拆成带颜色的 spans（token 颜色与
// 粗体/斜体取自 editor 的代码主题）；无主题、无 token 或空行时返回 nil。
func previewLineSpans(line string, toks []syntax.Token, th *editor.Theme) []ui.Span {
	if th == nil || len(toks) == 0 || line == "" {
		return nil
	}
	spans := make([]ui.Span, 0, len(toks)+1)
	start := 0
	for _, t := range toks {
		end := min(t.End, len(line))
		if end > start {
			ts := th.Tokens[t.Kind]
			attr := s.Of(s.TextColor(th.TokenColor(t.Kind)))
			if ts.Bold {
				attr = s.Of(attr, s.FontWeight(s.Bold))
			}
			if ts.Italic {
				attr = s.Of(attr, s.Italic(true))
			}
			spans = append(spans, ui.Span{Text: line[start:end], Style: attr})
		}
		start = max(start, end)
	}
	if start < len(line) {
		spans = append(spans, ui.Span{Text: line[start:], Style: s.TextColor(th.TokenColor(syntax.TokenText))})
	}
	if len(spans) == 0 {
		return nil
	}
	return spans
}

// OpenFilePreview 打开（或聚焦已打开的）文件预览独立窗口。
func (a *App) OpenFilePreview(rel string) {
	root := a.wsPath.Peek()
	if root == "" || strings.TrimSpace(rel) == "" {
		return
	}
	abs := filepath.Join(root, filepath.FromSlash(rel))
	title := previewWindowPrefix + rel
	for _, w := range mygo.Windows() {
		if w.Title() == title {
			if w.IsMinimized() {
				w.Restore()
			}
			w.Show()
			w.Focus()
			return
		}
	}
	p := newFilePreviewState(a, rel, abs)
	mygo.NewWindow(mygo.WindowOptions{
		Title:           title,
		Width:           960,
		Height:          720,
		MinWidth:        560,
		MinHeight:       400,
		BackgroundColor: backgroundColorForTheme(a.theme.Peek()),
		Content:         ui.View(p.view),
	})
	p.load()
}

// view 文件预览窗口视图：标题、搜索框与按搜索词过滤的文件内容。
func (p *filePreviewState) view() {
	p.ctx.Store(ui.Current())
	ui.Column().Style(fillCol, s.Background(s.Palette.Background)).Children(func() {
		ui.Column().Style(s.Padding(12, 14), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(filepath.Base(p.rel)).Style(s.FontSize(15), s.FontWeight(s.Bold))
				ui.Text(p.rel).Style(smallMuted).Tooltip(p.abs)
			})
			search := ui.TextInput(p.query)
			search.Placeholder("搜索文件内容（空格分隔多个关键词，全部匹配）")
			search.Label("搜索文件内容")
			search.Style(s.Width(s.Fill))
		})
		ui.Box().Style(divider)
		ui.ScrollView().Style(s.Grow(1), s.MinHeight(0)).Children(func() {
			ui.Column().Style(s.Padding(8, 14), s.Gap(0), s.Width(s.Fill)).Children(func() {
				ui.Dynamic(func() { p.contentView() })
			})
		})
	})
}

// contentView 渲染预览内容（按搜索词过滤）或加载/错误/空状态提示。
func (p *filePreviewState) contentView() {
	if p.loading.Get() {
		ui.Text("加载中…").Style(smallMuted)
		return
	}
	if e := p.errMsg.Get(); e != "" {
		ui.Text(e).Style(s.TextColor(s.Palette.Danger))
		return
	}
	if note := p.note.Get(); note != "" {
		ui.Text(note).Style(smallMuted)
	}
	lines := p.lines.Get()
	q := p.query.Get()
	shown, total := filterPreviewLines(lines, q, maxPreviewLines)
	if total == 0 {
		ui.Text("没有匹配的内容").Style(smallMuted)
		return
	}
	summary := fmt.Sprintf("共 %d 行", total)
	if strings.TrimSpace(q) != "" {
		summary = fmt.Sprintf("匹配 %d 行 / 共 %d 行", total, len(lines))
	}
	if total > len(shown) {
		summary += fmt.Sprintf("（仅显示前 %d 行）", len(shown))
	}
	ui.Text(summary).Style(smallMuted)
	toks := p.tokens.Get()
	var codeTheme *editor.Theme
	if c := ui.Current(); c != nil && c.Theme() != nil {
		codeTheme = editor.DefaultTheme(c.Theme())
	}
	ui.Column().Style(s.Gap(0), s.Width(s.Fill)).Selectable().Children(func() {
		for _, ln := range shown {
			var lineToks []syntax.Token
			if ln.No-1 < len(toks) {
				lineToks = toks[ln.No-1]
			}
			spans := previewLineSpans(ln.Text, lineToks, codeTheme)
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Start)).Children(func() {
				ui.Text(fmt.Sprintf("%5d", ln.No)).Style(
					s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.NoShrink(true),
				)
				if len(spans) > 0 {
					ui.Spans(spans).Style(s.FontSize(12), s.Grow(1))
				} else {
					ui.Text(ln.Text).Style(s.FontSize(12), s.Grow(1))
				}
			})
		}
	})
}
