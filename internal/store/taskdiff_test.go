package store

import (
	"testing"
	"time"
)

func TestTaskDiffStore(t *testing.T) {
	s := openTestStore(t)

	// 空库返回零值
	if d, err := s.LatestTaskDiff("s1"); err != nil || d.TaskID != "" {
		t.Fatalf("空库应返回零值: %+v, %v", d, err)
	}

	// 任务开始：记录基线
	base := TaskDiff{TaskID: "t1", SessionID: "s1", BaseRef: "abc", BaseUntracked: "a.txt", CreatedAt: time.Now()}
	if err := s.SaveTaskBaseline(base); err != nil {
		t.Fatalf("SaveTaskBaseline: %v", err)
	}
	got, err := s.GetTaskDiff("t1")
	if err != nil || got.BaseRef != "abc" || got.BaseUntracked != "a.txt" || got.Finalized {
		t.Fatalf("基线读取不符: %+v, %v", got, err)
	}
	if d, _ := s.LatestTaskDiff("s1"); d.TaskID != "" {
		t.Fatalf("未结束任务不应出现在 LatestTaskDiff: %+v", d)
	}

	// 任务结束：写入累计 diff
	if err := s.SetTaskDiff("t1", "+hello"); err != nil {
		t.Fatalf("SetTaskDiff: %v", err)
	}
	got, _ = s.GetTaskDiff("t1")
	if !got.Finalized || got.Diff != "+hello" || got.BaseRef != "abc" {
		t.Fatalf("结束后的任务 diff 不符: %+v", got)
	}
	latest, err := s.LatestTaskDiff("s1")
	if err != nil || latest.TaskID != "t1" || latest.Diff != "+hello" {
		t.Fatalf("LatestTaskDiff 不符: %+v, %v", latest, err)
	}

	// 任务完成但没有变更：也要返回（前端显示「无变更」而非上一个任务）
	if err := s.SetTaskDiff("t1", ""); err != nil {
		t.Fatalf("SetTaskDiff 空 diff: %v", err)
	}
	latest, _ = s.LatestTaskDiff("s1")
	if latest.TaskID != "t1" || latest.Diff != "" {
		t.Fatalf("空 diff 任务也应返回: %+v", latest)
	}

	// 同 task_id 覆盖基线
	if err := s.SaveTaskBaseline(TaskDiff{TaskID: "t1", SessionID: "s1", BaseRef: "def"}); err != nil {
		t.Fatalf("覆盖基线: %v", err)
	}
	got, _ = s.GetTaskDiff("t1")
	if got.BaseRef != "def" {
		t.Fatalf("基线应被覆盖: %+v", got)
	}

	// 会话隔离
	if d, _ := s.LatestTaskDiff("s2"); d.TaskID != "" {
		t.Fatalf("其他会话不应看到该任务: %+v", d)
	}
}
