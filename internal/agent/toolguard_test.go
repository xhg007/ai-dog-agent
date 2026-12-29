package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/cloudwego/eino/compose"
)

// newGuardedEndpoint 构造带 guard 中间件的端点并统计真实执行次数。
func newGuardedEndpoint(counter *int, result func(in *compose.ToolInput) (string, error)) (*obsInfo, compose.InvokableToolEndpoint) {
	oi := &obsInfo{Guard: newToolCallGuard()}
	mw := toolGuardMiddleware()
	endpoint := mw.Invokable(func(_ context.Context, in *compose.ToolInput) (*compose.ToolOutput, error) {
		(*counter)++
		res, err := result(in)
		if err != nil {
			return nil, err
		}
		return &compose.ToolOutput{Result: res}, nil
	})
	return oi, func(ctx context.Context, in *compose.ToolInput) (*compose.ToolOutput, error) {
		return endpoint(withObsInfo(ctx, oi), in)
	}
}

// TestToolGuardCachesIdenticalReadCalls 相同参数的只读调用复用缓存结果，不重复执行。
func TestToolGuardCachesIdenticalReadCalls(t *testing.T) {
	n := 0
	_, run := newGuardedEndpoint(&n, func(in *compose.ToolInput) (string, error) {
		return "result:" + in.Arguments, nil
	})
	ctx := context.Background()

	out, err := run(ctx, &compose.ToolInput{Name: "read_file", Arguments: `{"path":"a.go","limit":100}`})
	if err != nil || out.Result != `result:{"path":"a.go","limit":100}` {
		t.Fatalf("首次调用结果不符: %+v, %v", out, err)
	}
	// 参数键顺序不同但语义相同，应命中缓存
	out2, err := run(ctx, &compose.ToolInput{Name: "read_file", Arguments: `{ "limit": 100, "path": "a.go" }`})
	if err != nil {
		t.Fatalf("重复调用不应报错: %v", err)
	}
	if !strings.Contains(out2.Result, `result:{"path":"a.go","limit":100}`) || !strings.Contains(out2.Result, "复用缓存结果") {
		t.Fatalf("应返回缓存结果与提示: %q", out2.Result)
	}
	if n != 1 {
		t.Fatalf("重复只读调用不应再次执行，实际执行 %d 次", n)
	}

	// 参数不同仍应正常执行
	if _, err := run(ctx, &compose.ToolInput{Name: "read_file", Arguments: `{"path":"b.go"}`}); err != nil {
		t.Fatalf("不同参数调用失败: %v", err)
	}
	if n != 2 {
		t.Fatalf("不同参数应执行，实际 %d 次", n)
	}
}

// TestToolGuardClearsOnMutation 写操作清空缓存，写后重读能拿到最新内容。
func TestToolGuardClearsOnMutation(t *testing.T) {
	n := 0
	_, run := newGuardedEndpoint(&n, func(in *compose.ToolInput) (string, error) {
		if in.Name == "edit_file" {
			return "written", nil
		}
		return "content", nil
	})
	ctx := context.Background()
	read := &compose.ToolInput{Name: "read_file", Arguments: `{"path":"a.go"}`}

	if _, err := run(ctx, read); err != nil {
		t.Fatal(err)
	}
	if _, err := run(ctx, read); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("重复读取应命中缓存: %d", n)
	}
	if _, err := run(ctx, &compose.ToolInput{Name: "edit_file", Arguments: `{"path":"a.go"}`}); err != nil {
		t.Fatal(err)
	}
	out, err := run(ctx, read)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.Result, "复用缓存结果") {
		t.Fatalf("写操作后不应再命中旧缓存: %q", out.Result)
	}
	if n != 3 { // read 首次 + edit + read 重读
		t.Fatalf("写操作后应重新读取，实际执行 %d 次", n)
	}
}

// TestToolGuardDoesNotCacheError 失败的调用不缓存，模型修正参数或重试仍会真实执行。
func TestToolGuardDoesNotCacheError(t *testing.T) {
	n := 0
	_, run := newGuardedEndpoint(&n, func(in *compose.ToolInput) (string, error) {
		return "", errors.New("临时失败")
	})
	in := &compose.ToolInput{Name: "search_code", Arguments: `{"pattern":"x"}`}
	for range 2 {
		if _, err := run(context.Background(), in); err == nil {
			t.Fatal("应返回原始错误")
		}
	}
	if n != 2 {
		t.Fatalf("失败调用不应缓存，实际执行 %d 次", n)
	}
}
