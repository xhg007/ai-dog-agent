package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	_ "modernc.org/sqlite" // 注册 "sqlite" database/sql 驱动（纯 Go，无需 CGO）
)

// SQLiteStore Store 接口的 SQLite 实现（modernc.org/sqlite 纯 Go 驱动）。
// 单连接串行访问（MaxOpenConns=1）避免 SQLite 写锁竞争；
// 并发读写由 database/sql 与 SQLite 自身（WAL + busy_timeout）处理。
type SQLiteStore struct {
	db  *sql.DB
	now func() time.Time // 测试注入
}

const sqliteDriver = "sqlite"

// Open 打开（或创建）SQLite 数据库文件并建表。
//
// 统计是可再生数据：文件损坏时按「先删 WAL/SHM、再重建主文件」自愈，保证统计库
// 不会阻塞应用启动。第一级只丢未 checkpoint 的数据；第二级把主文件重命名为
// .corrupt 备份后重建空库（不直接销毁，便于人工排查）。
func Open(path string) (*SQLiteStore, error) {
	st, err := openConn(path)
	if err == nil {
		if merr := st.migrate(); merr == nil {
			return st, nil
		} else {
			st.Close()
			err = merr
		}
	}
	// 内存库或空路径没有文件可自愈
	if path == "" || path == ":memory:" {
		return nil, err
	}

	// 1) WAL 损坏：删掉 WAL/SHM 后重试，主文件中已 checkpoint 的数据仍可用
	walExisted := false
	for _, suf := range []string{"-wal", "-shm"} {
		if _, statErr := os.Stat(path + suf); statErr == nil {
			walExisted = true
			_ = os.Remove(path + suf)
		}
	}
	if walExisted {
		if retried, retryErr := openAndMigrate(path); retryErr == nil {
			slog.Warn("统计库 WAL 不可恢复，已删除 WAL（丢失未 checkpoint 的统计数据）", "path", path)
			return retried, nil
		}
	}

	// 2) 主文件损坏：备份为 .corrupt 后重建空库
	if _, statErr := os.Stat(path); statErr == nil {
		backup := path + ".corrupt"
		_ = os.Remove(backup)
		if renameErr := os.Rename(path, backup); renameErr == nil {
			_ = os.Remove(path + "-wal")
			_ = os.Remove(path + "-shm")
			if retried, retryErr := openAndMigrate(path); retryErr == nil {
				slog.Warn("统计库文件损坏，已重建空库（原文件已备份）", "path", path, "backup", backup)
				return retried, nil
			}
		}
	}
	return nil, err
}

// openAndMigrate 打开连接并建表；任一步失败都关闭连接。
func openAndMigrate(path string) (*SQLiteStore, error) {
	st, err := openConn(path)
	if err != nil {
		return nil, err
	}
	if err := st.migrate(); err != nil {
		st.Close()
		return nil, err
	}
	return st, nil
}

// openConn 建立连接并 Ping（不建表）。
func openConn(path string) (*SQLiteStore, error) {
	db, err := sql.Open(sqliteDriver, path)
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 失败: %w", err)
	}
	// 单连接：SQLite 同一时刻只允许一个写者；串行化避免 SQLITE_BUSY 与事务竞争。
	db.SetMaxOpenConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("连接 SQLite 失败: %w", err)
	}
	_, _ = db.Exec(`PRAGMA busy_timeout = 5000`)
	if path != ":memory:" {
		_, _ = db.Exec(`PRAGMA journal_mode = WAL`)
		_, _ = db.Exec(`PRAGMA synchronous = NORMAL`)
	}
	return &SQLiteStore{db: db, now: time.Now}, nil
}

