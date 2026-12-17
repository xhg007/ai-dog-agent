package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"ai-dog-agent/internal/nativeui/mindmap"
)

func TestParseMindmapOutline(t *testing.T) {
	cases := []struct {
		name      string
		src       string
		wantTitle string
		wantItems []mindmap.Item
	}{
		{
			name:      "缩进大纲",
			src:       "产品发布\n  调研\n    用户访谈\n  设计\n    原型\n",
			wantTitle: "产品发布",
			wantItems: []mindmap.Item{
				{Text: "调研", Depth: 0},
				{Text: "用户访谈", Depth: 1},
				{Text: "设计", Depth: 0},
				{Text: "原型", Depth: 1},
			},
		},
		{
			name:      "Markdown 列表",
			src:       "# 学习计划\n- 数学\n  - 线代\n  - 概率\n- 编程\n",
			wantTitle: "学习计划",
			wantItems: []mindmap.Item{
				{Text: "数学", Depth: 0},
				{Text: "线代", Depth: 1},
				{Text: "概率", Depth: 1},
				{Text: "编程", Depth: 0},
			},
		},
		{
			name:      "Mermaid mindmap",
			src:       "mindmap\n  root((中心主题))\n    分支A\n      子项A1\n    分支B\n",
			wantTitle: "中心主题",
			wantItems: []mindmap.Item{
				{Text: "分支A", Depth: 0},
				{Text: "子项A1", Depth: 1},
				{Text: "分支B", Depth: 0},
			},
		},
		{
			name:      "编号列表与形状节点",
			src:       "主题\n1. 第一部分\n   2. 子部分\n3. 第二部分\n",
			wantTitle: "主题",
			wantItems: []mindmap.Item{
				{Text: "第一部分", Depth: 0},
				{Text: "子部分", Depth: 1},
				{Text: "第二部分", Depth: 0},
			},
		},
		{
			name:      "普通括号不当作节点形状",
			src:       "中心\n  分支 (说明)\n",
			wantTitle: "中心",
			wantItems: []mindmap.Item{
				{Text: "分支 (说明)", Depth: 0},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			title, items := parseMindmapOutline(c.src)
			if title != c.wantTitle {
				t.Fatalf("标题 = %q，期望 %q", title, c.wantTitle)
			}
			if len(items) != len(c.wantItems) {
				t.Fatalf("节点数 = %d，期望 %d：%+v", len(items), len(c.wantItems), items)
			}
			for i, want := range c.wantItems {
				if items[i] != want {
					t.Errorf("节点[%d] = %+v，期望 %+v", i, items[i], want)
				}
			}
		})
	}
}

func TestEnableMindmap(t *testing.T) {
	var o markdown.Options
	enableMindmap(&o)
	if o.Code["mindmap"] == nil {
		t.Fatal("enableMindmap 应注册 mindmap 代码块渲染器")
	}
}

func TestMindmapCodeBlockRendering(t *testing.T) {
	o := markdown.Options{}
	enableMath(&o)
	enableMindmap(&o)
	src := "```mindmap\n产品发布\n  调研\n    用户访谈\n  设计\n```\n"
	tt := ui.NewTester(func() {
		markdown.View(src, &o)
	}, 900, 600)
	tt.Frame()
	for _, want := range []string{"产品发布", "调研", "用户访谈", "设计"} {
		if !tt.HasText(want) {
			t.Errorf("思维导图代码块缺少节点 %q：%q", want, tt.Texts())
		}
	}
}
