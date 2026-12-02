package agent

import (
	"testing"

	"ai-dog-agent/internal/workspace"
)

// TestRestoreSessionsFillsWorkspaceForLegacy 旧会话没有 workspacePath 时，
// 恢复阶段归属到当前工作区并落盘，避免切换线程时工作区不跟随。
func TestRestoreSessionsFillsWorkspaceForLegacy(t *testing.T) {
	dir := t.TempDir()
	st := newSessionStore(dir)
	if err := st.save(sessionRecord{
		ID: "legacy", Title: "旧线程", CreatedAt: 1, LastActive: 2,
	}); err != nil {
		t.Fatal(err)
	}
	ws := workspace.New()
	if err := ws.SetRoot(t.TempDir()); err != nil {
		t.Fatal(err)
	}

	svc := &ChatService{store: st, sessions: make(map[string]*chatSession), ws: ws}
	if err := svc.restoreSessions(); err != nil {
		t.Fatalf("restoreSessions: %v", err)
	}
	list := svc.ListSessions()
	if len(list) != 1 || list[0].WorkspacePath != ws.Root() {
		t.Fatalf("旧会话应填充当前工作区: %+v (want %s)", list, ws.Root())
	}

	// 迁移结果应落盘，重启后不再重复填充。
	recs, err := st.load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(recs) != 1 || recs[0].WorkspacePath != ws.Root() {
		t.Fatalf("迁移未落盘: %+v", recs)
	}
}
