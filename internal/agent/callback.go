package agent

// 全局 eino callbacks.Handler（M5 FR-5.1/5.3/5.4）：
// - ChatModel 节点结束：采集 TokenUsage → token_usage 落库 + llm_usage 事件（按调用粒度）
// - Tool 节点前后：before/after checkpoint 落库 + tool_call 事件
// 通过 callbacks.AppendGlobalHandlers 在服务装配时注册一次（非线程安全，仅启动期）。

import (
	"context"
	"log/slog"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/cloudwego/eino/callbacks"
	"github.com/cloudwego/eino/components"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"ai-dog-agent/internal/eventbus"
	"ai-dog-agent/internal/store"
	"ai-dog-agent/internal/task"
)

// obsInfo 经 ctx 从 ChatService 传递到 handler：会话/任务标识 + 消息快照。
type obsInfo struct {
	SessionID string
	TaskID    string
	Snapshot  string // runTurn 初始消息历史 JSON（checkpoint 用）

	// 实际调用模型信息（work agent 可能使用独立模型）；
	// 为空时 recordModelUsage 回退全局激活模型单价。
	AgentID   string
	ModelID   string
	ModelName string
	PriceIn   float64
	PriceOut  float64

	// Exec 本次执行的资源计数器（步骤/工具/Token/成本上限）；nil 时不限流。
	Exec *Execution

	// SubAgent 当前回调来自子 Agent（explorer/work agent）：只累计 token/成本，
	// 不计入主 Agent 的步骤上限（子 Agent 的迭代由各自 ADK MaxIterations 限制）。
	SubAgent bool

	// Budget 子 Agent 本次运行的独立工具调用预算；主 Agent 为 nil（使用 Exec 上限）。
	Budget *AgentBudget

	// Guard 本次运行的只读工具结果缓存（去重）；nil 时不去重。
	Guard *toolCallGuard

	// Usage 等待流式 usage 采集完成：runTurn 在终止判定前等待，
	// 保证最后一次模型调用的 token 能触发当轮预算超限。
	Usage *asyncWaiter
}

type obsKey struct{}

func withObsInfo(ctx context.Context, oi *obsInfo) context.Context {
	return context.WithValue(ctx, obsKey{}, oi)
}

func obsFromCtx(ctx context.Context) *obsInfo {
	oi, _ := ctx.Value(obsKey{}).(*obsInfo)
	return oi
}

// PriceFunc 查询当前激活模型的名称与单价（元/1M tokens）。
type PriceFunc func() (model string, priceIn, priceOut float64)

// obsPriceFn 由 RegisterObsHandler 注入，handler 在 LLM 调用结束时查询。
var obsPriceFn atomic.Value // PriceFunc

// RegisterObsHandler 注册全局观测 handler（应用启动时调用一次；非线程安全）。
func RegisterObsHandler(tasks *task.Manager, price PriceFunc) {
	if price != nil {
		obsPriceFn.Store(price)
	}
	callbacks.AppendGlobalHandlers(newObsHandler(tasks))
	slog.Info("已注册 eino 全局观测 handler")
}

