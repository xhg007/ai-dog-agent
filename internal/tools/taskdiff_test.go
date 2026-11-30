package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ai-dog-agent/internal/workspace"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func newGitRepo(t *testing.T) (*workspace.Manager, string) {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "config", "user.email", "test@example.com")
	gitIn(t, dir, "config", "user.name", "Test")
	writeRepoFile(t, dir, "tracked.txt", "v1\n")
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-q", "-m", "init")
	ws := workspace.New()
	if err := ws.SetRoot(dir); err != nil {
		t.Fatal(err)
	}
	return ws, dir
}

func writeRepoFile(t *testing.T, dir, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCaptureGitBaselineClean(t *testing.T) {
	ws, _ := newGitRepo(t)
	base := CaptureGitBaseline(ws)
	if base.Ref == "" {
		t.Fatal("干净仓库的基线应为 HEAD")
	}
	if base.Untracked != "" {
		t.Fatalf("干净仓库不应有未跟踪文件，got %q", base.Untracked)
	}
}

func TestTaskDiffExcludesPreExistingChanges(t *testing.T) {
	ws, dir := newGitRepo(t)
	// 任务开始前已有未提交改动
	writeRepoFile(t, dir, "tracked.txt", "pre-task\n")
	base := CaptureGitBaseline(ws)
	if base.Ref == "" {
		t.Fatal("基线不应为空")
	}
	// 任务期间继续修改
	writeRepoFile(t, dir, "tracked.txt", "pre-task\ntask-change\n")

	diff, err := TaskDiff(ws, base)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "+task-change") {
		t.Fatalf("任务 diff 应包含任务期间的改动:\n%s", diff)
	}
	if strings.Contains(diff, "+pre-task") {
		t.Fatalf("任务 diff 不应包含任务前的改动:\n%s", diff)
	}
}

func TestTaskDiffIncludesNewUntracked(t *testing.T) {
	ws, dir := newGitRepo(t)
	base := CaptureGitBaseline(ws)
	writeRepoFile(t, dir, "new.txt", "hello\n")

	diff, err := TaskDiff(ws, base)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(diff, "新增未跟踪文件") || !strings.Contains(diff, "+hello") {
		t.Fatalf("任务 diff 应包含新增未跟踪文件的内容:\n%s", diff)
	}
}

func TestTaskDiffSkipsPreExistingUntracked(t *testing.T) {
	ws, dir := newGitRepo(t)
	writeRepoFile(t, dir, "old.txt", "old\n")
	base := CaptureGitBaseline(ws)
	if !strings.Contains(base.Untracked, "old.txt") {
		t.Fatalf("基线应记录已有未跟踪文件，got %q", base.Untracked)
	}

	diff, err := TaskDiff(ws, base)
	if err != nil {
		t.Fatal(err)
	}
	if diff != "" {
		t.Fatalf("任务前已存在的未跟踪文件不应计入任务 diff:\n%s", diff)
	}
}

func TestTaskDiffNonGit(t *testing.T) {
	dir := t.TempDir()
	ws := workspace.New()
	if err := ws.SetRoot(dir); err != nil {
		t.Fatal(err)
	}
	base := CaptureGitBaseline(ws)
	if base.Ref != "" || base.Untracked != "" {
		t.Fatalf("非 git 目录基线应为空，got %+v", base)
	}
	diff, err := TaskDiff(ws, base)
	if err != nil {
		t.Fatalf("非 git 目录不应报错: %v", err)
	}
	if diff != "" {
		t.Fatalf("非 git 目录不应有 diff:\n%s", diff)
	}
}
