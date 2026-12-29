package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/google/uuid"

	"ai-dog-agent/internal/agentspec"
	"ai-dog-agent/internal/approval"
	"ai-dog-agent/internal/config"
	"ai-dog-agent/internal/eventbus"
	"ai-dog-agent/internal/llm"
	"ai-dog-agent/internal/mcp"
	"ai-dog-agent/internal/question"
	"ai-dog-agent/internal/store"
	"ai-dog-agent/internal/task"
	"ai-dog-agent/internal/tools"
	"ai-dog-agent/internal/workspace"
)

// ChatService 会话服务。
// 每个会话持有一个独立的 ADK ChatModelAgent 实例：Agent 内部维护会话历史，
// 即「独立上下文」的最小实现；子 Agent 的独立上下文机制在后续里程碑复用同一路径。
type ChatService struct {
	cfg        *config.Manager
	ws         *workspace.Manager
	bus        *eventbus.Bus
	appr       *approval.Manager
	backupRoot string
	store      *sessionStore     // 会话持久化（一个会话一个 JSON 文件）
	tasks      *task.Manager     // 任务生命周期（M5；nil 时跳过任务记录，仅事件推送）
	mcpMgr     *mcp.Manager      // 外部 MCP Server 连接（nil 时不接入 MCP 工具）
	registry   *Registry         // work agent 私聊会话（按 session/agent 保存）
	question   *question.Manager // 向用户提问（ask_user 工具；nil 时不提供该工具）
	smith      *Smith            // agent-smith 后台优化（nil 时不触发）
	smithSeen  sync.Map          // taskID -> 已触发（防止同一任务重复运行 smith）

	mu       sync.Mutex
	sessions map[string]*chatSession
}

type chatSession struct {
	id            string
	agentID       string // Agent 唯一 ID，随请求体 agent_id 字段上送
	agent         adk.Agent
	runner        *adk.Runner
	cancel        context.CancelFunc
	running       bool
	currentTaskID string                  // 当前轮次的任务 ID（M5）
	title         string                  // 线程标题（取首条用户消息摘要）
	wsPath        string                  // 创建会话时绑定的工作区（切换线程时据此切换项目）
	modelName     string                  // 构建 Agent 时使用的主模型显示名（chat_started 事件上报）
	modelCfg      config.ModelConfig      // 实际主模型配置（用量按真实模型归因）
	limits        Limits                  // 本轮执行上限（主 Agent 默认 + 项目覆盖）
	contextCfg    agentspec.ContextConfig // 上下文压缩配置（项目 main.json 覆盖）
	lastCompress  time.Time               // 上次上下文压缩时间（冷却防抖）
	createdAt     time.Time
	lastActive    time.Time
	messages      []StoredMessage // 持久化消息历史
	configVersion uint64          // 构建 Agent 时的配置版本（变更后下一轮重建）
}

// SessionInfo 线程列表条目（对齐 Codex 左栏 Threads）。
type SessionInfo struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	CreatedAt  int64  `json:"createdAt"`  // Unix 毫秒
	LastActive int64  `json:"lastActive"` // Unix 毫秒
	Running    bool   `json:"running"`
	// WorkspacePath 会话绑定的工作区（旧会话为空，前端回退到当前工作区）。
	WorkspacePath string `json:"workspacePath,omitempty"`
}

// NewChatService 创建服务实例，并从 sessionDir 恢复历史会话。
// tasks 为任务管理器（M5 FR-5.2）；传 nil 时跳过任务记录（仅事件推送）。
func NewChatService(cfg *config.Manager, ws *workspace.Manager, bus *eventbus.Bus,
	appr *approval.Manager, backupRoot, sessionDir string, tasks *task.Manager,
	mcpMgr *mcp.Manager) *ChatService {
	reg := NewRegistry()
	reg.SetBus(bus)
	reg.SetChatStore(sessionDir) // 私聊历史随会话目录落盘，重启后恢复
	s := &ChatService{
		cfg:        cfg,
		ws:         ws,
		bus:        bus,
		appr:       appr,
		backupRoot: backupRoot,
		tasks:      tasks,
		mcpMgr:     mcpMgr,
		registry:   reg,
		smith:      NewSmith(cfg, ws, appr, tasks, bus),
		sessions:   make(map[string]*chatSession),
	}
	// 注册全局观测 handler（M5）：tasks 非 nil 时才注册，避免测试中重复注册全局 handler
	if tasks != nil {
		RegisterObsHandler(tasks, func() (string, float64, float64) {
			if mc, err := cfg.ActiveModel(); err == nil {
				return mc.Model, mc.PriceIn, mc.PriceOut
			}
			return "", 0, 0
		})
	}
	// 审批等待/恢复驱动任务状态机：等待决策时 BLOCKED，决策后回到 RUNNING。
	// 审批被拒也回到 RUNNING，由工具错误驱动后续终态（避免任务卡在 BLOCKED）。
	if tasks != nil && appr != nil {
		appr.SetStateHooks(
			func(sessionID string) {
				if id := tasks.RunningTaskID(sessionID); id != "" {
					if err := tasks.Transition(sessionID, id, store.StatusBlocked, ""); err != nil {
						slog.Warn("任务进入 BLOCKED 失败", "task", id, "err", err)
					}
				}
			},
			func(sessionID string) {
				if id := tasks.RunningTaskID(sessionID); id != "" {
					if err := tasks.Transition(sessionID, id, store.StatusRunning, ""); err != nil {
						slog.Warn("任务恢复 RUNNING 失败", "task", id, "err", err)
					}
				}
			},
		)
	}
	if sessionDir != "" {
		s.store = newSessionStore(sessionDir)
		if err := s.restoreSessions(); err != nil {
			slog.Error("恢复历史会话失败", "err", err)
		}
	}
	return s
}

