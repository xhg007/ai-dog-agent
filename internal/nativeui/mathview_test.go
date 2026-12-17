package nativeui

import (
	"testing"

	"github.com/egoist/mygo/ui/markdown"
)

func TestTexToUnicode(t *testing.T) {
	cases := []struct {
		tex  string
		want string
	}{
		{`\frac{a}{b}`, "a/b"},
		{`\frac{x+1}{2}`, "(x+1)/2"},
		{`x^2 + y^2 = z^2`, "x² + y² = z²"},
		{`\alpha + \beta \leq \gamma`, "α + β ≤ γ"},
		{`\sqrt{x}`, "√x"},
		{`\sqrt{x+1}`, "√(x+1)"},
		{`\sqrt[3]{x}`, "³√x"},
		{`\sum_{i=1}^{n} i`, "∑ᵢ₌₁ⁿ i"},
		{`\text{速度} = \frac{d}{t}`, "速度 = d/t"},
		{`E = mc^2`, "E = mc²"},
		{`x^{n+1}`, "xⁿ⁺¹"},
		{`x_{10}`, "x₁₀"},
		{`\left( x \right)`, "( x )"},
		{`a \\ b`, "a\nb"},
		{`\foo`, "foo"},
		{`\frac{\alpha}{2}`, "α/2"},
		{`3 \times 4 \div 2`, "3 × 4 ÷ 2"},
		{`\sum_{k=0}^{\infty} a_k`, "∑ₖ₌₀∞ aₖ"},
	}
	for _, c := range cases {
		if got := texToUnicode(c.tex); got != c.want {
			t.Errorf("texToUnicode(%q) = %q, want %q", c.tex, got, c.want)
		}
	}
}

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
