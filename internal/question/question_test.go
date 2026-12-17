package question

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAskAndAnswer(t *testing.T) {
	mgr := New(nil)
	type res struct {
		ans Answer
		err error
	}
	ch := make(chan res, 1)
	go func() {
		a, err := mgr.Ask(context.Background(), "s1", "选哪个？",
			[]Option{{Label: "A"}, {Label: "B", Description: "第二个"}}, false)
		ch <- res{a, err}
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(mgr.ListPending()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("timeout waiting pending")
		}
		time.Sleep(5 * time.Millisecond)
	}
	req := mgr.ListPending()[0]
	if req.Question != "选哪个？" || len(req.Options) != 2 || req.SessionID != "s1" || req.Multi {
		t.Fatalf("request = %+v", req)
	}
	if err := mgr.Answer(req.ID, []int{1}, "补充"); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	select {
	case r := <-ch:
		if r.err != nil {
			t.Fatalf("Ask err: %v", r.err)
		}
		if len(r.ans.Chosen) != 1 || r.ans.Chosen[0] != 1 || r.ans.Other != "补充" {
			t.Fatalf("answer = %+v", r.ans)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting answer")
	}
	if len(mgr.ListPending()) != 0 {
		t.Fatalf("pending not cleared: %+v", mgr.ListPending())
	}
	if err := mgr.Answer(req.ID, nil, ""); err == nil {
		t.Fatal("重复回答应报错")
	}
}

func TestAskContextCancel(t *testing.T) {
	mgr := New(nil)
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan error, 1)
	go func() {
		_, err := mgr.Ask(ctx, "s1", "问题", nil, false)
		ch <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(mgr.ListPending()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("timeout waiting pending")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-ch:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting Ask")
	}
	if len(mgr.ListPending()) != 0 {
		t.Fatal("pending not cleared")
	}
}

func TestCancelSession(t *testing.T) {
	mgr := New(nil)
	done := make(chan Answer, 1)
	go func() {
		ans, _ := mgr.Ask(context.Background(), "s1", "问题", nil, false)
		done <- ans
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
	case ans := <-done:
		if len(ans.Chosen) != 0 || ans.Other != "" {
			t.Fatalf("cancelled answer = %+v", ans)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting cancelled Ask")
	}
}
