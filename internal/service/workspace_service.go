package service

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo"

	"ai-dog-agent/internal/config"
	"ai-dog-agent/internal/indexer/treesitter"
	"ai-dog-agent/internal/tools"
	"ai-dog-agent/internal/workspace"
)

// WorkspaceService 工作区服务。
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
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    mygo.FocusedWindow(),
		Title:     "选择项目目录",
		Directory: true,
	})
	if err != nil {
		return "", err
	}
	if len(paths) == 0 {
		return "", nil // 用户取消
	}
	if err := s.SetWorkspace(paths[0]); err != nil {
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

// ListDir 列出工作区某个目录的直接子项（相对路径，/ 分隔；目录在前、按名称排序）。
// rel 为空或 "." 表示工作区根目录；跳过与 @ 补全一致的忽略目录。
func (s *WorkspaceService) ListDir(rel string) ([]PathEntry, error) {
	if !s.ws.IsSet() {
		return []PathEntry{}, nil
	}
	abs, err := s.ws.Resolve(rel)
	if err != nil {
		return nil, err
	}
	items, err := os.ReadDir(abs)
	if err != nil {
		return nil, err
	}
	base := strings.Trim(filepath.ToSlash(rel), "/")
	if base == "." {
		base = ""
	}
	out := make([]PathEntry, 0, len(items))
	for _, it := range items {
		name := it.Name()
		if it.IsDir() && pickerSkipDirs[name] {
			continue
		}
		p := name
		if base != "" {
			p = base + "/" + name
		}
		out = append(out, PathEntry{Path: p, IsDir: it.IsDir()})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].IsDir != out[j].IsDir {
			return out[i].IsDir
		}
		return strings.ToLower(out[i].Path) < strings.ToLower(out[j].Path)
	})
	return out, nil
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
