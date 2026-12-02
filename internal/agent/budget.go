package agent

// 步骤软上限提示：超过 Limits.MaxSteps 后不立即终止执行，
// 而是在下一次模型输入末尾追加一条提示，引导 Agent 收敛步骤。
// 硬上限（2× 软上限，至少 +10）仍由 Execution 终止，避免失控。

import (
	"context"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// withStepBudgetHint 包装主 Agent 模型：每次调用前检查步骤预算并追加提示。
func withStepBudgetHint(cm model.BaseChatModel) model.BaseChatModel {
	if cm == nil {
		return nil
	}
	return &stepHintModel{inner: cm}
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

// appendStepHint 在主 Agent 的模型输入末尾追加软上限提示；
// 子 Agent 或未启用执行计数时原样返回。
func appendStepHint(ctx context.Context, in []*schema.Message) []*schema.Message {
	oi := obsFromCtx(ctx)
	if oi == nil || oi.Exec == nil || oi.SubAgent {
		return in
	}
	hint := oi.Exec.StepHint()
	if hint == "" {
		return in
	}
	out := make([]*schema.Message, 0, len(in)+1)
	out = append(out, in...)
	out = append(out, schema.UserMessage(hint))
	return out
}
