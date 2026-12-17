package nativeui

import (
	"fmt"
	"strconv"
	"strings"

	sty "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/google/uuid"

	"ai-dog-agent/internal/agentspec"
	"ai-dog-agent/internal/config"
	"ai-dog-agent/internal/store"
)

type detectState struct {
	providerID   string
	providerName string
	loading      bool
	errMsg       string
	models       []string
	selected     map[string]*ui.Signal[bool]
}

// settingsState 设置页的状态与工作副本（主线程读写）。
type settingsState struct {
	app *App

	tab         *ui.Signal[int]
	rev         *ui.Signal[int]
	scrollReset *ui.Signal[int]

	cfg           config.Config
	configDir     string
	agentDir      string
	project       config.ProjectConfig
	agents        []agentspec.Spec
	projectStatus *config.ProjectStatus

	errorMsg     *ui.Signal[string]
	saved        *ui.Signal[bool]
	busy         *ui.Signal[bool]
	projectBusy  *ui.Signal[bool]
	projectMsg   *ui.Signal[string]
	smithBusy    *ui.Signal[bool]
	smithMsg     *ui.Signal[string]
	newWhitelist *ui.Signal[string]

	presetOpen *ui.Signal[bool]
	presetName *ui.Signal[string]
	presetCur  string
	presetSel  map[string]*ui.Signal[bool]

	detectOpen *ui.Signal[bool]
	detect     *detectState

	usageRows   *ui.Signal[[]store.DailyUsageRow]
	usageErr    *ui.Signal[string]
	usageLoaded bool

	mcpTestLoading map[string]*ui.Signal[bool]
	mcpTestResult  map[string]*ui.Signal[string]
}

func newSettingsState(a *App) *settingsState {
	return &settingsState{
		app:            a,
		tab:            ui.NewSignal(0),
		rev:            ui.NewSignal(0),
		scrollReset:    ui.NewSignal(0),
		errorMsg:       ui.NewSignal(""),
		saved:          ui.NewSignal(false),
		busy:           ui.NewSignal(false),
		projectBusy:    ui.NewSignal(false),
		projectMsg:     ui.NewSignal(""),
		smithBusy:      ui.NewSignal(false),
		smithMsg:       ui.NewSignal(""),
		newWhitelist:   ui.NewSignal(""),
		presetOpen:     ui.NewSignal(false),
		presetName:     ui.NewSignal(""),
		presetSel:      map[string]*ui.Signal[bool]{},
		detectOpen:     ui.NewSignal(false),
		usageRows:      ui.NewSignalFunc[[]store.DailyUsageRow](nil, nil),
		usageErr:       ui.NewSignal(""),
		mcpTestLoading: map[string]*ui.Signal[bool]{},
		mcpTestResult:  map[string]*ui.Signal[string]{},
	}
}

func (s *settingsState) bump() {
	s.rev.Update(func(v int) int { return v + 1 })
}

func (s *settingsState) markDirty() {
	s.app.settingsDirty.Set(true)
	s.saved.Set(false)
}

func cloneConfig(c config.Config) config.Config {
	out := c
	out.Providers = append([]config.ProviderConfig(nil), c.Providers...)
	out.Models = append([]config.ModelConfig(nil), c.Models...)
	out.WorkspacePaths = append([]string(nil), c.WorkspacePaths...)
	out.Skills = append([]config.SkillConfig(nil), c.Skills...)
	out.MCPServers = append([]config.MCPServerConfig(nil), c.MCPServers...)
	for i := range out.MCPServers {
		out.MCPServers[i].Args = append([]string(nil), out.MCPServers[i].Args...)
	}
	out.ShellWhitelist = append([]string(nil), c.ShellWhitelist...)
	out.ToolCatalog = append([]config.ToolOption(nil), c.ToolCatalog...)
	out.TrustedProjects = append([]string(nil), c.TrustedProjects...)
	out.BlockedProjects = append([]string(nil), c.BlockedProjects...)
	return out
}

// onOpenSettings 进入设置页时载入全局配置、项目配置与项目 Agent。
func (a *App) onOpenSettings() {
	s := a.st
	s.errorMsg.Set("")
	s.cfg = cloneConfig(a.deps.Config.GetConfig())
	s.configDir = a.deps.Config.GetConfigDir()
	s.agentDir = a.deps.Config.GetProjectAgentDir()
	if agents, err := a.deps.Config.GetProjectAgents(); err == nil {
		s.agents = agents
	} else {
		s.agents = nil
	}
	if pc, err := a.deps.Config.GetProjectConfig(); err == nil {
		s.project = pc
	} else {
		s.project = config.ProjectConfig{}
	}
	s.projectStatus = nil
	if st, err := a.deps.Config.GetProjectStatus(); err == nil {
		cp := st
		s.projectStatus = &cp
	}
	a.settingsDirty.Set(false)
	s.saved.Set(false)
	s.scrollReset.Update(func(v int) int { return v + 1 })
	s.bump()
}

// ---- 表单辅助 ----

func formRow(label string, build func()) {
	ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Start), sty.Width(sty.Fill)).Children(func() {
		ui.Text(label).Style(
			sty.FontSize(12), sty.TextColor(sty.Palette.TextMuted),
			sty.Width(150), sty.NoShrink(true), sty.PaddingTop(5),
		)
		build()
	})
}

func (s *settingsState) textField(value string, onChange func(string)) {
	sig := ui.NewSignal(value)
	in := ui.TextInput(sig)
	in.OnChange(func() { onChange(sig.Peek()); s.markDirty() })
	in.Style(sty.Grow(1))
}

func (s *settingsState) passwordField(value string, onChange func(string)) {
	sig := ui.NewSignal(value)
	in := ui.TextInput(sig)
	in.Password(true)
	in.OnChange(func() { onChange(sig.Peek()); s.markDirty() })
	in.Style(sty.Grow(1))
}

func (s *settingsState) areaField(value string, onChange func(string)) {
	sig := ui.NewSignal(value)
	in := ui.TextArea(sig)
	in.OnChange(func() { onChange(sig.Peek()); s.markDirty() })
	in.Style(sty.Grow(1))
}

func (s *settingsState) boolField(value bool, onChange func(bool)) {
	sig := ui.NewSignal(value)
	sw := ui.Switch(sig, "")
	sw.OnChange(func() { onChange(sig.Peek()); s.markDirty() })
}

func (s *settingsState) intField(value int, onChange func(int)) {
	s.textField(strconv.Itoa(value), func(v string) {
		if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil {
			onChange(n)
		}
	})
}

func (s *settingsState) floatField(value float64, onChange func(float64)) {
	s.textField(strconv.FormatFloat(value, 'f', -1, 64), func(v string) {
		if n, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			onChange(n)
		}
	})
}

func splitCSV(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// ---- 设置页主视图 ----

func (a *App) settingsPage() {
	s := a.st
	ui.Column().Style(fillCol, sty.MinWidth(560), sty.Padding(16), sty.Gap(10)).Children(func() {
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
			ui.Button("☰").Tooltip("显示/隐藏侧栏").OnClick(a.toggleSidebar)
			ui.Text("设置").Style(sty.FontSize(20), sty.FontWeight(sty.Bold))
			ui.Show(a.settingsDirty, func() {
				ui.Text("未保存").Style(sty.FontSize(12), sty.TextColor(sty.Palette.Warning))
			})
			ui.Spacer()
			ui.Button("← 返回对话").OnClick(a.requestCloseSettings)
		})
		ui.Segmented(s.tab, "模型", "Skills", "MCP", "项目设置", "安全", "可观测性", "用量", "外观").Label("设置分区")
		// 切换分区或重新打开设置页时重建滚动视图，回到顶部。
		ui.DynamicOn(func() string {
			return fmt.Sprintf("%d:%d", s.tab.Get(), s.scrollReset.Get())
		}, func(_ string) {
			ui.ScrollView().Style(sty.Grow(1), sty.MinHeight(0)).Children(func() {
				ui.Dynamic(func() {
					tab := s.tab.Get()
					_ = s.rev.Get()
					switch tab {
					case 0:
						s.modelsTab()
					case 1:
						s.skillsTab()
					case 2:
						s.mcpTab()
					case 3:
						s.projectTab()
					case 4:
						s.securityTab()
					case 5:
						s.telemetryTab()
					case 6:
						s.usageTab()
					case 7:
						s.appearanceTab()
					}
					if e := s.errorMsg.Get(); e != "" {
						ui.Text("保存失败："+e).Style(sty.FontSize(12), sty.TextColor(sty.Palette.Danger))
					}
				})
			})
		})
		ui.Show(func() bool {
			t := s.tab.Get()
			return t != 6 && t != 7
		}, func() {
			ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
				ui.Text(func() string {
					if a.settingsDirty.Get() {
						return "有未保存修改"
					}
					if s.saved.Get() {
						return "已保存"
					}
					return ""
				}).Style(smallMuted)
				ui.Spacer()
				ui.PrimaryButton("保存").Disabled(func() bool {
					return !a.settingsDirty.Get() || s.busy.Get()
				}).OnClick(s.saveCurrent)
			})
		})
		s.presetDialog()
		s.detectDialog()
	})
}