// NewSession 创建新会话，返回会话 ID。Agent 实例在首次发消息时惰性构建。
func (s *ChatService) NewSession() string {
	id := uuid.NewString()
	agentID := uuid.NewString() // 占位；首次构建 Agent 时固化为随项目的稳定 ID（identity.go）
	now := time.Now()
	s.mu.Lock()
	wsPath := ""
	if s.ws != nil {
		wsPath = s.ws.Root()
	}
	s.sessions[id] = &chatSession{id: id, agentID: agentID, wsPath: wsPath, createdAt: now, lastActive: now}
	s.persistLocked(s.sessions[id])
	s.mu.Unlock()
	return id
}

// ListSessions 返回全部线程，按最近活跃倒序。
func (s *ChatService) ListSessions() []SessionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := make([]SessionInfo, 0, len(s.sessions))
	for _, sess := range s.sessions {
		list = append(list, SessionInfo{
			ID:            sess.id,
			Title:         sess.title,
			CreatedAt:     sess.createdAt.UnixMilli(),
			LastActive:    sess.lastActive.UnixMilli(),
			Running:       sess.running,
			WorkspacePath: sess.wsPath,
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].LastActive > list[j].LastActive })
	return list
}

// SessionObservation 观测台的会话快照（只读，不含消息历史）。
type SessionObservation struct {
	ID            string `json:"id"`
	Title         string `json:"title"`
	AgentID       string `json:"agentId"` // 主 Agent ID（事件归因用）
	Model         string `json:"model"`   // 主模型显示名
	Running       bool   `json:"running"`
	CurrentTaskID string `json:"currentTaskId,omitempty"`
	LastActive    int64  `json:"lastActive"` // Unix 毫秒
}

// ObserveSessions 返回所有会话的只读快照（观测台用），按最近活跃降序。
func (s *ChatService) ObserveSessions() []SessionObservation {
	s.mu.Lock()
	defer s.mu.Unlock()
	list := make([]SessionObservation, 0, len(s.sessions))
	for _, sess := range s.sessions {
		list = append(list, SessionObservation{
			ID:            sess.id,
			Title:         sess.title,
			AgentID:       sess.agentID,
			Model:         sess.modelName,
			Running:       sess.running,
			CurrentTaskID: sess.currentTaskID,
			LastActive:    sess.lastActive.UnixMilli(),
		})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].LastActive > list[j].LastActive })
	return list
}

// ObserveAgents 返回所有会话已注册子 Agent 的只读快照（观测台用）。
func (s *ChatService) ObserveAgents() []Observation {
	if s.registry == nil {
		return nil
	}
	return s.registry.ListAll()
}

// SetQuestionManager 注入提问管理器（ask_user 工具使用）；应在启动 UI 前调用。
func (s *ChatService) SetQuestionManager(mgr *question.Manager) {
	s.mu.Lock()
	s.question = mgr
	s.mu.Unlock()
}

// DeleteSession 删除线程；正在执行的先中断。
func (s *ChatService) DeleteSession(sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sessionID]
	if !ok {
		return false
	}
	if sess.cancel != nil {
		sess.cancel()
	}
	// 撤下该会话挂起的审批，避免工具 goroutine 永久阻塞、卡片残留在前端
	if s.appr != nil {
		s.appr.CancelSession(sessionID)
		s.appr.ForgetSession(sessionID)
	}
	if s.question != nil {
		s.question.CancelSession(sessionID)
	}
	delete(s.sessions, sessionID)
	if s.registry != nil {
		s.registry.RemoveSession(sessionID) // 释放该会话的 work agent 私聊会话与历史
	}
	if s.store != nil {
		if err := s.store.delete(sessionID); err != nil {
			slog.Warn("删除会话文件失败", "session", sessionID, "err", err)
		}
	}
	return true
}

// claimSession 原子地「检查空闲并占用」会话。
// 检查与占用必须在同一临界区内完成：否则并发两次 SendMessage 会同时通过
// running 检查，同一会话并行执行两轮、历史被写两遍。
func (s *ChatService) claimSession(sessionID string) (*chatSession, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sessionID]
	if !ok {
		return nil, fmt.Errorf("会话不存在: %s", sessionID)
	}
	if sess.running {
		return nil, errors.New("当前会话正在执行中，请等待完成或先中断")
	}
	sess.running = true
	return sess, nil
}

