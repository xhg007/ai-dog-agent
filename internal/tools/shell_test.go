package tools

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/encoding/simplifiedchinese"

	"ai-dog-agent/internal/approval"
	"ai-dog-agent/internal/eventbus"
)

// --- ShellRun：白名单执行内核 ---

// TestShellRun_WhitelistedExecutes 白名单内命令免审批直接执行。
func TestShellRun_WhitelistedExecutes(t *testing.T) {
	ws, _ := writeSetupWS(t)
	bus := eventbus.New()
	sub, cancel := bus.Subscribe()
	defer cancel()
	out, err := ShellRun(context.Background(), ws, []string{"go"}, nil, "s1", "go version")
	if err != nil {
		t.Fatalf("白名单内命令应直接执行: %v", err)
	}
	if !strings.Contains(strings.ToLower(out), "go") {
		t.Fatalf("输出不符: %q", out)
	}
	select {
	case ev := <-sub:
		t.Fatalf("白名单内命令不应产生审批事件: %+v", ev)
	default:
	}
}

// TestShellRun_OutsideWhitelistRequiresApproval 白名单外命令经审批后执行。
func TestShellRun_OutsideWhitelistRequiresApproval(t *testing.T) {
	ws, _ := writeSetupWS(t)
	appr := approval.New(eventbus.New())
	type result struct {
		out string
		err error
	}
	done := make(chan result, 1)
	go func() {
		// go 不在白名单，但真实存在：批准后应成功执行
		out, err := ShellRun(context.Background(), ws, []string{"git"}, appr, "s1", "go version")
		done <- result{out, err}
	}()
	mustApprove(appr)
	r := <-done
	if r.err != nil {
		t.Fatalf("批准后应执行成功: %v", r.err)
	}
	if !strings.Contains(strings.ToLower(r.out), "go") {
		t.Fatalf("输出不符: %q", r.out)
	}
}

