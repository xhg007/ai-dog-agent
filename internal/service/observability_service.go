// ObservabilityService Agent 协作观测台：
//   - OpenWindow 打开/聚焦独立的观测窗口（单例）；
//   - Snapshot 提供窗口打开时的初始快照。
//
// 实时数据走事件总线（原生 UI 事件层广播到所有窗口），本服务不维护第二份状态。

package service

import (
	"context"
	"errors"
	"time"

	"ai-dog-agent/internal/agent"
	"ai-dog-agent/internal/store"
	"ai-dog-agent/internal/task"
)

// ObservabilityService 观测台窗口与快照服务。
type ObservabilityService struct {
	chats      *agent.ChatService
	tasks      *task.Manager
	spans      *store.DuckDBStore
	openWindow func() error // 由原生 UI 层注入：打开或聚焦观测窗口
}

// NewObservabilityService 创建观测服务；tasks 可为 nil（无统计层时只返回会话与 Agent）。
func NewObservabilityService(chats *agent.ChatService, tasks *task.Manager, spans *store.DuckDBStore, openWindow func() error) *ObservabilityService {
	return &ObservabilityService{chats: chats, tasks: tasks, spans: spans, openWindow: openWindow}
}

// OpenWindow 打开 Agent 协作观测窗口；已存在则显示并聚焦。
func (o *ObservabilityService) OpenWindow() error {
	if o.openWindow != nil {
		return o.openWindow()
	}
	return errors.New("应用尚未就绪")
}

// ObservationSnapshot 观测窗口的初始快照（前端据此建立 Agent 节点与任务起点）。
type ObservationSnapshot struct {
	Sessions     []agent.SessionObservation `json:"sessions"`
	Agents       []agent.AgentObservation   `json:"agents"`
	Tasks        []store.Task               `json:"tasks"`
	RunningTasks map[string]string          `json:"runningTasks"` // sessionID -> taskID
	ServerTime   int64                      `json:"serverTime"`   // Unix 毫秒
}

// Snapshot 汇总当前会话、子 Agent 与最近任务。
func (o *ObservabilityService) Snapshot() (ObservationSnapshot, error) {
	sessions := o.chats.ObserveSessions()
	agents := o.chats.ObserveAgents()
	snap := ObservationSnapshot{
		Sessions:     sessions,
		Agents:       agents,
		Tasks:        []store.Task{},
		RunningTasks: buildRunningTasks(sessions),
		ServerTime:   time.Now().UnixMilli(),
	}
	if snap.Agents == nil {
		snap.Agents = []agent.AgentObservation{}
	}
	if o.tasks != nil {
		tasks, err := o.tasks.ListTasks(100)
		if err != nil {
			return ObservationSnapshot{}, err
		}
		if tasks != nil {
			snap.Tasks = tasks
		}
	}
	return snap, nil
}

// ListTraces 返回最近 limit 个 trace 汇总（DuckDB 追踪视图）。
func (o *ObservabilityService) ListTraces(limit int) ([]store.TraceSummary, error) {
	if o.spans == nil {
		return []store.TraceSummary{}, nil
	}
	return o.spans.ListTraces(context.Background(), limit)
}

// TraceSpans 返回指定 trace 的全部 span（按开始时间升序）。
func (o *ObservabilityService) TraceSpans(traceID string) ([]store.SpanRow, error) {
	if o.spans == nil {
		return []store.SpanRow{}, nil
	}
	return o.spans.TraceSpans(context.Background(), traceID)
}

// buildRunningTasks 提取会话 → 运行中任务 ID；空任务 ID 不进入映射。
func buildRunningTasks(sessions []agent.SessionObservation) map[string]string {
	out := make(map[string]string, len(sessions))
	for _, s := range sessions {
		if s.CurrentTaskID != "" {
			out[s.ID] = s.CurrentTaskID
		}
	}
	return out
}
