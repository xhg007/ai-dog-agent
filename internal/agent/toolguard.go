package agent

// 只读工具结果去重：同一 Agent 运行内，参数完全相同的只读工具调用直接复用
// 第一次的结果，避免模型反复执行相同检索/读取（既浪费工具预算也拖慢收敛）。
// 一旦执行了可能修改工作区的工具（写文件、Shell、分派等），缓存立即清空，
// 保证写后重读能看到最新内容。

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/cloudwego/eino/compose"

	"ai-dog-agent/internal/tools"
)

// maxGuardCacheBytes 单条缓存结果上限；超大结果不缓存，避免占用过多内存。
const maxGuardCacheBytes = 256 << 10

// guardCachedReadTools 可复用结果的只读工具集合（纯查询、无副作用）。
var guardCachedReadTools = func() map[string]bool {
	m := map[string]bool{
		tools.ToolReadFile:      true,
		tools.ToolListFiles:     true,
		tools.ToolSearchCode:    true,
		tools.ToolSearchSymbols: true,
		tools.ToolGitDiff:       true,
		tools.ToolGitStatus:     true,
		"project_summary":       true, // 内置 explorer 的项目摘要工具
	}
	for _, n := range tools.DevDocToolNames {
		m[n] = true
	}
	for _, n := range tools.DevLocalToolNames {
		m[n] = true
	}
	return m
}()

// toolCallGuard 保存一次运行内的只读工具结果缓存（并发安全）。
type toolCallGuard struct {
	mu     sync.Mutex
	cached map[string]string
}

func newToolCallGuard() *toolCallGuard {
	return &toolCallGuard{cached: make(map[string]string)}
}

func (g *toolCallGuard) get(sig string) (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	res, ok := g.cached[sig]
	return res, ok
}

func (g *toolCallGuard) put(sig, result string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.cached[sig] = result
}

func (g *toolCallGuard) clear() {
	g.mu.Lock()
	defer g.mu.Unlock()
	clear(g.cached)
}

// normalizeToolArgs 规范化工具参数 JSON（忽略空白与键顺序）。
func normalizeToolArgs(args string) string {
	trimmed := strings.TrimSpace(args)
	if trimmed == "" || trimmed == "null" {
		return "{}"
	}
	var v any
	if err := json.Unmarshal([]byte(trimmed), &v); err != nil {
		return trimmed
	}
	normalized, err := json.Marshal(v)
	if err != nil {
		return trimmed
	}
	return string(normalized)
}

// toolGuardMiddleware 包装工具调用：重复的只读调用直接返回缓存结果；
// 非只读调用执行前清空缓存。放在 toolErrorMiddleware 内侧（先于错误格式化），
// 只在工具成功返回后缓存结果，失败调用不会被缓存。
func toolGuardMiddleware() compose.ToolMiddleware {
	return compose.ToolMiddleware{
		Invokable: func(next compose.InvokableToolEndpoint) compose.InvokableToolEndpoint {
			return func(ctx context.Context, in *compose.ToolInput) (*compose.ToolOutput, error) {
				oi := obsFromCtx(ctx)
				if oi == nil || oi.Guard == nil || in == nil {
					return next(ctx, in)
				}
				if !guardCachedReadTools[in.Name] {
					oi.Guard.clear()
					return next(ctx, in)
				}
				sig := in.Name + "\x00" + normalizeToolArgs(in.Arguments)
				if cached, ok := oi.Guard.get(sig); ok {
					return &compose.ToolOutput{Result: fmt.Sprintf(
						"%s\n（注意：与之前的 %s 调用参数完全相同，已复用缓存结果，未重复执行；请直接使用该结果，或更换查询参数/工具。）",
						cached, in.Name)}, nil
				}
				out, err := next(ctx, in)
				if err == nil && out != nil && len(out.Result) <= maxGuardCacheBytes {
					oi.Guard.put(sig, out.Result)
				}
				return out, err
			}
		},
	}
}
