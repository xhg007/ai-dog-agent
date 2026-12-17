package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"

	"ai-dog-agent/internal/eventbus"
)

// PlanStepInput 是 update_plan 工具的一步：标题与状态（pending / in_progress / done）。
type PlanStepInput struct {
	Title  string `json:"title" jsonschema:"步骤标题"`
	Status string `json:"status" jsonschema:"步骤状态：pending、in_progress 或 done"`
}

// UpdatePlanArgs 是 update_plan 工具的参数。
type UpdatePlanArgs struct {
	Title string          `json:"title,omitempty" jsonschema:"计划标题（可选）"`
	Steps []PlanStepInput `json:"steps" jsonschema:"计划步骤列表（按执行顺序）"`
}

// UpdatePlanTool 构建 update_plan 工具：Agent 用它提交或更新当前任务的执行计划，
// 每次调用都会向前端推送 plan_update 事件以刷新计划卡片。
func UpdatePlanTool(bus *eventbus.Bus, sessionID string) (tool.BaseTool, error) {
	return utils.InferTool("update_plan",
		"提交或更新当前任务的执行计划（步骤列表）。每完成一步就调用一次更新状态，便于用户看到进度。",
		func(_ context.Context, args UpdatePlanArgs) (string, error) {
			steps := normalizePlanSteps(args.Steps)
			if len(steps) == 0 {
				return "", errors.New("steps 不能为空")
			}
			data := eventbus.PlanUpdateData{
				Title: strings.TrimSpace(args.Title),
				Steps: steps,
			}
			if bus != nil {
				bus.Emit(eventbus.Event{Type: eventbus.EvPlanUpdate, SessionID: sessionID, Data: data})
			}
			done := 0
			for _, st := range steps {
				if st.Status == "done" {
					done++
				}
			}
			return fmt.Sprintf("计划已更新：%d/%d 步完成", done, len(steps)), nil
		})
}

// normalizePlanSteps 归一化计划步骤：跳过空标题，状态映射到 pending / in_progress / done。
func normalizePlanSteps(in []PlanStepInput) []eventbus.PlanStepData {
	out := make([]eventbus.PlanStepData, 0, len(in))
	for _, st := range in {
		title := strings.TrimSpace(st.Title)
		if title == "" {
			continue
		}
		out = append(out, eventbus.PlanStepData{Title: title, Status: normalizePlanStatus(st.Status)})
	}
	return out
}

// normalizePlanStatus 把常见写法归一化为 pending / in_progress / done。
func normalizePlanStatus(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "done", "complete", "completed", "finished":
		return "done"
	case "in_progress", "in-progress", "running", "doing", "active":
		return "in_progress"
	default:
		return "pending"
	}
}
