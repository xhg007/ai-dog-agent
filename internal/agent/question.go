package agent

import (
	"context"
	"errors"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"

	"ai-dog-agent/internal/question"
)

// AskUserOptionInput 是 ask_user 工具的一个选项。
type AskUserOptionInput struct {
	Label       string `json:"label" jsonschema:"选项标题"`
	Description string `json:"description,omitempty" jsonschema:"选项说明（可选）"`
}

// AskUserArgs 是 ask_user 工具的参数。
type AskUserArgs struct {
	Question string               `json:"question" jsonschema:"要向用户提出的问题（简洁明确）"`
	Options  []AskUserOptionInput `json:"options,omitempty" jsonschema:"可选项列表；省略或为空时只等待用户输入文字"`
	Multi    bool                 `json:"multi,omitempty" jsonschema:"是否允许多选（默认单选）"`
}

// AskUserTool 构建 ask_user 工具：向用户提问并等待回答（阻塞直到用户作答或取消）。
func AskUserTool(mgr *question.Manager, sessionID string) (tool.BaseTool, error) {
	return utils.InferTool("ask_user",
		"当需要用户确认方案、选择方向或补充信息时向用户提问。会阻塞等待用户回答，返回用户的回答。",
		func(ctx context.Context, args AskUserArgs) (string, error) {
			if mgr == nil {
				return "", errors.New("提问管理器不可用")
			}
			q := strings.TrimSpace(args.Question)
			if q == "" {
				return "", errors.New("question 不能为空")
			}
			opts := make([]question.Option, 0, len(args.Options))
			for _, o := range args.Options {
				label := strings.TrimSpace(o.Label)
				if label == "" {
					continue
				}
				opts = append(opts, question.Option{
					Label:       label,
					Description: strings.TrimSpace(o.Description),
				})
			}
			ans, err := mgr.Ask(ctx, sessionID, q, opts, args.Multi)
			if err != nil {
				if errors.Is(err, question.ErrCancelled) {
					return "用户未回答（提问已取消）。", nil
				}
				return "", err
			}
			return formatQuestionAnswer(opts, ans), nil
		})
}

// formatQuestionAnswer 把回答格式化为给模型阅读的文本。
func formatQuestionAnswer(opts []question.Option, ans question.Answer) string {
	var chosen []string
	for _, i := range ans.Chosen {
		if i >= 0 && i < len(opts) {
			chosen = append(chosen, opts[i].Label)
		}
	}
	var parts []string
	if len(chosen) > 0 {
		parts = append(parts, "用户选择："+strings.Join(chosen, "、"))
	}
	if other := strings.TrimSpace(ans.Other); other != "" {
		parts = append(parts, "用户补充："+other)
	}
	if len(parts) == 0 {
		return "用户未回答（跳过）。"
	}
	return strings.Join(parts, "\n")
}
