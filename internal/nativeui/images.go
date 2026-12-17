package nativeui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

const (
	// maxPendingImages 单条消息最多附加的图片张数。
	maxPendingImages = 6
	// maxImageBytes 单张图片文件大小上限（10 MB）。
	maxImageBytes = 10 << 20
)

// imageExts 支持发送的图片扩展名（与 OpenAI 兼容接口常见格式一致）。
var imageExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
}

// validImageFile 校验本地图片：扩展名受支持、普通文件且不超过大小上限。
func validImageFile(path string) bool {
	if path == "" || !imageExts[strings.ToLower(filepath.Ext(path))] {
		return false
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxImageBytes {
		return false
	}
	return true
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
