package telemetry

import (
	"context"
	"testing"
)

func TestSetupDisabledNoop(t *testing.T) {
	shutdown, err := Setup(context.Background(), Config{})
	if err != nil {
		t.Fatalf("禁用时不应报错: %v", err)
	}
	if shutdown == nil {
		t.Fatal("shutdown 不应为 nil")
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("noop shutdown 失败: %v", err)
	}
}

func TestNormalizeEndpoint(t *testing.T) {
	cases := []struct {
		in         string
		insecure   bool
		wantEP     string
		wantSecure bool
	}{
		{"", false, "localhost:4318", true},
		{"collector:4318", false, "collector:4318", false},
		{"http://localhost:4318", false, "localhost:4318", true},
		{"https://otel.example.com:4318", false, "otel.example.com:4318", false},
	}
	for _, c := range cases {
		ep, insecure := normalizeEndpoint(c.in, c.insecure)
		if ep != c.wantEP || insecure != c.wantSecure {
			t.Fatalf("normalizeEndpoint(%q, %v) = (%q, %v), want (%q, %v)",
				c.in, c.insecure, ep, insecure, c.wantEP, c.wantSecure)
		}
	}
}