// ---- 模型 ----

func (s *settingsState) modelsTab() {
	ui.Column().Style(sty.Gap(8)).Children(func() {
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
			ui.Text("模型配置（OpenAI 兼容）").Style(sty.FontSize(16), sty.FontWeight(sty.Bold), sty.Grow(1))
			ui.Button("添加预设").OnClick(s.openPresetDialog)
			ui.Button("＋ 添加供应商").OnClick(func() {
				s.cfg.Providers = append(s.cfg.Providers, config.ProviderConfig{ID: uuid.NewString(), Name: "新供应商"})
				s.markDirty()
				s.bump()
			})
		})
		ui.Text("一个供应商只需填写一次 Base URL / API Key，其下可挂多个模型；「检测模型」会请求供应商的 /models 接口，勾选后批量添加。").Style(smallMuted)

		providers := s.cfg.Providers
		if len(providers) == 0 {
			ui.Text("尚未配置供应商，点击右上角「添加供应商」或「添加预设」。").Style(smallMuted)
		}
		for pi := range providers {
			pi := pi
			s.providerSection(pi)
		}

		hasLegacy := false
		for _, m := range s.cfg.Models {
			if m.ProviderID == "" {
				hasLegacy = true
				break
			}
		}
		if hasLegacy {
			ui.Column().Style(cardStyle, sty.Padding(12), sty.Gap(8)).Children(func() {
				ui.Text("未归属供应商的模型").Style(sty.FontWeight(sty.Bold))
				ui.Text("旧式独立模型（自带 Base URL / API Key），建议归入某个供应商。").Style(smallMuted)
				for mi := range s.cfg.Models {
					if s.cfg.Models[mi].ProviderID != "" {
						continue
					}
					mi := mi
					s.modelCard(mi, false)
				}
			})
		}
		ui.Text("配置文件：" + s.configDir).Style(smallMuted)
		ui.Text("点击「设为当前」会立即切换当前模型；其它字段修改需点右下角「保存」。保存后对当前会话下一轮生效；超时 0 表示默认 300s。").Style(smallMuted)
	})
}

func (s *settingsState) providerSection(pi int) {
	p := s.cfg.Providers[pi]
	ui.Column().Style(cardStyle, sty.Padding(12), sty.Gap(8)).Children(func() {
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
			name := p.Name
			if name == "" {
				name = "未命名供应商"
			}
			ui.Text(name).Style(sty.FontWeight(sty.Bold), sty.Grow(1))
			ui.Button("检测模型").OnClick(func() { s.openDetectDialog(pi) })
			ui.Button("＋ 添加模型").OnClick(func() {
				s.cfg.Models = append(s.cfg.Models, config.ModelConfig{
					ID: uuid.NewString(), ProviderID: s.cfg.Providers[pi].ID, Name: "新模型",
				})
				s.markDirty()
				s.bump()
			})
			ui.Button("删除").Tooltip("删除供应商（连同其下模型）").OnClick(func() {
				pid := s.cfg.Providers[pi].ID
				remaining := make([]config.ModelConfig, 0, len(s.cfg.Models))
				for _, m := range s.cfg.Models {
					if m.ProviderID != pid {
						remaining = append(remaining, m)
					}
				}
				s.cfg.Models = remaining
				ps := make([]config.ProviderConfig, 0, len(s.cfg.Providers))
				for i, x := range s.cfg.Providers {
					if i != pi {
						ps = append(ps, x)
					}
				}
				s.cfg.Providers = ps
				s.markDirty()
				s.bump()
			})
		})
		formRow("名称", func() {
			s.textField(p.Name, func(v string) { s.cfg.Providers[pi].Name = v })
		})
		formRow("Base URL", func() {
			s.textField(p.BaseURL, func(v string) { s.cfg.Providers[pi].BaseURL = v })
		})
		formRow("API Key", func() {
			s.passwordField(p.APIKey, func(v string) { s.cfg.Providers[pi].APIKey = v })
		})
		count := 0
		for mi := range s.cfg.Models {
			if s.cfg.Models[mi].ProviderID != p.ID {
				continue
			}
			count++
			mi := mi
			s.modelCard(mi, true)
		}
		if count == 0 {
			ui.Text("该供应商下暂无模型，点击右上角「添加模型」或「检测模型」。").Style(smallMuted)
		}
	})
}

func (s *settingsState) modelCard(mi int, inProvider bool) {
	m := s.cfg.Models[mi]
	active := s.cfg.ActiveModelID == m.ID
	card := sty.Of(cardStyle, sty.Padding(12), sty.Gap(6))
	if active {
		card = sty.Of(card, sty.BorderColor(sty.Palette.Accent))
	}
	ui.Column().Style(card).Children(func() {
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
			label := m.Name
			if label == "" {
				label = m.Model
			}
			if label == "" {
				label = "未命名模型"
			}
			ui.Text(label).Style(sty.FontWeight(sty.Bold), sty.Grow(1))
			if active {
				ui.Text("当前使用").Style(sty.FontSize(11), sty.TextColor(sty.Palette.Success))
			} else {
				ui.Button("设为当前").OnClick(func() { s.activateModel(m.ID) })
			}
			ui.Button("删除").Tooltip("删除模型").OnClick(func() {
				ms := make([]config.ModelConfig, 0, len(s.cfg.Models))
				for i, x := range s.cfg.Models {
					if i != mi {
						ms = append(ms, x)
					}
				}
				s.cfg.Models = ms
				s.markDirty()
				s.bump()
			})
		})
		formRow("显示名", func() {
			s.textField(m.Name, func(v string) { s.cfg.Models[mi].Name = v })
		})
		if !inProvider {
			formRow("Base URL", func() {
				s.textField(m.BaseURL, func(v string) { s.cfg.Models[mi].BaseURL = v })
			})
			formRow("API Key", func() {
				s.passwordField(m.APIKey, func(v string) { s.cfg.Models[mi].APIKey = v })
			})
		}
		formRow("Model ID", func() {
			s.textField(m.Model, func(v string) { s.cfg.Models[mi].Model = v })
		})
		formRow("输入单价/1M", func() {
			s.floatField(m.PriceIn, func(v float64) { s.cfg.Models[mi].PriceIn = v })
		})
		formRow("输出单价/1M", func() {
			s.floatField(m.PriceOut, func(v float64) { s.cfg.Models[mi].PriceOut = v })
		})
		formRow("上下文窗口", func() {
			s.intField(m.ContextWindow, func(v int) { s.cfg.Models[mi].ContextWindow = v })
		})
		formRow("超时（秒）", func() {
			s.intField(m.TimeoutSeconds, func(v int) { s.cfg.Models[mi].TimeoutSeconds = v })
		})
		formRow("发送 agent_id", func() {
			s.boolField(!m.DisableExtraFields, func(v bool) { s.cfg.Models[mi].DisableExtraFields = !v })
		})
	})
}

