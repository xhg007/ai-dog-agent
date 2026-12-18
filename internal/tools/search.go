package tools

// search_code 检索后端：优先外部引擎（ripgrep → grep），都不可用时回退内置实现。
// 外部引擎由 argv 直接执行（不经 shell），模式与 glob 作为独立参数传入，无注入面。

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ai-dog-agent/internal/indexer/treesitter"
	"ai-dog-agent/internal/winproc"
	"ai-dog-agent/internal/workspace"
)

// SearchOptions search_code 检索选项。
type SearchOptions struct {
	Pattern    string
	Glob       string
	IsRegex    bool
	IgnoreCase bool
	MaxResults int
}

const (
	defaultSearchMax = 100
	maxSearchMax     = 500
)

// searchTimeout 外部检索引擎的超时；内置实现受调用方 ctx 控制。
var searchTimeout = 30 * time.Second

// searchEngineOverride 供测试注入：空=自动，rg/grep/builtin=强制指定。
var searchEngineOverride string

var (
	searchEngineOnce sync.Once
	searchEngineName string
)

// detectSearchEngine 选择检索后端：ripgrep 优先，其次 grep，最后内置实现。
func detectSearchEngine() string {
	if searchEngineOverride != "" {
		return searchEngineOverride
	}
	searchEngineOnce.Do(func() {
		if _, err := exec.LookPath("rg"); err == nil {
			searchEngineName = "rg"
			return
		}
		if _, err := exec.LookPath("grep"); err == nil {
			searchEngineName = "grep"
			return
		}
		searchEngineName = "builtin"
	})
	return searchEngineName
}

func normalizeMaxResults(n int) int {
	if n <= 0 {
		return defaultSearchMax
	}
	if n > maxSearchMax {
		return maxSearchMax
	}
	return n
}

// SearchCodeWith 在 workspace 内检索代码，返回命中行（附带所属符号）。
// 引擎选择：ripgrep → grep → 内置实现；结果上限之外的行不再读取。
func SearchCodeWith(ctx context.Context, ws *workspace.Manager, opts SearchOptions) ([]SearchHit, error) {
	if strings.TrimSpace(opts.Pattern) == "" {
		return nil, fmt.Errorf("检索内容不能为空")
	}
	if opts.IsRegex {
		if _, err := regexp.Compile(opts.Pattern); err != nil {
			return nil, fmt.Errorf("非法正则: %w", err)
		}
	}
	root := ws.Root()
	if root == "" {
		return nil, workspace.ErrNoWorkspace
	}
	maxResults := normalizeMaxResults(opts.MaxResults)

	var (
		hits []SearchHit
		err  error
	)
	switch detectSearchEngine() {
	case "rg":
		hits, err = searchWithRipgrep(ctx, root, opts, maxResults)
	case "grep":
		hits, err = searchWithGrep(ctx, root, opts, maxResults)
	default:
		hits, err = searchWithBuiltin(ctx, root, opts, maxResults)
	}
	if err != nil {
		return nil, err
	}
	attachSymbols(ctx, root, hits)
	return hits, nil
}

// searchIgnoreDirs 外部引擎需要排除的目录：与内置实现保持一致，并补上本仓库的
// AI/编辑器目录（索引器同样跳过它们）。
func searchIgnoreDirs() []string {
	dirs := make([]string, 0, len(ignoreDirs)+4)
	for d := range ignoreDirs {
		dirs = append(dirs, d)
	}
	dirs = append(dirs, ".zed", ".tokensave", ".reasonix", ".aidog")
	sort.Strings(dirs)
	return dirs
}

func searchWithRipgrep(ctx context.Context, root string, opts SearchOptions, maxResults int) ([]SearchHit, error) {
	// --no-ignore/--hidden：不被 .gitignore 与隐藏属性挡掉文件（搜得到优先），
	// 噪声目录用显式 --glob 排除。
	args := []string{"--line-number", "--no-heading", "--color", "never",
		"--no-ignore", "--hidden"}
	for _, d := range searchIgnoreDirs() {
		args = append(args, "--glob", "!"+d+"/**")
	}
	if opts.Glob != "" {
		args = append(args, "--glob", opts.Glob)
	}
	if opts.IgnoreCase {
		args = append(args, "--ignore-case")
	}
	if !opts.IsRegex {
		args = append(args, "--fixed-strings")
	}
	args = append(args, "--regexp", opts.Pattern, ".")
	return runSearchCommand(ctx, root, "rg", args, maxResults)
}

