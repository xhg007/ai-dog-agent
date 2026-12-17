package service

import (
	"ai-dog-agent/internal/eventbus"
	"ai-dog-agent/internal/question"
)

// QuestionService 提问服务：前端提问卡片提交答案。
type QuestionService struct {
	mgr *question.Manager
}

// NewQuestionService 创建提问服务。
func NewQuestionService(mgr *question.Manager) *QuestionService {
	return &QuestionService{mgr: mgr}
}

// ListPending 返回当前全部待回答的提问。
func (s *QuestionService) ListPending() []eventbus.QuestionRequestData {
	return s.mgr.ListPending()
}

// Answer 提交提问的回答：chosen 为选中的选项索引，other 为补充文本。
func (s *QuestionService) Answer(id string, chosen []int, other string) error {
	return s.mgr.Answer(id, chosen, other)
}
