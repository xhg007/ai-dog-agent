package mindmap

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestViewRendersAndChooses(t *testing.T) {
	var st State
	items := []Item{
		{Text: "Research", Depth: 0},
		{Text: "Interviews", Depth: 1},
		{Text: "Survey", Depth: 1},
		{Text: "Design", Depth: 0},
	}
	tt := ui.NewTester(func() {
		View(&st, "Product launch", items)
	}, 900, 600)
	tt.Frame()
	for _, want := range []string{"Product launch", "Research", "Interviews", "Survey", "Design"} {
		if !tt.HasText(want) {
			t.Errorf("思维导图缺少节点 %q：%q", want, tt.Texts())
		}
	}
	if err := tt.Click("Design"); err != nil {
		t.Fatalf("点击节点失败：%v", err)
	}
	tt.Frame()
	if i, ok := st.Chosen(); !ok || i != 3 {
		t.Fatalf("Chosen() = (%d, %v)，期望 (3, true)", i, ok)
	}
}

func TestViewFoldsBranch(t *testing.T) {
	var st State
	items := []Item{
		{Text: "Research", Depth: 0},
		{Text: "Interviews", Depth: 1},
		{Text: "Design", Depth: 0},
	}
	tt := ui.NewTester(func() {
		View(&st, "Launch", items)
	}, 900, 600)
	tt.Frame()
	if !tt.HasText("Interviews") {
		t.Fatalf("折叠前应显示子项：%q", tt.Texts())
	}
	if err := tt.Click("Fold"); err != nil {
		t.Fatalf("点击折叠圆点失败：%v", err)
	}
	tt.Frame()
	if tt.HasText("Interviews") {
		t.Fatalf("折叠后不应显示子项：%q", tt.Texts())
	}
}
