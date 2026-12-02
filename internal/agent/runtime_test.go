package agent

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"

	"ai-dog-agent/internal/agentspec"
)

func TestWorkLimitsDefaultsAndOverride(t *testing.T) {
	def := WorkLimits(agentspec.Budget{}, 0)
	if def.MaxSteps != DefaultWorkMaxSteps || def.MaxTokens != DefaultWorkMaxTokens ||
		def.MaxToolCalls != DefaultWorkMaxToolCalls || def.MaxCost != DefaultWorkMaxCost ||
		def.MaxDuration != DefaultMaxDuration || def.MaxRetries != DefaultMaxRetries {
		t.Fatalf("work 默认上限不符: %+v", def)
	}
	custom := WorkLimits(agentspec.Budget{
		MaxSteps: 5, MaxTokens: 1000, MaxDurationSeconds: 30,
		MaxToolCalls: 3, MaxCost: 0.5, MaxRetries: 1,
	}, 0)
	if custom.MaxSteps != 5 || custom.MaxTokens != 1000 || custom.MaxDuration != 30*time.Second ||
		custom.MaxToolCalls != 3 || custom.MaxCost != 0.5 || custom.MaxRetries != 1 {
		t.Fatalf("work 覆盖上限不符: %+v", custom)
	}
	main := MainLimits(agentspec.Budget{}, 0)
	if main.MaxSteps != DefaultMainMaxSteps || main.MaxTokens != DefaultMainMaxTokens {
		t.Fatalf("主 Agent 默认上限不符: %+v", main)
	}
}

// TestTokenBudgetFollowsContextWindow 未显式配置时 Token 预算随模型上下文窗口放大，
// 显式配置优先；窗口小于保守默认值时维持默认值。
func TestTokenBudgetFollowsContextWindow(t *testing.T) {
	const longWindow = 1_000_000

	longWork := WorkLimits(agentspec.Budget{}, longWindow)
	if longWork.MaxTokens != longWindow {
		t.Fatalf("1M 窗口的 work agent 预算应放大到 %d: %+v", longWindow, longWork)
	}
	longMain := MainLimits(agentspec.Budget{}, longWindow)
	if longMain.MaxTokens != longWindow {
		t.Fatalf("1M 窗口的主 Agent 预算应放大到 %d: %+v", longWindow, longMain)
	}
	// 显式配置优先于窗口推导
	explicit := MainLimits(agentspec.Budget{MaxTokens: 42}, longWindow)
	if explicit.MaxTokens != 42 {
		t.Fatalf("显式 max_tokens 应优先: %+v", explicit)
	}
	// 窗口小于保守默认值：保持默认值，不被压低
	small := MainLimits(agentspec.Budget{}, 32000)
	if small.MaxTokens != DefaultMainMaxTokens {
		t.Fatalf("小窗口不应压低默认预算: %+v", small)
	}
	if got := TokenBudgetFor(0, DefaultMainMaxTokens); got != DefaultMainMaxTokens {
		t.Fatalf("窗口未知时应回退默认预算: %d", got)
	}
}

func TestHardIterationLimit(t *testing.T) {
	if got := HardIterationLimit(8, 20); got != 8 {
		t.Fatalf("Spec.MaxTurns 应优先: %d", got)
	}
	if got := HardIterationLimit(0, 20); got != 20 {
		t.Fatalf("未配置 MaxTurns 应回退 max_steps: %d", got)
	}
	if got := HardIterationLimit(0, 0); got != DefaultWorkMaxSteps {
		t.Fatalf("两者都未配置应回退默认: %d", got)
	}
}

func TestExecutionStepSoftAndHardLimit(t *testing.T) {
	e, _, cancel := StartExecution(context.Background(), Limits{
		MaxSteps: 2, MaxTokens: 1_000_000, MaxToolCalls: 10, MaxCost: 0, MaxDuration: time.Minute,
	})
	defer cancel()

	e.AddLLM(nil, 0, 0) // 1 步
	if hint := e.StepHint(); hint != "" {
		t.Fatalf("未到软上限不应提示: %q", hint)
	}

	e.AddLLM(nil, 0, 0) // 2 步，达到软上限
	if err := e.StopError(); err != nil {
		t.Fatalf("达到软上限不应终止: %v", err)
	}
	if hint := e.StepHint(); hint == "" {
		t.Fatal("达到软上限应给出提示")
	}

	e.AddLLM(nil, 0, 0) // 3 步，仍在提示间隔内
	if err := e.StopError(); err != nil {
		t.Fatalf("超过软上限不应终止: %v", err)
	}
	if hint := e.StepHint(); hint != "" {
		t.Fatalf("相邻步不应重复提示: %q", hint)
	}

	// 硬上限 = max(2*2, 2+10) = 12
	for e.Snapshot().Steps <= 12 {
		e.AddLLM(nil, 0, 0)
	}
	if !errors.Is(e.StopError(), ErrMaxSteps) {
		t.Fatalf("超过硬上限应终止: %v", e.StopError())
	}
	var le *LimitError
	if !errors.As(e.StopError(), &le) || le.Limit != 12 {
		t.Fatalf("硬上限 LimitError 不符: %+v", le)
	}
}

