package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"ai-dog-agent/internal/question"
)

func TestAskUserToolRoundTrip(t *testing.T) {
	mgr := question.New(nil)
	tl, err := AskUserTool(mgr, "s1")
	if err != nil {
		t.Fatalf("AskUserTool: %v", err)
	}
	done := make(chan string, 1)
	go func() {
		out, _ := invokeTool(t, tl, `{"question":"选哪个？","options":[{"label":"方案A"},{"label":"方案B","description":"更稳"}]}`)
		done <- out
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(mgr.ListPending()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("timeout waiting pending")
		}
		time.Sleep(5 * time.Millisecond)
	}
	req := mgr.ListPending()[0]
	if req.Question != "选哪个？" || len(req.Options) != 2 {
		t.Fatalf("request = %+v", req)
	}
	if err := mgr.Answer(req.ID, []int{1}, "补充一句"); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	select {
	case out := <-done:
		if !strings.Contains(out, "用户选择：方案B") || !strings.Contains(out, "用户补充：补充一句") {
			t.Fatalf("out = %q", out)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting tool result")
	}
}

func TestAskUserToolCancelled(t *testing.T) {
	mgr := question.New(nil)
	tl, err := AskUserTool(mgr, "s1")
	if err != nil {
		t.Fatalf("AskUserTool: %v", err)
	}
	done := make(chan string, 1)
	go func() {
		out, _ := invokeTool(t, tl, `{"question":"选哪个？"}`)
		done <- out
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(mgr.ListPending()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("timeout waiting pending")
		}
		time.Sleep(5 * time.Millisecond)
	}
	mgr.CancelSession("s1")
	select {
	case out := <-done:
		if !strings.Contains(out, "取消") {
			t.Fatalf("out = %q，期望包含取消说明", out)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting cancelled tool result")
	}
}

func TestAskUserToolEmptyQuestion(t *testing.T) {
	tl, err := AskUserTool(question.New(nil), "s1")
	if err != nil {
		t.Fatalf("AskUserTool: %v", err)
	}
	if _, err := invokeTool(t, tl, `{"question":"  "}`); err == nil {
		t.Fatal("空问题应报错")
	}
}

func TestFormatQuestionAnswerEmpty(t *testing.T) {
	if got := formatQuestionAnswer(nil, question.Answer{}); got != "用户未回答（跳过）。" {
		t.Fatalf("got %q", got)
	}
	if got := formatQuestionAnswer([]question.Option{{Label: "A"}}, question.Answer{Chosen: []int{0}}); got != "用户选择：A" {
		t.Fatalf("got %q", got)
	}
}

var _ = context.Background