func (s *settingsState) activateModel(id string) {
	s.cfg.ActiveModelID = id
	s.bump()
	go func() {
		err := s.app.deps.Config.SetActiveModel(id)
		s.app.post(func() {
			if err != nil {
				s.cfg.ActiveModelID = s.app.deps.Config.GetConfig().ActiveModelID
				s.errorMsg.Set(err.Error())
			}
			s.bump()
			s.app.th.refreshModels()
		})
	}()
}

func (s *settingsState) openDetectDialog(pi int) {
	// 检测接口从已保存配置读取 BaseURL/APIKey：先落盘当前编辑
	if err := s.saveConfigCopy(cloneConfig(s.cfg)); err != nil {
		s.errorMsg.Set(err.Error())
		return
	}
	p := s.cfg.Providers[pi]
	name := p.Name
	if name == "" {
		name = p.BaseURL
	}
	s.detect = &detectState{
		providerID:   p.ID,
		providerName: name,
		loading:      true,
		selected:     map[string]*ui.Signal[bool]{},
	}
	s.detectOpen.Set(true)
	s.bump()
	pid := p.ID
	go func() {
		list, err := s.app.deps.Config.DetectProviderModels(pid)
		s.app.post(func() {
			if s.detect == nil {
				return
			}
			s.detect.loading = false
			if err != nil {
				s.detect.errMsg = err.Error()
				s.bump()
				return
			}
			existing := map[string]bool{}
			for _, m := range s.cfg.Models {
				if m.ProviderID == pid {
					existing[m.Model] = true
				}
			}
			var fresh []string
			for _, id := range list {
				if !existing[id] {
					fresh = append(fresh, id)
				}
			}
			s.detect.models = fresh
			s.detect.selected = map[string]*ui.Signal[bool]{}
			if len(fresh) == 0 {
				s.detect.errMsg = "该供应商的模型已全部添加。"
			} else {
				for _, id := range fresh {
					s.detect.selected[id] = ui.NewSignal(true)
				}
			}
			s.bump()
		})
	}()
}

func selectedCount(m map[string]*ui.Signal[bool]) int {
	n := 0
	for _, sig := range m {
		if sig.Get() {
			n++
		}
	}
	return n
}

func (s *settingsState) confirmDetect() {
	d := s.detect
	if d == nil {
		return
	}
	for _, id := range d.models {
		sel := d.selected[id]
		if sel != nil && sel.Peek() {
			s.cfg.Models = append(s.cfg.Models, config.ModelConfig{
				ID: uuid.NewString(), ProviderID: d.providerID, Name: id, Model: id,
			})
		}
	}
	s.detect = nil
	s.detectOpen.Set(false)
	s.markDirty()
	s.bump()
}

func (s *settingsState) detectDialog() {
	ui.Dialog(s.detectOpen, func(panel ui.Element) {
		panel.Style(sty.Width(560), sty.Padding(20), sty.Gap(12))
		ui.Dynamic(func() {
			_ = s.rev.Get()
			d := s.detect
			if d == nil {
				return
			}
			ui.Text("检测可用模型").Style(sty.FontSize(16), sty.FontWeight(sty.Bold))
			ui.Text("供应商：" + d.providerName).Style(mutedText)
			if d.loading {
				ui.Text("正在请求 /models…").Style(smallMuted)
			}
			if d.errMsg != "" {
				ui.Text(d.errMsg).Style(sty.FontSize(12), sty.TextColor(sty.Palette.Danger))
			}
			if !d.loading && len(d.models) > 0 {
				ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
					ui.Button("全选").OnClick(func() {
						for _, sel := range d.selected {
							sel.Set(true)
						}
					})
					ui.Button("全不选").OnClick(func() {
						for _, sel := range d.selected {
							sel.Set(false)
						}
					})
					ui.Text(func() string {
						return fmt.Sprintf("已选 %d / %d", selectedCount(d.selected), len(d.models))
					}).Style(smallMuted)
				})
				ui.ScrollView().Style(sty.MaxHeight(280)).Children(func() {
					for _, id := range d.models {
						sel := d.selected[id]
						if sel == nil {
							continue
						}
						ui.Checkbox(sel, id)
					}
				})
			}
			ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Justify(sty.End)).Children(func() {
				ui.Button("取消").OnClick(func() {
					s.detectOpen.Set(false)
					s.detect = nil
				})
				ui.PrimaryButton("添加选中").Disabled(func() bool {
					return d.loading || selectedCount(d.selected) == 0
				}).OnClick(s.confirmDetect)
			})
		})
	})
}

func (s *settingsState) openPresetDialog() {
	p := &providerPresets[0]
	s.presetCur = p.ID
	s.presetName.Set(p.Name)
	s.initPresetSelection(p)
	s.presetOpen.Set(true)
	s.bump()
}

func (s *settingsState) initPresetSelection(p *providerPreset) {
	s.presetSel = map[string]*ui.Signal[bool]{}
	hasRecommended := false
	for _, m := range p.Models {
		if m.Recommended {
			hasRecommended = true
		}
	}
	for _, m := range p.Models {
		s.presetSel[m.ID] = ui.NewSignal(!hasRecommended || m.Recommended)
	}
}

func (s *settingsState) confirmPreset() {
	p := findProviderPreset(s.presetCur)
	providerID := uuid.NewString()
	s.cfg.Providers = append(s.cfg.Providers, config.ProviderConfig{
		ID: providerID, Name: p.Name, BaseURL: p.BaseURL,
	})
	for _, m := range p.Models {
		sel := s.presetSel[m.ID]
		if sel == nil || !sel.Peek() {
			continue
		}
		s.cfg.Models = append(s.cfg.Models, config.ModelConfig{
			ID: uuid.NewString(), ProviderID: providerID, Name: m.Name, Model: m.ID,
			ContextWindow: m.ContextWindow,
		})
	}
	s.presetOpen.Set(false)
	s.markDirty()
	s.bump()
}

func (s *settingsState) presetDialog() {
	ui.Dialog(s.presetOpen, func(panel ui.Element) {
		panel.Style(sty.Width(600), sty.Padding(20), sty.Gap(12))
		ui.Dynamic(func() {
			_ = s.rev.Get()
			p := findProviderPreset(s.presetCur)
			ui.Text("添加预设供应商").Style(sty.FontSize(16), sty.FontWeight(sty.Bold))
			ui.Text("选择供应商与候选模型；添加后填写 API Key 并保存即可使用。").Style(mutedText)
			formRow("供应商", func() {
				sel := ui.Select(s.presetName, func() []string {
					out := make([]string, 0, len(providerPresets))
					for _, x := range providerPresets {
						out = append(out, x.Name)
					}
					return out
				})
				sel.Label("供应商")
				sel.Style(sty.Grow(1), sty.MaxWidth(360))
				ui.Watch(func() string { return s.presetName.Get() }, func(name, _ string) {
					for i := range providerPresets {
						if providerPresets[i].Name == name && providerPresets[i].ID != s.presetCur {
							s.presetCur = providerPresets[i].ID
							s.initPresetSelection(&providerPresets[i])
							s.bump()
							return
						}
					}
				})
			})
			formRow("Base URL", func() {
				ui.Text(p.BaseURL).Style(smallMuted)
			})
			if p.Note != "" {
				ui.Text(p.Note).Style(smallMuted)
			}
			for _, m := range p.Models {
				sel := s.presetSel[m.ID]
				if sel == nil {
					continue
				}
				label := m.Name + "  (" + m.ID + ")"
				if m.Note != "" {
					label += " · " + m.Note
				}
				ui.Checkbox(sel, label)
			}
			if p.DocsURL != "" {
				ui.Text("文档：" + p.DocsURL).Style(smallMuted)
			}
			ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Justify(sty.End)).Children(func() {
				ui.Button("取消").OnClick(func() { s.presetOpen.Set(false) })
				ui.PrimaryButton("添加选中模型").Disabled(func() bool {
					return selectedCount(s.presetSel) == 0
				}).OnClick(s.confirmPreset)
			})
		})
	})
}

