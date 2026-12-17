package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"path/filepath"

	"github.com/egoist/mygo"

	// 导入 MyGo 自带的简体中文翻译：设置语言为 zh-Hans 后，
	// 框架内置文案（右键菜单的剪切/复制/粘贴/全选等）才显示中文。
	_ "github.com/egoist/mygo/locales/zh-Hans"

	"ai-dog-agent/internal/agent"
	"ai-dog-agent/internal/approval"
	"ai-dog-agent/internal/config"
	"ai-dog-agent/internal/eventbus"
	"ai-dog-agent/internal/logging"
	"ai-dog-agent/internal/mcp"
	"ai-dog-agent/internal/nativeui"
	"ai-dog-agent/internal/question"
	"ai-dog-agent/internal/service"
	"ai-dog-agent/internal/store"
	"ai-dog-agent/internal/task"
	"ai-dog-agent/internal/telemetry"
	"ai-dog-agent/internal/workspace"
)

//go:embed resources/icon.png
var appIconPNG []byte

func main() {
	if err := run(); err != nil {
		// 此时 run 的 defer 已执行完（统计库/写入器/MCP 均已关闭），不会留下未落盘的 WAL。
		log.Fatal(err)
	}
}

// run 装配并启动应用。错误通过返回值上抛，而不是在各处 log.Fatal：
// log.Fatal 内部是 os.Exit，会跳过 defer，导致统计库与 MCP 子进程未正常关闭。
func run() error {
	// 声明应用语言为简体中文：界面文案均为中文，同时让 MyGo 内置控件、
	// 菜单与右键菜单（剪切/复制/粘贴/全选等）跟随显示中文而非默认英文。
	mygo.App.SetLanguages("zh-Hans")

	cfgMgr, err := config.NewManager()
	if err != nil {
		return fmt.Errorf("初始化配置失败: %w", err)
	}
	cfgDir, err := config.Dir()
	if err != nil {
		return fmt.Errorf("获取配置目录失败: %w", err)
	}
	if err := logging.Setup(filepath.Join(cfgDir, "logs")); err != nil {
		return fmt.Errorf("初始化日志失败: %w", err)
	}

	// 工作区（从配置恢复上次使用）
	wsMgr := workspace.New()
	if cfgMgr.Get().WorkspacePath != "" {
		if err := wsMgr.SetRoot(cfgMgr.Get().WorkspacePath); err != nil {
			slog.Warn("恢复上次 workspace 失败", "err", err)
		}
	}

	bus := eventbus.New()
	backupRoot := filepath.Join(cfgDir, "backups")
	sessionDir := filepath.Join(cfgDir, "sessions")

	// 统计持久层：SQLite 单文件 + 异步写入器。
	// 打开失败（文件损坏/被占用）不应阻止应用启动：降级为内存库，
	// 本次运行仍能记录与展示用量，只是重启后历史统计丢失。
	// 损坏文件原样保留，便于人工排查或删除。
	statDB, err := store.Open(filepath.Join(cfgDir, "stats.db"))
	if err != nil {
		slog.Warn("统计数据库不可用，已降级为内存库（本次统计不会持久化）", "err", err)
		statDB, err = store.Open(":memory:")
		if err != nil {
			return fmt.Errorf("初始化内存统计库失败: %w", err)
		}
	}
	defer statDB.Close()
	writer := store.NewAsyncWriter(statDB, 512)
	defer writer.Close()

	// 可观测性（FR-5.5）：关闭 / 写入 SQLite / 导出 OTLP/HTTP。
	tcfg := cfgMgr.Get().Telemetry
	shutdownTracing, terr := telemetry.Setup(context.Background(), telemetry.Config{
		Mode: tcfg.Mode, Enabled: tcfg.Enabled,
		Endpoint: tcfg.Endpoint, Insecure: tcfg.Insecure, Service: "ai-dog-agent",
	}, sqliteSpanSink{db: statDB})
	if terr != nil {
		slog.Warn("初始化 tracing 失败（继续运行）", "err", terr)
	}
	defer shutdownTracing(context.Background())

	apprMgr := approval.New(bus)
	questionMgr := question.New(bus)
	taskMgr := task.New(statDB, writer, bus)
	// 外部 MCP Server：按配置懒连接；应用退出时关闭子进程
	mcpMgr := mcp.NewManager(apprMgr)
	defer mcpMgr.Close()
	chatSvc := agent.NewChatService(cfgMgr, wsMgr, bus, apprMgr, backupRoot, sessionDir, taskMgr, mcpMgr)
	chatSvc.SetQuestionManager(questionMgr)
	cfgSvc := service.NewConfigService(cfgMgr, wsMgr)
	wsSvc := service.NewWorkspaceService(cfgMgr, wsMgr)
	apprSvc := service.NewApprovalService(apprMgr, wsMgr, backupRoot)
	questionSvc := service.NewQuestionService(questionMgr)
	mcpSvc := service.NewMCPService(wsMgr, mcpMgr)
	taskSvc := service.NewTaskService(taskMgr)
	// 观测窗口由原生 UI 层创建/聚焦；通过闭包注入，避免服务层依赖 UI 实现。
	var openObs func() error
	obsSvc := service.NewObservabilityService(chatSvc, taskMgr, statDB, func() error {
		if openObs == nil {
			return errors.New("应用尚未就绪")
		}
		return openObs()
	})

	appUI := nativeui.New(nativeui.Deps{
		Bus:           bus,
		Chats:         chatSvc,
		Config:        cfgSvc,
		Workspace:     wsSvc,
		Approval:      apprSvc,
		Question:      questionSvc,
		Tasks:         taskSvc,
		MCP:           mcpSvc,
		Observability: obsSvc,
		IconPNG:       appIconPNG,
	})
	openObs = appUI.OpenObservabilityWindow

	mygo.App.WhenReady(func() {
		appUI.Start()
	})
	slog.Info("ai-dog-agent 启动")
	return mygo.App.Run()
}

// sqliteSpanSink 把 telemetry.SpanData 写入 SQLite spans 表。
type sqliteSpanSink struct{ db *store.SQLiteStore }

func (s sqliteSpanSink) AppendSpans(_ context.Context, spans []telemetry.SpanData) error {
	recs := make([]store.SpanRecord, 0, len(spans))
	for _, sp := range spans {
		attrs, _ := json.Marshal(sp.Attributes)
		events, _ := json.Marshal(sp.Events)
		recs = append(recs, store.SpanRecord{
			TraceID:      sp.TraceID,
			SpanID:       sp.SpanID,
			ParentSpanID: sp.ParentSpanID,
			Name:         sp.Name,
			Kind:         sp.Kind,
			Status:       sp.Status,
			Attributes:   string(attrs),
			Events:       string(events),
			StartTime:    sp.StartTime,
			EndTime:      sp.EndTime,
			DurationMS:   float64(sp.EndTime.Sub(sp.StartTime).Milliseconds()),
		})
	}
	return s.db.AppendSpans(context.Background(), recs)
}
