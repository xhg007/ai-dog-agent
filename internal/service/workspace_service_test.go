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

// TestListDir 文件浏览器目录列举：忽略目录跳过、目录优先排序、相对路径拼接与越界拒绝。
func TestListDir(t *testing.T) {
	mgr, err := config.NewManagerAt(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	ws := workspace.New()
	if err := ws.SetRoot(root); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{filepath.Join("src", "pkg"), "node_modules"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := NewWorkspaceService(mgr, ws)

	entries, err := svc.ListDir("")
	if err != nil {
		t.Fatalf("ListDir 根目录: %v", err)
	}
	if len(entries) != 2 || entries[0].Path != "src" || !entries[0].IsDir || entries[1].Path != "README.md" || entries[1].IsDir {
		t.Fatalf("根目录列举不符（目录优先且跳过 node_modules）: %+v", entries)
	}
	sub, err := svc.ListDir("src")
	if err != nil {
		t.Fatalf("ListDir src: %v", err)
	}
	if len(sub) != 2 || sub[0].Path != "src/pkg" || !sub[0].IsDir || sub[1].Path != "src/main.go" || sub[1].IsDir {
		t.Fatalf("子目录列举不符: %+v", sub)
	}
	if _, err := svc.ListDir("../.."); err == nil {
		t.Fatal("越界路径应报错")
	}
}
