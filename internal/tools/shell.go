package tools

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"ai-dog-agent/internal/approval"
	"ai-dog-agent/internal/winproc"
	"ai-dog-agent/internal/workspace"
)

// ShellRun 在 workspace 内执行 Shell 命令。
//
// 安全策略（FR-4.2 / spec 3.3）：
//   - 命令首 token 能解析为真实可执行文件时（go/git 等）直接 exec，不经 shell
//     解释，无注入面；
//   - 首 token 解析不到可执行文件时（PowerShell cmdlet 如 Get-Content、
//     Get-ChildItem，或 dir/ls 这类 PowerShell 别名、shell 内建）回退到系统
//     shell 解释执行；解释执行可被 `;`、管道、重定向串联任意命令，因此只有
//     「内建只读 cmdlet + 整条命令不含 shell 元字符」免审批，其余一律强制审批；
//   - 白名单内命令免审批直接执行；白名单外命令必须经审批门（无审批器时拒绝）；
//   - go / git 即使在白名单内，也仅放行只读子命令，其余子命令（install/get、
//     push/commit/reset 等）强制审批；
//   - 超时 shellTimeout（默认 120s，FR-3.5）、输出截断 MaxShellOutput（64KB）、
//     进程内并发上限 1（shellSem）。
//   - ctx 取消（用户中断）会同时撤销审批等待并终止子进程。
func ShellRun(ctx context.Context, ws *workspace.Manager, whitelist []string, appr *approval.Manager, sessionID, command string) (string, error) {
	text, code, err := ShellRunResult(ctx, ws, whitelist, appr, sessionID, command)
	if err != nil {
		return "", err
	}
	if code != 0 {
		// 命令本身执行完成但返回非零：把完整输出交给模型分析
		return "", fmt.Errorf("命令失败（退出码 %d）:\n%s", code, text)
	}
	return text, nil
}

// ShellRunResult 执行命令并返回输出与退出码；非零退出码不算错误，
// err 仅表示无法执行（审批拒绝、超时、启动失败、命令解析失败）。
// 供需要区分「验证失败」与「执行失败」的程序化工具（run_fix_loop）使用。
func ShellRunResult(ctx context.Context, ws *workspace.Manager, whitelist []string, appr *approval.Manager, sessionID, command string) (string, int, error) {
	if !ws.IsSet() {
		return "", -1, workspace.ErrNoWorkspace
	}
	fields, err := splitCommand(command)
	if err != nil {
		return "", -1, err
	}
	if len(fields) == 0 {
		return "", -1, fmt.Errorf("命令为空")
	}
	prog, args := fields[0], fields[1:]

	// 首 token 不是 PATH 中的可执行文件：PowerShell cmdlet / 别名 / shell 内建，
	// 只能交给系统 shell 解释执行。解释执行会让白名单不再是硬边界（`;`、管道、
	// 重定向都能串联任意命令），因此仅「内建只读 cmdlet + 无 shell 元字符」免审批。
	if !hasExecutable(prog) {
		if !shellReadOnly(prog, command) {
			if appr == nil {
				return "", -1, fmt.Errorf("命令 %q 需经 shell 解释执行且无审批通道，已拒绝执行", command)
			}
			preview := "命令: " + command + "\n（该命令需经 PowerShell/shell 解释执行，需要审批）"
			if _, err := appr.RequestContext(ctx, sessionID, "run_shell", command, preview); err != nil {
				return "", -1, err
			}
		}
		shellProg, shellArgs, err := shellInvocation(command)
		if err != nil {
			return "", -1, err
		}
		return runCommand(ctx, ws, shellProg, shellArgs)
	}

	allowed, needsApproval := classifyCommand(prog, args, whitelist)
	if needsApproval || !allowed {
		if appr == nil {
			return "", -1, fmt.Errorf("命令 %q 不在白名单内且无审批通道，已拒绝执行", prog)
		}
		preview := "命令: " + command
		if !allowed {
			preview += "\n（不在 Shell 白名单内，需要审批）"
		} else {
			preview += "\n（该子命令为写操作/超出只读范围，需要审批）"
		}
		if _, err := appr.RequestContext(ctx, sessionID, "run_shell", command, preview); err != nil {
			return "", -1, err
		}
	}
	return runCommand(ctx, ws, prog, args)
}