func searchWithGrep(ctx context.Context, root string, opts SearchOptions, maxResults int) ([]SearchHit, error) {
	// grep 的 --include 只支持文件名形式，带路径的 glob 交给内置实现。
	if strings.Contains(opts.Glob, "/") {
		return searchWithBuiltin(ctx, root, opts, maxResults)
	}
	args := []string{"-r", "-n", "-I", "--binary-files=without-match"}
	for _, d := range searchIgnoreDirs() {
		args = append(args, "--exclude-dir="+d)
	}
	if opts.Glob != "" {
		args = append(args, "--include="+opts.Glob)
	}
	if opts.IgnoreCase {
		args = append(args, "-i")
	}
	if opts.IsRegex {
		args = append(args, "-E")
	} else {
		args = append(args, "-F")
	}
	args = append(args, "-e", opts.Pattern, ".")
	return runSearchCommand(ctx, root, "grep", args, maxResults)
}

// searchLineRe 匹配 rg/grep 的 path:line:text 输出；路径可能含冒号，用行号段定界。
var searchLineRe = regexp.MustCompile(`^(.+?):(\d+):(.*)$`)

// runSearchCommand 执行外部引擎并逐行解析：读够 maxResults 条就终止子进程，
// 避免大仓库把整段输出读进内存。
func runSearchCommand(ctx context.Context, root, prog string, args []string, maxResults int) ([]SearchHit, error) {
	runCtx, cancel := context.WithTimeout(ctx, searchTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, prog, args...)
	cmd.Dir = root
	winproc.HideConsole(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr := newCommandOutput(8<<10, 8<<10)
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动 %s 失败: %w", prog, err)
	}

	hits := make([]SearchHit, 0, maxResults)
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	reached := false
	for scanner.Scan() {
		if hit, ok := parseSearchLine(scanner.Text()); ok {
			hits = append(hits, hit)
			if len(hits) >= maxResults {
				reached = true
				break
			}
		}
	}
	// 读够条数时 break 也会走到这里，此时 Err 为 nil（无错误）；扫描出错
	// （如单行超过缓冲区上限）则取到具体错误。
	scanErr := scanner.Err()
	// 读够条数或扫描出错时都要提前终止子进程：剩余的 stdout 不再读取，
	// 不终止的话 Wait 会阻塞在写管道上。
	if reached || scanErr != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if reached {
		return hits, nil
	}
	if runCtx.Err() != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("检索已中断: %w", ctx.Err())
		}
		return nil, fmt.Errorf("检索超时（>%v），已终止", searchTimeout)
	}
	if scanErr != nil {
		return nil, fmt.Errorf("%s 输出读取失败: %w", prog, scanErr)
	}
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) && exitErr.ExitCode() == 1 {
			return hits, nil // 无命中
		}
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return nil, fmt.Errorf("%s 检索失败: %w: %s", prog, waitErr, msg)
		}
		return nil, fmt.Errorf("%s 检索失败: %w", prog, waitErr)
	}
	return hits, nil
}

func parseSearchLine(line string) (SearchHit, bool) {
	m := searchLineRe.FindStringSubmatch(line)
	if m == nil {
		return SearchHit{}, false
	}
	lineNo, err := strconv.Atoi(m[2])
	if err != nil || lineNo <= 0 {
		return SearchHit{}, false
	}
	// rg 在 Windows 上输出 ".\a.go"，先统一分隔符再去掉 ./ 前缀，
	// 否则符号索引按相对路径查找会失配。
	file := filepath.ToSlash(m[1])
	file = strings.TrimPrefix(file, "./")
	return SearchHit{
		File: file,
		Line: lineNo,
		Text: truncate(m[3], 300),
	}, true
}

