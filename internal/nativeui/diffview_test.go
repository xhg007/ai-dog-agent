package nativeui

import "testing"

func TestDiffLineKind(t *testing.T) {
	cases := []struct {
		line string
		want diffKind
	}{
		{"diff --git a/x b/x", diffFile},
		{"+++ b/x", diffFile},
		{"--- a/x", diffFile},
		{"@@ -1,2 +1,3 @@", diffHunk},
		{"+added", diffAdd},
		{"-removed", diffDel},
		{" context", diffContext},
		{"", diffContext},
	}
	for _, c := range cases {
		if got := diffLineKind(c.line); got != c.want {
			t.Errorf("diffLineKind(%q)=%v want %v", c.line, got, c.want)
		}
	}
}
