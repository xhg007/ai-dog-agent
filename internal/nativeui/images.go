package nativeui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

const (
	// maxPendingAttachments 单条消息最多附加的附件个数（图片与文本文件合计）。
	maxPendingAttachments = 10
	// maxImageBytes 单张图片文件大小上限（10 MB）。
	maxImageBytes = 10 << 20
	// maxTextBytes 单个文本附件大小上限（256 KB）。
	maxTextBytes = 256 << 10
)

// imageExts 支持发送的图片扩展名（与 OpenAI 兼容接口常见格式一致）。
var imageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
}

// attachmentExts 文件选择框中的常见文本/代码/文档扩展名（其余文件可经「所有文件」选择，
// 是否接受仍由内容校验决定）。
var attachmentExts = []string{
	"txt", "md", "markdown", "json", "yaml", "yml", "toml", "ini", "conf", "cfg",
	"csv", "log", "xml", "html", "htm", "css", "js", "jsx", "ts", "tsx", "vue",
	"go", "mod", "sum", "py", "java", "kt", "c", "h", "cpp", "hpp", "cs", "rs",
	"rb", "php", "sh", "bash", "ps1", "bat", "sql", "diff", "patch",
}

// isImagePath 按扩展名判断附件是否为图片。
func isImagePath(path string) bool {
	return imageExts[strings.ToLower(filepath.Ext(path))]
}

// validAttachmentFile 校验本地附件：图片或文本文件，普通文件且不超过大小上限。
func validAttachmentFile(path string) bool {
	if path == "" {
		return false
	}
	if isImagePath(path) {
		return validImageFile(path)
	}
	return validTextFile(path)
}

// validImageFile 校验本地图片：扩展名受支持、普通文件且不超过大小上限。
func validImageFile(path string) bool {
	if path == "" || !isImagePath(path) {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxImageBytes {
		return false
	}
	return true
}

// validTextFile 校验文本附件：普通文件、大小不超过上限且前 4KB 不含 NUL 字节（排除二进制）。
func validTextFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxTextBytes {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	head := make([]byte, 4096)
	n, _ := f.Read(head)
	if n == 0 {
		return false
	}
	return bytes.IndexByte(head[:n], 0) < 0
}

// attachmentKindLabel 返回文本附件的类型标签（扩展名大写，最多 4 个字符）。
func attachmentKindLabel(path string) string {
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(path), "."))
	if ext == "" {
		return "FILE"
	}
	if len(ext) > 4 {
		ext = ext[:4]
	}
	return ext
}

var thumbCache sync.Map // key "<path>|<maxSide>" -> *ui.Bitmap

// loadImageThumb 解码并缓存本地图片缩略图（最长边不超过 maxSide 像素）；失败返回 nil。
func loadImageThumb(path string, maxSide int) *ui.Bitmap {
	if path == "" {
		return nil
	}
	key := fmt.Sprintf("%s|%d", path, maxSide)
	if v, ok := thumbCache.Load(key); ok {
		return v.(*ui.Bitmap)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	bmp, err := ui.DecodeBitmapScaled(data, maxSide)
	if err != nil {
		return nil
	}
	thumbCache.Store(key, bmp)
	return bmp
}
