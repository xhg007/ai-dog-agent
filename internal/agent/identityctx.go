package agent

// work agent 运行身份注入：
//   - approval.WithAgentID：工具调用审批请求显示发起 Agent；
//   - obsInfo.AgentID/Model：tool_call 事件与 LLM 用量按实际 Agent/模型归因。

import (
	"context"
	"sync"

	"github.com/cloudwego/eino/adk"

	"ai-dog-agent/internal/approval"
	"ai-dog-agent/internal/config"
	"ai-dog-agent/internal/llm"
)

// withAgentIdentity 为 work agent 运行上下文注入 AgentID、实际模型信息，
// 以及本次运行的独立工具调用预算与去重缓存。
func withAgentIdentity(ctx context.Context, agentID string, mc config.ModelConfig, limits *Limits) context.Context {
	// 子 Agent 与主 Agent 可能共用同一个 tap 包装模型（内置 explorer）：
	// 清除流式旁路，避免子 Agent 的推理文本以 chat_delta 混入主回复气泡。
	ctx = llm.WithoutTap(ctx)
	ctx = approval.WithAgentID(ctx, agentID)
	if oi := obsFromCtx(ctx); oi != nil {
		cp := *oi
		cp.AgentID = agentID
		cp.SubAgent = true
		cp.Guard = newToolCallGuard()
		if limits != nil {
			cp.Budget = newAgentBudget(*limits)
		}
		if mc.ID != "" {
			cp.ModelID = mc.ID
			cp.ModelName = mc.Name
			cp.PriceIn = mc.PriceIn
			cp.PriceOut = mc.PriceOut
		}
		ctx = withObsInfo(ctx, &cp)
	}
	return ctx
}

// agentWithIdentity 包装 adk.Agent，在 Run 时注入身份。
// 用于 dispatch/explorer：其内部工具调用与审批请求归属对应子 Agent。
type agentWithIdentity struct {
	adk.Agent
	agentID string
	model   config.ModelConfig
	// limits 子 Agent 自身的执行上限（工具调用按此单独约束）；nil 时使用主上限。
	limits *Limits
	// lock 与私聊共享（Session.mu）：同一 Agent 的 dispatch 与私聊串行执行，
	// 避免两份运行同时改动同一上下文/工具状态。explorer 等不注册会话的 Agent 为 nil。
	lock *sync.Mutex
}

func (a *agentWithIdentity) Run(ctx context.Context, input *adk.AgentInput,
	opts ...adk.AgentRunOption) *adk.AsyncIterator[*adk.AgentEvent] {
	ctx = withAgentIdentity(ctx, a.agentID, a.model, a.limits)
	if a.lock == nil {
		return a.Agent.Run(ctx, input, opts...)
	}
	// 锁必须覆盖整个事件流：Run 返回 iterator 时 Agent 尚未真正执行，
	// 因此加锁后把事件转发到新 iterator，在转发 goroutine 结束时解锁。
	a.lock.Lock()
	inner := a.Agent.Run(ctx, input, opts...)
	out, gen := adk.NewAsyncIteratorPair[*adk.AgentEvent]()
	go func() {
		defer func() {
			a.lock.Unlock()
			gen.Close()
		}()
		for {
			ev, ok := inner.Next()
			if !ok {
				return
			}
			gen.Send(ev)
		}
	}()
	return out
}
