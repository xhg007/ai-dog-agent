package service

import (
	"testing"

	"ai-dog-agent/internal/config"
	"ai-dog-agent/internal/workspace"
)

// TestWorkspaceListLifecycle 多工作区列表：切换去重置顶、移除、幂等。
func TestWorkspaceListLifecycle(t *testing.T) {
	mgr, err := config.NewManagerAt(t.TempDir())
	if err != nil {
		t.Fatalf("创建配置: %v", err)
	}
	svc := NewWorkspaceService(mgr, workspace.New())

	dirA, dirB := t.TempDir(), t.TempDir()
	if err := svc.SetWorkspace(dirA); err != nil {
		t.Fatalf("SetWorkspace A: %v", err)
	}
	rootA := svc.GetWorkspace()
	if err := svc.SetWorkspace(dirB); err != nil {
		t.Fatalf("SetWorkspace B: %v", err)
	}
	rootB := svc.GetWorkspace()

	list := svc.ListWorkspaces()
	if len(list) != 2 || list[0] != rootB || list[1] != rootA {
		t.Fatalf("最近使用应排最前: %v", list)
	}

	// 再次切回 A：去重并置顶
	if err := svc.SetWorkspace(dirA); err != nil {
		t.Fatalf("SetWorkspace A2: %v", err)
	}
	list = svc.ListWorkspaces()
	if len(list) != 2 || list[0] != rootA || list[1] != rootB {
		t.Fatalf("重复切换应去重置顶: %v", list)
	}

	// 移除非当前项
	if err := svc.RemoveWorkspace(rootB); err != nil {
		t.Fatalf("RemoveWorkspace: %v", err)
	}
	list = svc.ListWorkspaces()
	if len(list) != 1 || list[0] != rootA {
		t.Fatalf("移除后列表不符: %v", list)
	}
	// 移除不存在的项：幂等
	if err := svc.RemoveWorkspace("C:\\not-in-list"); err != nil {
		t.Fatalf("移除不存在项不应报错: %v", err)
	}
}
