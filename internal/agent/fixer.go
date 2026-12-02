package agent

// 程序化修复循环（FR-3.3/3.4）：
// run_fix_loop 工具在程序内执行「验证命令 → 解析错误 → fixer 子 Agent 修复 → 重测」，
// 最多 max_rounds 轮（默认 3）；超限返回未解决清单。
// fixer 为独立上下文的 ChatModelAgent：只读 + 写操作（审批）+ devtools，不执行验证命令。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"ai-dog-agent/internal/approval"
	"ai-dog-agent/internal/llm"
	"ai-dog-agent/internal/prompts"
	"ai-dog-agent/internal/tools"
	"ai-dog-agent/internal/workspace"
)

// ToolRunFixLoop 程序化修复循环工具名。
const ToolRunFixLoop = "run_fix_loop"

// DefaultMaxFixRounds 默认最大修复轮数（FR-3.4）。
const DefaultMaxFixRounds = 3

// maxFixRoundsLimit 工具参数允许的最大轮数上限。
const maxFixRoundsLimit = 10

// FixLoopArgs run_fix_loop 工具参数。
type FixLoopArgs struct {
	Command   string `json:"command,omitempty" jsonschema:"验证命令，例如 go test ./...；留空则按项目类型推断"`
	MaxRounds int    `json:"max_rounds,omitempty" jsonschema:"最大修复轮数，默认 3，上限 10"`
}

// BuildFixer 构建 fixer 子 Agent（只读定位 + 写操作审批 + devtools）。
func BuildFixer(ctx context.Context, ws *workspace.Manager, cm model.BaseChatModel,
	appr *approval.Manager, backupRoot, sessionID string) (adk.Agent, error) {
	toolList := tools.ReadOnlyToolset(ws)
	if appr != nil {
		toolList = append(toolList, tools.WriteToolset(ws, backupRoot, appr, sessionID)...)
	}
	toolList = append(toolList, tools.DevToolset(ws)...)

	instruction, err := prompts.Render("fixer.tmpl", nil)
	if err != nil {
		return nil, err
	}
	return adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        "fixer",
		Description: "编译/测试失败修复子 Agent：定位错误并做最小修复",
		Instruction: instruction,
		Model:       cm,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{
				Tools:               toolList,
				ToolCallMiddlewares: []compose.ToolMiddleware{toolErrorMiddleware()},
			},
		},
		MaxIterations: DefaultWorkMaxSteps,
	})
}

// FixLoopTool 构建 run_fix_loop 工具（需要审批通道才能写文件，调用方仅在 appr 非空时注册）。
func FixLoopTool(ws *workspace.Manager, cm model.BaseChatModel, appr *approval.Manager,
	backupRoot, sessionID string, whitelist []string) (tool.BaseTool, error) {
	fixer, err := BuildFixer(context.Background(), ws, cm, appr, backupRoot, sessionID)
	if err != nil {
		return nil, fmt.Errorf("构建 fixer 子 Agent 失败: %w", err)
	}
	deps := fixLoopDeps{
		ws: ws, fixer: fixer, appr: appr, sessionID: sessionID, whitelist: whitelist,
	}
	return utils.InferTool(ToolRunFixLoop,
		"程序化修复循环：运行验证命令；失败时调用 fixer 子 Agent 修复并自动重测，"+
			"最多 max_rounds 轮（默认 3）。返回每轮摘要与未解决清单。",
		func(ctx context.Context, args FixLoopArgs) (string, error) {
			return runFixLoop(ctx, deps, args)
		})
}

type fixLoopDeps struct {
	ws        *workspace.Manager
	fixer     adk.Agent
	appr      *approval.Manager
	sessionID string
	whitelist []string
}

