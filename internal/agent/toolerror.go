package agent

// 工具错误中间件：单个工具失败不应终止整轮执行。可纠正的错误（参数非法、
// 网络失败、只读校验拒绝等）转为工具结果交回模型，让它修正后重试；
// 审批拒绝、用户取消/超时、框架 interrupt 仍按错误上抛，保持原有终止语义。

import (
	"context"
	"errors"
	"fmt"

	"github.com/cloudwego/eino/compose"

	"ai-dog-agent/internal/approval"
)

// toolErrorMiddleware 包装工具调用，把可纠正的工具错误转成模型可见的结果文本。
func toolErrorMiddleware() compose.ToolMiddleware {
	return compose.ToolMiddleware{
		Invokable: func(next compose.InvokableToolEndpoint) compose.InvokableToolEndpoint {
			return func(ctx context.Context, in *compose.ToolInput) (*compose.ToolOutput, error) {
				out, err := next(ctx, in)
				if err == nil {
					return out, nil
				}
				if shouldTerminateToolError(ctx, err) {
					return nil, err
				}
				return &compose.ToolOutput{Result: formatToolFailure(in.Name, err)}, nil
			}
		},
	}
}

// shouldTerminateToolError 判断错误是否必须终止整轮：
// 审批拒绝（不能让模型绕过审批）、用户取消/超时、框架 interrupt。
func shouldTerminateToolError(ctx context.Context, err error) bool {
	if errors.Is(err, approval.ErrDenied) {
		return true
	}
	if ctx.Err() != nil {
		return true
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	if _, ok := compose.IsInterruptRerunError(err); ok {
		return true
	}
	return false
}

// formatToolFailure 生成回传给模型的错误说明，明确要求它修正后重试或告知用户。
func formatToolFailure(name string, err error) string {
	return fmt.Sprintf("工具 %s 执行失败: %v\n（请检查参数或环境后重试；若无法通过调整修复，请向用户说明原因）", name, err)
}
