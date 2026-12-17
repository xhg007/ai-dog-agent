// Package eventbus 将 Agent 执行事件推送到前端（原生 UI 订阅），后续同时落库。
package eventbus

import (
	"sync"
)

// 事件类型常量（前端按 type 分发渲染）。
const (
	EvChatStarted = "chat_started"
	EvChatDelta   = "chat_delta"
	EvChatDone    = "chat_done"
	EvChatError   = "chat_error"
	EvToolResult  = "tool_result"

	EvApprovalRequest = "approval_request" // 审批请求（前端弹审批卡片）
	EvApprovalDecided = "approval_decided" // 审批已决策（前端移除卡片）

	// M5 生产化事件（FR-5.1），同时落库 task_events 表
	EvTaskState         = "task_state"         // 任务状态流转（运行/完成/失败/中断）
	EvToolCall          = "tool_call"          // 工具调用开始（含参数摘要）
	EvLLMUsage          = "llm_usage"          // LLM 调用用量与成本
	EvModelFallback     = "model_fallback"     // 模型故障切换
	EvAgentMessage      = "agent_message"      // Agent 私聊消息
	EvAgentSmith        = "agent_smith"        // agent-smith 优化事件
	EvContextCompressed = "context_compressed" // 上下文压缩事件
	EvPlanUpdate        = "plan_update"        // 执行计划更新（update_plan 工具）
	EvQuestionRequest   = "question_request"   // 向用户提问（前端弹提问卡片）
	EvQuestionAnswered  = "question_answered"  // 提问已回答（前端移除卡片）
)

// TaskStateData 任务状态载荷（由 task.Manager 的状态迁移统一发出并落库 task_events）。
type TaskStateData struct {
	TaskID string `json:"taskId"`
	Status string `json:"status"` // store.Status*：pending/ready/assigned/running/blocked/review/rejected/completed/cancelled/failed
	Title  string `json:"title,omitempty"`
	Error  string `json:"error,omitempty"`
}

// EventName 事件命名空间常量（原生 UI 事件适配层按它分发）。
const EventName = "agent:event"

// Event 推送到前端的统一事件结构。
type Event struct {
	Type      string `json:"type"`
	SessionID string `json:"sessionId"`
	Data      any    `json:"data"`
}

// ChatStartedData 开始载荷：Agent 唯一 ID 与所用模型。
type ChatStartedData struct {
	AgentID string `json:"agentId"`
	Model   string `json:"model"`
}

// ChatDeltaData 流式增量。
type ChatDeltaData struct {
	Delta string `json:"delta"`
}

// ToolResultData 工具执行结果载荷。
type ToolResultData struct {
	Tool    string `json:"tool"`
	Content string `json:"content"`
}

// ChatDoneData 完成载荷：完整回复 + Token 用量。
type ChatDoneData struct {
	Content          string `json:"content"`
	PromptTokens     int64  `json:"promptTokens"`
	CompletionTokens int64  `json:"completionTokens"`
	TotalTokens      int64  `json:"totalTokens"`
}

// ToolCallData 工具调用开始载荷（TaskID 关联任务；Args 为 JSON 摘要）。
type ToolCallData struct {
	TaskID  string `json:"taskId,omitempty"`
	AgentID string `json:"agentId,omitempty"`
	Tool    string `json:"tool"`
	Args    string `json:"args,omitempty"`
}

// LLMUsageData LLM 调用用量与成本载荷（FR-5.4）。
// Model 为显示名，ModelID 为实际调用模型配置 ID（Agent 独立模型时用于对账）。
type LLMUsageData struct {
	TaskID       string  `json:"taskId,omitempty"`
	AgentID      string  `json:"agentId,omitempty"`
	Model        string  `json:"model"`
	ModelID      string  `json:"modelId,omitempty"`
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	CostIn       float64 `json:"costIn"`  // 元
	CostOut      float64 `json:"costOut"` // 元
}

// ModelFallbackData 模型故障切换载荷（FR-5.6）。
type ModelFallbackData struct {
	AgentID string `json:"agentId,omitempty"`
	From    string `json:"from"`
	To      string `json:"to"`
	Reason  string `json:"reason"`
}

