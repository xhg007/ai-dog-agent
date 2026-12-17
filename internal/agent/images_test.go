package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

// TestHistoryMessagesWithImages 带图片的用户消息应构造为多模态输入（文本 + base64 图片）。
func TestHistoryMessagesWithImages(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(imgPath, []byte("\x89PNG\r\n\x1a\nfake"), 0o644); err != nil {
		t.Fatal(err)
	}
	msgs := []StoredMessage{
		{Role: "user", Content: "看图", Images: []string{imgPath, filepath.Join(dir, "missing.png")}},
		{Role: "assistant", Content: "好的"},
	}
	got := historyMessages(msgs)
	if len(got) != 2 {
		t.Fatalf("期望 2 条消息，got %d", len(got))
	}
	u := got[0]
	if u.Role != schema.User || len(u.UserInputMultiContent) != 2 {
		t.Fatalf("应包含文本段与 1 张可用图片（缺失文件跳过）: %+v", u.UserInputMultiContent)
	}
	if u.UserInputMultiContent[0].Type != schema.ChatMessagePartTypeText || u.UserInputMultiContent[0].Text != "看图" {
		t.Fatalf("文本段不符: %+v", u.UserInputMultiContent[0])
	}
	img := u.UserInputMultiContent[1]
	if img.Type != schema.ChatMessagePartTypeImageURL || img.Image == nil ||
		img.Image.Base64Data == nil || *img.Image.Base64Data == "" || img.Image.MIMEType != "image/png" {
		t.Fatalf("图片段不符: %+v", img.Image)
	}

	// 无图片的消息保持纯文本
	plain := historyMessages([]StoredMessage{{Role: "user", Content: "hi"}})
	if len(plain) != 1 || plain[0].Content != "hi" || len(plain[0].UserInputMultiContent) != 0 {
		t.Fatalf("普通文本消息不应变为多模态: %+v", plain)
	}

	// 仅图片、无文本：只有图片段
	onlyImg := historyMessages([]StoredMessage{{Role: "user", Images: []string{imgPath}}})
	if len(onlyImg) != 1 || len(onlyImg[0].UserInputMultiContent) != 1 ||
		onlyImg[0].UserInputMultiContent[0].Type != schema.ChatMessagePartTypeImageURL {
		t.Fatalf("仅图片消息应为单个图片段: %+v", onlyImg)
	}
}

// TestMessageTextMultimodal 多模态消息的文本提取应包含文本段与图片标记。
func TestMessageTextMultimodal(t *testing.T) {
	m := &schema.Message{
		Role: schema.User,
		UserInputMultiContent: []schema.MessageInputPart{
			{Type: schema.ChatMessagePartTypeText, Text: "描述这张图"},
			{Type: schema.ChatMessagePartTypeImageURL, Image: &schema.MessageInputImage{}},
		},
	}
	got := messageText(m)
	if !strings.Contains(got, "描述这张图") || !strings.Contains(got, "图片") {
		t.Fatalf("多模态文本提取不符: %q", got)
	}
	if plain := messageText(schema.UserMessage("hello")); plain != "hello" {
		t.Fatalf("纯文本提取不符: %q", plain)
	}
}