func newObsHandler(tasks *task.Manager) callbacks.Handler {
	b := callbacks.NewHandlerBuilder()
	// 未启用 tracing 时 tracer.Start 返回 noop span，End/SetAttributes 均为空操作。
	tracer := otel.Tracer("ai-dog-agent")

	// ---- OnEnd：ChatModel（非流式 usage 采集）与 Tool（after checkpoint）共用一个 fn
	//（HandlerBuilder 的 OnEndFn 后设覆盖先设，必须合并）----
	b.OnEndFn(func(ctx context.Context, info *callbacks.RunInfo, output callbacks.CallbackOutput) context.Context {
		if info == nil {
			return ctx
		}
		span := spanFromCtx(ctx)
		switch info.Component {
		case components.ComponentOfChatModel:
			if mo := model.ConvCallbackOutput(output); mo != nil {
				oi := obsFromCtx(ctx)
				if oi != nil && oi.Exec != nil {
					if oi.SubAgent {
						oi.Exec.AddSubAgentLLM(mo.TokenUsage, oi.PriceIn, oi.PriceOut)
					} else {
						oi.Exec.AddLLM(mo.TokenUsage, oi.PriceIn, oi.PriceOut)
					}
				}
				if span != nil && mo.TokenUsage != nil {
					span.SetAttributes(
						attribute.Int64("gen_ai.usage.input_tokens", int64(mo.TokenUsage.PromptTokens)),
						attribute.Int64("gen_ai.usage.output_tokens", int64(mo.TokenUsage.CompletionTokens)),
					)
				}
				recordModelUsage(tasks, oi, info, mo.TokenUsage)
			}
		case components.ComponentOfTool:
			oi := obsFromCtx(ctx)
			result := ""
			if tout := tool.ConvCallbackOutput(output); tout != nil {
				result = tout.Response
			}
			if span != nil {
				span.SetAttributes(attribute.String("tool.result", truncateAttr(result, 2048)))
			}
			if oi != nil && tasks != nil && oi.TaskID != "" {
				seq := tasks.NextCheckpointSeq(oi.TaskID)
				tasks.AppendCheckpoint(store.Checkpoint{
					TaskID: oi.TaskID, Seq: seq, Phase: "after",
					ToolName: info.Name, ToolResult: result,
				})
			}
		}
		if span != nil {
			span.End()
		}
		return ctx
	})

	// ---- ChatModel：流式结束 ----
	// 框架为每个 handler 复制独立流副本（inject.go OnWithStreamHandle），
	// 但该回调是同步调用的：在这里循环读到 EOF 会把模型 Stream() 阻塞到生成结束，
	// 导致下游（tap/ADK）只能一次性拿到全部 token。因此改为异步消费副本：
	// handler 立即返回，流式链路保持实时；usage 在副本读完后补记。
	b.OnEndWithStreamOutputFn(func(ctx context.Context, info *callbacks.RunInfo,
		output *schema.StreamReader[callbacks.CallbackOutput]) context.Context {
		if info == nil || info.Component != components.ComponentOfChatModel {
			return ctx
		}
		oi := obsFromCtx(ctx)
		span := spanFromCtx(ctx)
		var waiter *asyncWaiter
		if oi != nil {
			waiter = oi.Usage
		}
		// Add 必须在启动 goroutine 前完成：runTurn 的 Wait 不能漏掉本次采集
		if waiter != nil {
			waiter.Add()
		}
		go func() {
			defer output.Close()
			if waiter != nil {
				defer waiter.Done()
			}
			var usage *model.TokenUsage
			for {
				chunk, err := output.Recv()
				if err != nil {
					break // EOF 或错误：以最后拿到的 usage 为准
				}
				if mo := model.ConvCallbackOutput(chunk); mo != nil && mo.TokenUsage != nil {
					usage = mo.TokenUsage
				}
			}
			if oi != nil && oi.Exec != nil {
				if oi.SubAgent {
					oi.Exec.AddSubAgentLLM(usage, oi.PriceIn, oi.PriceOut)
				} else {
					oi.Exec.AddLLM(usage, oi.PriceIn, oi.PriceOut)
				}
			}
			if span != nil {
				if usage != nil {
					span.SetAttributes(
						attribute.Int64("gen_ai.usage.input_tokens", int64(usage.PromptTokens)),
						attribute.Int64("gen_ai.usage.output_tokens", int64(usage.CompletionTokens)),
					)
				}
				span.End()
			}
			recordModelUsage(tasks, oi, info, usage)
		}()
		return ctx
	})

	// ---- Tool：执行前（before checkpoint + tool_call 事件）----
	b.OnStartFn(func(ctx context.Context, info *callbacks.RunInfo, input callbacks.CallbackInput) context.Context {
		if info == nil {
			return ctx
		}
		oi := obsFromCtx(ctx)
		switch info.Component {
		case components.ComponentOfChatModel:
			attrs := []attribute.KeyValue{attribute.String("gen_ai.operation.name", "chat")}
			if oi != nil {
				attrs = append(attrs,
					attribute.String("gen_ai.request.model", oi.ModelName),
					attribute.String("ai.agent.id", oi.AgentID),
					attribute.String("ai.session.id", oi.SessionID),
					attribute.String("ai.task.id", oi.TaskID),
				)
			}
			sctx, span := tracer.Start(ctx, "chat", trace.WithAttributes(attrs...))
			return withSpan(sctx, span)

		case components.ComponentOfTool:
			if oi != nil && oi.Exec != nil {
				if oi.SubAgent {
					oi.Exec.AddSubAgentToolCall(oi.AgentID, oi.Budget)
				} else {
					oi.Exec.AddToolCall()
				}
			}
			tin := tool.ConvCallbackInput(input)
			args := ""
			if tin != nil {
				args = tin.ArgumentsInJSON
			}
			attrs := []attribute.KeyValue{
				attribute.String("gen_ai.operation.name", "tool"),
				attribute.String("tool.name", info.Name),
				attribute.String("tool.args", truncateAttr(args, 2048)),
			}
			if oi != nil {
				attrs = append(attrs,
					attribute.String("ai.agent.id", oi.AgentID),
					attribute.String("ai.session.id", oi.SessionID),
					attribute.String("ai.task.id", oi.TaskID),
				)
			}
			sctx, span := tracer.Start(ctx, "tool "+info.Name, trace.WithAttributes(attrs...))
			ctx = withSpan(sctx, span)

			if oi == nil || tasks == nil || oi.TaskID == "" {
				return ctx
			}
			seq := tasks.NextCheckpointSeq(oi.TaskID)
			tasks.Emit(oi.SessionID, oi.TaskID, eventbus.EvToolCall, eventbus.ToolCallData{
				TaskID: oi.TaskID, AgentID: oi.AgentID, Tool: info.Name, Args: args,
			})
			tasks.AppendCheckpoint(store.Checkpoint{
				TaskID: oi.TaskID, Seq: seq, Phase: "before",
				ToolName: info.Name, ToolArgs: args, Messages: oi.Snapshot,
			})
			return ctx
		}
		return ctx
	})

	return b.Build()
}