// releaseSession 复位占用状态（SendMessage 前置步骤失败时调用）。
func (s *ChatService) releaseSession(sess *chatSession) {
	s.mu.Lock()
	sess.running = false
	s.mu.Unlock()
}

// configChanged 报告会话 Agent 构建后配置是否已变更（调用方持有 s.mu）。
func (s *ChatService) configChanged(sess *chatSession) bool {
	return sess.configVersion != s.cfg.Version()
}

// SendMessage 向指定会话发送用户消息，异步执行，过程与结果通过事件流推送。
// SendMessage 向指定会话发送用户消息，异步执行，过程与结果通过事件流推送。
// attachments 为可选的本地附件路径：图片随用户消息以多模态内容送入模型，
// 文本文件内容随消息附带（见 userSchemaMessage）。
func (s *ChatService) SendMessage(sessionID string, content string, attachments ...string) error {
	sess, err := s.claimSession(sessionID)
	if err != nil {
		return err
	}

	// 模型按当前激活配置构建（在 initAgentLocked 中完成）；修改模型配置后新建会话生效。
	if _, err := s.cfg.ActiveModel(); err != nil {
		s.releaseSession(sess)
		return err
	}

	s.mu.Lock()
	// 配置（模型 / Skills / MCP）变更后旧 Agent 已过期：下一轮沿用会话历史重建，
	// 使设置页的保存与模型切换对当前会话立即生效。
	if sess.agent != nil && s.configChanged(sess) {
		sess.agent = nil
		sess.runner = nil
		// 配置变更：清空该会话的 work agent 私聊会话，稍后按新配置重新注册
		if s.registry != nil {
			s.registry.RemoveSession(sess.id)
		}
	}
	if sess.agent == nil {
		if err := s.initAgentLocked(sess); err != nil {
			sess.running = false
			s.mu.Unlock()
			return err
		}
	}
	if sess.title == "" {
		titleSrc := content
		if strings.TrimSpace(titleSrc) == "" && len(attachments) > 0 {
			titleSrc = "附件消息"
		}
		sess.title = truncateTitle(titleSrc)
	}
	userMsg := StoredMessage{Role: "user", Content: content}
	if len(attachments) > 0 {
		userMsg.Attachments = append([]string(nil), attachments...)
	}
	sess.messages = append(sess.messages, userMsg)
	sess.lastActive = time.Now()
	sess.running = true
	s.persistLocked(sess)
	s.mu.Unlock()

	// 创建任务（FR-5.2）：一轮对话 = 一个任务
	if s.tasks != nil {
		taskTitle := content
		if strings.TrimSpace(taskTitle) == "" && len(attachments) > 0 {
			taskTitle = "附件消息"
		}
		taskID, err := s.tasks.Start(sessionID, truncateTitle(taskTitle))
		if err != nil {
			slog.Warn("创建任务失败（继续执行，仅缺少任务记录）", "err", err)
		} else {
			s.mu.Lock()
			sess.currentTaskID = taskID
			s.mu.Unlock()
			s.beginTaskBaseline(sessionID, taskID)
		}
	}

	bus := s.bus
	bus.Emit(eventbus.Event{Type: eventbus.EvChatStarted, SessionID: sessionID,
		Data: eventbus.ChatStartedData{AgentID: sess.agentID, Model: sess.modelName}})

	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	sess.cancel = cancel
	s.mu.Unlock()

	go func() {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("会话执行 panic", "session", sessionID, "panic", r)
				bus.Emit(eventbus.Event{Type: eventbus.EvChatError, SessionID: sessionID,
					Data: map[string]string{"message": fmt.Sprintf("内部错误: %v", r)}})
			}
			cancel()
			s.mu.Lock()
			sess.running = false
			sess.lastActive = time.Now()
			sess.cancel = nil
			s.persistLocked(sess)
			s.mu.Unlock()
		}()
		s.runTurn(ctx, sess)
	}()
	return nil
}

// beginTaskBaseline 记录任务开始时的 git 基线（FR-4.4）。
func (s *ChatService) beginTaskBaseline(sessionID, taskID string) {
	if s.tasks == nil || taskID == "" {
		return
	}
	base := tools.CaptureGitBaseline(s.ws)
	if err := s.tasks.SaveTaskBaseline(store.TaskDiff{
		TaskID:        taskID,
		SessionID:     sessionID,
		BaseRef:       base.Ref,
		BaseUntracked: base.Untracked,
		CreatedAt:     time.Now(),
	}); err != nil {
		slog.Warn("记录任务 git 基线失败", "task", taskID, "err", err)
	}
}

