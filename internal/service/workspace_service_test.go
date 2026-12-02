package service

import (
	"os"
	"path/filepath"
	"strings"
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

func TestSearchPaths(t *testing.T) {
	mgr, err := config.NewManagerAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	ws := workspace.New()
	if err := ws.SetRoot(root); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "src", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "node_modules"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "node_modules", "dep.js"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := NewWorkspaceService(mgr, ws)
	entries, err := svc.SearchPaths("", 100)
	if err != nil {
		t.Fatalf("SearchPaths: %v", err)
	}
	foundMain := false
	for _, e := range entries {
		if strings.Contains(e.Path, "node_modules") {
			t.Fatalf("补全不应包含 node_modules: %v", entries)
		}
		if e.Path == "src/main.go" && !e.IsDir {
			foundMain = true
		}
	}
	if !foundMain {
		t.Fatalf("补全应包含 src/main.go: %v", entries)
	}

	got, err := svc.SearchPaths("main", 10)
	if err != nil {
		t.Fatalf("SearchPaths(main): %v", err)
	}
	if len(got) != 1 || got[0].Path != "src/main.go" {
		t.Fatalf("过滤结果不符: %v", got)
	}
}