// ---- Skills ----

func newSkillConfig() config.SkillConfig {
	return config.SkillConfig{ID: uuid.NewString(), Name: "新 Skill", Enabled: true}
}

func isDirSkill(sk config.SkillConfig) bool {
	return sk.Source == config.SkillSourceUserDir || sk.Source == config.SkillSourceProjectDir
}

func (s *settingsState) skillsTab() {
	ui.Column().Style(sty.Gap(8)).Children(func() {
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
			ui.Text("Skills（可复用指令包）").Style(sty.FontSize(16), sty.FontWeight(sty.Bold), sty.Grow(1))
			ui.Button("＋ 添加 Skill").OnClick(func() {
				s.cfg.Skills = append(s.cfg.Skills, newSkillConfig())
				s.markDirty()
				s.bump()
			})
		})
		ui.Text("启用的 Skill 会追加到主 Agent 的动态上下文尾部（不破坏提示词缓存前缀）；保存后对当前会话下一轮生效。").Style(smallMuted)
		s.skillsEditor(&s.cfg.Skills)
	})
}

func (s *settingsState) skillsEditor(skills *[]config.SkillConfig) {
	ui.Column().Style(sty.Gap(8)).Children(func() {
		list := *skills
		if len(list) == 0 {
			ui.Text("暂无 Skill。").Style(smallMuted)
		}
		for i := range list {
			i := i
			sk := list[i]
			readOnly := isDirSkill(sk)
			ui.Column().Style(cardStyle, sty.Padding(12), sty.Gap(6)).Children(func() {
				ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
					title := sk.Name
					if title == "" {
						title = sk.ID
					}
					ui.Text(title).Style(sty.FontWeight(sty.Bold), sty.Grow(1))
					if readOnly {
						ui.Text("目录来源 · 只读").Style(smallMuted)
					} else {
						ui.Button("删除").Tooltip("删除 Skill").OnClick(func() {
							next := make([]config.SkillConfig, 0, len(*skills))
							for j, x := range *skills {
								if j != i {
									next = append(next, x)
								}
							}
							*skills = next
							s.markDirty()
							s.bump()
						})
					}
				})
				if readOnly {
					ui.Text("说明：" + sk.Description).Style(smallMuted)
					ui.Text(truncateText(strings.TrimSpace(sk.Prompt), 300)).Selectable().Style(smallMuted)
				} else {
					formRow("名称", func() {
						s.textField(sk.Name, func(v string) { (*skills)[i].Name = v })
					})
					formRow("说明", func() {
						s.textField(sk.Description, func(v string) { (*skills)[i].Description = v })
					})
					formRow("指令内容", func() {
						s.areaField(sk.Prompt, func(v string) { (*skills)[i].Prompt = v })
					})
					formRow("启用", func() {
						s.boolField(sk.Enabled, func(v bool) { (*skills)[i].Enabled = v })
					})
				}
			})
		}
	})
}

// ---- MCP ----

func newMCPServerConfig() config.MCPServerConfig {
	return config.MCPServerConfig{ID: uuid.NewString(), Name: "新 MCP Server", Transport: "auto", Enabled: true}
}

func mcpUsesStdio(m config.MCPServerConfig) bool {
	if m.Transport == "stdio" {
		return true
	}
	if m.Transport == "http" || m.Transport == "sse" {
		return false
	}
	if strings.TrimSpace(m.Command) != "" {
		return true
	}
	return strings.TrimSpace(m.URL) == ""
}

func (s *settingsState) mcpTestSignals(id string) (*ui.Signal[bool], *ui.Signal[string]) {
	l, ok := s.mcpTestLoading[id]
	if !ok {
		l = ui.NewSignal(false)
		s.mcpTestLoading[id] = l
	}
	r, ok := s.mcpTestResult[id]
	if !ok {
		r = ui.NewSignal("")
		s.mcpTestResult[id] = r
	}
	return l, r
}

func (s *settingsState) mcpTab() {
	ui.Column().Style(sty.Gap(8)).Children(func() {
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
			ui.Text("MCP Server（外部工具）").Style(sty.FontSize(16), sty.FontWeight(sty.Bold), sty.Grow(1))
			ui.Button("＋ 添加 MCP Server").OnClick(func() {
				s.cfg.MCPServers = append(s.cfg.MCPServers, newMCPServerConfig())
				s.markDirty()
				s.bump()
			})
		})
		ui.Text("支持 stdio 与 HTTP/SSE 远程连接。已启用 Server 在新建会话或配置变更后连接，工具以 mcp_<server>_<tool> 暴露给主 Agent；默认每次调用需审批（可「批准并记住」）。「只读工具免审批」仅对服务器声明 readOnlyHint=true 的工具跳过审批，默认关闭——该注解来自服务器，不可完全信任。").Style(smallMuted)
		s.mcpEditor(&s.cfg.MCPServers)
	})
}

func (s *settingsState) mcpEditor(mcps *[]config.MCPServerConfig) {
	ui.Column().Style(sty.Gap(8)).Children(func() {
		list := *mcps
		if len(list) == 0 {
			ui.Text("暂无 MCP Server。").Style(smallMuted)
		}
		for i := range list {
			i := i
			s.mcpCard(mcps, i, list[i])
		}
	})
}

func (s *settingsState) mcpCard(mcps *[]config.MCPServerConfig, i int, m config.MCPServerConfig) {
	tr := m.Transport
	if tr == "" {
		tr = "auto"
	}
	stdio := mcpUsesStdio(m)
	ui.Column().Style(cardStyle, sty.Padding(12), sty.Gap(6)).Children(func() {
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
			title := m.Name
			if title == "" {
				title = m.ID
			}
			ui.Text(title).Style(sty.FontWeight(sty.Bold), sty.Grow(1))
			if m.Enabled {
				ui.Text("已启用").Style(smallMuted)
			} else {
				ui.Text("未启用").Style(smallMuted)
			}
			ui.Button("删除").Tooltip("删除 MCP Server").OnClick(func() {
				next := make([]config.MCPServerConfig, 0, len(*mcps))
				for j, x := range *mcps {
					if j != i {
						next = append(next, x)
					}
				}
				*mcps = next
				s.markDirty()
				s.bump()
			})
		})
		formRow("名称", func() {
			s.textField(m.Name, func(v string) { (*mcps)[i].Name = v })
		})
		formRow("连接方式", func() {
			sig := ui.NewSignal(tr)
			sel := ui.Select(sig, []string{"auto", "stdio", "http", "sse"})
			sel.Label("连接方式")
			sel.Style(sty.Grow(1), sty.MaxWidth(260))
			sel.OnChange(func() {
				(*mcps)[i].Transport = sig.Peek()
				s.markDirty()
				s.bump()
			})
		})
		if stdio {
			formRow("启动命令", func() {
				s.textField(m.Command, func(v string) { (*mcps)[i].Command = v })
			})
			formRow("参数", func() {
				s.textField(strings.Join(m.Args, ", "), func(v string) { (*mcps)[i].Args = splitCSV(v) })
			})
			formRow("环境变量", func() {
				s.areaField(m.Env, func(v string) { (*mcps)[i].Env = v })
			})
		} else {
			formRow("服务地址", func() {
				s.textField(m.URL, func(v string) { (*mcps)[i].URL = v })
			})
			formRow("请求头", func() {
				s.areaField(m.Headers, func(v string) { (*mcps)[i].Headers = v })
			})
		}
		formRow("启用", func() {
			s.boolField(m.Enabled, func(v bool) { (*mcps)[i].Enabled = v })
		})
		formRow("只读工具免审批", func() {
			s.boolField(m.AutoApproveReadOnly, func(v bool) { (*mcps)[i].AutoApproveReadOnly = v })
		})
		loadSig, resSig := s.mcpTestSignals(m.ID)
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
			ui.Button("测试连接").Disabled(loadSig).OnClick(func() {
				sc := (*mcps)[i]
				s.testMCP(sc, loadSig, resSig)
			})
			ui.Text(func() string {
				if loadSig.Get() {
					return "连接中…"
				}
				return resSig.Get()
			}).Style(smallMuted)
		})
	})
}

