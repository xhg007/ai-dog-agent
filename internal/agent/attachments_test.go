package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
)

// TestHistoryMessagesWithTextAttachment 文本附件内容应拼接到用户消息文本中。
func TestHistoryMessagesWithTextAttachment(t *testing.T) {
	dir := t.TempDir()
	txtPath := filepath.Join(dir, "note.md")
	if err := os.WriteFile(txtPath, []byte("# 笔记\n记住这个要点"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := historyMessages([]StoredMessage{
		{Role: "user", Content: "看附件", Attachments: []string{txtPath}},
	})
	if len(got) != 1 {
		t.Fatalf("期望 1 条消息，got %d", len(got))
	}
	u := got[0]
	if len(u.UserInputMultiContent) != 0 {
		t.Fatalf("纯文本附件不应变为多模态: %+v", u.UserInputMultiContent)
	}
	if !strings.Contains(u.Content, "看附件") || !strings.Contains(u.Content, "记住这个要点") {
		t.Fatalf("文本附件内容未拼入消息: %q", u.Content)
	}
	if !strings.Contains(u.Content, `<attachment path="note.md">`) {
		t.Fatalf("缺少附件标记: %q", u.Content)
	}
}

// TestHistoryMessagesWithMixedAttachments 文本附件与图片混合：多模态文本段包含文本附件内容。
func TestHistoryMessagesWithMixedAttachments(t *testing.T) {
	dir := t.TempDir()
	txtPath := filepath.Join(dir, "readme.txt")
	if err := os.WriteFile(txtPath, []byte("附件文本内容"), 0o644); err != nil {
		t.Fatal(err)
	}
	imgPath := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(imgPath, []byte("\x89PNG\r\n\x1a\nfake"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := historyMessages([]StoredMessage{{
		Role: "user", Content: "看图", Attachments: []string{txtPath, imgPath},
	}})
	if len(got) != 1 {
		t.Fatalf("期望 1 条消息，got %d", len(got))
	}
	parts := got[0].UserInputMultiContent
	if len(parts) != 2 {
		t.Fatalf("应包含文本段与图片段: %+v", parts)
	}
	if parts[0].Type != schema.ChatMessagePartTypeText || !strings.Contains(parts[0].Text, "附件文本内容") {
		t.Fatalf("文本段应包含文本附件: %+v", parts[0])
	}
	if parts[1].Type != schema.ChatMessagePartTypeImageURL {
		t.Fatalf("第二个段应为图片: %+v", parts[1])
	}
}

// TestTextAttachmentRejectsBinary 二进制附件（含 NUL 字节）应被跳过，不影响纯文本消息。
func TestTextAttachmentRejectsBinary(t *testing.T) {
	dir := t.TempDir()
	binPath := filepath.Join(dir, "data.bin")
	if err := os.WriteFile(binPath, []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}
	got := historyMessages([]StoredMessage{{Role: "user", Content: "hi", Attachments: []string{binPath}}})
	if len(got) != 1 || got[0].Content != "hi" {
		t.Fatalf("二进制附件应被忽略: %+v", got)
	}
}

// TestTextAttachmentTruncated 超过上限的文本附件应截断并标注。
func TestTextAttachmentTruncated(t *testing.T) {
	dir := t.TempDir()
	big := filepath.Join(dir, "big.log")
	data := strings.Repeat("a", maxTextAttachmentBytes+100)
	if err := os.WriteFile(big, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	block, ok := textAttachmentBlock(big)
	if !ok {
		t.Fatal("超长文本附件应仍可发送（截断）")
	}
	if len(block) > maxTextAttachmentBytes+200 {
		t.Fatalf("截断后内容过大: %d", len(block))
	}
	if !strings.Contains(block, "已截断") {
		t.Fatal("应提示内容已截断")
	}
}
