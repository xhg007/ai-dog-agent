package nativeui

import "testing"

func TestParseMentionRefs(t *testing.T) {
	cases := []struct {
		text string
		want []string
	}{
		{"", nil},
		{"看一下 @internal/agent/plan.go 谢谢", []string{"internal/agent/plan.go"}},
		{"@a.go", []string{"a.go"}},
		{"请改 @a.go，然后再看 @b/c.go", []string{"a.go", "b/c.go"}},
		{"邮箱 foo@bar.com 不是引用", nil},
	}
	for _, c := range cases {
		refs := parseMentionRefs(c.text)
		if len(refs) != len(c.want) {
			t.Errorf("parseMentionRefs(%q) = %+v, want %v", c.text, refs, c.want)
			continue
		}
		for i, r := range refs {
			if r.Path != c.want[i] {
				t.Errorf("parseMentionRefs(%q)[%d] = %q, want %q", c.text, i, r.Path, c.want[i])
			}
		}
	}
}

func TestRemoveMentionRef(t *testing.T) {
	text := "看一下 @internal/a.go 谢谢"
	refs := parseMentionRefs(text)
	if len(refs) != 1 {
		t.Fatalf("refs = %+v", refs)
	}
	if got := removeMentionRef(text, refs[0]); got != "看一下 谢谢" {
		t.Fatalf("got %q, want %q", got, "看一下 谢谢")
	}
	if got := removeMentionRef("@a.go hi", parseMentionRefs("@a.go hi")[0]); got != "hi" {
		t.Fatalf("got %q", got)
	}
	if got := removeMentionRef("hi @a.go", parseMentionRefs("hi @a.go")[0]); got != "hi" {
		t.Fatalf("got %q", got)
	}
}
