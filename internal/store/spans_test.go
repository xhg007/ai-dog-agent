package store

import (
	"context"
	"testing"
	"time"
)

func TestAppendSpans(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()

	if n, err := s.CountSpans(ctx); err != nil || n != 0 {
		t.Fatalf("初始 span 数不符: n=%d err=%v", n, err)
	}

	now := time.Now()
	err := s.AppendSpans(ctx, []SpanRecord{
		{
			TraceID: "t1", SpanID: "s1", Name: "chat", Kind: "client", Status: "OK",
			Attributes: `{"gen_ai.request.model":"m1"}`, Events: `[]`,
			StartTime: now, EndTime: now.Add(12 * time.Millisecond), DurationMS: 12,
		},
		{
			TraceID: "t1", SpanID: "s2", ParentSpanID: "s1",
			Name: "tool read_file", StartTime: now,
		},
	})
	if err != nil {
		t.Fatalf("AppendSpans: %v", err)
	}
	if n, err := s.CountSpans(ctx); err != nil || n != 2 {
		t.Fatalf("写入后 span 数不符: n=%d err=%v", n, err)
	}
}

func TestListTracesAndSpans(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	now := time.Now()
	if err := s.AppendSpans(ctx, []SpanRecord{
		{TraceID: "t2", SpanID: "a", Name: "chat", Status: "OK", StartTime: now, EndTime: now.Add(10 * time.Millisecond), DurationMS: 10},
		{TraceID: "t2", SpanID: "b", ParentSpanID: "a", Name: "tool read_file", Status: "OK", StartTime: now.Add(time.Millisecond)},
		{TraceID: "t1", SpanID: "c", Name: "old chat", Status: "OK", StartTime: now.Add(-time.Minute), EndTime: now.Add(-time.Minute)},
	}); err != nil {
		t.Fatalf("AppendSpans: %v", err)
	}

	traces, err := s.ListTraces(ctx, 10)
	if err != nil {
		t.Fatalf("ListTraces: %v", err)
	}
	if len(traces) != 2 {
		t.Fatalf("trace 数不符: %d", len(traces))
	}
	if traces[0].TraceID != "t2" || traces[0].SpanCount != 2 || traces[0].RootName != "chat" {
		t.Fatalf("最近 trace 不符: %+v", traces[0])
	}

	spans, err := s.TraceSpans(ctx, "t2")
	if err != nil {
		t.Fatalf("TraceSpans: %v", err)
	}
	if len(spans) != 2 || spans[0].SpanID != "a" || spans[1].ParentSpanID != "a" {
		t.Fatalf("span 列表不符: %+v", spans)
	}
}