// finalizeTaskDiff 生成并写入任务累计 diff（FR-4.4）。
// 基线以任务开始时的工作区为准；任务期间切换工作区会让 diff 针对新目录，属已知限制。
func (s *ChatService) finalizeTaskDiff(taskID string) {
	if s.tasks == nil || taskID == "" {
		return
	}
	base, err := s.tasks.GetTaskDiff(taskID)
	if err != nil {
		slog.Warn("读取任务 git 基线失败", "task", taskID, "err", err)
		return
	}
	if base.TaskID == "" {
		return
	}
	diff, derr := tools.TaskDiff(s.ws, tools.GitBaseline{Ref: base.BaseRef, Untracked: base.BaseUntracked})
	if derr != nil {
		slog.Warn("生成任务累计 diff 失败", "task", taskID, "err", derr)
		return
	}
	if err := s.tasks.SetTaskDiff(taskID, diff); err != nil {
		slog.Warn("写入任务累计 diff 失败", "task", taskID, "err", err)
	}
}

// Cancel 中断会话当前执行。
func (s *ChatService) Cancel(sessionID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	sess, ok := s.sessions[sessionID]
	if !ok || !sess.running || sess.cancel == nil {
		return false
	}
	sess.cancel()
	return true
}

// initAgentLocked 惰性构建 Agent + Runner（调用方持有锁）。
func (s *ChatService) initAgentLocked(sess *chatSession) error {
	ctx := context.Background()
	// 主 Agent ID 随项目固化：同一项目恒定（不再随会话轮换），
	// 供应商侧相同 agent_id 才能复用缓存
	sess.agentID = s.agentIDForProject()
	s.persistLocked(sess)
	// 带故障切换的模型链（FR-5.6）：激活模型优先，其余按配置顺序备用；
	// 瞬态错误（网络/429/5xx/超时）自动切换并上报 model_fallback 事件
	sessionID := sess.id
	chain, modelName, modelCfg, err := llm.BuildModelChain(ctx, s.cfg, sess.agentID, sess.agentID,
		func(from, to, reason string) {
			slog.Warn("模型故障切换", "session", sessionID, "from", from, "to", to, "reason", reason)
			s.bus.Emit(eventbus.Event{Type: eventbus.EvModelFallback, SessionID: sessionID,
				Data: eventbus.ModelFallbackData{AgentID: sess.agentID, From: from, To: to, Reason: reason}})
		})
	if err != nil {
		return err
	}
	// 模型流实时旁路：token 生成过程中即推送到前端（ADK 的聚合交付不具实时性）
	cm := llm.WithTapModel(chain)
	cm = withStepBudgetHint(cm)

	prompt := s.buildPromptData()
	// 项目 Agent 动态分派工具（每个 Spec 一个 dispatch_<name>）
	var dispatchTools []tool.BaseTool
	if s.ws.IsSet() {
		dispatchTools, prompt.Dispatches = s.buildDispatchTools(ctx, sess, prompt.Agents)
		prompt.Dispatches = ensureBuiltinExplorer(prompt.Dispatches)
	}
	// 项目级预算覆盖主 Agent 默认上限；无项目配置时用主 Agent 默认值。
	// Token 预算未显式配置时随主模型上下文窗口放大（1M 窗口不再被 200k 卡住）。
	eff := s.cfg.Effective(s.ws.Root())
	var budget agentspec.Budget
	var contextCfg agentspec.ContextConfig
	if eff.Project != nil {
		budget = eff.Project.Main.Budget
		contextCfg = eff.Project.Main.Context
	}
	limits := MainLimits(budget, modelCfg.EffectiveContextWindow())
	// 外部 MCP 工具 + 项目 Agent 分派工具：单个 MCP server 失败只跳过（不阻塞会话）
	var extraTools []tool.BaseTool
	if s.mcpMgr != nil {
		extraTools = s.mcpMgr.Tools(ctx, eff.MCPServers, s.ws.Root(), sess.id)
	}
	extraTools = append(extraTools, dispatchTools...)
	// 主 Agent 的私聊工具：向同会话的 work agent 发送消息并等待回复。
	if s.registry != nil {
		msgTool, err := SendMessageTool(s.registry, s.bus, sess.id, sess.agentID, "orchestrator")
		if err != nil {
			return fmt.Errorf("注册 send_message 工具失败: %w", err)
		}
		extraTools = append(extraTools, msgTool)
	}
	// 主 Agent 的计划工具：提交/更新当前任务的执行计划（前端展示计划卡片）。
	if planTool, perr := UpdatePlanTool(s.bus, sess.id); perr == nil {
		extraTools = append(extraTools, planTool)
	} else {
		slog.Warn("注册 update_plan 工具失败", "err", perr)
	}
	// 主 Agent 的提问工具：需要用户确认方案或补充信息时向用户提问。
	if s.question != nil {
		if askTool, aerr := AskUserTool(s.question, sess.id); aerr == nil {
			extraTools = append(extraTools, askTool)
		} else {
			slog.Warn("注册 ask_user 工具失败", "err", aerr)
		}
	}
	var ag adk.Agent
	if s.ws.IsSet() {
		// workspace 已设置：主 Agent 携带 explorer 分派工具 + 写操作审批工具 + 执行工具 + MCP 工具
		ag, err = BuildOrchestrator(ctx, s.ws, cm, s.appr, s.backupRoot, sess.id,
			s.cfg.ShellWhitelist(), prompt, extraTools, limits)
	} else {
		// 未设置 workspace：纯对话模式（仍可携带 MCP 工具）
		ag, err = newPlainOrchestrator(ctx, cm, prompt, extraTools, limits)
	}
	if err != nil {
		return fmt.Errorf("构建 Agent 失败: %w", err)
	}
	sess.agent = ag
	sess.runner = adk.NewRunner(ctx, adk.RunnerConfig{
		Agent:           ag,
		EnableStreaming: true,
	})
	// 记录主模型显示名与实际模型配置：chat_started 事件如实上报，用量按真实模型归因
	sess.modelName = modelName
	sess.modelCfg = modelCfg
	sess.limits = limits
	sess.contextCfg = contextCfg
	// 记录构建时的配置版本：Settings 保存后 configChanged 为 true，下一轮重建
	sess.configVersion = s.cfg.Version()
	slog.Info("会话 Agent 已构建", "session", sess.id, "agentId", sess.agentID,
		"model", modelName, "bodyField", llm.BodyAgentIDField)
	return nil
}