// recordModelUsage 记录一次 LLM 调用用量：成本按实际调用模型单价折算（元/1M tokens）。
// 优先使用 obsInfo 中的模型信息（work agent 独立模型），缺失时回退全局激活模型。
func recordModelUsage(tasks *task.Manager, oi *obsInfo, info *callbacks.RunInfo, usage *model.TokenUsage) {
	if tasks == nil || usage == nil || oi == nil || oi.TaskID == "" {
		return
	}
	modelID, modelName := oi.ModelID, oi.ModelName
	pIn, pOut := oi.PriceIn, oi.PriceOut
	if modelID == "" && modelName == "" {
		if fn, ok := obsPriceFn.Load().(PriceFunc); ok && fn != nil {
			modelName, pIn, pOut = fn()
		}
	}
	in, out := int64(usage.PromptTokens), int64(usage.CompletionTokens)
	data := eventbus.LLMUsageData{
		TaskID: oi.TaskID, AgentID: oi.AgentID, Model: modelName, ModelID: modelID,
		InputTokens: in, OutputTokens: out,
		CostIn:  float64(in) / 1e6 * pIn,
		CostOut: float64(out) / 1e6 * pOut,
	}
	tasks.Emit(oi.SessionID, oi.TaskID, eventbus.EvLLMUsage, data)
	tasks.AppendTokenUsage(store.TokenUsage{
		TaskID: oi.TaskID, Model: modelName, ModelID: modelID,
		InputTokens: in, OutputTokens: out,
		CostIn: data.CostIn, CostOut: data.CostOut,
		CreatedAt: time.Now(),
	})
}

type spanKey struct{}

// withSpan 把本组件创建的 span 存入 ctx，供 OnEnd 精确结束（避免误结束父 span）。
func withSpan(ctx context.Context, s trace.Span) context.Context {
	return context.WithValue(ctx, spanKey{}, s)
}

// spanFromCtx 取回本组件在 OnStart 创建的 span；未创建时返回 nil。
func spanFromCtx(ctx context.Context) trace.Span {
	s, _ := ctx.Value(spanKey{}).(trace.Span)
	return s
}

// truncateAttr 截断 span 属性值（避免超大参数/结果进入 tracing 后端）。
func truncateAttr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}
