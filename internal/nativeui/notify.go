package nativeui

import (
	"log/slog"
	"strings"

	"github.com/egoist/mygo"
)

// 任务完成/失败时发送系统通知：仅在主窗口未聚焦（或隐藏/最小化）时提示，
// 用户正看着窗口时不打扰；点击通知回到对应会话。

// notifyTaskFinished 在对话任务结束时发系统通知。
// ok=false 且 detail 为「已中断」时（用户主动中断）不通知。
func (a *App) notifyTaskFinished(sessionID string, ok bool, detail string) {
	if !ok && strings.TrimSpace(detail) == "已中断" {
		return
	}
	if !mygo.NotificationsSupported() {
		return
	}
	if w := a.mainWin; w != nil && w.IsVisible() && w.IsFocused() {
		return // 用户正在看窗口，界面已有结果
	}
	title := "任务完成"
	if !ok {
		title = "任务失败"
	}
	body := notificationBody(a.sessionTitle(sessionID), detail)
	n := mygo.NewNotification(mygo.NotificationOptions{
		ID:    "task-" + sessionID,
		Title: title,
		Body:  body,
		Group: appTitle,
	})
	sid := sessionID
	n.OnClick(func() {
		a.post(func() {
			a.showMainWindow()
			for _, t := range a.threads.Peek() {
				if t.ID == sid {
					a.selectThread(sid)
					return
				}
			}
		})
	})
	go func() {
		if err := n.Show(); err != nil {
			slog.Warn("发送任务完成通知失败", "err", err)
		}
	}()
}

// sessionTitle 查找会话标题（找不到时返回空串）。
func (a *App) sessionTitle(sessionID string) string {
	for _, t := range a.threads.Peek() {
		if t.ID == sessionID {
			if strings.TrimSpace(t.Title) == "" {
				return "新会话"
			}
			return t.Title
		}
	}
	return ""
}

// notificationBody 组装通知正文：会话标题 + 内容/错误摘要（单行截断）。
func notificationBody(sessionTitle, detail string) string {
	detail = summarizeNotification(detail, 120)
	switch {
	case sessionTitle != "" && detail != "":
		return sessionTitle + "\n" + detail
	case sessionTitle != "":
		return sessionTitle
	default:
		return detail
	}
}

// summarizeNotification 把多行文本压成单行摘要，并按 rune 截断到 max 长度。
func summarizeNotification(s string, max int) string {
	flat := strings.Join(strings.Fields(s), " ")
	r := []rune(flat)
	if len(r) > max {
		return string(r[:max]) + "…"
	}
	return flat
}