func TestExecutionLimitTokens(t *testing.T) {
	e, _, cancel := StartExecution(context.Background(), Limits{
		MaxSteps: 10, MaxTokens: 100, MaxToolCalls: 10, MaxCost: 10, MaxDuration: time.Second,
	})
	defer cancel()
	e.AddLLM(&model.TokenUsage{PromptTokens: 60, CompletionTokens: 60}, 0, 0)
	if !errors.Is(e.StopError(), ErrMaxTokens) {
		t.Fatalf("应触发 ErrMaxTokens: %v", e.StopError())
	}
}

func TestExecutionLimitCost(t *testing.T) {
	e, _, cancel := StartExecution(context.Background(), Limits{
		MaxSteps: 10, MaxTokens: 10_000_000, MaxToolCalls: 10, MaxCost: 1, MaxDuration: time.Second,
	})
	defer cancel()
	// 2M 输入 token × 1 元/1M = 2 元 > 1 元
	e.AddLLM(&model.TokenUsage{PromptTokens: 2_000_000}, 1, 0)
	if !errors.Is(e.StopError(), ErrBudgetExceeded) {
		t.Fatalf("应触发 ErrBudgetExceeded: %v", e.StopError())
	}
}

func TestExecutionLimitToolCalls(t *testing.T) {
	e, _, cancel := StartExecution(context.Background(), Limits{
		MaxSteps: 10, MaxTokens: 1000, MaxToolCalls: 1, MaxCost: 10, MaxDuration: time.Second,
	})
	defer cancel()
	e.AddToolCall()
	if e.StopError() != nil {
		t.Fatalf("未超限不应终止: %v", e.StopError())
	}
	e.AddToolCall()
	if !errors.Is(e.StopError(), ErrMaxToolCalls) {
		t.Fatalf("应触发 ErrMaxToolCalls: %v", e.StopError())
	}
}

func TestExecutionTimeout(t *testing.T) {
	e, ctx, cancel := StartExecution(context.Background(), Limits{
		MaxSteps: 10, MaxTokens: 1000, MaxToolCalls: 10, MaxCost: 10,
		MaxDuration: 10 * time.Millisecond,
	})
	defer cancel()
	<-ctx.Done()
	if err := e.Termination(ctx); !errors.Is(err, ErrTimeout) {
		t.Fatalf("应返回 ErrTimeout: %v", err)
	}
}

func TestExecutionTerminationNilOnCancel(t *testing.T) {
	parent, cancelParent := context.WithCancel(context.Background())
	e, ctx, cancel := StartExecution(parent, Limits{MaxDuration: time.Minute})
	defer cancel()
	cancelParent()
	<-ctx.Done()
	if err := e.Termination(ctx); err != nil {
		t.Fatalf("用户取消不应视为超限: %v", err)
	}
}

func TestSubAgentLLMDoesNotCountMainSteps(t *testing.T) {
	exec, _, cancel := StartExecution(context.Background(), Limits{MaxSteps: 2})
	defer cancel()

	// 子 Agent 的模型调用只累计用量，不应触发主 Agent 的步骤上限。
	for i := 0; i < 5; i++ {
		exec.AddSubAgentLLM(nil, 0, 0)
	}
	if err := exec.StopError(); err != nil {
		t.Fatalf("子 Agent 调用不应触发主步骤上限: %v", err)
	}
	if got := exec.Snapshot().Steps; got != 0 {
		t.Fatalf("子 Agent 调用不应增加主步骤计数: %d", got)
	}

	exec.AddLLM(nil, 0, 0)
	exec.AddLLM(nil, 0, 0)
	if err := exec.StopError(); err != nil {
		t.Fatalf("两次主调用应仍在软上限内: %v", err)
	}
	exec.AddLLM(nil, 0, 0)
	if err := exec.StopError(); err != nil {
		t.Fatalf("超过软上限不应终止: %v", err)
	}
	if exec.StepHint() == "" {
		t.Fatal("超过软上限应给出提示")
	}
}

func TestAppendStepHint(t *testing.T) {
	exec, _, cancel := StartExecution(context.Background(), Limits{MaxSteps: 1})
	defer cancel()
	ctx := withObsInfo(context.Background(), &obsInfo{Exec: exec})
	in := []*schema.Message{schema.UserMessage("hi")}

	if got := appendStepHint(ctx, in); len(got) != 1 {
		t.Fatalf("未到软上限不应追加: %d", len(got))
	}
	exec.AddLLM(nil, 0, 0) // 1 步，达到软上限
	got := appendStepHint(ctx, in)
	if len(got) != 2 || !strings.Contains(got[1].Content, "软上限") {
		t.Fatalf("应追加软上限提示: %+v", got)
	}

	subCtx := withObsInfo(context.Background(), &obsInfo{Exec: exec, SubAgent: true})
	if got := appendStepHint(subCtx, in); len(got) != 1 {
		t.Fatalf("子 Agent 不应追加提示: %d", len(got))
	}
}
