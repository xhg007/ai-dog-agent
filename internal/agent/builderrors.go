package agent

// 构建/测试失败输出解析（FR-3.3）：从命令输出中提取「文件:行[:列]: 信息」。
// 仅用于给 fixer 提供结构化定位，不替代模型对完整输出的理解。

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// CodeError 一条从构建/测试输出中解析出的错误定位。
type CodeError struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Column  int    `json:"column,omitempty"`
	Message string `json:"message"`
}

// maxParsedErrors 单次输出最多提取的错误条数（其余仍由 fixer 从原始输出中查看）。
const maxParsedErrors = 50

// codeErrRe 匹配 path/file.ext:line[:col]: message。
// 非贪婪的文件名部分让 Windows 盘符（C:\...）也能正确落入 File。
var codeErrRe = regexp.MustCompile(`^(.+?):(\d+)(?::(\d+))?:\s*(.+)$`)

// ParseBuildErrors 从输出中提取错误定位，按出现顺序去重。
func ParseBuildErrors(output string) []CodeError {
	var out []CodeError
	seen := make(map[string]bool)
	for _, raw := range strings.Split(output, "\n") {
		line := strings.TrimRight(raw, "\r")
		m := codeErrRe.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		file := strings.TrimSpace(m[1])
		if file == "" || !strings.Contains(file, ".") || strings.HasPrefix(file, "---") {
			continue
		}
		lineNo, err := strconv.Atoi(m[2])
		if err != nil || lineNo <= 0 {
			continue
		}
		col, _ := strconv.Atoi(m[3])
		msg := strings.TrimSpace(m[4])
		if msg == "" {
			continue
		}
		key := file + ":" + m[2] + ":" + m[3] + ":" + msg
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, CodeError{File: file, Line: lineNo, Column: col, Message: msg})
		if len(out) >= maxParsedErrors {
			break
		}
	}
	return out
}

// formatCodeErrors 把解析结果渲染成紧凑清单（fixer 提示词用）。
func formatCodeErrors(errs []CodeError) string {
	var sb strings.Builder
	for _, e := range errs {
		if e.Column > 0 {
			fmt.Fprintf(&sb, "- %s:%d:%d: %s\n", e.File, e.Line, e.Column, e.Message)
		} else {
			fmt.Fprintf(&sb, "- %s:%d: %s\n", e.File, e.Line, e.Message)
		}
	}
	return strings.TrimRight(sb.String(), "\n")
}
