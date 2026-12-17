package nativeui

import (
	"fmt"
	"math"
	"sort"
	"time"

	"ai-dog-agent/internal/agent"
)

// threadTimeGroup 是「最近」视图里的一个会话时间分组。
type threadTimeGroup struct {
	Label   string
	Threads []agent.SessionInfo
}

// groupThreadsByTime 按最后活跃时间把会话分组：今天、昨天、过去 7 天、过去 30 天，
// 更早的按年月；组内与组间都按最后活跃时间从新到旧排列。
func groupThreadsByTime(threads []agent.SessionInfo, now time.Time) []threadTimeGroup {
	sorted := append([]agent.SessionInfo(nil), threads...)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].LastActive > sorted[j].LastActive
	})
	loc := now.Location()
	today := startOfDay(now, loc)
	var groups []threadTimeGroup
	for _, t := range sorted {
		label := threadTimeSection(t.LastActive, today, loc)
		if n := len(groups); n > 0 && groups[n-1].Label == label {
			groups[n-1].Threads = append(groups[n-1].Threads, t)
			continue
		}
		groups = append(groups, threadTimeGroup{Label: label, Threads: []agent.SessionInfo{t}})
	}
	return groups
}

// startOfDay 返回 t 所在自然日的零点。
func startOfDay(t time.Time, loc *time.Location) time.Time {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// threadTimeSection 返回会话最后活跃时间（Unix 毫秒）对应的分组标题。
func threadTimeSection(ms int64, today time.Time, loc *time.Location) string {
	if ms == 0 {
		return "更早"
	}
	when := time.UnixMilli(ms).In(loc)
	// 用四舍五入计算相隔天数：夏令时切换当天是 23 或 25 小时。
	days := int(math.Round(today.Sub(startOfDay(when, loc)).Hours() / 24))
	switch {
	case days <= 0:
		return "今天"
	case days == 1:
		return "昨天"
	case days <= 7:
		return "过去 7 天"
	case days <= 30:
		return "过去 30 天"
	}
	return fmt.Sprintf("%d 年 %d 月", when.Year(), int(when.Month()))
}