// runFixLoop 执行程序化修复循环。
func runFixLoop(ctx context.Context, d fixLoopDeps, args FixLoopArgs) (string, error) {
	if d.ws == nil || !d.ws.IsSet() {
		return "", workspace.ErrNoWorkspace
	}
	command := strings.TrimSpace(args.Command)
	if command == "" {
		command = inferVerifyCommand(d.ws.Root())
	}
	if command == "" {
		return "", fmt.Errorf("无法从项目文件推断验证命令，请显式传入 command（如 go test ./...）")
	}
	rounds := args.MaxRounds
	if rounds <= 0 {
		rounds = DefaultMaxFixRounds
	}
	if rounds > maxFixRoundsLimit {
		rounds = maxFixRoundsLimit
	}

	var notes []string
	output, code, err := tools.ShellRunResult(ctx, d.ws, d.whitelist, d.appr, d.sessionID, command)
	if err != nil {
		return "", fmt.Errorf("验证命令无法执行: %w", err)
	}
	for round := 1; round <= rounds; round++ {
		if code == 0 {
			if len(notes) == 0 {
				return fmt.Sprintf("验证通过：%s", command), nil
			}
			return fmt.Sprintf("验证通过：%s\n\n共执行 %d 轮修复：\n%s",
				command, len(notes), strings.Join(notes, "\n")), nil
		}
		errs := ParseBuildErrors(output)
		summary, ferr := runFixer(ctx, d, fixerInput{
			Command: command, ExitCode: code, Output: output, Errors: errs,
			Round: round, MaxRounds: rounds, History: notes,
		})
		if ferr != nil {
			return "", fmt.Errorf("第 %d 轮 fixer 执行失败: %w", round, ferr)
		}
		notes = append(notes, fmt.Sprintf("第 %d 轮：%s", round, truncateFix(summary, 600)))
		slog.Info("run_fix_loop 轮次完成", "session", d.sessionID, "round", round, "exit", code)

		// 修复后立即重测；最后一轮也会重测，确保「未解决」的结论准确
		output, code, err = tools.ShellRunResult(ctx, d.ws, d.whitelist, d.appr, d.sessionID, command)
		if err != nil {
			return "", fmt.Errorf("重测命令无法执行: %w", err)
		}
	}
	if code == 0 {
		return fmt.Sprintf("验证通过：%s\n\n共执行 %d 轮修复：\n%s",
			command, len(notes), strings.Join(notes, "\n")), nil
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "未解决：执行 %d 轮修复后验证仍失败（%s）。\n\n已尝试：\n%s\n\n最后一次失败输出（截断）：\n%s",
		rounds, command, strings.Join(notes, "\n"), truncateFix(output, 6000))
	return sb.String(), nil
}

type fixerInput struct {
	Command   string
	ExitCode  int
	Output    string
	Errors    []CodeError
	Round     int
	MaxRounds int
	History   []string
}

// runFixer 运行一轮 fixer 子 Agent，返回其最终说明。
func runFixer(ctx context.Context, d fixLoopDeps, in fixerInput) (string, error) {
	prompt := buildFixerUserPrompt(in)
	// WithoutTap：fixer 的流式增量不能混入主对话；审批事件仍带 fixer 身份
	runCtx := llm.WithoutTap(approval.WithAgentID(ctx, "fixer"))
	// fixer 是子 Agent：只累计 token/成本，不占用主 Agent 的 max_steps。
	if oi := obsFromCtx(runCtx); oi != nil {
		cp := *oi
		cp.SubAgent = true
		runCtx = withObsInfo(runCtx, &cp)
	}
	runner := adk.NewRunner(runCtx, adk.RunnerConfig{Agent: d.fixer})
	iter := runner.Run(runCtx, []*schema.Message{schema.UserMessage(prompt)})

	var sb strings.Builder
	for {
		ev, ok := iter.Next()
		if !ok {
			break
		}
		if ev.Err != nil {
			return "", ev.Err
		}
		mo := ev.Output.MessageOutput
		if mo == nil {
			continue
		}
		// 工具结果不进入 fixer 的最终说明；调用方只关心修复摘要
		if mo.Role == schema.Tool {
			continue
		}
		if mo.IsStreaming && mo.MessageStream != nil {
			for {
				msg, err := mo.MessageStream.Recv()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					return "", err
				}
				if msg != nil {
					sb.WriteString(msg.Content)
				}
			}
			continue
		}
		if mo.Message != nil {
			sb.WriteString(mo.Message.Content)
		}
	}
	return strings.TrimSpace(sb.String()), nil
}

// buildFixerUserPrompt 组装单轮修复请求。
func buildFixerUserPrompt(in fixerInput) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "第 %d/%d 轮自动修复。\n\n验证命令：%s\n退出码：%d\n",
		in.Round, in.MaxRounds, in.Command, in.ExitCode)
	if len(in.Errors) > 0 {
		sb.WriteString("\n解析到的错误定位：\n")
		sb.WriteString(formatCodeErrors(in.Errors))
		sb.WriteString("\n")
	}
	if len(in.History) > 0 {
		sb.WriteString("\n此前轮次的修复摘要：\n")
		for _, h := range in.History {
			fmt.Fprintf(&sb, "- %s\n", h)
		}
	}
	sb.WriteString("\n失败输出（截断）：\n```\n")
	sb.WriteString(truncateFix(in.Output, 12000))
	sb.WriteString("\n```\n\n")
	sb.WriteString("请定位并修复导致失败的问题。只做最小必要修改；不要执行验证命令；完成后用一句话说明改了什么。")
	return sb.String()
}

// inferVerifyCommand 按项目文件推断验证命令（无法推断时返回空串）。
func inferVerifyCommand(root string) string {
	checks := []struct{ file, cmd string }{
		{"go.mod", "go test ./..."},
		{"package.json", "npm test"},
		{"pyproject.toml", "python -m pytest"},
		{"requirements.txt", "python -m pytest"},
		{"Cargo.toml", "cargo test"},
		{"pom.xml", "mvn test"},
	}
	for _, c := range checks {
		if _, err := os.Stat(filepath.Join(root, c.file)); err == nil {
			return c.cmd
		}
	}
	return ""
}

// truncateFix 按 UTF-8 边界截断（避免把中文切成半个字符）。
func truncateFix(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return strings.TrimSpace(s[:cut]) + "\n…（已截断）"
}