// runCommand 执行内核：并发限制、超时、输出截断。
// 调用方负责白名单判定与审批（ShellRun 分词后调用；dev_validate_go_code 直传参数数组，
// 规避含空格路径的字符串分词问题）。
// 返回值：命令成功或"正常失败"（非零退出码，如编译/测试失败）时 err 为 nil，
// exitCode 区分；启动失败、超时或 ctx 取消时 err 非 nil 且 exitCode 为 -1。
func runCommand(ctx context.Context, ws *workspace.Manager, prog string, args []string) (text string, exitCode int, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !ws.IsSet() {
		return "", -1, workspace.ErrNoWorkspace
	}
	shellSem <- struct{}{}
	defer func() { <-shellSem }()

	runCtx, cancel := context.WithTimeout(ctx, shellTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, prog, args...)
	cmd.Dir = ws.Root()
	// 子进程若把管道留给孙进程，Wait 可能无限阻塞：超过宽限期强制关闭
	cmd.WaitDelay = 5 * time.Second
	// GUI 进程没有控制台：阻止子进程分配可见窗口
	winproc.HideConsole(cmd)
	// 有界收集：命令可能无限打印，CombinedOutput 会把输出全读进内存直到进程退出
	out := newCommandOutput(outputHeadBytes, outputTailBytes)
	cmd.Stdout = out
	cmd.Stderr = out
	e := cmd.Run()
	text = out.String()
	if e != nil {
		// 父 ctx 取消 = 用户中断；与自身超时区分开，便于前端提示
		if ctx.Err() != nil {
			return "", -1, fmt.Errorf("命令已中断: %w", ctx.Err())
		}
		if runCtx.Err() != nil {
			return "", -1, fmt.Errorf("命令超时（>%v），已终止", shellTimeout)
		}
		var exitErr *exec.ExitError
		if errors.As(e, &exitErr) {
			// 命令执行完成但非零退出（如编译失败、测试失败）：属预期业务结果
			return text, exitErr.ExitCode(), nil
		}
		return "", -1, fmt.Errorf("启动命令失败: %w", e)
	}
	return text, 0, nil
}

// hasExecutable 判断首 token 是否为 PATH 中可解析的可执行文件。
// 解析不到时说明它是 PowerShell cmdlet / 别名 / shell 内建，需由 shell 解释执行。
func hasExecutable(prog string) bool {
	if prog == "" || strings.ContainsAny(prog, " \t") {
		return false
	}
	_, err := exec.LookPath(prog)
	return err == nil
}

// readOnlyCmdlets 是允许经 shell 解释执行且免审批的只读 cmdlet 与别名。
// 只收只读命令：写文件、改系统状态、执行外部程序的 cmdlet 一律不在内。
var readOnlyCmdlets = map[string]bool{
	// 文件 / 目录 / 内容查询
	"get-content": true, "gc": true, "cat": true, "type": true,
	"get-childitem": true, "gci": true, "dir": true, "ls": true,
	"get-item": true, "gi": true, "get-itemproperty": true, "gp": true,
	"select-string": true, "sls": true, "test-path": true,
	"resolve-path": true, "get-filehash": true,
	// 位置 / 帮助 / 环境
	"get-location": true, "pwd": true, "gl": true,
	"get-help": true, "help": true,
	"get-command": true, "gcm": true,
	"get-date": true, "get-process": true, "gps": true,
	// 纯输出
	"write-output": true, "echo": true,
	// 对象查看（常与只读输入搭配）
	"measure-object": true, "compare-object": true, "group-object": true,
	"select-object": true, "sort-object": true,
}