func (s *settingsState) testMCP(sc config.MCPServerConfig, loadSig *ui.Signal[bool], resSig *ui.Signal[string]) {
	loadSig.Set(true)
	resSig.Set("")
	go func() {
		names, err := s.app.deps.MCP.TestConnection(sc)
		s.app.post(func() {
			loadSig.Set(false)
			if err != nil {
				resSig.Set("连接失败：" + err.Error())
				return
			}
			toolText := strings.Join(names, ", ")
			if toolText == "" {
				toolText = "（无）"
			}
			resSig.Set("已连接，工具：" + toolText)
		})
	}()
}

// ---- 项目设置 ----

func (s *settingsState) projectTab() {
	ui.Column().Style(sty.Gap(10)).Children(func() {
		ui.Text("项目设置").Style(sty.FontSize(16), sty.FontWeight(sty.Bold))
		ui.Text("项目级配置来自 " + s.agentDir + "；加载前需确认信任，高危配置会被自动拉黑。保存后下次构建 Agent 时生效。").Style(smallMuted)
		s.projectTrustSection()
		s.projectAgentsSection()

		ui.Column().Style(cardStyle, sty.Padding(12), sty.Gap(6)).Children(func() {
			ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
				ui.Text("项目专属 Skills").Style(sty.FontWeight(sty.Bold), sty.Grow(1))
				ui.Button("＋ 添加 Skill").OnClick(func() {
					s.project.Skills = append(s.project.Skills, newSkillConfig())
					s.markDirty()
					s.bump()
				})
			})
			s.skillsEditor(&s.project.Skills)
		})

		ui.Column().Style(cardStyle, sty.Padding(12), sty.Gap(6)).Children(func() {
			ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
				ui.Text("项目专属 MCP Server").Style(sty.FontWeight(sty.Bold), sty.Grow(1))
				ui.Button("＋ 添加 MCP Server").OnClick(func() {
					s.project.MCPServers = append(s.project.MCPServers, newMCPServerConfig())
					s.markDirty()
					s.bump()
				})
			})
			s.mcpEditor(&s.project.MCPServers)
		})

		ui.Column().Style(cardStyle, sty.Padding(12), sty.Gap(6)).Children(func() {
			ui.Text("主 Agent 覆盖（.aidog/main.yml）").Style(sty.FontWeight(sty.Bold))
			s.projectMainEditor()
		})
		ui.Show(func() bool { return s.projectMsg.Get() != "" }, func() {
			ui.Text(s.projectMsg).Style(smallMuted)
		})
		ui.Text("保存会一并提交项目配置、work agent 定义与全局「自动优化 Agent」开关（分别写入 .aidog 与全局配置）。").Style(smallMuted)
	})
}

func (s *settingsState) projectTrustSection() {
	ui.Column().Style(cardStyle, sty.Padding(12), sty.Gap(6)).Children(func() {
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
			ui.Text("项目配置").Style(sty.FontWeight(sty.Bold), sty.Grow(1))
			st := s.projectStatus
			if st != nil {
				switch st.Status {
				case config.ProjectUntrusted:
					ui.Button("信任项目配置").OnClick(func() { s.updateTrust("trust") })
				case config.ProjectTrusted:
					ui.Button("取消信任").OnClick(func() { s.updateTrust("untrust") })
				case config.ProjectBlocked:
					ui.Button("解除拉黑").OnClick(func() { s.updateTrust("unblock") })
				}
			}
		})
		if s.projectStatus == nil {
			ui.Text("设置工作区后可查看项目配置状态。").Style(smallMuted)
			return
		}
		st := s.projectStatus
		formRow("信任状态", func() {
			ui.Badge(string(st.Status))
		})
		if st.Audit.Blocked {
			ui.Text("存在高危配置").Style(sty.FontSize(12), sty.TextColor(sty.Palette.Danger))
		}
		formRow("审计统计", func() {
			ui.Text(fmt.Sprintf("高危 %d · 中危 %d · 低危 %d", st.Audit.HighCount, st.Audit.MediumCount, st.Audit.LowCount)).Style(smallMuted)
		})
		formRow("项目根目录", func() {
			ui.Text(st.Root).Style(smallMuted)
		})
		if len(st.Audit.Findings) > 0 {
			ui.Text("审计发现").Style(sty.FontSize(12), sty.FontWeight(sty.Bold))
			for _, f := range st.Audit.Findings {
				ui.Text(fmt.Sprintf("[%s] %s · %s · %s", f.Severity, f.Rule, f.File, f.Evidence)).Style(smallMuted)
			}
		}
	})
}

func (s *settingsState) updateTrust(action string) {
	s.projectMsg.Set("")
	var err error
	switch action {
	case "trust":
		err = s.app.deps.Config.TrustProject()
	case "untrust":
		err = s.app.deps.Config.UntrustProject()
	case "unblock":
		err = s.app.deps.Config.UnblockProject()
	}
	if err != nil {
		s.projectMsg.Set(err.Error())
		return
	}
	if st, e := s.app.deps.Config.GetProjectStatus(); e == nil {
		cp := st
		s.projectStatus = &cp
	}
	switch action {
	case "trust":
		s.projectMsg.Set("已信任项目配置")
	case "untrust":
		s.projectMsg.Set("已取消信任")
	case "unblock":
		s.projectMsg.Set("已解除拉黑，请再次确认信任")
	}
	s.bump()
}

func (s *settingsState) projectAgentsSection() {
	ui.Column().Style(cardStyle, sty.Padding(12), sty.Gap(8)).Children(func() {
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
			ui.Text("项目 Agent（work agent）").Style(sty.FontWeight(sty.Bold), sty.Grow(1))
			ui.Button("＋ 添加 Agent").Disabled(s.agentDir == "").OnClick(func() {
				s.agents = append(s.agents, agentspec.Spec{Name: "新 Agent"})
				s.markDirty()
				s.bump()
			})
			ui.Button("优化 Agent").Disabled(func() bool {
				return s.agentDir == "" || s.app.activeID.Peek() == "" || s.smithBusy.Get()
			}).Tooltip("运行 agent-smith 优化项目 Agent").OnClick(s.optimizeAgents)
		})
		ui.Show(func() bool { return s.smithMsg.Get() != "" }, func() {
			ui.Text(s.smithMsg).Style(smallMuted)
		})
		if s.agentDir == "" {
			ui.Text("未设置工作区，请先在左侧「项目」选择目录。").Style(smallMuted)
		}
		ui.Text("目录：" + s.agentDir).Style(smallMuted)
		ui.Text("每个 Agent 对应 .aidog/agents 下的一个 .yml 文件：agent_id（自动生成固化，唯一不变）/ name / description / system_prompt / model / tools / skills / mcp_servers / max_turns / budget / context。").Style(smallMuted)
		formRow("自动优化 Agent", func() {
			s.boolField(s.cfg.AgentSmithAuto, func(v bool) { s.cfg.AgentSmithAuto = v })
			ui.Text("任务失败/取消后自动运行 agent-smith（写配置仍需审批）").Style(smallMuted)
		})
		if len(s.agents) == 0 {
			ui.Text("暂无项目 Agent，点击右上角「添加 Agent」创建。").Style(smallMuted)
		}
		for i := range s.agents {
			i := i
			s.agentCard(i)
		}
	})
}

func (s *settingsState) toolNames() []string {
	out := make([]string, 0, len(s.cfg.ToolCatalog))
	for _, t := range s.cfg.ToolCatalog {
		out = append(out, t.Name)
	}
	return out
}

