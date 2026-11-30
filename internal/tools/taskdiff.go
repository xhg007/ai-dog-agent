package tools

// 任务级累计 diff（FR-4.4）：
// 任务开始时用 git stash create 生成不影响工作区的基线 commit，
// 结束时 diff 基线 → 当前工作区，并补上任务期间新增的未跟踪文件。
// 与 GitRun 的只读白名单不同，这里的 git 子命令是固定参数（无用户输入），单独封装。

import (
	"bytes"
	"fmt"
	"os/exec"
	"sort"
	"strings"

	"ai-dog-agent/internal/winproc"
	"ai-dog-agent/internal/workspace"
)

// GitBaseline 任务开始时的 git 基线（FR-4.4）。
type GitBaseline struct {
	Ref       string `json:"ref"`       // 基线 commit（stash create 或 HEAD）；空=非 git/unborn HEAD
	Untracked string `json:"untracked"` // 基线时未跟踪文件（换行分隔的相对路径）
}

// maxTaskDiffNewFiles 任务 diff 中逐个展开内容的新增未跟踪文件上限。
const maxTaskDiffNewFiles = 50

// CaptureGitBaseline 记录任务开始时的 git 基线。
//   - 工作区有已跟踪改动：git stash create 生成基线 commit（不修改工作区、不创建 stash 引用）；
//   - 工作区干净：基线为 HEAD；
//   - unborn HEAD / 非 git 仓库：Ref 为空（结束时降级为工作区 diff）。
func CaptureGitBaseline(ws *workspace.Manager) GitBaseline {
	b := GitBaseline{}
	if ws == nil || !ws.IsSet() {
		return b
	}
	head, code, err := gitCapture(ws, "rev-parse", "--verify", "HEAD")
	if err != nil || code != 0 {
		// 没有 HEAD：仍尝试记录未跟踪文件（非 git 仓库时同样为空）
		if out, c, e := gitCapture(ws, "ls-files", "--others", "--exclude-standard"); e == nil && c == 0 {
			b.Untracked = out
		}
		return b
	}
	b.Ref = strings.TrimSpace(head)
	if stash, sc, e := gitCapture(ws, "stash", "create"); e == nil && sc == 0 {
		if s := strings.TrimSpace(stash); s != "" {
			b.Ref = s
		}
	}
	if out, c, e := gitCapture(ws, "ls-files", "--others", "--exclude-standard"); e == nil && c == 0 {
		b.Untracked = out
	}
	return b
}

// TaskDiff 生成从基线到当前工作区的累计 diff。
func TaskDiff(ws *workspace.Manager, base GitBaseline) (string, error) {
	if ws == nil || !ws.IsSet() {
		return "", workspace.ErrNoWorkspace
	}
	var sb strings.Builder
	if base.Ref != "" {
		out, code, err := gitCapture(ws, "diff", "--no-ext-diff", base.Ref)
		if err != nil {
			return "", err
		}
		if code != 0 {
			return "", fmt.Errorf("git diff %s 失败（exit %d）", base.Ref, code)
		}
		sb.WriteString(out)
	} else if out, code, err := gitCapture(ws, "diff", "--no-ext-diff"); err == nil && code == 0 {
		// 没有基线（unborn HEAD / 非 git 仓库）：退回工作区 diff
		sb.WriteString(out)
	}

	current, ccode, _ := gitCapture(ws, "ls-files", "--others", "--exclude-standard")
	if ccode != 0 {
		current = ""
	}
	added := newUntracked(base.Untracked, current)
	if len(added) > 0 {
		if sb.Len() > 0 {
			sb.WriteString("\n\n")
		}
		sb.WriteString("## 新增未跟踪文件\n")
		shown := added
		if len(shown) > maxTaskDiffNewFiles {
			shown = shown[:maxTaskDiffNewFiles]
		}
		for _, p := range shown {
			d, dc, derr := gitCapture(ws, "diff", "--no-ext-diff", "--no-index", "--", "/dev/null", p)
			// --no-index 有差异时退出码为 1，属正常
			if derr != nil || (dc != 0 && dc != 1) {
				continue
			}
			sb.WriteString("\n")
			sb.WriteString(d)
			sb.WriteString("\n")
		}
		if len(added) > len(shown) {
			fmt.Fprintf(&sb, "\n… 另有 %d 个新增文件未展开\n", len(added)-len(shown))
		}
	}
	return strings.TrimRight(sb.String(), "\r\n"), nil
}

// newUntracked 返回 current 中不在 base 里的未跟踪文件（排序后的相对路径）。
func newUntracked(base, current string) []string {
	known := make(map[string]bool)
	for _, l := range strings.Split(base, "\n") {
		if p := strings.TrimSpace(l); p != "" {
			known[p] = true
		}
	}
	var out []string
	for _, l := range strings.Split(current, "\n") {
		p := strings.TrimSpace(l)
		if p == "" || known[p] {
			continue
		}
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// gitCapture 在 workspace 内执行 git，返回输出与退出码。
// 退出码非 0 不算执行错误（例如 git diff --no-index 有差异时返回 1），
// 只有无法启动 git 时才返回 err。
func gitCapture(ws *workspace.Manager, args ...string) (string, int, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = ws.Root()
	winproc.HideConsole(cmd)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			// 退出码交给调用方判断；stderr 只用于诊断（例如 autocrlf 警告），
			// 不能混进 stdout——否则 stash create 的 hash 会被警告污染。
			return strings.TrimRight(stdout.String(), "\r\n"), ee.ExitCode(), nil
		}
		return strings.TrimRight(stdout.String(), "\r\n"), -1, err
	}
	return strings.TrimRight(stdout.String(), "\r\n"), 0, nil
}
