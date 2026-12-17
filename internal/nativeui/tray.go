package nativeui

import (
	"bytes"
	"image"
	"image/png"
	"log/slog"
	"os"

	"github.com/egoist/mygo"
)

// trayIconSize 托盘图标边长（Windows 通知区域 16pt，取 32px 适配高 DPI）。
const trayIconSize = 32

// setupTray 创建系统托盘图标与菜单（需在应用就绪后主线程调用）。
func (a *App) setupTray() {
	raw := a.deps.IconPNG
	if len(raw) == 0 {
		if b, err := os.ReadFile("resources/icon.png"); err == nil {
			raw = b
		}
	}
	icon := scaleTrayIcon(raw)
	if len(icon) == 0 {
		slog.Warn("系统托盘未启用：缺少图标")
		return
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		ID:      appTitle,
		Icon:    icon,
		ToolTip: appTitle + " · 多 Agent 编码助手",
	})
	if err != nil {
		slog.Warn("创建系统托盘失败（继续运行）", "err", err)
		return
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "显示主窗口", Click: func(*mygo.MenuItem, *mygo.Window) { a.showMainWindow() }},
		{Label: "新建会话", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showMainWindow()
			a.newThread()
		}},
		{Label: "设置", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.showMainWindow()
			if a.page.Peek() != "settings" {
				a.openSettings()
			}
		}},
		mygo.Separator(),
		{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { a.quitFromTray() }},
	})
	tray.SetMenu(menu)
	tray.OnClick(a.showMainWindow)
	a.tray = tray
	slog.Info("系统托盘已启用")
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		if a.tray != nil {
			a.tray.Destroy()
			a.tray = nil
		}
	})
}

// showMainWindow 显示并聚焦主窗口（从托盘恢复）。
func (a *App) showMainWindow() {
	w := a.mainWin
	if w == nil {
		return
	}
	if w.IsMinimized() {
		w.Restore()
	}
	w.Show()
	w.Focus()
}

// quitFromTray 托盘菜单退出：先置退出标记，避免被窗口关闭隐藏逻辑拦截。
func (a *App) quitFromTray() {
	a.quitting = true
	mygo.App.Quit()
}

// scaleTrayIcon 将图标 PNG 缩放为 32×32（托盘图标要求小尺寸 PNG）。
func scaleTrayIcon(raw []byte) []byte {
	if len(raw) == 0 {
		return nil
	}
	src, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	b := src.Bounds()
	if b.Dx() == trayIconSize && b.Dy() == trayIconSize {
		return raw
	}
	dst := image.NewNRGBA(image.Rect(0, 0, trayIconSize, trayIconSize))
	for y := 0; y < trayIconSize; y++ {
		for x := 0; x < trayIconSize; x++ {
			sx := b.Min.X + x*b.Dx()/trayIconSize
			sy := b.Min.Y + y*b.Dy()/trayIconSize
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil
	}
	return buf.Bytes()
}
