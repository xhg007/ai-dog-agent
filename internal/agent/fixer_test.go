package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestInferVerifyCommand(t *testing.T) {
	dir := t.TempDir()
	if got := inferVerifyCommand(dir); got != "" {
		t.Fatalf("空目录不应推断出命令: %q", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := inferVerifyCommand(dir); got != "go test ./..." {
		t.Fatalf("go.mod 应推断 go test ./..., got %q", got)
	}
}

func TestTruncateFixKeepsUTF8Valid(t *testing.T) {
	s := strings.Repeat("中", 100)
	got := truncateFix(s, 11)
	if !strings.Contains(got, "已截断") {
		t.Fatalf("应提示截断: %q", got)
	}
	body := strings.TrimSuffix(got, "\n…（已截断）")
	if !utf8.ValidString(body) {
		t.Fatalf("截断后不是合法 UTF-8: %q", body)
	}
	if len(body) > 11 {
		t.Fatalf("截断后长度超限: %d", len(body))
	}
}

func TestBuildFixerUserPrompt(t *testing.T) {
	got := buildFixerUserPrompt(fixerInput{
		Command: "go test ./...", ExitCode: 1, Output: "a.go:1:2: boom",
		Errors: []CodeError{{File: "a.go", Line: 1, Column: 2, Message: "boom"}},
		Round:  2, MaxRounds: 3, History: []string{"第 1 轮：改了 x"},
	})
	for _, want := range []string{"第 2/3 轮", "go test ./...", "- a.go:1:2: boom", "第 1 轮：改了 x", "不要执行验证命令"} {
		if !strings.Contains(got, want) {
			t.Fatalf("提示词缺少 %q:\n%s", want, got)
		}
	}
}
