package service

import (
	"ai-dog-agent/internal/store"
	"ai-dog-agent/internal/task"
)

// TaskService 任务查询与统计 RPC（M5 FR-5.2/5.4，原生 UI 任务面板与用量页）。
// 返回具体类型而非 any，让界面层直接使用强类型。
type TaskService struct {
	tasks *task.Manager
}

// NewTaskService 创建任务服务。
func NewTaskService(m *task.Manager) *TaskService { return &TaskService{tasks: m} }

// ListTasks 最近任务列表（created_at 降序）。
func (t *TaskService) ListTasks(limit int) ([]store.Task, error) {
	if limit <= 0 {
		limit = 50
	}
	return t.tasks.ListTasks(limit)
}

// GetTaskEvents 任务事件流（升序）。
func (t *TaskService) GetTaskEvents(taskID string, limit int) ([]store.TaskEvent, error) {
	if limit <= 0 {
		limit = 500
	}
	return t.tasks.TaskEvents(taskID, limit)
}

// GetDailyUsage 近 days 天按日聚合的 Token 用量与成本报表。
func (t *TaskService) GetDailyUsage(days int) ([]store.DailyUsageRow, error) {
	if days <= 0 {
		days = 30
	}
	return t.tasks.DailyUsage(days)
}

// GetTaskDiff 返回指定任务的基线与累计 diff（无记录时 TaskID 为空）。
func (t *TaskService) GetTaskDiff(taskID string) (store.TaskDiff, error) {
	if taskID == "" {
		return store.TaskDiff{}, nil
	}
	return t.tasks.GetTaskDiff(taskID)
}

// LatestTaskDiff 返回会话最近一次已结束任务的累计 diff（FR-4.4）。
// 无记录时返回零值（TaskID 为空），前端据此显示空状态。
func (t *TaskService) LatestTaskDiff(sessionID string) (store.TaskDiff, error) {
	if sessionID == "" {
		return store.TaskDiff{}, nil
	}
	return t.tasks.LatestTaskDiff(sessionID)
}
