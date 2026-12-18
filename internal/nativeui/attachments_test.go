package nativeui

import (
	"os"
	"path/filepath"
	"testing"
)

// TestValidAttachmentFile 附件校验：图片与文本可附，二进制/空文件/不存在文件被拒绝。
func TestValidAttachmentFile(t *testing.T) {
	dir := t.TempDir()
	txt := filepath.Join(dir, "note.md")
	if err := os.WriteFile(txt, []byte("# 笔记\n内容"), 0o644); err != nil {
		t.Fatal(err)
	}
	png := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(png, []byte("\x89PNG\r\n\x1a\nfake"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "data.bin")
	if err := os.WriteFile(bin, []byte{0x00, 0x01, 0x02}, 0o644); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(dir, "empty.txt")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if !validAttachmentFile(txt) {
		t.Fatal("文本文件应可作为附件")
	}
	if !validAttachmentFile(png) {
		t.Fatal("图片应可作为附件")
	}
	if validAttachmentFile(bin) {
		t.Fatal("二进制文件不应作为附件")
	}
	if validAttachmentFile(empty) {
		t.Fatal("空文件不应作为附件")
	}
	if validAttachmentFile(filepath.Join(dir, "missing.txt")) {
		t.Fatal("不存在的文件不应作为附件")
	}
	if !isImagePath(png) || isImagePath(txt) {
		t.Fatal("isImagePath 判断不符")
	}
	if got := attachmentKindLabel(txt); got != "MD" {
		t.Fatalf("attachmentKindLabel = %q，期望 MD", got)
	}
}
