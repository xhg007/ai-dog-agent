package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

func TestEnableMath(t *testing.T) {
	var o markdown.Options
	enableMath(&o)
	if o.Math == nil || o.InlineMath == nil {
		t.Fatal("enableMath 应设置 Math 与 InlineMath 回调")
	}
	if o.Extensions == 0 {
		t.Fatal("Extensions 应为非零（含默认扩展与 ExtDollarMath）")
	}
}

func TestMathInlineView(t *testing.T) {
	var obj markdown.InlineObject
	var ok bool
	ui.NewTester(func() {
		obj, ok = mathInlineView(`\frac{-b \pm \sqrt{b^2 - 4ac}}{2a}`, 14)
	}, 400, 120)
	if !ok {
		t.Fatal("mathInlineView 应返回 ok=true")
	}
	if obj.Width <= 0 || obj.Height+obj.Depth <= 0 {
		t.Fatalf("行内公式尺寸异常：width=%v height=%v depth=%v", obj.Width, obj.Height, obj.Depth)
	}
	if obj.Draw == nil {
		t.Fatal("行内公式缺少 Draw 回调")
	}
	if _, ok := mathInlineView("", 14); ok {
		t.Fatal("空公式应返回 ok=false")
	}
}

func TestMathMarkdownRendering(t *testing.T) {
	o := markdown.Options{}
	enableMath(&o)
	src := "块公式：\n\n$$\n\\frac{a}{b} + x^2\n$$\n\n行内 $a_i$ 结束。"
	tt := ui.NewTester(func() {
		markdown.View(src, &o)
	}, 500, 400)
	// 块级公式以 Label 暴露 TeX 源文本，行内公式在文本中占位。
	found := false
	for _, s := range tt.Texts() {
		if s == `\frac{a}{b} + x^2` {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("未找到块级公式渲染节点：%q", tt.Texts())
	}
}
