// Package logging 初始化结构化日志：控制台 + 文件双写。
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
)

// Setup 初始化 slog，日志写入 logDir/app.log 并输出到控制台。
func Setup(logDir string) error {
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		return fmt.Errorf("创建日志目录失败: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(logDir, "app.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("打开日志文件失败: %w", err)
	}
	// 文件放在前面：GUI 进程（无控制台）stdout 不可写时不影响日志落盘。
	handler := slog.NewTextHandler(io.MultiWriter(f, os.Stdout), &slog.HandlerOptions{
		Level: slog.LevelInfo,
	})
	slog.SetDefault(slog.New(handler))
	return nil
}