// shellMetaChars 会让 shell 把一条命令变成多条：命令分隔、管道、重定向、
// 子表达式、变量展开、脚本块、换行。出现任一字符即不可走「只读免审批」通道。
const shellMetaChars = ";|&><$()`{}" + "\r\n"

// shellReadOnly 判定回退到 shell 解释执行的命令能否免审批：
// 首 token 必须是内建只读 cmdlet/别名，且整条命令不含 shell 元字符。
// 引号内的元字符同样判为需审批（fail-closed：多弹一次审批好过放行串联命令）。
func shellReadOnly(prog, command string) bool {
	if strings.ContainsAny(command, shellMetaChars) {
		return false
	}
	return readOnlyCmdlets[strings.ToLower(prog)]
}

// psUTF8Prologue 让捕获到的 PowerShell 输出使用 UTF-8，而不是控制台代码页
// （中文 Windows 为 CP936）。每项赋值单独守卫：没有控制台或处于
// ConstrainedLanguage 时 [Console]::OutputEncoding 会抛错，不能让这个错误跳过
// 后续设置，也不能让它出现在每条命令的输出之前。
const psUTF8Prologue = "if($ExecutionContext.SessionState.LanguageMode -eq 'FullLanguage'){try{[Console]::OutputEncoding=[Text.UTF8Encoding]::new($false)}catch{};try{$OutputEncoding=[Text.UTF8Encoding]::new($false)}catch{}};"

// shellInvocation 返回解释执行整条命令的 shell 程序与参数。
//
// Windows 使用 Windows PowerShell，并把脚本以 -EncodedCommand（base64 UTF-16LE）
// 传入：引号、反斜杠路径和中文都不会被命令行解析破坏。脚本开头把控制台输出
// 编码设为 UTF-8，避免 GUI（无控制台）进程里中文输出变成 GBK 乱码；结尾把
// 原生命令退出码或 cmdlet 失败状态映射为进程退出码，模型才能看到失败。
func shellInvocation(command string) (string, []string, error) {
	if runtime.GOOS == "windows" {
		prog, err := windowsPowerShell()
		if err != nil {
			return "", nil, err
		}
		script := psUTF8Prologue + "$ProgressPreference='SilentlyContinue';" + command +
			"; if ($LASTEXITCODE) { exit $LASTEXITCODE } elseif (-not $?) { exit 1 }"
		return prog, []string{"-NoProfile", "-NonInteractive", "-NoLogo",
			"-EncodedCommand", encodePowerShellScript(script)}, nil
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		return "", nil, fmt.Errorf("系统未提供 sh，无法解释执行 %q: %w", command, err)
	}
	return sh, []string{"-c", command}, nil
}

// windowsPowerShell 定位 Windows PowerShell：先查 PATH，再回退系统目录
// （GUI 进程的 PATH 未必包含 System32\WindowsPowerShell\v1.0）。
func windowsPowerShell() (string, error) {
	if p, err := exec.LookPath("powershell"); err == nil {
		return p, nil
	}
	if root := os.Getenv("SystemRoot"); root != "" {
		p := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	return "", fmt.Errorf("未找到 powershell，无法解释执行命令")
}

// encodePowerShellScript 编码 -EncodedCommand 要求的 base64(UTF-16LE) 脚本。
func encodePowerShellScript(script string) string {
	units := utf16.Encode([]rune(script))
	buf := make([]byte, len(units)*2)
	for i, u := range units {
		binary.LittleEndian.PutUint16(buf[i*2:], u)
	}
	return base64.StdEncoding.EncodeToString(buf)
}

// splitCommand 按空白分词，支持单/双引号包裹含空格的参数。
// 反斜杠按字面保留（兼容 Windows 路径）；双引号内支持 \" 转义。
// 不做变量展开、管道、重定向或通配符解析。
func splitCommand(command string) ([]string, error) {
	var (
		args     []string
		cur      strings.Builder
		quote    rune
		hasToken bool
	)
	push := func() {
		if hasToken {
			args = append(args, cur.String())
			cur.Reset()
			hasToken = false
		}
	}
	rs := []rune(command)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case quote == '"' && r == '\\' && i+1 < len(rs) && rs[i+1] == '"':
			// 仅在双引号内把 \" 还原为引号，避免吃掉 Windows 路径的反斜杠
			cur.WriteRune('"')
			hasToken = true
			i++
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
			hasToken = true
		case r == '"' || r == '\'':
			quote = r
			hasToken = true
		case unicode.IsSpace(r):
			push()
		default:
			cur.WriteRune(r)
			hasToken = true
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("命令存在未闭合的引号")
	}
	push()
	return args, nil
}

