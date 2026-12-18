package nativeui

import (
	"path/filepath"
	"testing"
)

// TestFilterPreviewLines 预览搜索：空查询返回全部行（带行号），
// 多关键词需全部匹配（忽略大小写），超出 max 时截断但总数仍准确。
func TestFilterPreviewLines(t *testing.T) {
	lines := []string{"Hello World", "second line", "hello again", ""}
	got, total := filterPreviewLines(lines, "", 100)
	if total != 4 || len(got) != 4 {
		t.Fatalf("空查询: total=%d len=%d", total, len(got))
	}
	if got[1].No != 2 || got[1].Text != "second line" {
		t.Fatalf("行号不符: %+v", got[1])
	}
	got, total = filterPreviewLines(lines, "HELLO", 100)
	if total != 2 || len(got) != 2 || got[0].No != 1 || got[1].No != 3 {
		t.Fatalf("单关键词过滤不符: total=%d got=%+v", total, got)
	}
	got, total = filterPreviewLines(lines, "hello world", 100)
	if total != 1 || len(got) != 1 || got[0].No != 1 {
		t.Fatalf("多关键词过滤不符: total=%d got=%+v", total, got)
	}
	got, total = filterPreviewLines(lines, "hello line", 100)
	if total != 0 || len(got) != 0 {
		t.Fatalf("多关键词需全部匹配: total=%d got=%+v", total, got)
	}
	got, total = filterPreviewLines(lines, "hello", 1)
	if total != 2 || len(got) != 1 || got[0].No != 1 {
		t.Fatalf("截断不符: total=%d got=%+v", total, got)
	}
	got, total = filterPreviewLines(lines, "no-match", 100)
	if total != 0 || len(got) != 0 {
		t.Fatalf("无匹配应为空: total=%d got=%+v", total, got)
	}
}

// TestFileManagerCommand 系统文件管理器命令按平台与目录/文件区分。
func TestFileManagerCommand(t *testing.T) {
	dir := filepath.FromSlash("C:/proj")
	file := filepath.Join(dir, "a.txt")
	name, args := fileManagerCommand("windows", file, false)
	if name != "explorer.exe" || len(args) != 2 || args[0] != "/select," || args[1] != file {
		t.Fatalf("windows 文件: %s %v", name, args)
	}
	name, args = fileManagerCommand("windows", dir, true)
	if name != "explorer.exe" || len(args) != 1 || args[0] != dir {
		t.Fatalf("windows 目录: %s %v", name, args)
	}
	name, args = fileManagerCommand("darwin", file, false)
	if name != "open" || len(args) != 2 || args[0] != "-R" || args[1] != file {
		t.Fatalf("darwin 文件: %s %v", name, args)
	}
	name, args = fileManagerCommand("darwin", dir, true)
	if name != "open" || len(args) != 1 || args[0] != dir {
		t.Fatalf("darwin 目录: %s %v", name, args)
	}
	name, args = fileManagerCommand("linux", file, false)
	if name != "xdg-open" || len(args) != 1 || args[0] != dir {
		t.Fatalf("linux 文件: %s %v", name, args)
	}
	name, args = fileManagerCommand("linux", dir, true)
	if name != "xdg-open" || len(args) != 1 || args[0] != dir {
		t.Fatalf("linux 目录: %s %v", name, args)
	}
}
