package tools

import (
	"fmt"
	"os/exec"
	"strings"

	"ai-dog-agent/internal/winproc"
	"ai-dog-agent/internal/workspace"
)

// gitReadOnlySubcommands 允许的 git 只读子命令（安全白名单）。
var gitReadOnlySubcommands = map[string]bool{
	"status": true, "diff": true, "log": true, "show": true,
}

// gitBranchListFlags 放行的 git branch 查询选项（仅列出分支，不创建/删除/改名）。
var gitBranchListFlags = map[string]bool{
	"-a": true, "-r": true, "-v": true, "-vv": true,
	"--all": true, "--remotes": true, "--list": true, "--show-current": true,
	"--no-color": true,
}

// gitReadOnly 判定 git 子命令（含选项）是否只读。
//   - status/diff/log/show：拒绝会写文件的 --output 选项；
//   - branch：只放行列分支形式，-d/-D/-m/-M/-f/-c 等写操作与位置参数一律拒绝。
func gitReadOnly(sub string, rest []string) bool {
	if sub == "branch" {
		for _, a := range rest {
			if !gitBranchListFlags[a] {
				return false
			}
		}
		return true
	}
	if !gitReadOnlySubcommands[sub] {
		return false
	}
	for _, a := range rest {
		if a == "--output" || strings.HasPrefix(a, "--output=") {
			return false
		}
	}
	return true
}

// GitRun 在 workspace 内执行只读 git 命令（不经 shell，无注入面）。
// 仅放行白名单子命令；其余一律拒绝（写操作走 M3 审批流程）。
func GitRun(ws *workspace.Manager, args []string) (string, error) {
	if !ws.IsSet() {
		return "", workspace.ErrNoWorkspace
	}
	if len(args) == 0 {
		return "", fmt.Errorf("缺少 git 子命令")
	}
	sub := args[0]
	if !gitReadOnly(sub, args[1:]) {
		return "", fmt.Errorf("git %q 不在只读白名单内（允许: status/diff/log/show 与 branch 的列分支形式）", sub)
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = ws.Root()
	// GUI 进程没有控制台：阻止 git 子进程分配可见窗口
	winproc.HideConsole(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return "", fmt.Errorf("git %s 失败: %w", sub, err)
		}
		// 把 git 的 stderr（如 fatal: not a git repository）带进错误，便于定位。
		return msg, fmt.Errorf("git %s 失败: %w：%s", sub, err, msg)
	}
	// 只去掉末尾换行，保留 porcelain 首行的前导空格（否则第一行状态位/路径会被吃掉）
	return strings.TrimRight(string(out), "\r\n"), nil
}

// GitDiff 返回 workspace 的变更 diff。
// 有提交时相对 HEAD；空仓库（unborn HEAD，尚无任何提交）降级为工作区 diff，
// 并附上未跟踪文件清单，避免 exit 128。
func GitDiff(ws *workspace.Manager) (string, error) {
	// --no-ext-diff：不使用用户配置的外部 diff 工具（GUI 程序会弹窗，且输出不是文本 diff）
	out, err := GitRun(ws, []string{"diff", "--no-ext-diff", "HEAD"})
	if err == nil {
		return out, nil
	}
	// 非 git 仓库：降级为可读提示，避免工具失败导致整轮对话中断。
	if isNotGitRepo(out) {
		return "当前工作区不是 git 仓库：无 diff 可报告。", nil
	}
	// unborn HEAD：git diff HEAD 返回 128（ambiguous argument 'HEAD'）
	if strings.Contains(out, "unknown revision") || strings.Contains(out, "ambiguous argument") || strings.Contains(out, "bad revision") {
		tracked, derr := GitRun(ws, []string{"diff", "--no-ext-diff"})
		if derr != nil {
			return "", derr
		}
		untracked, uerr := GitRun(ws, []string{"status", "--porcelain"})
		if uerr != nil {
			untracked = ""
		}
		var sb strings.Builder
		if tracked != "" {
			sb.WriteString(tracked)
			sb.WriteString("\n")
		}
		if untracked != "" {
			sb.WriteString("## 空仓库：尚无任何提交，以下为全部未跟踪/变更文件\n")
			sb.WriteString(untracked)
			sb.WriteString("\n")
		}
		return strings.TrimRight(sb.String(), "\r\n"), nil
	}
	return out, err
}

// GitStatus 返回工作区状态（porcelain 格式）。
// 非 git 仓库返回可读提示而不是 error：只读工具失败不应中断整轮对话。
func GitStatus(ws *workspace.Manager) (string, error) {
	out, err := GitRun(ws, []string{"status", "--porcelain"})
	if err != nil {
		if isNotGitRepo(out) {
			return "当前工作区不是 git 仓库：无 git 状态可报告。", nil
		}
		return out, err
	}
	return out, nil
}

// isNotGitRepo 判断 git 输出是否表示当前目录不是 git 仓库。
// git status 返回 128（fatal: not a git repository），git diff 返回 129
// （warning: Not a git repository），大小写不统一。
func isNotGitRepo(out string) bool {
	return strings.Contains(strings.ToLower(out), "not a git repository")
}