func (s *SQLiteStore) migrate() error {
	ctx := context.Background()
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return fmt.Errorf("获取建表连接失败: %w", err)
	}
	defer conn.Close()

	stmts := []string{
		`CREATE TABLE IF NOT EXISTS tasks (
			id TEXT PRIMARY KEY,
			session_id TEXT NOT NULL,
			title TEXT NOT NULL,
			status TEXT NOT NULL,
			error TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL,
			finished_at INTEGER
		)`,
		`CREATE TABLE IF NOT EXISTS task_events (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id TEXT NOT NULL,
			type TEXT NOT NULL,
			payload TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_task_events_task ON task_events(task_id)`,
		`CREATE TABLE IF NOT EXISTS token_usage (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id TEXT NOT NULL,
			model TEXT NOT NULL,
			model_id TEXT NOT NULL DEFAULT '',
			input_tokens INTEGER NOT NULL,
			output_tokens INTEGER NOT NULL,
			cost_in REAL NOT NULL DEFAULT 0,
			cost_out REAL NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_token_usage_task ON token_usage(task_id)`,
		`CREATE TABLE IF NOT EXISTS checkpoints (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			task_id TEXT NOT NULL,
			seq INTEGER NOT NULL,
			phase TEXT NOT NULL,
			tool_name TEXT NOT NULL DEFAULT '',
			tool_args TEXT NOT NULL DEFAULT '',
			tool_result TEXT NOT NULL DEFAULT '',
			messages TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_checkpoints_task ON checkpoints(task_id, seq)`,
		`CREATE TABLE IF NOT EXISTS task_diffs (
			task_id TEXT PRIMARY KEY,
			session_id TEXT NOT NULL DEFAULT '',
			base_ref TEXT NOT NULL DEFAULT '',
			base_untracked TEXT NOT NULL DEFAULT '',
			diff TEXT NOT NULL DEFAULT '',
			finalized INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_task_diffs_session ON task_diffs(session_id)`,
		`CREATE TABLE IF NOT EXISTS spans (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			trace_id TEXT NOT NULL,
			span_id TEXT NOT NULL,
			parent_span_id TEXT NOT NULL DEFAULT '',
			name TEXT NOT NULL,
			kind TEXT NOT NULL DEFAULT '',
			status TEXT NOT NULL DEFAULT '',
			attributes TEXT NOT NULL DEFAULT '',
			events TEXT NOT NULL DEFAULT '',
			start_time INTEGER NOT NULL,
			end_time INTEGER,
			duration_ms REAL NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL
		)`,
		`CREATE INDEX IF NOT EXISTS idx_spans_trace ON spans(trace_id)`,
		`CREATE INDEX IF NOT EXISTS idx_spans_start ON spans(start_time)`,
	}
	for _, q := range stmts {
		if _, err := conn.ExecContext(ctx, q); err != nil {
			return fmt.Errorf("建表失败: %w (sql=%s)", err, q)
		}
	}
	// 旧库迁移：token_usage 增加 model_id（M6 work agent 按实际模型对账）。
	if err := ensureColumn(ctx, conn, "token_usage", "model_id",
		`ALTER TABLE token_usage ADD COLUMN model_id TEXT NOT NULL DEFAULT ''`); err != nil {
		return fmt.Errorf("迁移 token_usage.model_id 失败: %w", err)
	}
	// 旧任务状态迁移：interrupted → cancelled（阶段 B 终态；幂等）。
	if _, err := conn.ExecContext(ctx,
		`UPDATE tasks SET status = 'cancelled' WHERE status = 'interrupted'`); err != nil {
		return fmt.Errorf("迁移旧任务状态失败: %w", err)
	}
	return nil
}