// classifyCommand 判定命令是否可执行：返回 (白名单放行, 需要强制审批)。
func classifyCommand(prog string, args []string, whitelist []string) (allowed bool, needsApproval bool) {
	if !containsToken(whitelist, prog) {
		return false, false // 白名单外：走审批（或拒绝）
	}
	if !subcommandReadOnly(prog, args) {
		return true, true
	}
	return true, false
}

// subcommandReadOnly 判定白名单程序的子命令是否为只读（可免审批执行）。
// go 只放行 build/test/vet/fmt/version 且参数不含执行外部程序/写文件的选项；
// git 只放行 status/diff/log/show 与 branch 的列分支形式。其余子命令
// （install/get、push/commit/reset、branch -D/-m 等）可联网、可写文件或可改
// 仓库状态，一律要求审批（spec 3.3）。
func subcommandReadOnly(prog string, args []string) bool {
	if len(args) == 0 {
		return true
	}
	sub := args[0]
	switch prog {
	case "go":
		if !goSafeSubcommands[sub] {
			return false
		}
		return goArgsReadOnly(args[1:])
	case "git":
		return gitReadOnly(sub, args[1:])
	}
	return true
}

var goSafeSubcommands = map[string]bool{
	"build": true, "test": true, "vet": true, "fmt": true, "version": true,
	"doc": true,
}

// goUnsafeFlags 会执行外部程序或写文件的 go 选项：即使子命令在白名单内也必须审批。
// 否则 run_shell 可用 `go test -exec` / `go build -toolexec` / `go vet -vettool`
// 绕过审批执行任意程序，或用 `-o` / `-coverprofile` 等往任意路径写文件。
var goUnsafeFlags = []string{
	"-exec", "-toolexec", "-vettool",
	"-o", "-outputdir",
	"-coverprofile", "-cpuprofile", "-memprofile",
	"-blockprofile", "-mutexprofile", "-trace",
}

// goArgsReadOnly 检查 go 子命令的其余参数是否只读（不含 -exec/-toolexec/-o）。
func goArgsReadOnly(args []string) bool {
	for _, a := range args {
		for _, bad := range goUnsafeFlags {
			if a == bad || strings.HasPrefix(a, bad+"=") {
				return false
			}
		}
	}
	return true
}

// containsToken 判断白名单是否包含该程序名（忽略大小写与路径形式）。
func containsToken(whitelist []string, prog string) bool {
	base := strings.ToLower(prog)
	for _, w := range whitelist {
		if strings.ToLower(strings.TrimSpace(w)) == base {
			return true
		}
	}
	return false
}

// MaxShellOutput 命令输出截断上限：64KB（FR-3.5）。
const MaxShellOutput = 64 << 10

// 单次命令在内存中保留的输出量：开头 + 结尾，合计不超过 MaxShellOutput。
// 结尾单独保留，因为编译/测试失败信息通常打印在最后。
const (
	outputHeadBytes = MaxShellOutput * 3 / 4
	outputTailBytes = MaxShellOutput - outputHeadBytes
)

