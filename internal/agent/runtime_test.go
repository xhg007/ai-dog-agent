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
	for range 5 {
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

func TestExecutionToolCallHint(t *testing.T) {
	e, _, cancel := StartExecution(context.Background(), Limits{
		MaxSteps: 10, MaxTokens: 1_000_000, MaxToolCalls: 10, MaxCost: 0, MaxDuration: time.Minute,
	})
	defer cancel()

	for range 5 {
		e.AddToolCall()
	}
	if hint := e.ToolCallHint(); hint != "" {
		t.Fatalf("未到 60%% 不应提示: %q", hint)
	}
	e.AddToolCall() // 6/10 = 60%
	hint := e.ToolCallHint()
	if !strings.Contains(hint, "6/10") || !strings.Contains(hint, "剩余 4 次") {
		t.Fatalf("60%% 应提示剩余预算: %q", hint)
	}
	if again := e.ToolCallHint(); again != "" {
		t.Fatalf("同一阶段不应重复提示: %q", again)
	}
	for range 3 {
		e.AddToolCall()
	}
	hint = e.ToolCallHint() // 9/10 >= 85%
	if !strings.Contains(hint, "9/10") || !strings.Contains(hint, "仅剩 1 次") {
		t.Fatalf("85%% 应给出最后警告: %q", hint)
	}
	if e.StopError() != nil {
		t.Fatalf("提示不应终止执行: %v", e.StopError())
	}
}

// TestSubAgentToolBudget 子 Agent 工具调用按自身预算单独计数并终止，
// 不占用主 Agent 的 MaxToolCalls。
func TestSubAgentToolBudget(t *testing.T) {
	exec, _, cancel := StartExecution(context.Background(), Limits{
		MaxSteps: 10, MaxTokens: 1_000_000, MaxToolCalls: 40, MaxCost: 0, MaxDuration: time.Minute,
	})
	defer cancel()
	budget := newAgentBudget(Limits{MaxToolCalls: 2})

	exec.AddSubAgentToolCall("explorer", budget)
	exec.AddSubAgentToolCall("explorer", budget)
	if err := exec.StopError(); err != nil {
		t.Fatalf("未超预算不应终止: %v", err)
	}
	exec.AddSubAgentToolCall("explorer", budget)
	err := exec.StopError()
	if !errors.Is(err, ErrMaxToolCalls) {
		t.Fatalf("应触发 ErrMaxToolCalls: %v", err)
	}
	var le *LimitError
	if !errors.As(err, &le) || le.Agent != "explorer" || le.Limit != 2 || le.Used != 3 {
		t.Fatalf("LimitError 应带子 Agent 标识与用量: %+v", le)
	}
	if got := exec.Snapshot().ToolCalls; got != 0 {
		t.Fatalf("子 Agent 工具调用不应计入主 Agent 计数: %d", got)
	}
}

// TestAppendBudgetHintSubAgent 子 Agent 的工具预算提示随模型输入注入。
func TestAppendBudgetHintSubAgent(t *testing.T) {
	exec, _, cancel := StartExecution(context.Background(), Limits{MaxToolCalls: 40})
	defer cancel()
	budget := newAgentBudget(Limits{MaxToolCalls: 5})
	subCtx := withObsInfo(context.Background(), &obsInfo{Exec: exec, SubAgent: true, Budget: budget})
	in := []*schema.Message{schema.UserMessage("hi")}

	for range 3 {
		exec.AddSubAgentToolCall("explorer", budget)
	}
	got := appendStepHint(subCtx, in)
	if len(got) != 2 || !strings.Contains(got[1].Content, "3/5") {
		t.Fatalf("子 Agent 应追加工具预算提示: %+v", got)
	}
}

func TestLimitErrorFormat(t *testing.T) {
	err := &LimitError{Kind: LimitToolCalls, Limit: 30, Used: 31, Sentinel: ErrMaxToolCalls}
	if got, want := err.Error(), "超过最大工具调用次数（上限 30，已用 31）"; got != want {
		t.Fatalf("计数类上限应显示整数: got %q, want %q", got, want)
	}
	sub := &LimitError{Kind: LimitToolCalls, Limit: 30, Used: 31, Sentinel: ErrMaxToolCalls, Agent: "explorer"}
	if got := sub.Error(); !strings.HasPrefix(got, "子 Agent explorer ") {
		t.Fatalf("子 Agent 超限应带 agent_id: %q", got)
	}
	cost := &LimitError{Kind: LimitCost, Limit: 1.5, Used: 1.75, Sentinel: ErrBudgetExceeded}
	if got := cost.Error(); !strings.Contains(got, "上限 1.50，已用 1.75") {
		t.Fatalf("成本上限保留两位小数: %q", got)
	}
}
