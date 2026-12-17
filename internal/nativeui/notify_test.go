package nativeui

import "testing"

func TestSummarizeNotification(t *testing.T) {
	got := summarizeNotification("第一行\n\n第二行  多余空格", 100)
	if got != "第一行 第二行 多余空格" {
		t.Fatalf("应压成单行: %q", got)
	}
	long := summarizeNotification("abcdefghij", 5)
	if long != "abcde…" {
		t.Fatalf("应按 rune 截断: %q", long)
	}
}

func TestNotificationBody(t *testing.T) {
	if got := notificationBody("修复登录", "已改好，请验证。"); got != "修复登录\n已改好，请验证。" {
		t.Fatalf("标题+摘要不符: %q", got)
	}
	if got := notificationBody("", "只剩摘要"); got != "只剩摘要" {
		t.Fatalf("无标题时只保留摘要: %q", got)
	}
	if got := notificationBody("只有标题", "   "); got != "只有标题" {
		t.Fatalf("空摘要时只保留标题: %q", got)
	}
}
