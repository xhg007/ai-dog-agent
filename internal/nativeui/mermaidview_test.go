package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestParseMermaidPie(t *testing.T) {
	src := `pie title 代码行数分布
	"internal/agent" : 45
	"internal/agentspec" : 15
	"internal/approval" : 10
	"frontend" : 30`
	spec, ok := parseMermaidPie(src)
	if !ok {
		t.Fatal("parseMermaidPie 应解析成功")
	}
	if spec.Title != "代码行数分布" {
		t.Errorf("Title = %q，期望 %q", spec.Title, "代码行数分布")
	}
	if len(spec.Slices) != 4 {
		t.Fatalf("扇区数 = %d，期望 4：%+v", len(spec.Slices), spec.Slices)
	}
	if spec.Slices[0].Label != "internal/agent" || spec.Slices[0].Value != 45 {
		t.Errorf("扇区[0] = %+v", spec.Slices[0])
	}
	if _, ok := parseMermaidPie("pie title 空"); ok {
		t.Fatal("没有扇区的 pie 应返回 false")
	}
}

func TestParseMermaidPieRejectsNonFinite(t *testing.T) {
	src := "pie title 非法数据\n\t\"bad-nan\" : NaN\n\t\"bad-inf\" : +Inf\n\t\"ok\" : 10"
	spec, ok := parseMermaidPie(src)
	if !ok {
		t.Fatal("应保留有效扇区并解析成功")
	}
	if len(spec.Slices) != 1 || spec.Slices[0].Label != "ok" {
		t.Fatalf("Slices = %+v，期望仅保留 ok 扇区", spec.Slices)
	}
}

func TestParseMermaidER(t *testing.T) {
	src := `erDiagram
	SESSION ||--o{ MESSAGE : contains
	SESSION {
		string id PK
		string title
		datetime updated_at
	}
	MESSAGE {
		string role
		string content
		datetime ts
	}`
	spec, ok := parseMermaidER(src)
	if !ok {
		t.Fatal("parseMermaidER 应解析成功")
	}
	if len(spec.Entities) != 2 {
		t.Fatalf("实体数 = %d，期望 2：%+v", len(spec.Entities), spec.Entities)
	}
	if spec.Entities[0].Name != "SESSION" || len(spec.Entities[0].Fields) != 3 {
		t.Errorf("第一个实体 = %+v", spec.Entities[0])
	}
	if spec.Entities[0].Fields[0].Name != "id" || spec.Entities[0].Fields[0].Key != "PK" {
		t.Errorf("SESSION 第一个字段 = %+v", spec.Entities[0].Fields[0])
	}
	if len(spec.Relations) != 1 {
		t.Fatalf("关系数 = %d，期望 1", len(spec.Relations))
	}
	rel := spec.Relations[0]
	if rel.Left != "SESSION" || rel.Right != "MESSAGE" || rel.Label != "contains" || rel.LeftMark != "||" || rel.RightMark != "o{" {
		t.Errorf("关系解析错误：%+v", rel)
	}
}

func TestEnableMindmapRegistersMermaid(t *testing.T) {
	var o markdown.Options
	enableMindmap(&o)
	if o.Code["mindmap"] == nil {
		t.Fatal("enableMindmap 应注册 mindmap 代码块渲染器")
	}
	if o.Code["mermaid"] == nil {
		t.Fatal("enableMindmap 应注册 mermaid 代码块渲染器")
	}
}

func TestMermaidCodeBlockRendering(t *testing.T) {
	o := markdown.Options{}
	enableMath(&o)
	enableMindmap(&o)
	src := "```mermaid\npie title 代码行数分布\n  \"internal/agent\" : 45\n  \"frontend\" : 30\n```\n\n" +
		"```mermaid\nerDiagram\n  SESSION ||--o{ MESSAGE : contains\n  SESSION {\n    string id PK\n  }\n  MESSAGE {\n    string role\n  }\n```\n\n" +
		"```mermaid\nmindmap\n  root((产品发布))\n    调研\n      用户访谈\n    设计\n```\n"
	tt := ui.NewTester(func() {
		markdown.View(src, &o)
	}, 900, 900)
	tt.Frame()
	for _, want := range []string{"代码行数分布", "internal/agent", "frontend", "产品发布", "调研", "用户访谈", "设计"} {
		if !tt.HasText(want) {
			t.Errorf("Mermaid 渲染缺少文本 %q：%q", want, tt.Texts())
		}
	}
}
