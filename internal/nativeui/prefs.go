package nativeui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"

	"ai-dog-agent/internal/config"
)

// uiPrefs 界面布局与外观偏好（持久化到 <configDir>/ui.json）。
type uiPrefs struct {
	SidebarWidth float32 `json:"sidebarWidth"`
	ReviewWidth  float32 `json:"reviewWidth"`
	SidebarOpen  *bool   `json:"sidebarOpen,omitempty"`
	ReviewOpen   *bool   `json:"reviewOpen,omitempty"`
	Theme        string  `json:"theme,omitempty"`    // dark | light | system
	Vibrancy     string  `json:"vibrancy,omitempty"` // "" | mica | acrylic | sidebar | glass
}

func prefsPath() string {
	dir, err := config.Dir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "ui.json")
}

func loadUIPrefs() uiPrefs {
	p := uiPrefs{SidebarWidth: 250, ReviewWidth: 380, Theme: "dark"}
	path := prefsPath()
	if path == "" {
		return p
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return p
	}
	_ = json.Unmarshal(b, &p)
	if p.SidebarWidth < 40 {
		p.SidebarWidth = 250
	}
	if p.ReviewWidth < 40 {
		p.ReviewWidth = 380
	}
	if p.Theme == "" {
		p.Theme = "dark"
	}
	return p
}

func saveUIPrefs(p uiPrefs) {
	path := prefsPath()
	if path == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, b, 0o644)
}

// snapshotPrefs 读取当前布局/外观信号（只在主线程调用）。
func (a *App) snapshotPrefs() uiPrefs {
	so, ro := a.sidebarOpen.Peek(), a.reviewOpen.Peek()
	return uiPrefs{
		SidebarWidth: a.sidebarWidth.Peek(),
		ReviewWidth:  a.reviewWidth.Peek(),
		SidebarOpen:  &so,
		ReviewOpen:   &ro,
		Theme:        a.theme.Peek(),
		Vibrancy:     a.vibrancy.Peek(),
	}
}

// scheduleSavePrefs 防抖 400ms 后把界面偏好写入磁盘（只在主线程调用）。
func (a *App) scheduleSavePrefs() {
	p := a.snapshotPrefs()
	a.prefsMu.Lock()
	a.prefsPending = p
	if a.prefsTimer == nil {
		a.prefsTimer = time.AfterFunc(400*time.Millisecond, func() {
			a.prefsMu.Lock()
			pending := a.prefsPending
			a.prefsTimer = nil
			a.prefsMu.Unlock()
			saveUIPrefs(pending)
		})
	}
	a.prefsMu.Unlock()
}

func themeSourceOf(mode string) mygo.ThemeSource {
	switch mode {
	case "light":
		return mygo.ThemeLight
	case "system":
		return mygo.ThemeSystem
	default:
		return mygo.ThemeDark
	}
}

func backgroundColorForTheme(mode string) string {
	switch mode {
	case "light":
		return "#f5f5f7"
	case "system":
		return "light-dark(#f5f5f7, #0d1117)"
	default:
		return "#0d1117"
	}
}

func vibrancyOf(name string) mygo.Vibrancy {
	switch name {
	case "mica":
		return mygo.VibrancyMica
	case "acrylic":
		return mygo.VibrancyAcrylic
	case "sidebar":
		return mygo.VibrancySidebar
	case "glass":
		return mygo.VibrancyGlass
	default:
		return mygo.VibrancyNone
	}
}

// applyTheme 应用主题到 MyGo（后续新建/现有窗口随之切换）。
func (a *App) applyTheme() {
	mygo.Theme.SetSource(themeSourceOf(a.theme.Peek()))
}

// applyAppearance 立即应用主题与窗口材质；部分平台材质改动需重启生效。
func (a *App) applyAppearance() {
	a.applyTheme()
	v := vibrancyOf(a.vibrancy.Peek())
	if w := a.mainWin; w != nil {
		w.SetVibrancy(v)
		if v == mygo.VibrancyNone {
			_ = w.SetBackgroundColor(backgroundColorForTheme(a.theme.Peek()))
		}
	}
}
