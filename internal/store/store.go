// Package store 持久层：任务、任务事件、Token 用量、工具检查点（M5 FR-5.2/5.3/5.4）。
// 实现基于 DuckDB（单文件分析型库，聚合报表用 SQL 完成）。
package store

import "time"

// 任务状态机（设计文档 §3.11）。值保持小写以兼容旧数据与前端展示。
const (
	StatusPending   = "pending"   // 已创建，等待调度
	StatusReady     = "ready"     // 依赖/上下文就绪
	StatusAssigned  = "assigned"  // 已分配给某 Agent
	StatusRunning   = "running"   // 执行中
	StatusBlocked   = "blocked"   // 等待审批或外部输入
	StatusReview    = "review"    // 完成，待校验
	StatusRejected  = "rejected"  // 校验失败/被拒
	StatusCompleted = "completed" // 完成（终态）
	StatusCancelled = "cancelled" // 用户取消（终态）
	StatusFailed    = "failed"    // 不可重试失败（终态）

	// StatusInterrupted 旧版中断状态；读取时归一为 StatusCancelled。
	StatusInterrupted = "interrupted"
)

// NormalizeStatus 把旧状态映射到新状态机。
func NormalizeStatus(status string) string {
	if status == StatusInterrupted {
		return StatusCancelled
	}
	return status
}

// IsTerminal 是否为终态（旧 interrupted 也算终态）。
func IsTerminal(status string) bool {
	switch NormalizeStatus(status) {
	case StatusCompleted, StatusCancelled, StatusFailed:
		return true
	}
	return false
}

// Task 一次用户消息触发的执行轮次。
type Task struct {
	ID        string    `json:"id"`        // UUID，由调用方生成
	SessionID string    `json:"sessionId"` // 关联线程，前端跳转用
	Title     string    `json:"title"`
	Status    string    `json:"status"` // 见状态机常量
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	// FinishedAt 终态时间；运行中为 nil（JSON 省略，避免前端看到零值时间）。
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

// TaskEvent 任务事件流记录（task_events 表，FR-5.1 事件落库）。
type TaskEvent struct {
	ID        int64     `json:"id"`
	TaskID    string    `json:"taskId"`
	Type      string    `json:"type"`    // task_state/tool_call/tool_result/llm_usage/model_fallback/chat_error...
	Payload   string    `json:"payload"` // JSON 文本
	CreatedAt time.Time `json:"createdAt"`
}

// TokenUsage 一次 LLM 调用的用量与成本（token_usage 表，FR-5.4）。
type TokenUsage struct {
	ID           int64     `json:"id"`
	TaskID       string    `json:"taskId"`
	Model        string    `json:"model"`
	ModelID      string    `json:"modelId,omitempty"` // 实际调用模型配置 ID（agent 独立模型时对账用）
	InputTokens  int64     `json:"inputTokens"`
	OutputTokens int64     `json:"outputTokens"`
	CostIn       float64   `json:"costIn"`  // 元
	CostOut      float64   `json:"costOut"` // 元
	CreatedAt    time.Time `json:"createdAt"`
}

// Checkpoint 工具级检查点（checkpoints 表，FR-5.3 断点恢复）。
// phase=before 在工具执行前写（含 args + 消息快照）；phase=after 在执行后写（追加 result）。
type Checkpoint struct {
	ID         int64     `json:"id"`
	TaskID     string    `json:"taskId"`
	Seq        int64     `json:"seq"`   // 任务内递增序号
	Phase      string    `json:"phase"` // "before" / "after"
	ToolName   string    `json:"toolName"`
	ToolArgs   string    `json:"toolArgs"`   // JSON 文本
	ToolResult string    `json:"toolResult"` // JSON 文本（仅 after）
	Messages   string    `json:"messages"`   // 会话消息快照 JSON（仅 before 携带，供断点重建历史）
	CreatedAt  time.Time `json:"createdAt"`
}

// TaskDiff 任务级累计 diff（FR-4.4）：任务开始时记录 git 基线，
// 任务结束时写入从基线到当前工作区的累计 diff。
type TaskDiff struct {
	TaskID        string    `json:"taskId"`
	SessionID     string    `json:"sessionId"`
	BaseRef       string    `json:"baseRef"`       // 基线 commit（git stash create 或 HEAD）；空=非 git/unborn HEAD
	BaseUntracked string    `json:"baseUntracked"` // 基线时未跟踪文件（换行分隔的相对路径）
	Diff          string    `json:"diff"`          // 任务累计 diff；Finalized=false 时为空
	Finalized     bool      `json:"finalized"`     // 任务是否已结束并写入 diff
	CreatedAt     time.Time `json:"createdAt"`
}

// DailyUsageRow 日维度用量汇总（DailyUsage 聚合结果）。
type DailyUsageRow struct {
	Date         string  `json:"date"` // YYYY-MM-DD
	Calls        int64   `json:"calls"`
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	CostTotal    float64 `json:"costTotal"`
}

// Store 持久层接口（DuckDB 实现；写入建议经 AsyncWriter 异步化）。
type Store interface {
	CreateTask(t Task) error
	UpdateTaskStatus(id, status, errMsg string) error
	AppendTaskEvent(taskID, evType string, payload string) error
	AppendTokenUsage(u TokenUsage) error
	AppendCheckpoint(c Checkpoint) error
	// LastAfterCheckpoint 返回任务最后一个 after 检查点（无则返回 nil, nil）。
	LastAfterCheckpoint(taskID string) (*Checkpoint, error)
	// GetTask 返回单个任务（无则 ErrNoTask）。
	GetTask(id string) (*Task, error)
	// CheckpointBySeq 返回任务指定序号的检查点（无则 nil, nil）。
	CheckpointBySeq(taskID string, seq int64) (*Checkpoint, error)
	ListTasks(limit int) ([]Task, error)
	// TaskEvents 返回任务的事件流（按时间升序）。
	TaskEvents(taskID string, limit int) ([]TaskEvent, error)
	// DailyUsage 近 days 天按日聚合的用量报表（日期降序）。
	DailyUsage(days int) ([]DailyUsageRow, error)
	// SaveTaskBaseline 记录任务开始时的 git 基线（FR-4.4）；同 task_id 覆盖。
	SaveTaskBaseline(d TaskDiff) error
	// SetTaskDiff 写入任务结束时的累计 diff，并标记 finalized。
	SetTaskDiff(taskID, diff string) error
	// GetTaskDiff 返回任务的基线/累计 diff（无则零值, nil）。
	GetTaskDiff(taskID string) (TaskDiff, error)
	// LatestTaskDiff 返回会话最近一次已结束任务的累计 diff（无则零值, nil）。
	LatestTaskDiff(sessionID string) (TaskDiff, error)
	Close() error
}