func (s *settingsState) skillNames() []string {
	var out []string
	seen := map[string]bool{}
	for _, sk := range append(append([]config.SkillConfig{}, s.cfg.Skills...), s.project.Skills...) {
		v := sk.Name
		if v == "" {
			v = sk.ID
		}
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

func (s *settingsState) mcpNames() []string {
	var out []string
	seen := map[string]bool{}
	for _, m := range append(append([]config.MCPServerConfig{}, s.cfg.MCPServers...), s.project.MCPServers...) {
		v := m.Name
		if v == "" {
			v = m.ID
		}
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// modelSelectRow 生成模型覆盖下拉：选中为 "defaultLabel" 时置空，否则写入匹配的模型 ID。
func (s *settingsState) modelSelectRow(current string, defaultLabel string, onChange func(string)) {
	opts := []string{defaultLabel}
	label := defaultLabel
	if current != "" {
		found := false
		for _, m := range s.cfg.Models {
			if m.ID == current || m.Name == current || m.Model == current {
				label = modelDisplayLabel(m)
				found = true
				break
			}
		}
		if !found {
			label = current
			opts = append(opts, current)
		}
	}
	for _, m := range s.cfg.Models {
		opts = append(opts, modelDisplayLabel(m))
	}
	sig := ui.NewSignal(label)
	sel := ui.Select(sig, opts)
	sel.Label("模型覆盖")
	sel.Style(sty.Grow(1), sty.MaxWidth(420))
	sel.OnChange(func() {
		v := sig.Peek()
		if v == defaultLabel {
			onChange("")
			s.markDirty()
			return
		}
		for _, m := range s.cfg.Models {
			if modelDisplayLabel(m) == v {
				onChange(m.ID)
				s.markDirty()
				return
			}
		}
		onChange(v)
		s.markDirty()
	})
}

func (s *settingsState) agentCard(i int) {
	ag := s.agents[i]
	ui.Column().Style(cardStyle, sty.Padding(12), sty.Gap(6)).Children(func() {
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
			title := ag.Name
			if title == "" {
				title = "未命名 Agent"
			}
			ui.Text(title).Style(sty.FontWeight(sty.Bold), sty.Grow(1))
			ui.Button("撤销优化").Disabled(ag.Name == "").Tooltip("撤销上次优化").OnClick(func() {
				s.restoreAgentByName(ag.Name)
			})
			ui.Button("删除").Tooltip("删除 Agent").OnClick(func() {
				s.removeAgentAt(i, ag.Name)
			})
		})
		formRow("名称", func() {
			s.textField(ag.Name, func(v string) { s.agents[i].Name = v })
		})
		formRow("说明", func() {
			s.textField(ag.Description, func(v string) { s.agents[i].Description = v })
		})
		formRow("系统提示词", func() {
			s.areaField(ag.SystemPrompt, func(v string) { s.agents[i].SystemPrompt = v })
		})
		formRow("模型覆盖", func() {
			s.modelSelectRow(ag.Model, "跟随当前模型", func(v string) { s.agents[i].Model = v })
		})
		formRow("工具集", func() {
			sig := ui.NewSignalFunc[[]string](append([]string(nil), ag.Tools...), nil)
			tf := ui.TokenField(sig, s.toolNames())
			tf.Label("工具集")
			tf.Style(sty.Grow(1))
			tf.OnChange(func() {
				s.agents[i].Tools = append([]string(nil), sig.Peek()...)
				s.markDirty()
			})
		})
		formRow("Skills", func() {
			sig := ui.NewSignalFunc[[]string](append([]string(nil), ag.Skills...), nil)
			tf := ui.TokenField(sig, s.skillNames())
			tf.Label("Skills")
			tf.Style(sty.Grow(1))
			tf.OnChange(func() {
				s.agents[i].Skills = append([]string(nil), sig.Peek()...)
				s.markDirty()
			})
		})
		formRow("MCP Servers", func() {
			sig := ui.NewSignalFunc[[]string](append([]string(nil), ag.MCPServers...), nil)
			tf := ui.TokenField(sig, s.mcpNames())
			tf.Label("MCP Servers")
			tf.Style(sty.Grow(1))
			tf.OnChange(func() {
				s.agents[i].MCPServers = append([]string(nil), sig.Peek()...)
				s.markDirty()
			})
		})
		formRow("最大轮数", func() {
			s.intField(ag.MaxTurns, func(v int) { s.agents[i].MaxTurns = v })
		})
		formRow("预算：最大步骤", func() {
			s.intField(ag.Budget.MaxSteps, func(v int) { s.agents[i].Budget.MaxSteps = v })
		})
		formRow("最大 Token", func() {
			s.intField(int(ag.Budget.MaxTokens), func(v int) { s.agents[i].Budget.MaxTokens = int64(v) })
		})
		formRow("最大时长(秒)", func() {
			s.intField(ag.Budget.MaxDurationSeconds, func(v int) { s.agents[i].Budget.MaxDurationSeconds = v })
		})
		formRow("最大工具调用", func() {
			s.intField(ag.Budget.MaxToolCalls, func(v int) { s.agents[i].Budget.MaxToolCalls = v })
		})
		formRow("最大成本(元)", func() {
			s.floatField(ag.Budget.MaxCost, func(v float64) { s.agents[i].Budget.MaxCost = v })
		})
		formRow("最大重试", func() {
			s.intField(ag.Budget.MaxRetries, func(v int) { s.agents[i].Budget.MaxRetries = v })
		})
		formRow("压缩阈值（0-1）", func() {
			s.floatField(ag.Context.CompressThreshold, func(v float64) { s.agents[i].Context.CompressThreshold = v })
		})
		formRow("保留最近轮数", func() {
			s.intField(ag.Context.KeepRecent, func(v int) { s.agents[i].Context.KeepRecent = v })
		})
		meta := ag.Name + ".yml"
		if ag.AgentID != "" {
			meta += "  ·  " + ag.AgentID
		}
		ui.Text(meta).Style(smallMuted)
	})
}

func (s *settingsState) removeAgentAt(i int, name string) {
	if strings.TrimSpace(name) != "" {
		if err := s.app.deps.Config.DeleteProjectAgent(name); err != nil {
			s.errorMsg.Set(err.Error())
			return
		}
	}
	next := make([]agentspec.Spec, 0, len(s.agents))
	for j, x := range s.agents {
		if j != i {
			next = append(next, x)
		}
	}
	s.agents = next
	s.bump()
}

func (s *settingsState) restoreAgentByName(name string) {
	if strings.TrimSpace(name) == "" {
		return
	}
	s.smithMsg.Set("")
	backups, err := s.app.deps.Config.ListAgentBackups(name)
	if err != nil {
		s.errorMsg.Set(err.Error())
		return
	}
	if len(backups) == 0 {
		s.smithMsg.Set("「" + name + "」没有可撤销的备份")
		return
	}
	if err := s.app.deps.Config.RestoreProjectAgent(name, backups[0].Path); err != nil {
		s.errorMsg.Set(err.Error())
		return
	}
	if agents, err := s.app.deps.Config.GetProjectAgents(); err == nil {
		s.agents = agents
	}
	s.smithMsg.Set("已撤销「" + name + "」上次优化")
	s.bump()
}

func (s *settingsState) optimizeAgents() {
	id := s.app.activeID.Peek()
	if id == "" {
		return
	}
	s.smithBusy.Set(true)
	s.smithMsg.Set("")
	go func() {
		err := s.app.deps.Chats.OptimizeAgents(id)
		s.app.post(func() {
			s.smithBusy.Set(false)
			if err != nil {
				s.smithMsg.Set(err.Error())
				return
			}
			s.smithMsg.Set("agent-smith 已启动；结果会显示在当前对话的事件流中。")
		})
	}()
}

func (s *settingsState) projectMainEditor() {
	main := s.project.Main
	formRow("模型覆盖", func() {
		s.modelSelectRow(main.Model, "跟随全局激活模型", func(v string) { s.project.Main.Model = v })
	})
	formRow("工具", func() {
		sig := ui.NewSignalFunc[[]string](append([]string(nil), main.Tools...), nil)
		tf := ui.TokenField(sig, s.toolNames())
		tf.Label("工具")
		tf.Style(sty.Grow(1))
		tf.OnChange(func() {
			s.project.Main.Tools = append([]string(nil), sig.Peek()...)
			s.markDirty()
		})
	})
	formRow("Skills", func() {
		sig := ui.NewSignalFunc[[]string](append([]string(nil), main.Skills...), nil)
		tf := ui.TokenField(sig, s.skillNames())
		tf.Label("Skills")
		tf.Style(sty.Grow(1))
		tf.OnChange(func() {
			s.project.Main.Skills = append([]string(nil), sig.Peek()...)
			s.markDirty()
		})
	})
	formRow("MCP Servers", func() {
		sig := ui.NewSignalFunc[[]string](append([]string(nil), main.MCPServers...), nil)
		tf := ui.TokenField(sig, s.mcpNames())
		tf.Label("MCP Servers")
		tf.Style(sty.Grow(1))
		tf.OnChange(func() {
			s.project.Main.MCPServers = append([]string(nil), sig.Peek()...)
			s.markDirty()
		})
	})
	ui.Text("执行预算（0 = 按模型上下文窗口自动）").Style(sty.FontSize(12), sty.FontWeight(sty.Bold))
	formRow("最大步骤", func() {
		s.intField(main.Budget.MaxSteps, func(v int) { s.project.Main.Budget.MaxSteps = v })
	})
	formRow("最大 Token", func() {
		s.intField(int(main.Budget.MaxTokens), func(v int) { s.project.Main.Budget.MaxTokens = int64(v) })
	})
	formRow("最大时长(秒)", func() {
		s.intField(main.Budget.MaxDurationSeconds, func(v int) { s.project.Main.Budget.MaxDurationSeconds = v })
	})
	formRow("最大工具调用", func() {
		s.intField(main.Budget.MaxToolCalls, func(v int) { s.project.Main.Budget.MaxToolCalls = v })
	})
	formRow("最大成本(元)", func() {
		s.floatField(main.Budget.MaxCost, func(v float64) { s.project.Main.Budget.MaxCost = v })
	})
	formRow("最大重试", func() {
		s.intField(main.Budget.MaxRetries, func(v int) { s.project.Main.Budget.MaxRetries = v })
	})
	ui.Text("上下文压缩（阈值 0-1，0 = 默认 0.7）").Style(sty.FontSize(12), sty.FontWeight(sty.Bold))
	formRow("触发阈值", func() {
		s.floatField(main.Context.CompressThreshold, func(v float64) { s.project.Main.Context.CompressThreshold = v })
	})
	formRow("保留最近轮数", func() {
		s.intField(main.Context.KeepRecent, func(v int) { s.project.Main.Context.KeepRecent = v })
	})
}

// ---- 安全 ----

func (s *settingsState) securityTab() {
	ui.Column().Style(sty.Gap(8)).Children(func() {
		ui.Text("Shell 白名单").Style(sty.FontSize(16), sty.FontWeight(sty.Bold))
		ui.Text("run_shell 白名单内的命令免审批直接执行；白名单外命令需用户批准。其他语言（如 node / python / cargo / mvn）把对应构建、测试命令加入白名单即可免审批，未加入则逐次审批。go 仅放行 build/test/vet/fmt/version；git 仅放行 status/diff/log/show 与 branch 的列分支形式（如 branch -a），branch -D/-m、push/commit/reset 等写操作一律需审批（不受白名单影响）。保存后对当前会话下一轮生效。").Style(smallMuted)
		if len(s.cfg.ShellWhitelist) == 0 {
			ui.Text("白名单为空：所有 run_shell 命令都需审批。").Style(smallMuted)
		}
		for i := range s.cfg.ShellWhitelist {
			i := i
			w := s.cfg.ShellWhitelist[i]
			ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
				ui.Text(w).Style(sty.FontSize(12), sty.Grow(1))
				ui.Button("删除").Tooltip("删除白名单项").OnClick(func() {
					next := make([]string, 0, len(s.cfg.ShellWhitelist))
					for j, x := range s.cfg.ShellWhitelist {
						if j != i {
							next = append(next, x)
						}
					}
					s.cfg.ShellWhitelist = next
					s.markDirty()
					s.bump()
				})
			})
		}
		ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(8), sty.Align(sty.Center)).Children(func() {
			in := ui.TextInput(s.newWhitelist)
			in.Placeholder("程序名，如 node")
			in.Style(sty.Width(220))
			in.OnSubmit(s.addWhitelistEntry)
			ui.Button("添加").OnClick(s.addWhitelistEntry)
		})
	})
}

