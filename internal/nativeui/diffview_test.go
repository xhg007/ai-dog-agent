package nativeui

import "testing"

func TestDiffLineKind(t *testing.T) {
	cases := []struct {
		line   string
		inHunk bool
		want   diffKind
	}{
		{"diff --git a/x b/x", false, diffFile},
		{"diff --git a/x b/x", true, diffFile},
		{"+++ b/x", false, diffFile},
		{"--- a/x", false, diffFile},
		{"+++ added", true, diffAdd},
		{"--- removed", true, diffDel},
		{"@@ -1,2 +1,3 @@", false, diffHunk},
		{"+added", false, diffAdd},
		{"-removed", false, diffDel},
		{" context", false, diffContext},
		{"", false, diffContext},
	}
	for _, c := range cases {
		if got := diffLineKind(c.line, c.inHunk); got != c.want {
			t.Errorf("diffLineKind(%q, %v)=%v want %v", c.line, c.inHunk, got, c.want)
		}
	}
}

func TestDiffKindsHunkState(t *testing.T) {
	lines := []string{
		"diff --git a/f b/f",
		"--- a/f",
		"+++ b/f",
		"@@ -1,1 +1,1 @@",
		"+++ added",
		"--- removed",
		"diff --git a/g b/g",
		"--- a/g",
		"+++ b/g",
		"@@ -1 +1 @@",
		"+next add",
	}
	want := []diffKind{
		diffFile, diffFile, diffFile, diffHunk, diffAdd, diffDel,
		diffFile, diffFile, diffFile, diffHunk, diffAdd,
	}
	got := diffKinds(lines)
	if len(got) != len(want) {
		t.Fatalf("diffKinds 返回 %d 行，期望 %d 行", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 行 %q：类别 = %v，期望 %v", i, lines[i], got[i], want[i])
		}
	}
}