// commandOutput 有界收集子进程的 stdout/stderr：保留开头 headLimit 与结尾
// tailLimit 字节，中间丢弃并插入提示（参考 shellrun 的 boundedBuffer 做法）。
// 命令可能无限打印，全量收集会一直吃到进程退出；Write 始终报告全部字节已消费，
// 避免把安全上限变成子进程的短写失败。
type commandOutput struct {
	mu        sync.Mutex
	head      []byte
	tail      []byte
	headLimit int
	tailLimit int
	dropped   bool
}

func newCommandOutput(headLimit, tailLimit int) *commandOutput {
	return &commandOutput{headLimit: headLimit, tailLimit: tailLimit}
}

func (o *commandOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	written := len(p)
	if room := o.headLimit - len(o.head); room > 0 && len(p) > 0 {
		n := min(room, len(p))
		o.head = append(o.head, p[:n]...)
		p = p[n:]
	}
	if len(p) > 0 {
		o.dropped = true
		o.tail = appendBoundedTail(o.tail, p, o.tailLimit)
	}
	return written, nil
}

// String 返回解码后的输出；中间有丢失时插入省略提示。
func (o *commandOutput) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	head := decodeShellOutput(o.head)
	if !o.dropped {
		return head + decodeShellOutput(o.tail)
	}
	tail := decodeShellOutput(o.tail)
	return head + fmt.Sprintf("\n…（输出过长，已省略中间部分：保留开头 %d 字节、结尾 %d 字节）\n",
		len(o.head), len(o.tail)) + tail
}

// appendBoundedTail 把 p 追加到 dst 并只保留最后 limit 字节。
func appendBoundedTail(dst, p []byte, limit int) []byte {
	if limit <= 0 {
		return nil
	}
	if len(p) >= limit {
		return append(dst[:0], p[len(p)-limit:]...)
	}
	if overflow := len(dst) + len(p) - limit; overflow > 0 {
		copy(dst, dst[overflow:])
		dst = dst[:len(dst)-overflow]
	}
	return append(dst, p...)
}

// decodeShellOutput 把子进程输出解码为文本。Windows 控制台程序常按本地代码页
// （简体中文为 GBK）输出，直接当 UTF-8 会变成替换字符；解码顺序：合法 UTF-8 →
// 去掉缓冲边界切开的半个字符 → GB18030 → 保留可显示内容。
func decodeShellOutput(raw []byte) string {
	if len(raw) == 0 {
		return ""
	}
	if utf8.Valid(raw) {
		return string(raw)
	}
	if fixed, ok := fixUTF8Edges(raw); ok {
		return string(fixed)
	}
	if decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(raw); err == nil {
		return string(decoded)
	}
	return strings.ToValidUTF8(string(raw), "\uFFFD")
}

// fixUTF8Edges 判断无效字节只是缓冲边界被切开的半个字符：两端各最多去掉 3 字节，
// 中间必须是合法 UTF-8。成立时返回修正后的文本，否则交回调用方按代码页解码。
func fixUTF8Edges(b []byte) ([]byte, bool) {
	const maxCut = 3
	for head := 0; head <= maxCut && head < len(b); head++ {
		for tail := 0; tail <= maxCut && head+tail < len(b); tail++ {
			if cand := b[head : len(b)-tail]; utf8.Valid(cand) {
				return cand, true
			}
		}
	}
	return nil, false
}

// shellTimeout 命令超时（包级变量便于测试注入）。
var shellTimeout = 120 * time.Second

// shellSem 进程内并发上限：同时 1 个 Shell 任务（FR-3.5）。
var shellSem = make(chan struct{}, 1)

// ShellArgs run_shell 工具参数。
type ShellArgs struct {
	Command string `json:"command" jsonschema:"要执行的完整命令（首 token 为程序名或 PowerShell cmdlet/别名；程序直接执行，cmdlet 经 PowerShell 解释执行）"`
}