func (s *settingsState) addWhitelistEntry() {
	v := strings.TrimSpace(s.newWhitelist.Peek())
	if v == "" {
		return
	}
	for _, x := range s.cfg.ShellWhitelist {
		if x == v {
			s.newWhitelist.Set("")
			return
		}
	}
	s.cfg.ShellWhitelist = append(s.cfg.ShellWhitelist, v)
	s.newWhitelist.Set("")
	s.markDirty()
	s.bump()
}

// ---- 可观测性 ----

func telemetryModeOf(tc config.TelemetryConfig) string {
	if tc.Mode != "" {
		if tc.Mode == "duckdb" { // 旧配置值兼容
			return "sqlite"
		}
		return tc.Mode
	}
	if tc.Enabled {
		return "otlp"
	}
	return "off"
}

func (s *settingsState) telemetryTab() {
	mode := telemetryModeOf(s.cfg.Telemetry)
	ui.Column().Style(sty.Gap(8)).Children(func() {
		ui.Text("可观测性").Style(sty.FontSize(16), sty.FontWeight(sty.Bold))
		ui.Text("LLM 调用与工具执行会生成 span。可写入本地 SQLite（spans 表）留存，或通过 OTLP/HTTP 导出到 collector；也可以关闭。修改后需重启应用生效。").Style(smallMuted)
		formRow("输出方式", func() {
			labels := []string{"关闭", "写入 SQLite（本地）", "导出到 OTLP/HTTP"}
			cur := "关闭"
			switch mode {
			case "sqlite":
				cur = "写入 SQLite（本地）"
			case "otlp":
				cur = "导出到 OTLP/HTTP"
			}
			sig := ui.NewSignal(cur)
			sel := ui.Select(sig, labels)
			sel.Label("输出方式")
			sel.Style(sty.Grow(1), sty.MaxWidth(320))
			sel.OnChange(func() {
				l := sig.Peek()
				switch l {
				case "写入 SQLite（本地）":
					s.cfg.Telemetry.Mode = "sqlite"
					s.cfg.Telemetry.Enabled = true
				case "导出到 OTLP/HTTP":
					s.cfg.Telemetry.Mode = "otlp"
					s.cfg.Telemetry.Enabled = true
				default:
					s.cfg.Telemetry.Mode = "off"
					s.cfg.Telemetry.Enabled = false
				}
				s.markDirty()
				s.bump()
			})
		})
		if mode == "otlp" {
			formRow("OTLP Endpoint", func() {
				s.textField(s.cfg.Telemetry.Endpoint, func(v string) { s.cfg.Telemetry.Endpoint = v })
			})
			formRow("明文 HTTP", func() {
				s.boolField(s.cfg.Telemetry.Insecure, func(v bool) { s.cfg.Telemetry.Insecure = v })
			})
		}
	})
}

// ---- 外观 ----