// AgentMessageData Agent 私聊消息载荷（事件流展示来源/目标与结果）。
type AgentMessageData struct {
	From     string `json:"from"`
	FromName string `json:"fromName,omitempty"`
	To       string `json:"to"`
	ToName   string `json:"toName,omitempty"`
	Content  string `json:"content"` // 请求内容
	Reply    string `json:"reply,omitempty"`
	Depth    int    `json:"depth"`
	Error    string `json:"error,omitempty"`
}

// AgentSmithData agent-smith 运行事件载荷。
type AgentSmithData struct {
	TaskID string `json:"taskId,omitempty"`
	Phase  string `json:"phase"` // started/applied/rejected/skipped/failed
	Name   string `json:"name,omitempty"`
	Reason string `json:"reason,omitempty"`
	Error  string `json:"error,omitempty"`
}

// ContextCompressedData 上下文压缩事件载荷。
type ContextCompressedData struct {
	AgentID      string `json:"agentId"`
	BeforeTokens int    `json:"beforeTokens"`
	AfterTokens  int    `json:"afterTokens"`
	Strategy     string `json:"strategy"` // summary | truncate
	Summarized   int    `json:"summarized,omitempty"`
}

// PlanStepData 计划中的一步：标题与状态（pending / in_progress / done）。
type PlanStepData struct {
	Title  string `json:"title"`
	Status string `json:"status"`
}

// PlanUpdateData 执行计划更新事件载荷（由 update_plan 工具发出）。
type PlanUpdateData struct {
	Title string         `json:"title,omitempty"`
	Steps []PlanStepData `json:"steps"`
}

// QuestionOptionData 提问的一个可选项。
type QuestionOptionData struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// QuestionRequestData 向用户提问事件载荷。
type QuestionRequestData struct {
	ID        string               `json:"id"`
	SessionID string               `json:"sessionId,omitempty"`
	AgentID   string               `json:"agentId,omitempty"`
	Question  string               `json:"question"`
	Options   []QuestionOptionData `json:"options,omitempty"`
	Multi     bool                 `json:"multi,omitempty"`
}

// QuestionAnsweredData 提问回答事件载荷。
type QuestionAnsweredData struct {
	ID     string `json:"id"`
	Chosen []int  `json:"chosen,omitempty"`
	Other  string `json:"other,omitempty"`
}

// ApprovalRequestData 审批请求载荷。
type ApprovalRequestData struct {
	ID        string `json:"id"`
	SessionID string `json:"sessionId"`
	AgentID   string `json:"agentId,omitempty"` // 发起工具调用的 Agent（主/工作/smith）
	Tool      string `json:"tool"`
	Path      string `json:"path"`
	Preview   string `json:"preview"`
}

// ApprovalDecidedData 审批决策结果载荷。
type ApprovalDecidedData struct {
	ID       string `json:"id"`
	Approved bool   `json:"approved"`
}

// Bus 事件总线：推送事件给前端接收器，同时支持进程内订阅（供测试与内部模块）。
type Bus struct {
	mu   sync.Mutex
	subs map[int]chan Event
	next int
	sink func(Event)
}

// New 创建总线。
func New() *Bus { return &Bus{subs: make(map[int]chan Event)} }

// SetSink 设置前端事件接收器（原生 UI 适配层注入）。
// 接收器在 Emit 的调用方 goroutine 中执行，需自行把更新投递到主线程。
func (b *Bus) SetSink(fn func(Event)) {
	b.mu.Lock()
	b.sink = fn
	b.mu.Unlock()
}

// Subscribe 订阅进程内事件，返回只读通道与取消函数。
func (b *Bus) Subscribe() (<-chan Event, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()
	id := b.next
	b.next++
	ch := make(chan Event, 64)
	b.subs[id] = ch
	return ch, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if _, ok := b.subs[id]; ok {
			delete(b.subs, id)
			close(ch)
		}
	}
}

// notify 分发给进程内订阅者（缓冲满则丢弃，不阻塞业务）。
func (b *Bus) notify(ev Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, ch := range b.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Emit 推送事件到前端接收器与进程内订阅者。
func (b *Bus) Emit(ev Event) {
	b.notify(ev)
	b.mu.Lock()
	sink := b.sink
	b.mu.Unlock()
	if sink != nil {
		sink(ev)
	}
}