// buildPromptData 构建追加到稳定提示词尾部的动态数据：
// 已启用的 Skills、MCP Server 以及项目自定义子 Agent 配置（文本由模板渲染）。
func (s *ChatService) buildPromptData() PromptData {
	if s.cfg == nil {
		return PromptData{}
	}
	root := ""
	if s.ws.IsSet() {
		root = s.ws.Root()
	}
	cfg := s.cfg.Effective(root)
	var data PromptData
	for _, sk := range cfg.Skills {
		if sk.Enabled {
			data.Skills = append(data.Skills, sk)
		}
	}
	for _, m := range cfg.MCPServers {
		if m.Enabled {
			data.MCPServers = append(data.MCPServers, m)
		}
	}
	// 仅信任项目加载 .aidog/agents（Effective 未信任时 Project 为 nil）
	if cfg.Project != nil && root != "" {
		if specs, err := agentspec.List(root); err == nil {
			data.Agents = specs
		}
	}
	return data
}

// buildDispatchTools 为每个项目 Agent 构建独立 work agent 与 dispatch 工具。
// 工具名重复或构建失败的 Agent 跳过分派并记录警告，不阻塞会话。
func (s *ChatService) buildDispatchTools(ctx context.Context, sess *chatSession,
	specs []agentspec.Spec) ([]tool.BaseTool, []DispatchInfo) {
	if len(specs) == 0 {
		return nil, nil
	}
	deps := WorkAgentDeps{
		Config: s.cfg, Workspace: s.ws, Approval: s.appr,
		BackupDir: s.backupRoot, SessionID: sess.id,
		Whitelist: s.cfg.ShellWhitelist(), MCP: s.mcpMgr,
		Registry: s.registry, Bus: s.bus,
	}
	var out []tool.BaseTool
	var infos []DispatchInfo
	seen := make(map[string]bool, len(specs))
	for _, spec := range specs {
		if strings.TrimSpace(spec.AgentID) == "" {
			slog.Warn("跳过缺少 agent_id 的项目 Agent", "name", spec.Name)
			continue
		}
		agentID := spec.AgentID
		notify := func(from, to, reason string) {
			s.bus.Emit(eventbus.Event{Type: eventbus.EvModelFallback, SessionID: sess.id,
				Data: eventbus.ModelFallbackData{AgentID: agentID, From: from, To: to, Reason: reason}})
		}
		wa, err := BuildWorkAgent(ctx, deps, spec, sess.agentID, notify)
		if err != nil {
			slog.Warn("构建 work agent 失败，跳过分派", "agent", spec.Name, "err", err)
			continue
		}
		if seen[wa.ToolName] {
			slog.Warn("dispatch 工具名重复，跳过", "tool", wa.ToolName, "agent", spec.Name)
			continue
		}
		seen[wa.ToolName] = true
		var lock *sync.Mutex
		if s.registry != nil {
			// dispatch 与私聊共用同一把会话锁：同一 Agent 的两份执行串行，
			// 配置重建覆盖时仍清空该 Agent 私聊历史
			if as := s.registry.Register(sess.id, wa); as != nil {
				lock = &as.mu
			}
		}
		out = append(out, adk.NewAgentTool(ctx, &agentWithIdentity{
			Agent: wa.Agent, agentID: spec.AgentID, model: wa.Model, limits: &wa.Limits, lock: lock,
		}))
		infos = append(infos, DispatchInfo{Name: wa.ToolName, Description: spec.Description})
	}
	return out, infos
}