// ensureColumn 在列不存在时执行 ddl（用 PRAGMA table_info 检查）。
func ensureColumn(ctx context.Context, conn *sql.Conn, table, column, ddl string) error {
	rows, err := conn.QueryContext(ctx, fmt.Sprintf("PRAGMA table_info(`%s`)", strings.ReplaceAll(table, "`", "``")))
	if err != nil {
		return err
	}
	exists := false
	for rows.Next() {
		var (
			cid     int
			name    string
			colType string
			notNull int
			dflt    sql.NullString
			pk      int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		if name == column {
			exists = true
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if exists {
		return nil
	}
	_, err = conn.ExecContext(ctx, ddl)
	return err
}

// ---- 时间与扫描辅助 ----

func timeFromMS(v int64) time.Time { return time.UnixMilli(v) }

func timePtrFromNull(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.UnixMilli(v.Int64)
	return &t
}

func msOrNil(t *time.Time) any {
	if t == nil {
		return nil
	}
	return t.UnixMilli()
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTaskRow(sc rowScanner) (*Task, error) {
	var (
		t          Task
		createdMS  int64
		finishedAt sql.NullInt64
	)
	if err := sc.Scan(&t.ID, &t.SessionID, &t.Title, &t.Status, &t.Error, &createdMS, &finishedAt); err != nil {
		return nil, err
	}
	t.CreatedAt = timeFromMS(createdMS)
	t.FinishedAt = timePtrFromNull(finishedAt)
	return &t, nil
}

// CreateTask 写入新任务。
func (s *SQLiteStore) CreateTask(t Task) error {
	if t.ID == "" {
		return fmt.Errorf("task id 不能为空")
	}
	created := t.CreatedAt
	if created.IsZero() {
		created = s.now()
	}
	_, err := s.db.ExecContext(context.Background(),
		`INSERT INTO tasks (id, session_id, title, status, error, created_at, finished_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		t.ID, t.SessionID, t.Title, t.Status, t.Error, created.UnixMilli(), msOrNil(t.FinishedAt))
	return err
}

// UpdateTaskStatus 更新任务状态；终态时记录 finished_at。
func (s *SQLiteStore) UpdateTaskStatus(id, status, errMsg string) error {
	var finishedAt any
	if isTerminal(status) {
		finishedAt = s.now().UnixMilli()
	}
	_, err := s.db.ExecContext(context.Background(),
		`UPDATE tasks SET status = ?, error = ?, finished_at = ? WHERE id = ?`,
		status, errMsg, finishedAt, id)
	return err
}

// AppendTaskEvent 追加任务事件。
func (s *SQLiteStore) AppendTaskEvent(taskID, evType, payload string) error {
	_, err := s.db.ExecContext(context.Background(),
		`INSERT INTO task_events (task_id, type, payload, created_at) VALUES (?, ?, ?, ?)`,
		taskID, evType, payload, s.now().UnixMilli())
	return err
}

// AppendTokenUsage 追加一次 LLM 调用用量。
func (s *SQLiteStore) AppendTokenUsage(u TokenUsage) error {
	created := u.CreatedAt
	if created.IsZero() {
		created = s.now()
	}
	_, err := s.db.ExecContext(context.Background(),
		`INSERT INTO token_usage (task_id, model, model_id, input_tokens, output_tokens, cost_in, cost_out, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		u.TaskID, u.Model, u.ModelID, u.InputTokens, u.OutputTokens, u.CostIn, u.CostOut, created.UnixMilli())
	return err
}

// AppendCheckpoint 追加工具检查点。
func (s *SQLiteStore) AppendCheckpoint(c Checkpoint) error {
	created := c.CreatedAt
	if created.IsZero() {
		created = s.now()
	}
	_, err := s.db.ExecContext(context.Background(),
		`INSERT INTO checkpoints (task_id, seq, phase, tool_name, tool_args, tool_result, messages, created_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		c.TaskID, c.Seq, c.Phase, c.ToolName, c.ToolArgs, c.ToolResult, c.Messages, created.UnixMilli())
	return err
}

// LastAfterCheckpoint 返回任务最后一个 after 检查点（无则 nil, nil）。
func (s *SQLiteStore) LastAfterCheckpoint(taskID string) (*Checkpoint, error) {
	row := s.db.QueryRowContext(context.Background(),
		`SELECT id, task_id, seq, phase, tool_name, tool_args, tool_result, messages, created_at
		 FROM checkpoints WHERE task_id = ? AND phase = 'after'
		 ORDER BY seq DESC LIMIT 1`, taskID)
	return scanCheckpoint(row)
}

func scanCheckpoint(row *sql.Row) (*Checkpoint, error) {
	var (
		c         Checkpoint
		createdMS int64
	)
	if err := row.Scan(&c.ID, &c.TaskID, &c.Seq, &c.Phase, &c.ToolName,
		&c.ToolArgs, &c.ToolResult, &c.Messages, &createdMS); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	c.CreatedAt = timeFromMS(createdMS)
	return &c, nil
}

// ErrNoTask 任务不存在。
var ErrNoTask = fmt.Errorf("任务不存在")

// GetTask 单任务查询。
func (s *SQLiteStore) GetTask(id string) (*Task, error) {
	row := s.db.QueryRowContext(context.Background(),
		`SELECT id, session_id, title, status, error, created_at, finished_at
		 FROM tasks WHERE id = ?`, id)
	t, err := scanTaskRow(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, ErrNoTask
		}
		return nil, err
	}
	return t, nil
}

// CheckpointBySeq 指定序号检查点查询。
func (s *SQLiteStore) CheckpointBySeq(taskID string, seq int64) (*Checkpoint, error) {
	row := s.db.QueryRowContext(context.Background(),
		`SELECT id, task_id, seq, phase, tool_name, tool_args, tool_result, messages, created_at
		 FROM checkpoints WHERE task_id = ? AND seq = ?`, taskID, seq)
	return scanCheckpoint(row)
}

// ListTasks 最近任务（created_at 降序）。
func (s *SQLiteStore) ListTasks(limit int) ([]Task, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(context.Background(),
		`SELECT id, session_id, title, status, error, created_at, finished_at
		 FROM tasks ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Task
	for rows.Next() {
		t, err := scanTaskRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// SaveTaskBaseline 记录任务 git 基线（FR-4.4）；同 task_id 覆盖基线。
func (s *SQLiteStore) SaveTaskBaseline(d TaskDiff) error {
	created := d.CreatedAt
	if created.IsZero() {
		created = s.now()
	}
	_, err := s.db.ExecContext(context.Background(),
		`INSERT INTO task_diffs (task_id, session_id, base_ref, base_untracked, diff, finalized, created_at)
		 VALUES (?, ?, ?, ?, '', 0, ?)
		 ON CONFLICT (task_id) DO UPDATE SET
		   session_id = excluded.session_id,
		   base_ref = excluded.base_ref,
		   base_untracked = excluded.base_untracked,
		   created_at = excluded.created_at`,
		d.TaskID, d.SessionID, d.BaseRef, d.BaseUntracked, created.UnixMilli())
	return err
}

// SetTaskDiff 写入任务累计 diff 并标记 finalized；基线缺失时补建记录。
func (s *SQLiteStore) SetTaskDiff(taskID, diff string) error {
	_, err := s.db.ExecContext(context.Background(),
		`INSERT INTO task_diffs (task_id, session_id, base_ref, base_untracked, diff, finalized, created_at)
		 VALUES (?, '', '', '', ?, 1, ?)
		 ON CONFLICT (task_id) DO UPDATE SET diff = excluded.diff, finalized = 1`,
		taskID, diff, s.now().UnixMilli())
	return err
}

// GetTaskDiff 返回任务的基线与累计 diff（无则零值, nil）。
func (s *SQLiteStore) GetTaskDiff(taskID string) (TaskDiff, error) {
	row := s.db.QueryRowContext(context.Background(),
		`SELECT task_id, session_id, base_ref, base_untracked, diff, finalized, created_at
		 FROM task_diffs WHERE task_id = ?`, taskID)
	return scanTaskDiff(row)
}

// LatestTaskDiff 返回会话最近一次已结束任务的累计 diff（无则零值, nil）。
func (s *SQLiteStore) LatestTaskDiff(sessionID string) (TaskDiff, error) {
	row := s.db.QueryRowContext(context.Background(),
		`SELECT task_id, session_id, base_ref, base_untracked, diff, finalized, created_at
		 FROM task_diffs WHERE session_id = ? AND finalized = 1
		 ORDER BY created_at DESC LIMIT 1`, sessionID)
	return scanTaskDiff(row)
}

func scanTaskDiff(row rowScanner) (TaskDiff, error) {
	var (
		d         TaskDiff
		finalized int64
		createdMS int64
	)
	if err := row.Scan(&d.TaskID, &d.SessionID, &d.BaseRef, &d.BaseUntracked,
		&d.Diff, &finalized, &createdMS); err != nil {
		if err == sql.ErrNoRows {
			return TaskDiff{}, nil
		}
		return TaskDiff{}, err
	}
	d.Finalized = finalized != 0
	d.CreatedAt = timeFromMS(createdMS)
	return d, nil
}

// TaskEvents 任务事件流（时间升序）。
func (s *SQLiteStore) TaskEvents(taskID string, limit int) ([]TaskEvent, error) {
	if limit <= 0 {
		limit = 500
	}
	rows, err := s.db.QueryContext(context.Background(),
		`SELECT id, task_id, type, payload, created_at
		 FROM task_events WHERE task_id = ? ORDER BY id ASC LIMIT ?`, taskID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TaskEvent
	for rows.Next() {
		var (
			e         TaskEvent
			createdMS int64
		)
		if err := rows.Scan(&e.ID, &e.TaskID, &e.Type, &e.Payload, &createdMS); err != nil {
			return nil, err
		}
		e.CreatedAt = timeFromMS(createdMS)
		out = append(out, e)
	}
	return out, rows.Err()
}

// DailyUsage 近 days 天按日聚合的用量报表（日期降序）。
func (s *SQLiteStore) DailyUsage(days int) ([]DailyUsageRow, error) {
	if days <= 0 {
		days = 30
	}
	cutoff := s.now().AddDate(0, 0, -days).UnixMilli()
	rows, err := s.db.QueryContext(context.Background(),
		`SELECT strftime('%Y-%m-%d', created_at / 1000, 'unixepoch', 'localtime') AS day,
		        count(*) AS calls,
		        sum(input_tokens) AS in_tok,
		        sum(output_tokens) AS out_tok,
		        sum(cost_in + cost_out) AS cost
		 FROM token_usage
		 WHERE created_at >= ?
		 GROUP BY day ORDER BY day DESC`, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DailyUsageRow
	for rows.Next() {
		var r DailyUsageRow
		var cost sql.NullFloat64
		var inTok, outTok sql.NullInt64
		if err := rows.Scan(&r.Date, &r.Calls, &inTok, &outTok, &cost); err != nil {
			return nil, err
		}
		r.InputTokens, r.OutputTokens, r.CostTotal = inTok.Int64, outTok.Int64, cost.Float64
		out = append(out, r)
	}
	return out, rows.Err()
}

// Close 关闭数据库（刷新 WAL 落盘，务必调用）。
func (s *SQLiteStore) Close() error { return s.db.Close() }

func isTerminal(status string) bool {
	return IsTerminal(status)
}

// truncateForLog 日志用截断（避免把大 payload 全量打进日志）。
func truncateForLog(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.TrimSpace(s[:n]) + "…"
}
