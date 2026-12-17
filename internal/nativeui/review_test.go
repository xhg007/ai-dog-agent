package nativeui

import "testing"

func TestParseDiffStats(t *testing.T) {
	diff := `diff --git a/internal/a.go b/internal/a.go
index 1111111..2222222 100644
--- a/internal/a.go
+++ b/internal/a.go
@@ -1,3 +1,4 @@
 package x
-old
+new1
+new2
 keep
diff --git a/new.txt b/new.txt
new file mode 100644
--- /dev/null
+++ b/new.txt
@@ -0,0 +1,2 @@
+hello
+world
diff --git a/gone.txt b/gone.txt
deleted file mode 100644
--- a/gone.txt
+++ /dev/null
@@ -1,2 +0,0 @@
-bye
-done
`
	got := parseDiffStats(diff)
	if st := got["internal/a.go"]; st.Added != 2 || st.Removed != 1 {
		t.Errorf("internal/a.go = %+v, want added=2 removed=1", st)
	}
	if st := got["new.txt"]; st.Added != 2 || st.Removed != 0 {
		t.Errorf("new.txt = %+v, want added=2 removed=0", st)
	}
	if st := got["gone.txt"]; st.Added != 0 || st.Removed != 2 {
		t.Errorf("gone.txt = %+v, want added=0 removed=2", st)
	}
}

func TestGroupFileChanges(t *testing.T) {
	files := []fileChange{
		{Status: "M", Path: "README.md"},
		{Status: "M", Path: "internal/nativeui/a.go"},
		{Status: "A", Path: "internal/nativeui/b.go"},
		{Status: "D", Path: "docs/x.md"},
	}
	groups := groupFileChanges(files)
	if len(groups) != 3 {
		t.Fatalf("groups=%d want 3", len(groups))
	}
	if groups[0].Dir != "" || len(groups[0].Files) != 1 || groups[0].Files[0].Path != "README.md" {
		t.Errorf("root group = %+v", groups[0])
	}
	if groups[1].Dir != "docs" || groups[2].Dir != "internal/nativeui" {
		t.Errorf("dirs = %q, %q", groups[1].Dir, groups[2].Dir)
	}
	if len(groups[2].Files) != 2 {
		t.Errorf("internal/nativeui files = %d want 2", len(groups[2].Files))
	}
}

func TestGitChangeMeta(t *testing.T) {
	for _, tc := range []struct{ status, letter string }{
		{"??", "A"}, {"A", "A"}, {"M", "M"}, {"MM", "M"}, {"D", "D"}, {"R", "M"},
	} {
		if letter, _ := gitChangeMeta(tc.status); letter != tc.letter {
			t.Errorf("gitChangeMeta(%q) = %q, want %q", tc.status, letter, tc.letter)
		}
	}
}
