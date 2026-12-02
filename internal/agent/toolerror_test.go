package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/cloudwego/eino/compose"

	"ai-dog-agent/internal/approval"
)

// invokeWithToolError 用中间件包装一个固定错误的工具端点。
func invokeWithToolError(t *testing.T, err error) (*compose.ToolOutput, error) {
	t.Helper()
	mw := toolErrorMiddleware()
	endpoint := func(ctx context.Context, in *compose.ToolInput) (*compose.ToolOutput, error) {
		return nil, err
	}
	return mw.Invokable(endpoint)(context.Background(), &compose.ToolInput{Name: "dev_search_within_godoc"})
}

// TestToolErrorMiddlewareConvertsRecoverableError 参数类错误应转成工具结果而不是终止。
func TestToolErrorMiddlewareConvertsRecoverableError(t *testing.T) {
	out, err := invokeWithToolError(t, errors.New("package_url 含非法路径片段"))
	if err != nil {
		t.Fatalf("可纠正错误不应上抛: %v", err)
	}
	if out == nil || !strings.Contains(out.Result, "执行失败") || !strings.Contains(out.Result, "package_url") {
		t.Fatalf("结果应包含错误说明: %+v", out)
	}
}

// TestToolErrorMiddlewareKeepsDenied 审批拒绝仍应终止整轮。
func TestToolErrorMiddlewareKeepsDenied(t *testing.T) {
	_, err := invokeWithToolError(t, fmt.Errorf("%w: run_shell", approval.ErrDenied))
	if !errors.Is(err, approval.ErrDenied) {
		t.Fatalf("审批拒绝应原样上抛: %v", err)
	}
}

// TestToolErrorMiddlewareKeepsCancelled 用户取消仍应终止。
func TestToolErrorMiddlewareKeepsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	mw := toolErrorMiddleware()
	endpoint := func(ctx context.Context, in *compose.ToolInput) (*compose.ToolOutput, error) {
		return nil, context.Canceled
	}
	if _, err := mw.Invokable(endpoint)(ctx, &compose.ToolInput{Name: "x"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("取消应原样上抛: %v", err)
	}
}

// TestToolErrorMiddlewarePassesSuccess 成功结果原样透传。
func TestToolErrorMiddlewarePassesSuccess(t *testing.T) {
	mw := toolErrorMiddleware()
	endpoint := func(ctx context.Context, in *compose.ToolInput) (*compose.ToolOutput, error) {
		return &compose.ToolOutput{Result: "ok"}, nil
	}
	out, err := mw.Invokable(endpoint)(context.Background(), &compose.ToolInput{Name: "x"})
	if err != nil || out == nil || out.Result != "ok" {
		t.Fatalf("成功结果应透传: %+v, %v", out, err)
	}
}
