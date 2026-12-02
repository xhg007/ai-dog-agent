package service

import (
	"io/fs"
	"path/filepath"
	"strings"

	"ai-dog-agent/internal/config"
	"ai-dog-agent/internal/indexer/treesitter"
	"ai-dog-agent/internal/tools"
	"ai-dog-agent/internal/workspace"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// WorkspaceService 工作区服务（Wails Service）。
type WorkspaceService struct {
	mgr *config.Manager
	ws  *workspace.Manager
}

// NewWorkspaceService 创建工作区服务。
func NewWorkspaceService(mgr *config.Manager, ws *workspace.Manager) *WorkspaceService {
	return &WorkspaceService{mgr: mgr, ws: ws}
}

// SetWorkspace 设置工作区（校验并持久化到配置）；切换时释放旧项目的符号索引。
func (s *WorkspaceService) SetWorkspace(path string) error {
	old := s.ws.Root()
	if err := s.ws.SetRoot(path); err != nil {
		return err
	}
	newRoot := s.ws.Root()
	if old != "" && old != newRoot {
		treesitter.Release(old)
	}
	cfg := s.mgr.Get()
	cfg.WorkspacePath = newRoot
	cfg.WorkspacePaths = rememberWorkspace(cfg.WorkspacePaths, newRoot)
	return s.mgr.Save(cfg)
}

// maxWorkspaces 已知工作区列表上限。
const maxWorkspaces = 20

// ListWorkspaces 返回已知工作区列表（当前工作区排最前，去重）。
func (s *WorkspaceService) ListWorkspaces() []string {
	cfg := s.mgr.Get()
	out := make([]string, 0, len(cfg.WorkspacePaths)+1)
	seen := make(map[string]bool, len(cfg.WorkspacePaths)+1)
	if cur := s.ws.Root(); cur != "" {
		out = append(out, cur)
		seen[cur] = true
	}
	for _, p := range cfg.WorkspacePaths {
		if p == "" || seen[p] {
			continue
		}
		out = append(out, p)
		seen[p] = true
	}
	return out
}

// RemoveWorkspace 从已知工作区列表移除（不改变当前激活的工作区）。
func (s *WorkspaceService) RemoveWorkspace(path string) error {
	cfg := s.mgr.Get()
	kept := cfg.WorkspacePaths[:0]
	for _, p := range cfg.WorkspacePaths {
		if p != path {
			kept = append(kept, p)
		}
	}
	cfg.WorkspacePaths = kept
	return s.mgr.Save(cfg)
}

// rememberWorkspace 把 root 放到列表最前并去重（最多 maxWorkspaces 个）。
func rememberWorkspace(list []string, root string) []string {
	if root == "" {
		return list
	}
	out := make([]string, 0, len(list)+1)
	out = append(out, root)
	for _, p := range list {
		if p != "" && p != root {
			out = append(out, p)
		}
	}
	if len(out) > maxWorkspaces {
		out = out[:maxWorkspaces]
	}
	return out
}

// GetWorkspace 返回当前工作区路径（未设置为空串）。
func (s *WorkspaceService) GetWorkspace() string {
	return s.ws.Root()
}

// BrowseWorkspace 打开系统目录选择对话框并设置为工作区。
func (s *WorkspaceService) BrowseWorkspace() (string, error) {
	path, err := application.Get().Dialog.
		OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		CanCreateDirectories(false).
		SetTitle("选择项目目录").
		PromptForSingleSelection()
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil // 用户取消
	}
	if err := s.SetWorkspace(path); err != nil {
		return "", err
	}
	return s.ws.Root(), nil
}

// GitStatus 返回工作区 git 状态（porcelain 格式），供审查面板展示。
func (s *WorkspaceService) GitStatus() (string, error) {
	return tools.GitStatus(s.ws)
}

// GitDiff 返回工作区相对 HEAD 的变更 diff，供审查面板展示。
func (s *WorkspaceService) GitDiff() (string, error) {
	return tools.GitDiff(s.ws)
}

// PathEntry @ 补全的文件/目录项（相对 workspace，/ 分隔）。
type PathEntry struct {
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
}

// pickerSkipDirs 与 tools 的忽略目录保持一致，避免补全列表出现依赖/构建产物。
var pickerSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "dist": true, "vendor": true,
	"__pycache__": true, ".idea": true, ".vscode": true, "bin": true,
}

// SearchPaths 在工作区内搜索文件/目录（@ 补全用），返回相对路径（/ 分隔）。
func (s *WorkspaceService) SearchPaths(query string, limit int) ([]PathEntry, error) {
	if !s.ws.IsSet() {
		return []PathEntry{}, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	root := s.ws.Root()
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]PathEntry, 0, limit)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // 权限等错误跳过，不中断补全
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil || rel == "." {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() && pickerSkipDirs[d.Name()] {
			return fs.SkipDir
		}
		if q != "" && !strings.Contains(strings.ToLower(rel), q) {
			return nil
		}
		out = append(out, PathEntry{Path: rel, IsDir: d.IsDir()})
		if len(out) >= limit {
			return fs.SkipAll
		}
		return nil
	})
	return out, err
}
