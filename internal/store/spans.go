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

// AppendSpans 批量写入 span 到本地 spans 表。
func (s *SQLiteStore) AppendSpans(ctx context.Context, spans []SpanRecord) error {
	if len(spans) == 0 {
		return nil
	}
	for _, sp := range spans {
		start := sp.StartTime
		if start.IsZero() {
			start = s.now()
		}
		var endArg any
		if !sp.EndTime.IsZero() {
			endArg = sp.EndTime.UnixMilli()
		}
		if _, err := s.db.ExecContext(ctx,
			`INSERT INTO spans (trace_id, span_id, parent_span_id, name, kind, status,
			 attributes, events, start_time, end_time, duration_ms, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			sp.TraceID, sp.SpanID, sp.ParentSpanID, sp.Name, sp.Kind, sp.Status,
			sp.Attributes, sp.Events, start.UnixMilli(), endArg, sp.DurationMS, s.now().UnixMilli()); err != nil {
			return err
		}
	}
	return nil
}

// CountSpans 返回 span 总数（测试与诊断用）。
func (s *SQLiteStore) CountSpans(ctx context.Context) (int64, error) {
	var n int64
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM spans`).Scan(&n); err != nil {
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
// SQLite 没有 arg_min/arg_max：先聚合，再逐个 trace 查询根 span（最早的 span）的 name/status。
func (s *SQLiteStore) ListTraces(ctx context.Context, limit int) ([]TraceSummary, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT trace_id,
		        MIN(start_time) AS started_at,
		        MAX(COALESCE(end_time, start_time)) AS ended_at,
		        COUNT(*) AS span_count
		 FROM spans
		 GROUP BY trace_id
		 ORDER BY started_at DESC
		 LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	type traceAgg struct {
		traceID   string
		startedMS int64
		endedMS   int64
		spanCount int64
	}
	var aggs []traceAgg
	for rows.Next() {
		var a traceAgg
		if err := rows.Scan(&a.traceID, &a.startedMS, &a.endedMS, &a.spanCount); err != nil {
			rows.Close()
			return nil, err
		}
		aggs = append(aggs, a)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	out := make([]TraceSummary, 0, len(aggs))
	for _, a := range aggs {
		t := TraceSummary{
			TraceID:    a.traceID,
			StartedAt:  time.UnixMilli(a.startedMS),
			EndedAt:    time.UnixMilli(a.endedMS),
			DurationMS: float64(a.endedMS - a.startedMS),
			SpanCount:  a.spanCount,
		}
		var name, status string
		if err := s.db.QueryRowContext(ctx,
			`SELECT name, status FROM spans WHERE trace_id = ? ORDER BY start_time ASC, id ASC LIMIT 1`,
			a.traceID).Scan(&name, &status); err == nil {
			t.RootName = name
			t.Status = status
		}
		out = append(out, t)
	}
	return out, nil
}

// TraceSpans 返回指定 trace 的全部 span（按开始时间升序）。
func (s *SQLiteStore) TraceSpans(ctx context.Context, traceID string) ([]SpanRow, error) {
	if strings.TrimSpace(traceID) == "" {
		return []SpanRow{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT span_id, parent_span_id, name, kind, status,
		        start_time, end_time, duration_ms, attributes, events
		 FROM spans WHERE trace_id = ? ORDER BY start_time ASC, id ASC`, traceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []SpanRow{}
	for rows.Next() {
		var r SpanRow
		var startedMS int64
		var endedMS sql.NullInt64
		if err := rows.Scan(&r.SpanID, &r.ParentSpanID, &r.Name, &r.Kind, &r.Status,
			&startedMS, &endedMS, &r.DurationMS, &r.Attributes, &r.Events); err != nil {
			return nil, err
		}
		r.StartTime = time.UnixMilli(startedMS)
		if endedMS.Valid {
			r.EndTime = time.UnixMilli(endedMS.Int64)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
