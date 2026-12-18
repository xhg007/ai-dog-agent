package nativeui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// diffKind 标记 unified diff 行的类别。
type diffKind uint8

const (
	diffContext diffKind = iota
	diffAdd
	diffDel
	diffHunk
	diffFile
)

// diffLineKind 返回一行 diff 的类别；inHunk 为 true 时表示当前处于 hunk 内，
// 此时以 "+++ " / "--- " 开头的行按新增/删除着色，而不是当作文件头。
func diffLineKind(line string, inHunk bool) diffKind {
	switch {
	case strings.HasPrefix(line, "diff --git "):
		return diffFile
	case !inHunk && (strings.HasPrefix(line, "+++ ") || strings.HasPrefix(line, "--- ")):
		return diffFile
	case strings.HasPrefix(line, "@@"):
		return diffHunk
	case strings.HasPrefix(line, "+"):
		return diffAdd
	case strings.HasPrefix(line, "-"):
		return diffDel
	default:
		return diffContext
	}
}

// diffKinds 返回整个 diff 每一行的类别，并跟踪 hunk 状态：进入 @@ 后 hunk 内的
// "+++ " / "--- " 行按新增/删除行着色；遇到 diff --git 开始显示新文件时退出 hunk。
func diffKinds(lines []string) []diffKind {
	kinds := make([]diffKind, len(lines))
	inHunk := false
	for i, line := range lines {
		k := diffLineKind(line, inHunk)
		kinds[i] = k
		switch {
		case strings.HasPrefix(line, "diff --git "):
			inHunk = false
		case k == diffHunk:
			inHunk = true
		}
	}
	return kinds
}

// maxDiffViewLines 限制逐行渲染的 diff 行数，避免超大 diff 拖慢界面。
const maxDiffViewLines = 1500

// diffView 渲染只读的 hunk 高亮 diff（参考 hunks 组件的逐行着色展示）：
// 文件头加粗、hunk 头强调色，新增行绿色、删除行红色，其余行普通显示。
func diffView(d string) {
	lines := strings.Split(strings.TrimRight(d, "\n"), "\n")
	truncated := false
	if len(lines) > maxDiffViewLines {
		lines = lines[:maxDiffViewLines]
		truncated = true
	}
	ui.Column().Style(s.Gap(0)).Children(func() {
		kinds := diffKinds(lines)
		for i, line := range lines {
			if line == "" {
				ui.Text(" ").Style(s.FontSize(12))
				continue
			}
			st := s.Of(s.FontSize(12))
			switch kinds[i] {
			case diffFile:
				st = s.Of(s.FontSize(12), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
			case diffHunk:
				st = s.Of(s.FontSize(12), s.TextColor(s.Palette.Accent), s.Background(s.Palette.SurfaceHover))
			case diffAdd:
				st = s.Of(s.FontSize(12), s.TextColor(s.Palette.Success), s.Background(s.Palette.Success.Alpha(0.12)))
			case diffDel:
				st = s.Of(s.FontSize(12), s.TextColor(s.Palette.Danger), s.Background(s.Palette.Danger.Alpha(0.12)))
			}
			ui.Text(line).Selectable().Style(st)
		}
		if truncated {
			ui.Text(fmt.Sprintf("…（仅显示前 %d 行）", maxDiffViewLines)).Style(smallMuted)
		}
	})
}
