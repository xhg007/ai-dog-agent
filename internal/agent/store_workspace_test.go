package agent

import "testing"

// TestSessionStoreWorkspacePathRoundTrip 会话绑定的工作区随 meta.json 持久化。
func TestSessionStoreWorkspacePathRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st := newSessionStore(dir)
	rec := sessionRecord{
		ID:            "s-ws",
		Title:         "绑定项目",
		WorkspacePath: `C:\work\proj`,
		Messages:      []StoredMessage{{Role: "user", Content: "hi"}},
	}
	if err := st.save(rec); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, err := st.load()
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded) != 1 {
		t.Fatalf("期望 1 条会话，实际 %d", len(loaded))
	}
	if loaded[0].WorkspacePath != `C:\work\proj` {
		t.Fatalf("workspacePath 未持久化: %+v", loaded[0])
	}
}
