package nativeui

import (
	"strings"
	"testing"
)

func TestSplitAssistantText_Plain(t *testing.T) {
	parts := splitAssistantText("普通回复，没有工具调用。")
	if len(parts) != 1 || parts[0].tool != nil || parts[0].text != "普通回复，没有工具调用。" {
		t.Fatalf("普通文本应保持单段: %+v", parts)
	}
}

func TestSplitAssistantText_ToolCall(t *testing.T) {
	content := "我来运行当前工作区的 Go 测试。\n\n<tool_call>\n{\"name\": \"go_test\", \"arguments\": {}}\n</tool_call>"
	parts := splitAssistantText(content)
	if len(parts) != 2 {
		t.Fatalf("应拆成文本段与调用段，got %d: %+v", len(parts), parts)
	}
	if parts[0].tool != nil || !strings.Contains(parts[0].text, "Go 测试") {
		t.Fatalf("第一段应为文本: %+v", parts[0])
	}
	if parts[1].tool == nil || parts[1].tool.name != "go_test" || parts[1].tool.arguments != "{}" {
		t.Fatalf("第二段应为 go_test 调用: %+v", parts[1].tool)
	}
}

func TestSplitAssistantText_MultipleAndArgs(t *testing.T) {
	content := "前文<tool_call>{\"name\":\"read_file\",\"arguments\":{\"path\":\"a.go\"}}</tool_call>中间" +
		"<tool_call>{\"name\":\"run_shell\",\"arguments\":\"{\\\"command\\\":\\\"go test\\\"}\"}</tool_call>后文"
	parts := splitAssistantText(content)
	if len(parts) != 5 {
		t.Fatalf("应为 文本+调用+文本+调用+文本，got %d: %+v", len(parts), parts)
	}
	if parts[1].tool == nil || parts[1].tool.name != "read_file" || !strings.Contains(parts[1].tool.arguments, "\"a.go\"") {
		t.Fatalf("首个调用解析错误: %+v", parts[1].tool)
	}
	if parts[3].tool == nil || parts[3].tool.name != "run_shell" || !strings.Contains(parts[3].tool.arguments, "go test") {
		t.Fatalf("字符串形式 arguments 应被解开: %+v", parts[3].tool)
	}
	if parts[2].text != "中间" || parts[4].text != "后文" {
		t.Fatalf("文本段不符: %q / %q", parts[2].text, parts[4].text)
	}
}

func TestSplitAssistantText_CodeFenceIgnored(t *testing.T) {
	content := "示例：\n\n```xml\n<tool_call>\n{\"name\": \"go_test\", \"arguments\": {}}\n</tool_call>\n```\n\n结束"
	parts := splitAssistantText(content)
	if len(parts) != 1 || parts[0].tool != nil {
		t.Fatalf("围栏代码块内的标签不应解析: %+v", parts)
	}
}

func TestSplitAssistantText_UnclosedAndInvalid(t *testing.T) {
	unclosed := "前文<tool_call>{\"name\":\"go_test\""
	parts := splitAssistantText(unclosed)
	if len(parts) != 1 || parts[0].tool != nil {
		t.Fatalf("未闭合标签应按原文保留: %+v", parts)
	}
	invalid := "前文<tool_call>not-json</tool_call>后文"
	parts = splitAssistantText(invalid)
	if len(parts) != 1 || parts[0].tool != nil || parts[0].text != invalid {
		t.Fatalf("非法 JSON 应按原文保留: %+v", parts)
	}
}
