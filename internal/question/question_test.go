package question

import (
	"context"
	"errors"
	"sync"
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
	errCh := make(chan error, 1)
	go func() {
		_, err := mgr.Ask(context.Background(), "s1", "问题", nil, false)
		errCh <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(mgr.ListPending()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("timeout waiting pending")
		}
		time.Sleep(5 * time.Millisecond)
	}
	req := mgr.ListPending()[0]
	mgr.CancelSession("s1")
	select {
	case err := <-errCh:
		if !errors.Is(err, ErrCancelled) {
			t.Fatalf("err = %v, want ErrCancelled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting cancelled Ask")
	}
	if len(mgr.ListPending()) != 0 {
		t.Fatalf("pending not cleared: %+v", mgr.ListPending())
	}
	if err := mgr.Answer(req.ID, nil, ""); err == nil {
		t.Fatal("取消后的提问不应再接受回答")
	}
}

func TestAnswerConcurrentOnlyOneWins(t *testing.T) {
	mgr := New(nil)
	done := make(chan error, 1)
	go func() {
		_, err := mgr.Ask(context.Background(), "s1", "问题", []Option{{Label: "A"}}, false)
		done <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for len(mgr.ListPending()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("timeout waiting pending")
		}
		time.Sleep(5 * time.Millisecond)
	}
	req := mgr.ListPending()[0]
	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = mgr.Answer(req.ID, []int{0}, "")
		}(i)
	}
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("并发 Answer 阻塞")
	}
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("成功回答数 = %d，期望 1", ok)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Ask err: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timeout waiting answer")
	}
}