// attachSymbols 给命中行附加所属函数/类；索引不可用时保持纯文本结果。
func attachSymbols(ctx context.Context, root string, hits []SearchHit) {
	if len(hits) == 0 {
		return
	}
	idx := treesitter.ForWorkspace(root)
	if err := idx.EnsureFresh(ctx); err != nil {
		return
	}
	for i := range hits {
		if sym := idx.SymbolAt(hits[i].File, hits[i].Line); sym != nil {
			hits[i].Kind = string(sym.Kind)
			hits[i].Symbol = sym.Name
			hits[i].StartLine = sym.StartLine
			hits[i].EndLine = sym.EndLine
		}
	}
}

// searchWithBuiltin 内置实现：逐文件逐行扫描，作为 rg/grep 都不可用时的兜底。
func searchWithBuiltin(ctx context.Context, root string, opts SearchOptions, maxResults int) ([]SearchHit, error) {
	pattern := opts.Pattern
	if !opts.IsRegex {
		pattern = regexp.QuoteMeta(pattern)
	}
	if opts.IgnoreCase {
		pattern = "(?i)" + pattern
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("非法正则: %w", err)
	}
	var globRe *regexp.Regexp
	if opts.Glob != "" {
		globRe, err = globToRegexp(opts.Glob)
		if err != nil {
			return nil, err
		}
	}

	var hits []SearchHit
	walkErr := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			if p != root && ignoreDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, relErr := filepath.Rel(root, p)
		if relErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if globRe != nil && !globRe.MatchString(globTarget(opts.Glob, rel, d.Name())) {
			return nil
		}
		data, readErr := os.ReadFile(p)
		if readErr != nil || isBinary(data) {
			return nil
		}
		lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
		for i, line := range lines {
			if !re.MatchString(line) {
				continue
			}
			hits = append(hits, SearchHit{File: rel, Line: i + 1, Text: truncate(line, 300)})
			if len(hits) >= maxResults {
				return filepath.SkipAll
			}
		}
		return nil
	})
	if walkErr != nil {
		if errors.Is(walkErr, filepath.SkipAll) {
			return hits, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, walkErr
	}
	return hits, nil
}

// globTarget 决定 glob 匹配对象：含 "/" 的 glob 匹配相对路径，否则只匹配文件名
// （保持 `*.go` 这类旧用法的行为不变）。
func globTarget(glob, rel, base string) string {
	if strings.Contains(glob, "/") {
		return rel
	}
	return base
}

// globToRegexp 把 glob 转为匹配相对路径的正则：`*` 不跨目录、`**` 跨目录、
// `?` 匹配单个非分隔字符，支持 [abc] / [!abc] 字符类。
func globToRegexp(glob string) (*regexp.Regexp, error) {
	var sb strings.Builder
	sb.WriteString("^")
	for i := 0; i < len(glob); i++ {
		switch glob[i] {
		case '*':
			if i+1 < len(glob) && glob[i+1] == '*' {
				// `**/` 可匹配零层目录：src/**/*.go 同时命中 src/a.go 与 src/x/b.go
				if i+2 < len(glob) && glob[i+2] == '/' {
					sb.WriteString("(?:.*/)?")
					i += 2
				} else {
					sb.WriteString(".*")
					i++
				}
			} else {
				sb.WriteString("[^/]*")
			}
		case '?':
			sb.WriteString("[^/]")
		case '[':
			end := strings.IndexByte(glob[i:], ']')
			if end < 0 {
				return nil, fmt.Errorf("非法 glob: 未闭合的 [")
			}
			inner := glob[i+1 : i+end]
			if strings.HasPrefix(inner, "!") {
				inner = "^" + inner[1:]
			}
			sb.WriteString("[")
			sb.WriteString(inner)
			sb.WriteString("]")
			i += end
		default:
			sb.WriteString(regexp.QuoteMeta(string(glob[i])))
		}
	}
	sb.WriteString("$")
	re, err := regexp.Compile(sb.String())
	if err != nil {
		return nil, fmt.Errorf("非法 glob: %w", err)
	}
	return re, nil
}