// TestShellRun_OutsideWhitelistDenied 白名单外命令被拒绝时返回 ErrDenied。
func TestShellRun_OutsideWhitelistDenied(t *testing.T) {
	ws, _ := writeSetupWS(t)
	appr := approval.New(eventbus.New())
	done := make(chan error, 1)
	go func() {
		_, err := ShellRun(context.Background(), ws, []string{"git"}, appr, "s1", "go version")
		done <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(appr.ListPending()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	for _, p := range appr.ListPending() {
		_ = appr.Decide(p.ID, false, false)
	}
	err := <-done
	if !errors.Is(err, approval.ErrDenied) {
		t.Fatalf("拒绝后应返回 ErrDenied，got %v", err)
	}
}

// TestShellRun_OutsideWhitelistNoApprover 无审批管理器时白名单外命令直接拒绝。
func TestShellRun_OutsideWhitelistNoApprover(t *testing.T) {
	ws, _ := writeSetupWS(t)
	_, err := ShellRun(context.Background(), ws, []string{"git"}, nil, "s1", "go version")
	if err == nil {
		t.Fatal("白名单外且无审批器应拒绝执行")
	}
	if !strings.Contains(err.Error(), "审批") {
		t.Fatalf("错误应说明需审批: %v", err)
	}
}

// TestShellRun_GitWriteRequiresApproval git 在白名单但写子命令仍需审批。
func TestShellRun_GitWriteRequiresApproval(t *testing.T) {
	ws, _ := writeSetupWS(t)
	appr := approval.New(eventbus.New())
	done := make(chan error, 1)
	go func() {
		_, err := ShellRun(context.Background(), ws, []string{"git"}, appr, "s1", "git push origin main")
		done <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(appr.ListPending()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	pending := appr.ListPending()
	if len(pending) == 0 {
		t.Fatal("git push 应触发审批请求而不是直接执行")
	}
	for _, p := range pending {
		_ = appr.Decide(p.ID, false, false)
	}
	if err := <-done; !errors.Is(err, approval.ErrDenied) {
		t.Fatalf("git push 拒绝后应返回 ErrDenied，got %v", err)
	}
}

// TestShellRun_Timeout 超时命令被终止并返回错误。
func TestShellRun_Timeout(t *testing.T) {
	ws, _ := writeSetupWS(t)
	old := shellTimeout
	shellTimeout = 100 * time.Millisecond
	t.Cleanup(func() { shellTimeout = old })

	var cmd string
	switch runtime.GOOS {
	case "windows":
		cmd = "ping -n 30 127.0.0.1"
	default:
		cmd = "ping -c 30 127.0.0.1"
	}
	_, err := ShellRun(context.Background(), ws, []string{"ping"}, nil, "s1", cmd)
	if err == nil {
		t.Fatal("超时命令应返回错误")
	}
	if !strings.Contains(err.Error(), "超时") {
		t.Fatalf("错误应说明超时: %v", err)
	}
}

// TestShellRun_NoShellInterpretation 分隔符不经 shell 解释，不会拼接执行。
func TestShellRun_NoShellInterpretation(t *testing.T) {
	ws, _ := writeSetupWS(t)
	out, err := ShellRun(context.Background(), ws, []string{"git"}, nil, "s1", "git status && echo hacked")
	if err == nil {
		t.Fatalf("含分隔符的命令应被程序本身拒绝: out=%q", out)
	}
	if strings.Contains(out, "hacked") {
		t.Fatalf("输出不应包含被拼接命令的结果: %q", out)
	}
}

// TestShellRun_ContextCancel 父 ctx 取消时命令被终止并返回「中断」错误。
func TestShellRun_ContextCancel(t *testing.T) {
	ws, _ := writeSetupWS(t)
	var cmd string
	switch runtime.GOOS {
	case "windows":
		cmd = "ping -n 30 127.0.0.1"
	default:
		cmd = "ping -c 30 127.0.0.1"
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(150 * time.Millisecond)
		cancel()
	}()
	_, err := ShellRun(ctx, ws, []string{"ping"}, nil, "s1", cmd)
	if err == nil {
		t.Fatal("取消后命令应返回错误")
	}
	if !strings.Contains(err.Error(), "中断") {
		t.Fatalf("错误应说明被中断: %v", err)
	}
}

// TestSplitCommand 引号分词：支持空格路径与未闭合引号报错，反斜杠按字面保留。
func TestSplitCommand(t *testing.T) {
	cases := []struct {
		in      string
		want    []string
		wantErr bool
	}{
		{`go test ./...`, []string{"go", "test", "./..."}, false},
		{`a "b c" d`, []string{"a", "b c", "d"}, false},
		{`a 'b c' d`, []string{"a", "b c", "d"}, false},
		{`"C:\my project\a.go" x`, []string{`C:\my project\a.go`, "x"}, false},
		{`a "b \"c\"" d`, []string{"a", `b "c"`, "d"}, false},
		{`"unterminated`, nil, true},
		{`   `, nil, false},
	}
	for _, c := range cases {
		got, err := splitCommand(c.in)
		if c.wantErr {
			if err == nil {
				t.Fatalf("splitCommand(%q) 应报错", c.in)
			}
			continue
		}
		if err != nil {
			t.Fatalf("splitCommand(%q) 失败: %v", c.in, err)
		}
		if len(got) != len(c.want) {
			t.Fatalf("splitCommand(%q) = %v, want %v", c.in, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("splitCommand(%q)[%d] = %q, want %q", c.in, i, got[i], c.want[i])
			}
		}
	}
}

// --- PowerShell / shell 回退（首 token 不是可执行文件）---

// TestShellReadOnly 只有「内建只读 cmdlet + 无 shell 元字符」才可免审批。
func TestShellReadOnly(t *testing.T) {
	cases := []struct {
		prog    string
		command string
		want    bool
	}{
		{"Get-Content", "Get-Content main.go -Raw", true},
		{"get-content", "get-content main.go", true},
		{"Get-ChildItem", "Get-ChildItem -Recurse libs -Filter duckdb.dll", true},
		{"dir", "dir", true},
		{"ls", "ls -Force", true},
		{"type", "type main.go", true},
		// 元字符可把一条命令变成多条：一律需要审批
		{"Get-Content", "Get-Content a.txt; Remove-Item a.txt", false},
		{"Get-Content", "Get-Content a.txt | Out-File b.txt", false},
		{"Get-Content", "Get-Content a.txt > b.txt", false},
		{"Get-Content", "Get-Content (Get-Item a.txt)", false},
		{"echo", "$env:PATH", false},
		{"Get-Content", "Get-Content `a.txt`", false},
		{"Get-Content", "Get-Content a.txt" + "\n" + "Remove-Item a.txt", false},
		// 非只读 cmdlet 即使没有元字符也要审批
		{"Remove-Item", "Remove-Item a.txt", false},
		{"Set-Content", "Set-Content a.txt hi", false},
		{"New-Item", "New-Item -Path d -ItemType Directory", false},
	}
	for _, c := range cases {
		if got := shellReadOnly(c.prog, c.command); got != c.want {
			t.Fatalf("shellReadOnly(%q, %q) = %v, want %v", c.prog, c.command, got, c.want)
		}
	}
}

// TestShellRun_PowerShellFallback 只读 cmdlet 免审批经 PowerShell 执行，
// 且输出为 UTF-8（回归：此前直接 exec，报「executable file not found」）。
func TestShellRun_PowerShellFallback(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("PowerShell 回退仅在 Windows 需要")
	}
	ws, root := writeSetupWS(t)
	if err := os.WriteFile(filepath.Join(root, "sample.txt"), []byte("第一行 中文内容\n"), 0o644); err != nil {
		t.Fatalf("写样例文件失败: %v", err)
	}
	out, err := ShellRun(context.Background(), ws, []string{"go", "git"}, nil, "s1",
		"Get-Content sample.txt -Raw -Encoding UTF8")
	if err != nil {
		t.Fatalf("只读 cmdlet 应免审批执行成功: %v", err)
	}
	if !strings.Contains(out, "第一行 中文内容") {
		t.Fatalf("输出应为 UTF-8 中文，实际 %q", out)
	}
}

// TestShellRun_WindowsBuiltinAlias 默认白名单里的 dir 在 Windows 没有 dir.exe，
// 必须回退 PowerShell 别名执行，而不是启动失败。
func TestShellRun_WindowsBuiltinAlias(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("dir/ls 是 Windows PowerShell 别名")
	}
	ws, root := writeSetupWS(t)
	if err := os.WriteFile(filepath.Join(root, "listed.txt"), []byte("x"), 0o644); err != nil {
		t.Fatalf("写样例文件失败: %v", err)
	}
	out, err := ShellRun(context.Background(), ws, []string{"go", "git", "dir", "ls"}, nil, "s1", "dir")
	if err != nil {
		t.Fatalf("dir 应免审批执行成功: %v", err)
	}
	if !strings.Contains(out, "listed.txt") {
		t.Fatalf("dir 应列出工作区文件，实际 %q", out)
	}
}

// TestShellRun_NonReadonlyCmdletNeedsApproval 非只读 cmdlet 无审批通道时拒绝执行。
func TestShellRun_NonReadonlyCmdletNeedsApproval(t *testing.T) {
	ws, _ := writeSetupWS(t)
	_, err := ShellRun(context.Background(), ws, nil, nil, "s1", "Remove-Item nothing.txt")
	if err == nil {
		t.Fatal("非只读 cmdlet 无审批器时应拒绝")
	}
	if !strings.Contains(err.Error(), "审批") {
		t.Fatalf("错误应说明需审批: %v", err)
	}
}

// TestShellRun_NonReadonlyCmdletWithApproval 非只读 cmdlet 批准后经 PowerShell 执行。
func TestShellRun_NonReadonlyCmdletWithApproval(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Remove-Item 是 PowerShell cmdlet")
	}
	ws, root := writeSetupWS(t)
	victim := filepath.Join(root, "victim.txt")
	if err := os.WriteFile(victim, []byte("x"), 0o644); err != nil {
		t.Fatalf("写样例文件失败: %v", err)
	}
	appr := approval.New(eventbus.New())
	done := make(chan error, 1)
	go func() {
		_, err := ShellRun(context.Background(), ws, nil, appr, "s1", "Remove-Item victim.txt")
		done <- err
	}()
	mustApprove(appr)
	if err := <-done; err != nil {
		t.Fatalf("批准后应执行成功: %v", err)
	}
	if _, err := os.Stat(victim); !os.IsNotExist(err) {
		t.Fatalf("文件应已被删除，实际 err=%v", err)
	}
}

// --- 有界输出收集与编码解码（参考 shellrun 实现）---

// TestCommandOutputBounded 超过上限时保留开头与结尾，内存不随输出增长。
func TestCommandOutputBounded(t *testing.T) {
	o := newCommandOutput(32, 16)
	if _, err := o.Write([]byte(strings.Repeat("a", 100))); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	got := o.String()
	if !strings.HasPrefix(got, strings.Repeat("a", 32)) {
		t.Fatalf("应保留开头 32 字节: %q", got)
	}
	if !strings.HasSuffix(got, strings.Repeat("a", 16)) {
		t.Fatalf("应保留结尾 16 字节: %q", got)
	}
	if !strings.Contains(got, "已省略中间部分") {
		t.Fatalf("应提示中间被省略: %q", got)
	}
	if len(o.head) > 32 || len(o.tail) > 16 {
		t.Fatalf("内存应受上限约束: head=%d tail=%d", len(o.head), len(o.tail))
	}
}

// TestCommandOutputShort 未超过上限时原样返回，不插提示。
func TestCommandOutputShort(t *testing.T) {
	o := newCommandOutput(32, 16)
	text := "hello 世界"
	if _, err := o.Write([]byte(text)); err != nil {
		t.Fatalf("写入失败: %v", err)
	}
	if got := o.String(); got != text {
		t.Fatalf("未超限应原样返回: %q", got)
	}
}

// TestDecodeShellOutput GBK 输出按 GB18030 解码，UTF-8 原样返回。
func TestDecodeShellOutput(t *testing.T) {
	utf8Text := "中文输出 ok"
	if got := decodeShellOutput([]byte(utf8Text)); got != utf8Text {
		t.Fatalf("UTF-8 应原样返回: %q", got)
	}
	const gbkText = "构建失败：找不到包"
	gbk, err := simplifiedchinese.GBK.NewEncoder().Bytes([]byte(gbkText))
	if err != nil {
		t.Fatalf("编码 GBK 失败: %v", err)
	}
	if got := decodeShellOutput(gbk); !strings.Contains(got, "构建失败") {
		t.Fatalf("GBK 应按 GB18030 解码: %q", got)
	}
	if got := decodeShellOutput(nil); got != "" {
		t.Fatalf("空输入应返回空串: %q", got)
	}
}

// TestDecodeShellOutputPartialUTF8 被缓冲边界切开的半个 UTF-8 字符不应被当成 GBK。
func TestDecodeShellOutputPartialUTF8(t *testing.T) {
	full := []byte("中文输出结果")
	got := decodeShellOutput(full[:len(full)-1])
	if !strings.HasPrefix(got, "中文输出结") {
		t.Fatalf("半个字符应被去掉而不是重新解码: %q", got)
	}
}

// TestShellRun_BoundedOutput 端到端验证超长输出被有界收集：保留开头与结尾并提示，
// 不会把整段输出读进内存（回归：CombinedOutput 全量收集会随输出无限增长）。
func TestShellRun_BoundedOutput(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Get-Content 是 PowerShell cmdlet")
	}
	ws, root := writeSetupWS(t)
	big := strings.Repeat("a", 200<<10)
	if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte(big), 0o644); err != nil {
		t.Fatalf("写样例文件失败: %v", err)
	}
	out, err := ShellRun(context.Background(), ws, nil, nil, "s1", "Get-Content big.txt -Raw")
	if err != nil {
		t.Fatalf("只读 cmdlet 应免审批执行成功: %v", err)
	}
	if !strings.Contains(out, "已省略中间部分") {
		t.Fatalf("超长输出应提示中间被省略，实际长度 %d", len(out))
	}
	headOK := strings.HasPrefix(out, strings.Repeat("a", 64))
	right := strings.TrimRight(out, "\r\n")
	tailOK := strings.HasSuffix(right, strings.Repeat("a", 64))
	if !headOK || !tailOK {
		t.Fatalf("应保留开头与结尾内容（head=%v tail=%v），首部 %q 尾部 %q",
			headOK, tailOK, out[:min(32, len(out))], out[max(0, len(out)-32):])
	}
	if len(out) > MaxShellOutput+512 {
		t.Fatalf("模型可见输出应受 64KB 约束，实际 %d 字节", len(out))
	}
}
