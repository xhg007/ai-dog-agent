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
