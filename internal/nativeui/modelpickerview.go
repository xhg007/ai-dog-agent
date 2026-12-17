package nativeui

import (
	"fmt"
	"math"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"ai-dog-agent/internal/config"
)

// modelPickerView 渲染输入区的模型选择器：按钮 + 可搜索的分组面板（参考 modelpicker 组件）。
func (t *threadState) modelPickerView() {
	btn := ui.Row().Style(
		s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center),
		s.Padding(4, 8), s.Radius(8), s.Background(s.Palette.Surface),
		s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Cursor(s.CursorPointer),
	).Label("选择模型").Tooltip("切换模型（下一轮生效）").OnClick(func() {
		open := !t.modelPickerOpen.Peek()
		t.modelPickerOpen.Set(open)
		if open {
			t.modelQuery.Set("")
		}
	})
	btn.Children(func() {
		ui.Text(func() string {
			if v := t.modelChoice.Get(); v != "" {
				return v
			}
			return "选择模型"
		}).Style(s.FontSize(12), s.MaxWidth(240), s.MaxLines(1))
		ui.Text("▾").Style(smallMuted)
	})
	ui.Popover(btn, t.modelPickerOpen, t.modelPickerPanel)
}

// modelPickerPanel 构建模型选择面板：搜索框 + 按供应商分组的模型列表。
func (t *threadState) modelPickerPanel(panel ui.Element) {
	panel.Style(
		s.Width(360), s.Padding(6), s.Gap(4),
		s.Background(s.Palette.Background), s.BorderWidth(1),
		s.BorderColor(s.Palette.Border), s.Radius(10),
	)
	search := ui.TextInput(t.modelQuery)
	search.Placeholder("搜索模型")
	search.Label("搜索模型")
	search.Style(s.Width(s.Fill))
	ui.ScrollView().Style(s.MaxHeight(320), s.Width(s.Fill)).Children(func() {
		t.modelPickerList()
	})
}

// modelPickerList 渲染过滤后的模型列表（供应商分组，按配置顺序）。
func (t *threadState) modelPickerList() {
	ui.Dynamic(func() {
		models := t.models.Get()
		active := t.activeModel.Get()
		query := strings.ToLower(strings.TrimSpace(t.modelQuery.Get()))
		words := strings.Fields(query)
		providers := t.providerNames()

		var order []string
		grouped := map[string][]config.ModelConfig{}
		for _, m := range models {
			prov := providers[m.ProviderID]
			if prov == "" {
				prov = "未归属供应商"
			}
			text := strings.ToLower(m.Name + " " + m.Model + " " + prov)
			matched := true
			for _, w := range words {
				if !strings.Contains(text, w) {
					matched = false
					break
				}
			}
			if !matched {
				continue
			}
			if _, ok := grouped[prov]; !ok {
				order = append(order, prov)
			}
			grouped[prov] = append(grouped[prov], m)
		}
		if len(order) == 0 {
			ui.Text("没有匹配的模型").Style(smallMuted, s.Padding(6))
			return
		}
		ui.Column().Style(s.Gap(2), s.Padding(2)).Children(func() {
			for _, prov := range order {
				ui.Text(prov).Style(
					s.FontSize(11), s.FontWeight(s.Bold),
					s.TextColor(s.Palette.TextMuted), s.Padding(3, 6),
				)
				for _, m := range grouped[prov] {
					t.modelPickerRow(m, m.ID == active)
				}
			}
		})
	})
}

// modelPickerRow 渲染一行模型：名称、上下文窗口、单价与选中标记；点击切换模型并关闭面板。
func (t *threadState) modelPickerRow(m config.ModelConfig, active bool) {
	bg := s.Background(s.Transparent)
	if active {
		bg = s.Background(s.Palette.SurfaceHover)
	}
	ui.Row().Style(
		s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center),
		s.Padding(4, 8), s.Radius(6), bg, s.Cursor(s.CursorPointer),
	).Label(modelDisplayLabel(m)).OnClick(func() {
		if m.ID != t.activeModel.Peek() {
			t.switchModel(m.ID)
		}
		t.modelPickerOpen.Set(false)
		t.modelQuery.Set("")
	}).Children(func() {
		ui.Text(modelDisplayLabel(m)).Style(s.FontSize(12), s.Grow(1), s.MaxLines(1))
		ui.Text(formatContextWindow(m.EffectiveContextWindow())).
			Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted)).
			Tooltip("上下文窗口（tokens）")
		if m.PriceIn > 0 || m.PriceOut > 0 {
			ui.Text(formatPrice(m.PriceIn)+" / "+formatPrice(m.PriceOut)).
				Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted)).
				Tooltip("输入 / 输出单价（元/1M tokens）")
		}
		if active {
			ui.Text("✓").Style(s.FontSize(12), s.TextColor(s.Palette.Accent))
		}
	})
}

// providerNames 返回供应商 ID → 名称映射（来自当前配置）。
func (t *threadState) providerNames() map[string]string {
	cfg := t.app.deps.Config.GetConfig()
	out := make(map[string]string, len(cfg.Providers))
	for _, p := range cfg.Providers {
		name := p.Name
		if name == "" {
			name = p.BaseURL
		}
		out[p.ID] = name
	}
	return out
}

// formatContextWindow 格式化上下文窗口大小，如 32k、200k、1M。
func formatContextWindow(n int) string {
	switch {
	case n >= 1_000_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e6), ".0") + "M"
	case n >= 1000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e3), ".0") + "k"
	default:
		return fmt.Sprintf("%d", n)
	}
}

// formatPrice 格式化单价（元/1M tokens）。
func formatPrice(v float64) string {
	if v == 0 {
		return "¥0"
	}
	if v == math.Trunc(v) {
		return fmt.Sprintf("¥%.0f", v)
	}
	return fmt.Sprintf("¥%.2f", v)
}