// maybeRunSmith 在任务失败/取消且自动开关开启时异步运行 smith；
// 同一 taskID 只触发一次，避免重复消耗 token。
func (s *ChatService) maybeRunSmith(sessionID, taskID, mainID, status string) {
	if s.smith == nil || !s.shouldRunSmith(status, taskID) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		if _, err := s.smith.Run(ctx, SmithTrigger{SessionID: sessionID, TaskID: taskID, MainID: mainID}); err != nil {
			slog.Warn("agent-smith 自动优化失败", "task", taskID, "err", err)
		}
	}()
}

// shouldRunSmith 判断是否应自动触发：失败/取消状态、开关开启、同一任务未触发过。
func (s *ChatService) shouldRunSmith(status, taskID string) bool {
	if taskID == "" || s.cfg == nil {
		return false
	}
	st := store.NormalizeStatus(status)
	if st != store.StatusFailed && st != store.StatusCancelled {
		return false
	}
	if !s.cfg.Get().AgentSmithAuto {
		return false
	}
	if _, loaded := s.smithSeen.LoadOrStore(taskID, struct{}{}); loaded {
		return false
	}
	return true
}

// OptimizeAgents 手动触发 agent-smith（异步）。启动前校验工作区、会话与忙碌状态。
func (s *ChatService) OptimizeAgents(sessionID string) error {
	if s.smith == nil {
		return errors.New("agent-smith 不可用")
	}
	if s.ws == nil || !s.ws.IsSet() {
		return workspace.ErrNoWorkspace
	}
	s.mu.Lock()
	sess, ok := s.sessions[sessionID]
	mainID := ""
	if ok {
		mainID = sess.agentID
	}
	s.mu.Unlock()
	if !ok {
		return fmt.Errorf("会话不存在: %s", sessionID)
	}
	if s.smith.Busy(s.ws.Root()) {
		return ErrSmithBusy
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		if _, err := s.smith.Run(ctx, SmithTrigger{SessionID: sessionID, MainID: mainID}); err != nil {
			slog.Warn("agent-smith 手动优化失败", "session", sessionID, "err", err)
		}
	}()
	return nil
}

// compressSession 压缩主 Agent 会话历史并写回；失败时返回 nil（调用方继续用原 input）。
func (s *ChatService) compressSession(ctx context.Context, sess *chatSession,
	input []*schema.Message, mc config.ModelConfig, agentID, taskID string,
	contextCfg agentspec.ContextConfig) ([]*schema.Message, *CompressionResult) {
	if time.Since(sess.lastCompress) < compressCooldown {
		return nil, nil
	}
	cm, err := llm.BuildModel(ctx, mc, agentID, agentID)
	if err != nil {
		slog.Warn("构建压缩模型失败，跳过上下文压缩", "session", sess.id, "err", err)
		return nil, nil
	}
	compressed, res := CompressHistory(ctx, cm, input, CompressOptions{
		ContextWindow: mc.EffectiveContextWindow(),
		Threshold:     contextCfg.EffectiveThreshold(),
		KeepRecent:    contextCfg.EffectiveKeepRecent(),
	})
	if !res.Compressed {
		return nil, nil
	}
	stored := storedFromSchema(compressed)
	s.mu.Lock()
	sess.messages = stored
	sess.lastActive = time.Now()
	sess.lastCompress = time.Now()
	s.persistReplaceLocked(sess)
	s.mu.Unlock()
	slog.Info("上下文已压缩", "session", sess.id, "before", res.BeforeTokens,
		"after", res.AfterTokens, "strategy", res.Strategy, "summarized", res.Summarized)
	data := eventbus.ContextCompressedData{
		AgentID: agentID, BeforeTokens: res.BeforeTokens, AfterTokens: res.AfterTokens,
		Strategy: res.Strategy, Summarized: res.Summarized,
	}
	// 主 Agent 有任务时走 task.Manager.Emit（同时落 task_events 与推送）
	switch {
	case s.tasks != nil && taskID != "":
		s.tasks.Emit(sess.id, taskID, eventbus.EvContextCompressed, data)
	case s.bus != nil:
		s.bus.Emit(eventbus.Event{Type: eventbus.EvContextCompressed, SessionID: sess.id, Data: data})
	}
	return compressed, &res
}

// storedFromSchema 把压缩后的模型输入转回持久化消息（只保留 user/assistant）。
func storedFromSchema(msgs []*schema.Message) []StoredMessage {
	out := make([]StoredMessage, 0, len(msgs))
	for _, m := range msgs {
		if m == nil {
			continue
		}
		switch m.Role {
		case schema.User:
			out = append(out, StoredMessage{Role: "user", Content: messageText(m)})
		case schema.Assistant:
			if m.Content != "" {
				out = append(out, StoredMessage{Role: "assistant", Content: m.Content})
			}
		}
	}
	return out
}

// 流式旁路与 usage 采集的等待上限：超时只放弃等待，不阻塞对话终态。
const (
	deltaWaitTimeout = 5 * time.Second
	usageWaitTimeout = 3 * time.Second
)

