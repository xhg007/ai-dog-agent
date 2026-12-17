package nativeui

import (
	"testing"
	"time"

	"ai-dog-agent/internal/agent"
)

func TestGroupThreadsByTime(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.Local)
	at := func(d time.Time) int64 { return d.UnixMilli() }
	threads := []agent.SessionInfo{
		{ID: "old", LastActive: at(now.AddDate(0, -2, 0))},
		{ID: "today1", LastActive: at(now.Add(-time.Hour))},
		{ID: "yesterday", LastActive: at(now.AddDate(0, 0, -1))},
		{ID: "today2", LastActive: at(now.Add(-2 * time.Hour))},
		{ID: "week", LastActive: at(now.AddDate(0, 0, -5))},
		{ID: "month", LastActive: at(now.AddDate(0, 0, -15))},
	}
	groups := groupThreadsByTime(threads, now)
	wantLabels := []string{"今天", "昨天", "过去 7 天", "过去 30 天", "2026 年 10 月"}
	if len(groups) != len(wantLabels) {
		t.Fatalf("groups=%d want %d: %+v", len(groups), len(wantLabels), groups)
	}
	for i, want := range wantLabels {
		if groups[i].Label != want {
			t.Errorf("group[%d] = %q, want %q", i, groups[i].Label, want)
		}
	}
	if len(groups[0].Threads) != 2 {
		t.Fatalf("today threads = %d, want 2", len(groups[0].Threads))
	}
	if groups[0].Threads[0].ID != "today1" || groups[0].Threads[1].ID != "today2" {
		t.Errorf("today order = %q, %q; want today1, today2", groups[0].Threads[0].ID, groups[0].Threads[1].ID)
	}
}
