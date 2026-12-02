package store

import (
	"context"
	"time"
)

// SpanRecord 一条 OTel span（可观测性本地留存，FR-5.5）。
type SpanRecord struct {
	TraceID      string
	SpanID       string
	ParentSpanID string
	Name         string
	Kind         string
	Status       string
	Attributes   string // JSON
	Events       string // JSON
	StartTime    time.Time
	EndTime      time.Time
	DurationMS   float64
}

// AppendSpans 批量写入 span 到 DuckDB spans 表。
func (s *DuckDBStore) AppendSpans(ctx context.Context, spans []SpanRecord) error {
	if len(spans) == 0 {
		return nil
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	for _, sp := range spans {
		start := sp.StartTime
		if start.IsZero() {
			start = s.now()
		}
		var endArg any
		if !sp.EndTime.IsZero() {
			endArg = sp.EndTime
		}
		if _, err := conn.ExecContext(ctx,
			`INSERT INTO spans (trace_id, span_id, parent_span_id, name, kind, status,
			 attributes, events, start_time, end_time, duration_ms, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			sp.TraceID, sp.SpanID, sp.ParentSpanID, sp.Name, sp.Kind, sp.Status,
			sp.Attributes, sp.Events, start, endArg, sp.DurationMS, s.now()); err != nil {
			return err
		}
	}
	return nil
}

// CountSpans 返回 span 总数（测试与诊断用）。
func (s *DuckDBStore) CountSpans(ctx context.Context) (int64, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	var n int64
	if err := conn.QueryRowContext(ctx, `SELECT COUNT(*) FROM spans`).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}