// runTurn 执行一轮对话：回放持久化历史，消费事件流并转发到前端，同时落盘消息。
// 任务状态机：正常结束 → review → completed；用户中断 → cancelled；其余错误 → failed（FR-5.2）。
func (s *ChatService) runTurn(ctx context.Context, sess *chatSession) {
	bus := s.bus
	sessionID := sess.id
	taskID := sess.currentTaskID
	// 流式旁路：模型 token 实时推给前端（ADK 会在生成结束后才聚合交付，直接消费不具备实时性）
	tap := newDeltaTap(bus, sessionID)
	// 流式 usage 采集是异步的：收尾前等待，保证预算判定与统计完整
	usageWait := &asyncWaiter{}

	finishTask := func(status, errMsg string) {
		if s.tasks != nil && taskID != "" {
			s.finalizeTaskDiff(taskID)
			if err := s.tasks.Finish(sessionID, taskID, status, errMsg); err != nil {
				slog.Warn("任务状态落库失败", "task", taskID, "err", err)
			}
		}
		s.maybeRunSmith(sessionID, taskID, sess.agentID, status)
		s.mu.Lock()
		sess.currentTaskID = ""
		s.mu.Unlock()
	}
	emitError := func(msg string) {
		// 先落完 usage 与已产出的增量，再推错误终态：统计完整且 delta 不晚于 error
		usageWait.Wait(usageWaitTimeout)
		tap.WaitTimeout(deltaWaitTimeout)
		bus.Emit(eventbus.Event{Type: eventbus.EvChatError, SessionID: sessionID,
			Data: map[string]string{"message": msg}})
		s.appendMessages(sess, StoredMessage{Role: "error", Content: msg})
	}

	s.mu.Lock()
	stored := append([]StoredMessage(nil), sess.messages...)
	agentID := sess.agentID
	modelCfg := sess.modelCfg
	limits := sess.limits
	contextCfg := sess.contextCfg
	s.mu.Unlock()

	// 执行计数与超时上下文（压缩本身也计入预算）
	exec, execCtx, execCancel := StartExecution(ctx, limits)
	defer execCancel()

	input := historyMessages(stored)
	// 上下文压缩：超过模型窗口 × 阈值时，早期消息摘要 + 保留最近轮
	if ShouldCompress(input, modelCfg.EffectiveContextWindow(), contextCfg.EffectiveThreshold()) {
		if compressed, res := s.compressSession(execCtx, sess, input, modelCfg, agentID, taskID, contextCfg); compressed != nil {
			input = compressed
			s.mu.Lock()
			stored = append([]StoredMessage(nil), sess.messages...)
			s.mu.Unlock()
			if res != nil && res.Usage != nil {
				exec.AddLLM(&model.TokenUsage{
					PromptTokens:     res.Usage.PromptTokens,
					CompletionTokens: res.Usage.CompletionTokens,
					TotalTokens:      res.Usage.TotalTokens,
				}, modelCfg.PriceIn, modelCfg.PriceOut)
				if s.tasks != nil && taskID != "" {
					inTok, outTok := int64(res.Usage.PromptTokens), int64(res.Usage.CompletionTokens)
					costIn := float64(inTok) / 1e6 * modelCfg.PriceIn
					costOut := float64(outTok) / 1e6 * modelCfg.PriceOut
					s.tasks.Emit(sessionID, taskID, eventbus.EvLLMUsage, eventbus.LLMUsageData{
						TaskID: taskID, AgentID: agentID, Model: modelCfg.Name, ModelID: modelCfg.ID,
						InputTokens: inTok, OutputTokens: outTok, CostIn: costIn, CostOut: costOut,
					})
					s.tasks.AppendTokenUsage(store.TokenUsage{
						TaskID: taskID, Model: modelCfg.Name, ModelID: modelCfg.ID,
						InputTokens: inTok, OutputTokens: outTok, CostIn: costIn, CostOut: costOut,
						CreatedAt: time.Now(),
					})
				}
			}
		}
	}
	// 压缩开销也可能触发预算/步骤上限
	if err := exec.StopError(); err != nil {
		emitError(err.Error())
		finishTask(store.StatusFailed, truncateTitle(err.Error()))
		return
	}
	snapshot := marshalMessages(stored)
	// 观测上下文：会话/任务标识 + 消息快照 + 实际模型（用量归因）+ 执行计数器
	runCtx := llm.WithTap(withObsInfo(approval.WithAgentID(execCtx, agentID), &obsInfo{
		SessionID: sessionID, TaskID: taskID, Snapshot: snapshot,
		AgentID: agentID, ModelID: modelCfg.ID, ModelName: modelCfg.Name,
		PriceIn: modelCfg.PriceIn, PriceOut: modelCfg.PriceOut,
		Exec: exec, Usage: usageWait, Guard: newToolCallGuard(),
	}), tap)
	iter := exec.Run(runCtx, sess.runner, input)
	var sb []byte
	var usage schema.TokenUsage

	// 超限终止：保留已产出内容，按现有 failed 状态落库（B 阶段再换 FAILED 终态）。
	finishLimited := func(err error) {
		slog.Warn("执行超限终止", "session", sessionID, "err", err)
		if len(sb) > 0 {
			s.appendMessages(sess, StoredMessage{Role: "assistant", Content: string(sb)})
		}
		emitError(err.Error())
		finishTask(store.StatusFailed, truncateTitle(err.Error()))
	}

	for {
		ev, ok := iter.Next()
		if !ok {
			break
		}
		if ev.Err != nil {
			if ctx.Err() != nil {
				emitError("已中断")
				finishTask(store.StatusCancelled, "用户中断")
				return
			}
			if terr := exec.Termination(execCtx); terr != nil {
				finishLimited(terr)
				return
			}
			// 模型重试用尽（ADK RetryExhaustedError）归一为 ErrMaxRetries，失败原因可区分
			err := ClassifyModelError(ev.Err)
			slog.Error("Agent 执行错误", "session", sessionID, "err", err)
			emitError(err.Error())
			finishTask(store.StatusFailed, truncateTitle(err.Error()))
			return
		}
		mo := ev.Output.MessageOutput
		if mo == nil {
			continue
		}
		// 工具执行结果（含 explorer 子 Agent 的工具活动）：单独推送，不进入助手文本
		if mo.Role == schema.Tool {
			if !mo.IsStreaming && mo.Message != nil && mo.Message.Content != "" {
				toolName := mo.ToolName
				bus.Emit(eventbus.Event{Type: eventbus.EvToolResult, SessionID: sessionID,
					Data: eventbus.ToolResultData{Tool: toolName, Content: mo.Message.Content}})
				s.appendMessages(sess, StoredMessage{Role: "tool", Tool: toolName, Content: mo.Message.Content})
			}
			continue
		}
		if mo.IsStreaming {
			if mo.MessageStream == nil {
				continue
			}
			for {
				msg, err := mo.MessageStream.Recv()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					if ctx.Err() != nil {
						emitError("已中断")
						finishTask(store.StatusCancelled, "用户中断")
						return
					}
					if terr := exec.Termination(execCtx); terr != nil {
						finishLimited(terr)
						return
					}
					slog.Error("读取流失败", "session", sessionID, "err", err)
					emitError(err.Error())
					finishTask(store.StatusFailed, truncateTitle(err.Error()))
					return
				}
				collectDelta(&sb, msg, &usage)
				// delta 由 llm.WithTapModel 的旁路实时推送，这里不再重复发送
			}
		} else if mo.Message != nil {
			collectDelta(&sb, mo.Message, &usage)
		}
	}

	// 中断可能表现为正常结束（无错误）：按 ctx 状态定终态
	if ctx.Err() != nil {
		emitError("已中断")
		finishTask(store.StatusCancelled, "用户中断")
		return
	}
	// 等待流式 usage 副本读完：AddLLM 的预算判定需要完整用量，否则最后一次调用的
	// token 会晚于终止检查到达，预算超限无法在当轮生效。
	usageWait.Wait(usageWaitTimeout)
	// 超时/超限也可能表现为迭代器正常结束：以执行计数器的终止原因为准
	if err := exec.Termination(execCtx); err != nil {
		finishLimited(err)
		return
	}

	tap.WaitTimeout(deltaWaitTimeout) // 先推完所有增量，再发完成事件
	bus.Emit(eventbus.Event{Type: eventbus.EvChatDone, SessionID: sessionID,
		Data: eventbus.ChatDoneData{
			Content:          string(sb),
			PromptTokens:     int64(usage.PromptTokens),
			CompletionTokens: int64(usage.CompletionTokens),
			TotalTokens:      int64(usage.TotalTokens),
		}})
	if len(sb) > 0 {
		s.appendMessages(sess, StoredMessage{Role: "assistant", Content: string(sb)})
	}
	// Token 用量按调用粒度由全局 callbacks handler 记录（见 callback.go）
	finishTask(store.StatusCompleted, "")
}

// collectDelta 累积文本内容并记录 Token 用量。
func collectDelta(sb *[]byte, msg *schema.Message, usage *schema.TokenUsage) {
	if msg == nil {
		return
	}
	*sb = append(*sb, msg.Content...)
	if msg.ResponseMeta != nil && msg.ResponseMeta.Usage != nil {
		*usage = *msg.ResponseMeta.Usage
	}
}

// marshalMessages 会话消息快照 JSON（checkpoint 断点恢复用）。
func marshalMessages(msgs []StoredMessage) string {
	if len(msgs) == 0 {
		return "[]"
	}
	b, err := json.Marshal(msgs)
	if err != nil {
		return "[]"
	}
	return string(b)
}

// truncateTitle 取首条用户消息前 30 字符作为线程标题。
func truncateTitle(content string) string {
	content = strings.TrimSpace(strings.ReplaceAll(content, "\n", " "))
	runes := []rune(content)
	if len(runes) > 30 {
		return string(runes[:30]) + "…"
	}
	return content
}
