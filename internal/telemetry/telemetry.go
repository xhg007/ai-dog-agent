// Package telemetry 应用级 OpenTelemetry tracing（FR-5.5）：
// 支持三种输出方式——关闭 / 写入 SQLite（本地留存）/ 导出 OTLP/HTTP。
package telemetry

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Mode tracing 输出方式。
type Mode string

// ModeOff 关闭（noop，零开销）；ModeSQLite 写入本地 SQLite spans 表；ModeOTLP 导出到 OTLP/HTTP collector。
const (
	ModeOff    Mode = "off"    // 关闭（noop，零开销）
	ModeSQLite Mode = "sqlite" // 写入本地 SQLite spans 表
	ModeOTLP   Mode = "otlp"   // 导出到 OTLP/HTTP collector
)

// SpanData 交给本地 sink 的 span 数据（避免 telemetry 依赖具体存储实现）。
type SpanData struct {
	TraceID      string
	SpanID       string
	ParentSpanID string
	Name         string
	Kind         string
	Status       string
	Attributes   map[string]string
	Events       []string
	StartTime    time.Time
	EndTime      time.Time
}

// Sink 本地 span 写入目标（SQLite 实现）。
type Sink interface {
	AppendSpans(ctx context.Context, spans []SpanData) error
}

// Config tracing 配置（由 config.TelemetryConfig 映射）。
type Config struct {
	Mode     string // off | sqlite | otlp
	Enabled  bool   // 兼容旧配置：mode 为空时 true 视为 otlp
	Endpoint string // OTLP/HTTP 端点；默认 localhost:4318
	Insecure bool   // 明文 HTTP（本地 collector）
	Service  string // service.name；默认 ai-dog-agent
}

// NormalizeMode 归一化输出方式（未知值回退 off）。
func NormalizeMode(cfg Config) Mode {
	switch strings.ToLower(strings.TrimSpace(cfg.Mode)) {
	case "sqlite", "duckdb": // duckdb 为旧配置值，兼容映射到 SQLite
		return ModeSQLite
	case "otlp":
		return ModeOTLP
	case "off":
		return ModeOff
	case "":
		if cfg.Enabled {
			return ModeOTLP
		}
		return ModeOff
	default:
		return ModeOff
	}
}

// Setup 初始化全局 TracerProvider。未启用时返回 noop shutdown。
func Setup(ctx context.Context, cfg Config, sink Sink) (func(context.Context) error, error) {
	noop := func(context.Context) error { return nil }
	mode := NormalizeMode(cfg)
	if mode == ModeOff {
		return noop, nil
	}

	service := strings.TrimSpace(cfg.Service)
	if service == "" {
		service = "ai-dog-agent"
	}
	res, err := resource.Merge(resource.Default(),
		resource.NewSchemaless(attribute.String("service.name", service)))
	if err != nil {
		return noop, err
	}

	switch mode {
	case ModeSQLite:
		if sink == nil {
			return noop, fmt.Errorf("telemetry sqlite 模式缺少 SpanSink")
		}
		tp := sdktrace.NewTracerProvider(
			sdktrace.WithBatcher(&sqliteExporter{sink: sink}),
			sdktrace.WithResource(res),
		)
		otel.SetTracerProvider(tp)
		slog.Info("已启用 tracing（写入 SQLite）")
		return tp.Shutdown, nil

	case ModeOTLP:
		endpoint, insecure := normalizeEndpoint(cfg.Endpoint, cfg.Insecure)
		opts := []otlptracehttp.Option{otlptracehttp.WithEndpoint(endpoint)}
		if insecure {
			opts = append(opts, otlptracehttp.WithInsecure())
		}
		exp, err := otlptracehttp.New(ctx, opts...)
		if err != nil {
			return noop, err
		}
		tp := sdktrace.NewTracerProvider(
			sdktrace.WithBatcher(exp),
			sdktrace.WithResource(res),
		)
		otel.SetTracerProvider(tp)
		slog.Info("已启用 tracing（OTLP/HTTP）", "endpoint", endpoint, "insecure", insecure)
		return tp.Shutdown, nil
	}
	return noop, nil
}

// sqliteExporter 把 OTel span 转成 SpanData 写入本地 sink。
type sqliteExporter struct {
	sink Sink
}

func (e *sqliteExporter) ExportSpans(ctx context.Context, spans []sdktrace.ReadOnlySpan) error {
	if len(spans) == 0 {
		return nil
	}
	data := make([]SpanData, 0, len(spans))
	for _, s := range spans {
		attrs := make(map[string]string, len(s.Attributes()))
		for _, kv := range s.Attributes() {
			attrs[string(kv.Key)] = kv.Value.String()
		}
		events := make([]string, 0, len(s.Events()))
		for _, ev := range s.Events() {
			events = append(events, ev.Name)
		}
		parent := ""
		if p := s.Parent(); p.IsValid() {
			parent = p.SpanID().String()
		}
		data = append(data, SpanData{
			TraceID:      s.SpanContext().TraceID().String(),
			SpanID:       s.SpanContext().SpanID().String(),
			ParentSpanID: parent,
			Name:         s.Name(),
			Kind:         s.SpanKind().String(),
			Status:       s.Status().Code.String(),
			Attributes:   attrs,
			Events:       events,
			StartTime:    s.StartTime(),
			EndTime:      s.EndTime(),
		})
	}
	return e.sink.AppendSpans(ctx, data)
}

func (e *sqliteExporter) Shutdown(context.Context) error { return nil }

// normalizeEndpoint 兼容 host:port 与 http(s):// URL；http:// 自动视为 insecure。
func normalizeEndpoint(endpoint string, insecure bool) (string, bool) {
	e := strings.TrimSpace(endpoint)
	if e == "" {
		return "localhost:4318", true
	}
	switch {
	case strings.HasPrefix(e, "http://"):
		return strings.TrimPrefix(e, "http://"), true
	case strings.HasPrefix(e, "https://"):
		return strings.TrimPrefix(e, "https://"), insecure
	}
	return e, insecure
}