func (s *settingsState) appearanceTab() {
	a := s.app
	ui.Column().Style(sty.Gap(8)).Children(func() {
		ui.Text("外观").Style(sty.FontSize(16), sty.FontWeight(sty.Bold))
		ui.Text("主题切换立即生效并保存到界面偏好；窗口材质需要桌面环境支持（Windows 11 Mica/Acrylic、macOS 材质、Linux 无），部分平台上从「关闭」切换到材质需重启应用生效。").Style(smallMuted)
		formRow("主题", func() {
			labels := []string{"深色", "浅色", "跟随系统"}
			values := []string{"dark", "light", "system"}
			cur := "深色"
			curMode := a.theme.Peek()
			for i, v := range values {
				if v == curMode {
					cur = labels[i]
				}
			}
			sig := ui.NewSignal(cur)
			sel := ui.Select(sig, labels)
			sel.Label("主题")
			sel.Style(sty.Grow(1), sty.MaxWidth(240))
			sel.OnChange(func() {
				label := sig.Peek()
				for i, l := range labels {
					if l == label {
						a.theme.Set(values[i])
					}
				}
				a.applyAppearance()
				a.scheduleSavePrefs()
				s.bump()
			})
		})
		formRow("窗口材质", func() {
			labels := []string{"关闭", "Mica（云母）", "亚克力（Acrylic）", "侧栏玻璃（Sidebar）", "Liquid Glass"}
			values := []string{"", "mica", "acrylic", "sidebar", "glass"}
			cur := "关闭"
			curVib := a.vibrancy.Peek()
			for i, v := range values {
				if v == curVib {
					cur = labels[i]
				}
			}
			sig := ui.NewSignal(cur)
			sel := ui.Select(sig, labels)
			sel.Label("窗口材质")
			sel.Style(sty.Grow(1), sty.MaxWidth(280))
			sel.OnChange(func() {
				label := sig.Peek()
				for i, l := range labels {
					if l == label {
						a.vibrancy.Set(values[i])
					}
				}
				a.applyAppearance()
				a.scheduleSavePrefs()
				s.bump()
			})
		})
		ui.Text("当前界面为原生 GPU 绘制，窗口材质启用时主内容区背景变透明以透出系统模糊材质；未启用时使用主题背景色。").Style(smallMuted)
	})
}

// ---- 用量 ----

func (s *settingsState) usageTab() {
	if !s.usageLoaded {
		s.usageLoaded = true
		go func() {
			rows, err := s.app.deps.Tasks.GetDailyUsage(30)
			s.app.post(func() {
				if err != nil {
					s.usageErr.Set(err.Error())
				} else {
					s.usageRows.Set(rows)
				}
				s.bump()
			})
		}()
	}
	ui.Column().Style(sty.Gap(8)).Children(func() {
		ui.Text("Token 用量（近 30 天）").Style(sty.FontSize(16), sty.FontWeight(sty.Bold))
		ui.Text("每次 LLM 调用的输入/输出 tokens 与成本（元/1M tokens 单价折算）按日汇总。成本随模型设置中的单价实时折算，历史记录不改写。").Style(smallMuted)
		ui.Show(func() bool { return s.usageErr.Get() != "" }, func() {
			ui.Text(s.usageErr).Style(sty.FontSize(12), sty.TextColor(sty.Palette.Danger))
		})
		ui.Dynamic(func() {
			rows := s.usageRows.Get()
			if len(rows) == 0 {
				ui.Text("暂无用量记录").Style(smallMuted)
				return
			}
			var calls, in, out int64
			var cost float64
			for _, r := range rows {
				calls += r.Calls
				in += r.InputTokens
				out += r.OutputTokens
				cost += r.CostTotal
			}
			ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(12)).Children(func() {
				ui.Text("日期").Style(sty.FontSize(12), sty.FontWeight(sty.Bold), sty.Width(100))
				ui.Text("调用").Style(sty.FontSize(12), sty.FontWeight(sty.Bold), sty.Width(60))
				ui.Text("输入 tok").Style(sty.FontSize(12), sty.FontWeight(sty.Bold), sty.Width(120))
				ui.Text("输出 tok").Style(sty.FontSize(12), sty.FontWeight(sty.Bold), sty.Width(120))
				ui.Text("成本（元）").Style(sty.FontSize(12), sty.FontWeight(sty.Bold))
			})
			for _, r := range rows {
				ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(12)).Children(func() {
					ui.Text(r.Date).Style(sty.FontSize(12), sty.Width(100))
					ui.Text(fmt.Sprintf("%d", r.Calls)).Style(sty.FontSize(12), sty.Width(60))
					ui.Text(fmt.Sprintf("%d", r.InputTokens)).Style(sty.FontSize(12), sty.Width(120))
					ui.Text(fmt.Sprintf("%d", r.OutputTokens)).Style(sty.FontSize(12), sty.Width(120))
					ui.Text(fmt.Sprintf("%.2f", r.CostTotal)).Style(sty.FontSize(12))
				})
			}
			ui.Row().Style(sty.Direction(sty.Horizontal), sty.Gap(12)).Children(func() {
				ui.Text("总计").Style(sty.FontSize(12), sty.FontWeight(sty.Bold), sty.Width(100))
				ui.Text(fmt.Sprintf("%d", calls)).Style(sty.FontSize(12), sty.FontWeight(sty.Bold), sty.Width(60))
				ui.Text(fmt.Sprintf("%d", in)).Style(sty.FontSize(12), sty.FontWeight(sty.Bold), sty.Width(120))
				ui.Text(fmt.Sprintf("%d", out)).Style(sty.FontSize(12), sty.FontWeight(sty.Bold), sty.Width(120))
				ui.Text(fmt.Sprintf("%.2f", cost)).Style(sty.FontSize(12), sty.FontWeight(sty.Bold))
			})
		})
	})
}

// ---- 保存 ----

func (s *settingsState) saveConfigCopy(cfg config.Config) error {
	kept := make([]config.SkillConfig, 0, len(cfg.Skills))
	for _, sk := range cfg.Skills {
		if isDirSkill(sk) {
			continue
		}
		kept = append(kept, sk)
	}
	cfg.Skills = kept
	// activeModelId 由 SetActiveModel 单独维护：保存前重新读一次当前值，
	// 避免用打开设置页时的旧快照覆盖 Composer 里刚做的模型切换。
	latest := s.app.deps.Config.GetConfig()
	cfg.ActiveModelID = latest.ActiveModelID
	if err := s.app.deps.Config.SaveConfig(cfg); err != nil {
		return err
	}
	return nil
}

func (s *settingsState) saveCurrent() {
	if s.busy.Peek() {
		return
	}
	s.errorMsg.Set("")
	projectTab := s.tab.Peek() == 3
	cfg := cloneConfig(s.cfg)
	project := s.project
	agents := append([]agentspec.Spec(nil), s.agents...)
	if projectTab {
		kept := make([]config.SkillConfig, 0, len(project.Skills))
		for _, sk := range project.Skills {
			if !isDirSkill(sk) {
				kept = append(kept, sk)
			}
		}
		project.Skills = kept
	}
	s.busy.Set(true)
	go func() {
		var (
			err             error
			reloadedProject *config.ProjectConfig
			reloadedAgents  []agentspec.Spec
			reloadedStatus  *config.ProjectStatus
		)
		if projectTab {
			if err = s.app.deps.Config.SaveProjectConfig(project); err == nil {
				for i := range agents {
					if err = s.app.deps.Config.SaveProjectAgent(agents[i]); err != nil {
						break
					}
				}
			}
		}
		if err == nil {
			err = s.saveConfigCopy(cloneConfig(cfg))
		}
		if err == nil && projectTab {
			if pc, e := s.app.deps.Config.GetProjectConfig(); e == nil {
				reloadedProject = &pc
			}
			if ag, e := s.app.deps.Config.GetProjectAgents(); e == nil {
				reloadedAgents = ag
			}
			if st, e := s.app.deps.Config.GetProjectStatus(); e == nil {
				cp := st
				reloadedStatus = &cp
			}
		}
		s.app.post(func() {
			s.busy.Set(false)
			if err != nil {
				s.errorMsg.Set(err.Error())
				return
			}
			s.cfg.ActiveModelID = s.app.deps.Config.GetConfig().ActiveModelID
			s.saved.Set(true)
			s.app.settingsDirty.Set(false)
			if reloadedProject != nil {
				s.project = *reloadedProject
			}
			if reloadedAgents != nil {
				s.agents = reloadedAgents
			}
			if reloadedStatus != nil {
				s.projectStatus = reloadedStatus
			}
			s.bump()
			s.app.th.refreshModels()
		})
	}()
}
