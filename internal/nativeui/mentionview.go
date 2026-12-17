package nativeui

import (
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// mentionRef 是输入文本中的一段 @引用（字节区间与路径）。
type mentionRef struct {
	Start int
	End   int
	Path  string
}

// parseMentionRefs 扫描输入文本中的 @路径 引用：
// @ 位于开头或空白/标点之后，路径到空白或中文标点为止（邮箱中的 @ 不算）。
func parseMentionRefs(text string) []mentionRef {
	var out []mentionRef
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		if r != '@' {
			i += size
			continue
		}
		if i > 0 {
			prev, _ := utf8.DecodeLastRuneInString(text[:i])
			if !isMentionBoundary(prev) {
				i += size
				continue
			}
		}
		j := i + size
		for j < len(text) {
			r2, s2 := utf8.DecodeRuneInString(text[j:])
			if unicode.IsSpace(r2) || isMentionStop(r2) {
				break
			}
			j += s2
		}
		if j > i+size {
			out = append(out, mentionRef{Start: i, End: j, Path: text[i+size : j]})
		}
		i = j
	}
	return out
}

func isMentionBoundary(r rune) bool {
	if unicode.IsSpace(r) {
		return true
	}
	switch r {
	case '(', '[', '（', '【', '，', '：', ':', ',', '；', ';':
		return true
	}
	return false
}

func isMentionStop(r rune) bool {
	switch r {
	case '，', '。', '；', '：', '！', '？', ')', '）', ']', '】', ',', ';', ':', '!', '?':
		return true
	}
	return false
}

// removeMentionRef 返回移除指定 @引用 后的文本（连带其后或前紧邻的一个空格）。
func removeMentionRef(text string, ref mentionRef) string {
	if ref.Start < 0 || ref.End > len(text) || ref.Start >= ref.End {
		return text
	}
	if ref.End < len(text) && text[ref.End] == ' ' {
		return text[:ref.Start] + text[ref.End+1:]
	}
	if ref.Start > 0 && text[ref.Start-1] == ' ' {
		return text[:ref.Start-1] + text[ref.End:]
	}
	return text[:ref.Start] + text[ref.End:]
}

// mentionChip 渲染一个 @引用 的 token 芯片（点击 × 从输入中移除）。
func (t *threadState) mentionChip(ref mentionRef) {
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Gap(4), s.Align(s.Center),
		s.Padding(2, 6), s.Radius(6), s.Background(s.Palette.SurfaceHover),
	).Children(func() {
		ui.Text("@"+ref.Path).Style(s.FontSize(11), s.TextColor(s.Palette.Accent), s.MaxWidth(200), s.MaxLines(1)).
			Tooltip(ref.Path)
		ui.Box().Style(s.Width(14), s.Height(14), s.Cursor(s.CursorPointer)).
			Label("移除引用").Tooltip("移除引用").OnClick(func() {
			t.input.Set(removeMentionRef(t.input.Peek(), ref))
			t.clearPicker()
		}).Draw(func(p *ui.Painter, r ui.Rect) {
			cx, cy, k := r.X+r.W/2, r.Y+r.H/2, r.W/4
			p.StrokePolyline([][2]float32{{cx - k, cy - k}, {cx + k, cy + k}}, 1.25, s.Palette.TextMuted)
			p.StrokePolyline([][2]float32{{cx + k, cy - k}, {cx - k, cy + k}}, 1.25, s.Palette.TextMuted)
		})
	})
}
