package agent

// 预算软提示：步骤/工具调用接近上限时不立即终止执行，
// 而是在下一次模型输入末尾追加提示，引导 Agent 收敛；硬上限仍由 Execution 终止。

import (
	"context"
	"strings"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// withStepBudgetHint 包装主 Agent 模型：每次调用前检查步骤/工具预算并追加提示。
func withStepBudgetHint(cm model.BaseChatModel) model.BaseChatModel {
	if cm == nil {
		return nil
	}
	return &stepHintModel{inner: cm}
}

// withToolCallingBudgetHint 包装 work agent 的模型链（ToolCallingChatModel），
// 保留 WithTools 能力并注入工具预算提示。
func withToolCallingBudgetHint(cm model.ToolCallingChatModel) model.ToolCallingChatModel {
	if cm == nil {
		return nil
	}
	return &stepHintToolModel{inner: cm}
}

type stepHintModel struct {
	inner model.BaseChatModel
}

func (m *stepHintModel) Generate(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return m.inner.Generate(ctx, appendStepHint(ctx, in), opts...)
}

func (m *stepHintModel) Stream(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return m.inner.Stream(ctx, appendStepHint(ctx, in), opts...)
}

type stepHintToolModel struct {
	inner model.ToolCallingChatModel
}

func (m *stepHintToolModel) Generate(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return m.inner.Generate(ctx, appendStepHint(ctx, in), opts...)
}

func (m *stepHintToolModel) Stream(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	return m.inner.Stream(ctx, appendStepHint(ctx, in), opts...)
}

func (m *stepHintToolModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	next, err := m.inner.WithTools(tools)
	if err != nil {
		return nil, err
	}
	return &stepHintToolModel{inner: next}, nil
}

// appendStepHint 在模型输入末尾追加预算软提示：
//   - 主 Agent：步骤软上限提示 + 工具调用预算提示；
//   - 子 Agent：仅其本次运行的独立工具预算提示（步骤由 ADK MaxIterations 约束）。
//
// 未启用执行计数或暂无提示时原样返回。
func appendStepHint(ctx context.Context, in []*schema.Message) []*schema.Message {
	oi := obsFromCtx(ctx)
	if oi == nil || oi.Exec == nil {
		return in
	}
	var hints []string
	if oi.SubAgent {
		if oi.Budget != nil {
			if h := oi.Budget.ToolHint(); h != "" {
				hints = append(hints, h)
			}
		}
	} else {
		if h := oi.Exec.StepHint(); h != "" {
			hints = append(hints, h)
		}
		if h := oi.Exec.ToolCallHint(); h != "" {
			hints = append(hints, h)
		}
	}
	if len(hints) == 0 {
		return in
	}
	out := make([]*schema.Message, 0, len(in)+1)
	out = append(out, in...)
	out = append(out, schema.UserMessage(strings.Join(hints, "\n")))
	return out
}
