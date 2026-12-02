package store

import (
	"context"
	"database/sql"
	"strings"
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

// TraceSummary 一次请求的 trace 汇总（追踪视图列表）。
type TraceSummary struct {
	TraceID    string    `json:"traceId"`
	StartedAt  time.Time `json:"startedAt"`
	EndedAt    time.Time `json:"endedAt"`
	DurationMS float64   `json:"durationMs"`
	SpanCount  int64     `json:"spanCount"`
	RootName   string    `json:"rootName"`
	Status     string    `json:"status"`
}

// SpanRow 追踪视图中的一条 span。
type SpanRow struct {
	SpanID       string    `json:"spanId"`
	ParentSpanID string    `json:"parentSpanId"`
	Name         string    `json:"name"`
	Kind         string    `json:"kind"`
	Status       string    `json:"status"`
	StartTime    time.Time `json:"startTime"`
	EndTime      time.Time `json:"endTime"`
	DurationMS   float64   `json:"durationMs"`
	Attributes   string    `json:"attributes"`
	Events       string    `json:"events"`
}

// ListTraces 返回最近 limit 个 trace 的汇总（按开始时间倒序）。
func (s *DuckDBStore) ListTraces(ctx context.Context, limit int) ([]TraceSummary, error) {
	if limit <= 0 {
		limit = 50
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	rows, err := conn.QueryContext(ctx,
		`SELECT trace_id,
		        min(start_time) AS started_at,
		        max(coalesce(end_time, start_time)) AS ended_at,
		        count(*) AS span_count,
		        arg_min(name, start_time) AS root_name,
		        arg_max(status, start_time) AS status
		 FROM spans
		 GROUP BY trace_id
		 ORDER BY started_at DESC
		 LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]TraceSummary, 0, limit)
	for rows.Next() {
		var t TraceSummary
		var started, ended time.Time
		if err := rows.Scan(&t.TraceID, &started, &ended, &t.SpanCount, &t.RootName, &t.Status); err != nil {
			return nil, err
		}
		t.StartedAt, t.EndedAt = started, ended
		t.DurationMS = float64(ended.Sub(started).Milliseconds())
		out = append(out, t)
	}
	return out, rows.Err()
}

// TraceSpans 返回指定 trace 的全部 span（按开始时间升序）。
func (s *DuckDBStore) TraceSpans(ctx context.Context, traceID string) ([]SpanRow, error) {
	if strings.TrimSpace(traceID) == "" {
		return []SpanRow{}, nil
	}
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	rows, err := conn.QueryContext(ctx,
		`SELECT span_id, parent_span_id, name, kind, status,
		        start_time, end_time, duration_ms, attributes, events
		 FROM spans WHERE trace_id = ? ORDER BY start_time ASC`, traceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []SpanRow{}
	for rows.Next() {
		var r SpanRow
		var started time.Time
		var ended sql.NullTime
		if err := rows.Scan(&r.SpanID, &r.ParentSpanID, &r.Name, &r.Kind, &r.Status,
			&started, &ended, &r.DurationMS, &r.Attributes, &r.Events); err != nil {
			return nil, err
		}
		r.StartTime = started
		if ended.Valid {
			r.EndTime = ended.Time
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
