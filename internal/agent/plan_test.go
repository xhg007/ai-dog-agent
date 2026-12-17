package agent

import (
	"encoding/json"
	"testing"

	"ai-dog-agent/internal/eventbus"
)

func TestUpdatePlanToolEmitsEvent(t *testing.T) {
	bus := eventbus.New()
	sub, cancel := bus.Subscribe()
	defer cancel()
	tl, err := UpdatePlanTool(bus, "s1")
	if err != nil {
		t.Fatalf("UpdatePlanTool: %v", err)
	}
	args, _ := json.Marshal(UpdatePlanArgs{
		Title: "修复构建",
		Steps: []PlanStepInput{
			{Title: "定位失败原因", Status: "running"},
			{Title: "修改代码", Status: "pending"},
			{Title: "运行测试", Status: "Done"},
		},
	})
	out, err := invokeTool(t, tl, string(args))
	if err != nil {
		t.Fatalf("invokeTool: %v", err)
	}
	if out != "计划已更新：1/3 步完成" {
		t.Fatalf("out=%q", out)
	}
	ev := waitEventCb(t, sub, eventbus.EvPlanUpdate)
	if ev.SessionID != "s1" {
		t.Fatalf("session=%q", ev.SessionID)
	}
	data, ok := ev.Data.(eventbus.PlanUpdateData)
	if !ok {
		t.Fatalf("事件载荷类型不符: %T", ev.Data)
	}
	if data.Title != "修复构建" || len(data.Steps) != 3 {
		t.Fatalf("载荷不符: %+v", data)
	}
	if data.Steps[0].Status != "in_progress" || data.Steps[1].Status != "pending" || data.Steps[2].Status != "done" {
		t.Fatalf("状态归一化不符: %+v", data.Steps)
	}
}

func TestUpdatePlanToolRejectsEmptySteps(t *testing.T) {
	tl, err := UpdatePlanTool(eventbus.New(), "s1")
	if err != nil {
		t.Fatalf("UpdatePlanTool: %v", err)
	}
	if _, err := invokeTool(t, tl, `{"steps":[]}`); err == nil {
		t.Fatal("空 steps 应返回错误")
	}
	if _, err := invokeTool(t, tl, `{"steps":[{"title":"  ","status":"pending"}]}`); err == nil {
		t.Fatal("空标题应被过滤并返回错误")
	}
}
