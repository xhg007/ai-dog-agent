// Package telemetry 应用级 OpenTelemetry tracing（FR-5.5）：
// 按配置启用 OTLP/HTTP 导出；未启用时保持全局 noop provider（零开销）。
package telemetry

import (
	"context"
	"log/slog"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Config tracing 配置（由 config.TelemetryConfig 映射，避免包间依赖）。
type Config struct {
	Enabled  bool
	Endpoint string // OTLP/HTTP 端点；默认 localhost:4318
	Insecure bool   // 明文 HTTP（本地 collector）
	Service  string // service.name；默认 ai-dog-agent
}

// Setup 初始化全局 TracerProvider。未启用时返回 noop shutdown。
func Setup(ctx context.Context, cfg Config) (func(context.Context) error, error) {
	noop := func(context.Context) error { return nil }
	if !cfg.Enabled {
		return noop, nil
	}
	endpoint, insecure := normalizeEndpoint(cfg.Endpoint, cfg.Insecure)
	opts := []otlptracehttp.Option{otlptracehttp.WithEndpoint(endpoint)}
	if insecure {
		opts = append(opts, otlptracehttp.WithInsecure())
	}
	exp, err := otlptracehttp.New(ctx, opts...)
	if err != nil {
		return noop, err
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
	tp := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exp),
		sdktrace.WithResource(res),
	)
	otel.SetTracerProvider(tp)
	slog.Info("已启用 OpenTelemetry tracing", "endpoint", endpoint, "insecure", insecure)
	return tp.Shutdown, nil
}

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
