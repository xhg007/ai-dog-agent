package nativeui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// flatButtonStyle 全局扁平化按钮样式：去掉边框与常驻背景，仅悬停/按下时显示浅色反馈。
// 叠加在 mygo 按钮默认样式之上（后设置的属性优先），保留其尺寸、圆角与交互语义。
var flatButtonStyle = s.Of(
	s.BorderWidth(0),
	s.Background(s.Transparent),
	s.Hover(s.Background(s.Palette.SurfaceHover)),
	s.Pressed(s.Background(s.Palette.SurfacePressed)),
)

// appButton 全局扁平化按钮（替代 ui.Button）：支持字符串或动态文本标签。
func appButton[V ui.StringValue](label V) ui.Element {
	return ui.Button(label).Style(flatButtonStyle)
}
