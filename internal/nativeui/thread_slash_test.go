package nativeui

import (
	"strings"
	"testing"
)

// TestSlashInitCommand /init 命令已注册为 action，帮助文本包含该命令。
func TestSlashInitCommand(t *testing.T) {
	found := false
	for _, c := range slashCommands {
		if c.Name == "init" {
			found = true
			if c.Kind != "action" || c.Action != "init" {
				t.Fatalf("/init 命令定义不符: %+v", c)
			}
		}
	}
	if !found {
		t.Fatal("slashCommands 缺少 /init")
	}
	if !strings.Contains(helpText, "/init") {
		t.Fatal("helpText 缺少 /init")
	}
	if !strings.Contains(helpMarkdown, "/init") {
		t.Fatal("helpMarkdown 缺少 /init")
	}
}
