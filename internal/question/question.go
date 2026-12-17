// Package question 向用户提问的管理器：Agent 通过 ask_user 工具发起提问并阻塞等待，
// 原生 UI 展示提问卡片并通过 Service.Answer 提交答案。
package question

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"

	"ai-dog-agent/internal/approval"
	"ai-dog-agent/internal/eventbus"
)

// ErrCancelled 提问被取消（会话被中断或删除）。
var ErrCancelled = errors.New("提问已取消")

// Option 是提问的一个可选项。
type Option struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
}

// Answer 是用户的回答：选中的选项索引与其他自由文本。
type Answer struct {
	Chosen []int  `json:"chosen,omitempty"`
	Other  string `json:"other,omitempty"`
}

type pendingReq struct {
	req    eventbus.QuestionRequestData
	result chan Answer
}

// Manager 提问管理器。
type Manager struct {
	bus     *eventbus.Bus
	mu      sync.Mutex
	pending map[string]*pendingReq
}

// New 创建提问管理器。
func New(bus *eventbus.Bus) *Manager {
	return &Manager{bus: bus, pending: make(map[string]*pendingReq)}
}

// Ask 向用户提问并阻塞等待回答；ctx 取消时会撤下 pending 并返回 ctx.Err()。
func (m *Manager) Ask(ctx context.Context, sessionID, question string, options []Option, multi bool) (Answer, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	id := uuid.NewString()
	opts := make([]eventbus.QuestionOptionData, 0, len(options))
	for _, o := range options {
		opts = append(opts, eventbus.QuestionOptionData{Label: o.Label, Description: o.Description})
	}
	pr := &pendingReq{result: make(chan Answer, 1)}
	pr.req = eventbus.QuestionRequestData{
		ID: id, SessionID: sessionID, AgentID: approval.AgentIDFromContext(ctx),
		Question: question, Options: opts, Multi: multi,
	}
	m.mu.Lock()
	m.pending[id] = pr
	m.mu.Unlock()
	if m.bus != nil {
		m.bus.Emit(eventbus.Event{Type: eventbus.EvQuestionRequest, SessionID: sessionID, Data: pr.req})
	}

	var ans Answer
	select {
	case ans = <-pr.result:
	case <-ctx.Done():
		m.mu.Lock()
		delete(m.pending, id)
		m.mu.Unlock()
		if m.bus != nil {
			m.bus.Emit(eventbus.Event{Type: eventbus.EvQuestionAnswered, SessionID: sessionID,
				Data: eventbus.QuestionAnsweredData{ID: id}})
		}
		return Answer{}, ctx.Err()
	}
	m.mu.Lock()
	delete(m.pending, id)
	m.mu.Unlock()
	if m.bus != nil {
		m.bus.Emit(eventbus.Event{Type: eventbus.EvQuestionAnswered, SessionID: sessionID,
			Data: eventbus.QuestionAnsweredData{ID: id, Chosen: ans.Chosen, Other: ans.Other}})
	}
	return ans, nil
}

// Answer 提交用户对某次提问的回答（界面服务调用）。
func (m *Manager) Answer(id string, chosen []int, other string) error {
	m.mu.Lock()
	pr, ok := m.pending[id]
	m.mu.Unlock()
	if !ok {
		return fmt.Errorf("提问不存在或已处理: %s", id)
	}
	pr.result <- Answer{Chosen: append([]int(nil), chosen...), Other: other}
	return nil
}

// ListPending 返回全部待回答提问。
func (m *Manager) ListPending() []eventbus.QuestionRequestData {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := make([]eventbus.QuestionRequestData, 0, len(m.pending))
	for _, pr := range m.pending {
		list = append(list, pr.req)
	}
	return list
}

// CancelSession 撤销某会话的全部待回答提问（会话被删除/中断时调用）。
func (m *Manager) CancelSession(sessionID string) {
	m.mu.Lock()
	targets := make([]*pendingReq, 0, len(m.pending))
	for _, pr := range m.pending {
		if pr.req.SessionID == sessionID {
			targets = append(targets, pr)
		}
	}
	m.mu.Unlock()
	for _, pr := range targets {
		select {
		case pr.result <- Answer{}:
		default: // 已有回答在队列中，无需重复
		}
	}
}
