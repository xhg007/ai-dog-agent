import { useEffect, useRef, useState } from 'react'
import type { ComponentType } from 'react'
import { Events } from '@wailsio/runtime'
import {
  ArrowDown, BookOpen, Bot, Check, Compass, Copy, FileCode, FileSearch, FileText,
  Folder, FolderTree, GitBranch, Pencil, Search, SendHorizontal, ShieldCheck, Square,
  Terminal, Wrench,
} from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Badge } from '@/components/ui/badge'
import { Textarea } from '@/components/ui/textarea'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { ChatService } from '../../bindings/ai-dog-agent/internal/agent/index.js'
import { ConfigService, WorkspaceService } from '../../bindings/ai-dog-agent/internal/service/index.js'
import ApprovalCard, { PendingApproval } from './ApprovalCard'
import AgentMessageCard, { AgentMessageData } from './AgentMessageCard'
import MarkdownBody from './MarkdownBody'
import { copyText } from '../lib/clipboard'

interface Msg {
  role: 'user' | 'assistant' | 'error' | 'tool' | 'system' | 'agent'
  content: string
  tool?: string
  running?: boolean // 工具调用已开始、结果未回（tool_call 事件已到）
  agentMsg?: AgentMessageData // role='agent' 时的私聊消息
}

interface PickerPath {
  path: string
  isDir: boolean
}

interface SlashCommand {
  name: string
  desc: string
  kind: 'action' | 'insert'
  action?: 'new' | 'settings' | 'stop' | 'help' | 'agents'
  text?: string
}

const SLASH_COMMANDS: SlashCommand[] = [
  { name: 'help', desc: '显示命令与快捷键帮助', kind: 'action', action: 'help' },
  { name: 'new', desc: '新建会话', kind: 'action', action: 'new' },
  { name: 'clear', desc: '清空当前对话（新建会话）', kind: 'action', action: 'new' },
  { name: 'settings', desc: '打开设置', kind: 'action', action: 'settings' },
  { name: 'stop', desc: '中断当前运行', kind: 'action', action: 'stop' },
  { name: 'explore', desc: '分析当前项目结构', kind: 'insert', text: '请分析一下当前项目的结构、依赖、入口与关键模块。' },
  { name: 'fix', desc: '运行验证并自动修复', kind: 'insert', text: '请运行项目验证；如果失败，用 run_fix_loop 自动修复并重测。' },
  { name: 'review', desc: '审查工作区未提交变更', kind: 'insert', text: '请审查当前工作区的未提交变更，指出风险和需要修改的地方。' },
  { name: 'agents', desc: '自动配置项目子 Agent（生成/修改 .aidog/agents/*.yml）', kind: 'action', action: 'agents' },
]

const HELP_TEXT = [
  '可用命令：',
  '  /help      显示本帮助',
  '  /new       新建会话',
  '  /clear     清空当前对话（新建会话）',
  '  /settings  打开设置',
  '  /stop      中断当前运行',
  '  /explore   分析当前项目结构',
  '  /fix       运行验证并自动修复',
  '  /review    审查工作区未提交变更',
  '  /agents    自动配置项目子 Agent（生成/修改 .aidog/agents/*.yml）',
  '',
  '输入 @ 可引用工作区文件或目录；输入 / 可执行命令。',
].join('\n')

interface TriggerInfo {
  kind: 'at' | 'slash'
  start: number
  query: string
}

// currentTrigger 判断光标前是否处于 @ / 补全状态（触发符前必须是行首或空白）。
function currentTrigger(value: string, caret: number): TriggerInfo | null {
  const before = value.slice(0, caret)
  const m = before.match(/(^|\s)([@/])([^\s@/]*)$/)
  if (!m) return null
  return { kind: m[2] === '@' ? 'at' : 'slash', start: caret - m[3].length - 1, query: m[3] }
}

interface PickerState {
  kind: 'at' | 'slash'
  start: number
  query: string
  index: number
  paths: PickerPath[]
  commands: SlashCommand[]
}

interface AgentActivity {
  name: string
  state: string
  since: number
}

interface AgentEvent {
  type: string
  sessionId: string
  data: any
}

interface Usage {
  promptTokens: number
  completionTokens: number
  totalTokens: number
}

const toolIcons: Record<string, ComponentType<{ className?: string }>> = {
  read_file: FileText, list_files: Folder, search_code: Search,
  git_diff: GitBranch, git_status: GitBranch, project_summary: Compass,
  dispatch_explorer: Compass,
  write_file: Pencil, edit_file: Pencil,
  run_shell: Terminal,
  dev_search_godoc: BookOpen, dev_read_godoc: BookOpen, dev_search_within_godoc: BookOpen,
  dev_search_rustdoc: BookOpen, dev_read_rustdoc: BookOpen, dev_search_within_rustdoc: BookOpen,
  dev_search_pydoc: BookOpen, dev_read_pydoc: BookOpen, dev_search_within_pydoc: BookOpen,
  dev_tree_dir: FolderTree, dev_search_local_files: FileSearch, dev_scan_markdown: FileCode,
  dev_outline_go_package: FileCode, dev_validate_go_code: ShieldCheck,
}

// settleRunningCards 把没等到结果的工具卡片标记为结束。
// 中断 / panic / 事件丢失时工具不会回 tool_result，不处理会一直显示「执行中」。
function settleRunningCards(m: Msg[]): Msg[] {
  let changed = false
  const next = m.map(x => {
    if (!x.running) return x
    changed = true
    return { ...x, running: false, content: x.content ? `${x.content}\n（未返回结果）` : '（未返回结果）' }
  })
  return changed ? next : m
}

// mergeToolResult 把工具结果合并进对应的「执行中」卡片；同名并行调用取最近的未完成项，
// 找不到匹配（例如事件丢失或历史回放）时追加一条结果卡片。
function mergeToolResult(m: Msg[], tool: string, content: string): Msg[] {
  for (let i = m.length - 1; i >= 0; i--) {
    if (m[i].role === 'tool' && m[i].running && m[i].tool === tool) {
      const next = [...m]
      next[i] = { role: 'tool', tool, content }
      return next
    }
  }
  return [...m, { role: 'tool', tool, content }]
}

// MessageCopyButton 复制 AI 回复的 Markdown 原文（悬停在气泡上显示）。
function MessageCopyButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false)
  const onCopy = async () => {
    if (!(await copyText(text))) return
    setCopied(true)
    window.setTimeout(() => setCopied(false), 1400)
  }
  return (
    <button
      type="button"
      className="msg-copy"
      title={copied ? '已复制' : '复制回复'}
      aria-label={copied ? '已复制' : '复制回复'}
      onClick={onCopy}
    >
      {copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
    </button>
  )
}

export default function ThreadPanel({ activeId, activeTitle, wsPath, runningHint, pendingApprovals, onApprovalDone, onNewThread, onOpenSettings }: {
  activeId: string
  activeTitle: string
  wsPath: string
  runningHint: boolean
  pendingApprovals: PendingApproval[]
  onApprovalDone: (id: string) => void
  onNewThread?: () => void
  onOpenSettings?: () => void
}) {
  const [messages, setMessages] = useState<Msg[]>([])
  const [input, setInput] = useState('')
  const [running, setRunning] = useState(false)
  // awaiting：已发送、尚未收到首个 token（聊天区显示「思考中」占位）
  // streaming：正在流式输出（显示光标）；两者都由事件驱动，避免 ref 不触发渲染
  const [awaiting, setAwaiting] = useState(false)
  const [streaming, setStreaming] = useState(false)
  const [usage, setUsage] = useState<Usage | null>(null)
  const [modelName, setModelName] = useState('')
  const [agentId, setAgentId] = useState('')
  // 本轮累计估算成本（llm_usage 事件按调用粒度累加，单位元）
  const [cost, setCost] = useState(0)
  const [threadTitle, setThreadTitle] = useState('新线程')
  const [openSteps, setOpenSteps] = useState<Record<number, boolean>>({})
  // 子 Agent 活动（dispatch_* / send_message 期间）：聊天区顶部实时提示
  const [activeAgents, setActiveAgents] = useState<Record<string, AgentActivity>>({})
  const [, setAgentTick] = useState(0)
  const [picker, setPicker] = useState<PickerState | null>(null)
  const textareaRef = useRef<HTMLTextAreaElement>(null)
  const pickerCount = picker ? (picker.kind === 'at' ? picker.paths.length : picker.commands.length) : 0

  // @ 文件/目录补全：防抖查询工作区路径。
  useEffect(() => {
    if (!picker || picker.kind !== 'at') return
    let cancelled = false
    const q = picker.query
    const timer = window.setTimeout(async () => {
      try {
        const list = await WorkspaceService.SearchPaths(q, 50)
        if (cancelled) return
        setPicker(p => (p && p.kind === 'at' && p.query === q ? { ...p, paths: (list as PickerPath[] | null) ?? [], index: 0 } : p))
      } catch {
        if (!cancelled) setPicker(p => (p && p.kind === 'at' ? { ...p, paths: [] } : p))
      }
    }, 120)
    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [picker?.kind, picker?.query])

  // applyPicker 把选中的路径/命令写回输入框或执行动作。
  const applyPicker = (item: PickerPath | SlashCommand) => {
    if (!picker) return
    const caret = textareaRef.current?.selectionStart ?? input.length
    const replaceEnd = Math.max(caret, picker.start)
    if (picker.kind === 'at') {
      const p = item as PickerPath
      const insert = '@' + p.path + (p.isDir ? '/' : '') + ' '
      const next = input.slice(0, picker.start) + insert + input.slice(replaceEnd)
      setInput(next)
      setPicker(null)
      requestAnimationFrame(() => {
        const el = textareaRef.current
        if (!el) return
        const pos = picker.start + insert.length
        el.focus()
        el.setSelectionRange(pos, pos)
      })
      return
    }
    const cmd = item as SlashCommand
    const base = input.slice(0, picker.start) + input.slice(replaceEnd)
    setPicker(null)
    if (cmd.kind === 'insert') {
      const next = base + (cmd.text ?? '')
      setInput(next)
      requestAnimationFrame(() => {
        const el = textareaRef.current
        if (!el) return
        el.focus()
        el.setSelectionRange(next.length, next.length)
      })
      return
    }
    setInput(base)
    switch (cmd.action) {
      case 'help':
        setMessages(m => [...m, { role: 'system', content: HELP_TEXT }])
        break
      case 'new':
        onNewThread?.()
        break
      case 'settings':
        onOpenSettings?.()
        break
      case 'stop':
        if (running) cancel()
        break
      case 'agents':
        if (!activeId) {
          setMessages(m => [...m, { role: 'error', content: '自动配置失败：未选择会话' }])
          break
        }
        setMessages(m => [...m, {
          role: 'system',
          content: '正在分析当前会话与项目配置，生成/更新项目子 Agent…完成后会提示结果。',
        }])
        ChatService.OptimizeAgents(activeId).catch(err => {
          const msg = typeof err === 'string' ? err : err?.message ?? String(err)
          setMessages(m => [...m, { role: 'error', content: `自动配置失败：${msg}` }])
        })
        break
    }
  }

  // 仅当用户停在底部时自动跟随流式输出；向上翻阅时不抢滚动位置
  const [atBottom, setAtBottom] = useState(true)
  const atBottomRef = useRef(true)

  // 模型列表（Composer 工具条）
  const [models, setModels] = useState<any[]>([])
  const [activeModelId, setActiveModelId] = useState('')

  const scrollRef = useRef<HTMLDivElement>(null)
  // 中文输入法：Enter 是选词确认，不是发送。部分浏览器 compositionend 早于 keydown，
  // 所以同时用 composition 事件与 nativeEvent.isComposing 双重判断。
  const composingRef = useRef(false)

  // 切换线程时清空并载入该会话的持久化消息历史（重启应用后可恢复）
  useEffect(() => {
    let cancelled = false
    setMessages([])
    setUsage(null)
    setCost(0)
    setModelName('')
    setAgentId('')
    setRunning(false)
    setAwaiting(false)
    setStreaming(false)
    setOpenSteps({})
    setActiveAgents({})
    atBottomRef.current = true
    setAtBottom(true)
    if (activeId) {
      ChatService.GetMessages(activeId).then((hist: any[] | null) => {
        if (cancelled) return
        setMessages((hist ?? []).map(m => ({
          role: m.role as Msg['role'],
          content: m.content ?? '',
          tool: m.tool,
        })))
      }).catch(() => { /* 会话可能刚被删除 */ })
    }
    return () => { cancelled = true }
  }, [activeId])

  // 后端仍在执行该线程（例如切回运行中的线程）：恢复「执行中/中断」状态，
  // 否则会出现可点发送但被后端拒绝、也点不到中断的情况。
  useEffect(() => {
    if (runningHint) { setRunning(true); setAwaiting(true) }
  }, [activeId, runningHint])

  useEffect(() => {
    ConfigService.GetConfig().then((c: any) => {
      setModels(c.models ?? [])
      setActiveModelId(c.activeModelId ?? '')
      const active = (c.models ?? []).find((m: any) => m.id === c.activeModelId)
      setModelName(active?.name ?? '')
    })
  }, [])

  useEffect(() => {
    const off = Events.On('agent:event', (ev: any) => {
      const e: AgentEvent = ev.data
      if (!e || e.sessionId !== activeId) return
      switch (e.type) {
        case 'chat_started':
          setStreaming(true)
          setAwaiting(true)
          setCost(0)
          setActiveAgents({})
          if (e.data?.agentId) setAgentId(e.data.agentId)
          if (e.data?.model) setModelName(e.data.model)
          break
        case 'chat_delta':
          setStreaming(true)
          setAwaiting(false)
          setMessages(m => {
            const last = m[m.length - 1]
            if (!last || last.role !== 'assistant') {
              return [...m, { role: 'assistant', content: e.data?.delta ?? '' }]
            }
            return [...m.slice(0, -1), { ...last, content: last.content + (e.data?.delta ?? '') }]
          })
          break
        case 'tool_call': {
          // 工具调用开始：先落一张「执行中」卡片，tool_result 到达时就地替换
          const tool = e.data?.tool ?? ''
          const args = e.data?.args ?? ''
          // 子 Agent 分派 / 私聊：聊天区顶部显示「还有 Agent 在干活」
          if (tool.startsWith('dispatch_') || tool === 'send_message') {
            let name = tool.startsWith('dispatch_') ? tool.slice('dispatch_'.length) : ''
            let state = '执行中'
            if (tool === 'send_message') {
              state = '私聊中'
              try {
                const parsed = JSON.parse(args || '{}')
                name = parsed.to || 'agent'
              } catch { name = 'agent' }
            }
            setActiveAgents(prev => ({ ...prev, [tool]: { name: name || 'agent', state, since: Date.now() } }))
          }
          setMessages(m => [...m, { role: 'tool', tool, content: args, running: true }])
          break
        }
        case 'tool_result': {
          const tool = e.data?.tool ?? ''
          if (tool.startsWith('dispatch_') || tool === 'send_message') {
            setActiveAgents(prev => {
              if (!(tool in prev)) return prev
              const next = { ...prev }
              delete next[tool]
              return next
            })
          }
          setStreaming(false)
          setMessages(m => mergeToolResult(m, tool, e.data?.content ?? ''))
          break
        }
        case 'llm_usage':
          // 按调用粒度累加估算成本（元）；单价在设置页配置
          setCost(c => c + (e.data?.costIn ?? 0) + (e.data?.costOut ?? 0))
          break
        case 'chat_done':
          setStreaming(false)
          setAwaiting(false)
          setRunning(false)
          setActiveAgents({})
          setMessages(m => {
            const settled = settleRunningCards(m)
            if (e.data?.content == null) return settled
            const last = settled[settled.length - 1]
            const done: Msg = { role: 'assistant', content: e.data.content }
            return last && last.role === 'assistant' ? [...settled.slice(0, -1), done] : [...settled, done]
          })
          if (e.data?.totalTokens) {
            setUsage({
              promptTokens: e.data.promptTokens ?? 0,
              completionTokens: e.data.completionTokens ?? 0,
              totalTokens: e.data.totalTokens,
            })
          }
          break
        case 'agent_message':
          // 私聊卡片只展示当前运行事件，不写入会话历史（刷新后不保留）
          if (e.data) {
            setMessages(m => [...m, { role: 'agent', content: '', agentMsg: e.data as AgentMessageData }])
          }
          break
        case 'agent_smith': {
          const d = e.data ?? {}
          if (d.phase === 'started') break // 开始事件不打扰用户，结果再展示
          const name = d.name || 'Agent'
          let text = ''
          if (d.phase === 'applied') {
            text = `✓ agent-smith 已更新「${name}」${d.reason ? `：${d.reason}` : ''}`
          } else if (d.phase === 'rejected') {
            text = `agent-smith 的修改未通过审批${d.error ? `：${d.error}` : ''}`
          } else if (d.phase === 'skipped') {
            text = `agent-smith 跳过修改${d.reason ? `：${d.reason}` : ''}`
          } else {
            text = `agent-smith 执行失败${d.error ? `：${d.error}` : ''}`
          }
          setMessages(m => [...m, { role: 'system', content: text }])
          break
        }
        case 'context_compressed': {
          const d = e.data ?? {}
          const strategy = d.strategy === 'summary' ? '模型摘要' : '规则截断'
          const summarized = d.summarized ? `，压缩 ${d.summarized} 条早期消息` : ''
          setMessages(m => [...m, {
            role: 'system',
            content: `上下文已压缩：${d.beforeTokens ?? '?'} → ${d.afterTokens ?? '?'} tokens（${strategy}${summarized}）`,
          }])
          break
        }
        case 'chat_error':
          setStreaming(false)
          setAwaiting(false)
          setRunning(false)
          setActiveAgents({})
          setMessages(m => [...settleRunningCards(m), { role: 'error', content: e.data?.message ?? '未知错误' }])
          break
        case 'model_fallback':
          // 头部模型名跟随实际在用的模型，避免切换后仍显示主模型
          if (e.data?.to) setModelName(e.data.to)
          setMessages(m => [...m, {
            role: 'system',
            content: `⚠ 主模型不可用，已切换到「${e.data?.to}」（${e.data?.reason}）`,
          }])
          break
      }
    })
    return () => { off() }
  }, [activeId])

  // 有子 Agent 活动时每秒刷新耗时显示。
  useEffect(() => {
    if (Object.keys(activeAgents).length === 0) return
    const t = window.setInterval(() => setAgentTick(n => n + 1), 1000)
    return () => window.clearInterval(t)
  }, [activeAgents])

  const scrollToBottom = (behavior: ScrollBehavior = 'auto') => {
    const el = scrollRef.current
    if (!el) return
    el.scrollTo({ top: el.scrollHeight, behavior })
    atBottomRef.current = true
    setAtBottom(true)
  }

  const onMessagesScroll = () => {
    const el = scrollRef.current
    if (!el) return
    const nearBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 48
    atBottomRef.current = nearBottom
    setAtBottom(nearBottom)
  }

  // 用户上翻阅读时不抢滚动位置；只有停在底部才跟随新消息
  useEffect(() => {
    if (atBottomRef.current) scrollToBottom()
  }, [messages, pendingApprovals, awaiting])

  const send = () => {
    const text = input.trim()
    if (!text || running || !activeId) return
    setInput('')
    setUsage(null)
    if (messages.length === 0) setThreadTitle(text.slice(0, 30))
    atBottomRef.current = true
    setAtBottom(true)
    setMessages(m => [...m, { role: 'user', content: text }])
    setRunning(true)
    setAwaiting(true)
    ChatService.SendMessage(activeId, text).catch(err => {
      setRunning(false)
      setAwaiting(false)
      // 发送失败把草稿还回输入框（若用户已重新输入则不覆盖），方便直接重试
      setInput(prev => prev || text)
      setMessages(m => [...m, { role: 'error', content: String(err) }])
    })
  }

  const switchModel = async (id: string) => {
    const prev = activeModelId
    try {
      setActiveModelId(id)
      // 只切换激活项，避免「读整份配置 → 覆盖保存」丢失其他并发修改
      await ConfigService.SetActiveModel(id)
      const m = models.find((x: any) => x.id === id)
      setModelName(m?.name ?? '')
    } catch {
      setActiveModelId(prev) // 失败回滚，避免 UI 与实际配置不一致
    }
  }

  const cancel = () => {
    if (activeId) ChatService.Cancel(activeId)
  }

  const isEmpty = messages.length === 0

  return (
    <div className="thread">
      <div className="thread-header">
        <span className="thread-header-title">{activeTitle || threadTitle}</span>
        {agentId && <Badge variant="outline" className="font-mono text-[10px]">Agent {agentId.slice(0, 8)}</Badge>}
        {modelName && <span className="thread-header-model" title="当前主模型">{modelName}</span>}
        <span className="spacer" />
        <span className="usage-inline">
          {usage ? `Tokens ${usage.totalTokens}（入 ${usage.promptTokens} / 出 ${usage.completionTokens}）` : ''}
          {cost > 0 ? `${usage ? ' · ' : ''}成本 ¥${cost.toFixed(4)}` : ''}
        </span>
      </div>

      {Object.keys(activeAgents).length > 0 && (
        <div className="agent-activity" aria-live="polite" aria-label="子 Agent 活动">
          {Object.entries(activeAgents).map(([key, a]) => (
            <span className="agent-chip" key={key}>
              <span className="agent-chip-dot" />
              <span className="agent-chip-name">{a.name}</span>
              <span className="agent-chip-state">
                {a.state} {Math.max(1, Math.round((Date.now() - a.since) / 1000))}s
              </span>
            </span>
          ))}
        </div>
      )}

      <div className="chat-scroll">
        <div className="chat-messages" ref={scrollRef} onScroll={onMessagesScroll}>
        {isEmpty && (
          <div className="chat-empty">
            <div className="chat-empty-icon"><Bot className="size-8" /></div>
            <h2>ai-dog-agent</h2>
            <p>多 Agent 编码开发助手 · 主 Agent 已就绪</p>
            {wsPath
              ? <p>工作区已就绪。试试：<span className="text-primary">「理解一下这个项目」</span> — 主 Agent 会分派 explorer 子 Agent 分析语言与构建方式、依赖、入口与关键模块。</p>
              : <p>在左侧「项目」中选择目录后，即可进行项目理解与代码探索。</p>}
          </div>
        )}
        {messages.map((m, i) => {
          if (m.role === 'agent' && m.agentMsg) {
            return <AgentMessageCard key={i} msg={m.agentMsg} />
          }
          if (m.role === 'assistant') {
            const isStreaming = streaming && i === messages.length - 1
            return (
              <div key={i} className={`msg assistant${isStreaming ? ' streaming' : ''}`}>
                <div className="avatar">AI</div>
                <div className="body">
                  <MarkdownBody content={m.content} />
                </div>
                {!isStreaming && m.content && <MessageCopyButton text={m.content} />}
              </div>
            )
          }
          if (m.role === 'tool') {
            const open = openSteps[i] ?? false
            const running = m.running === true
            const StepIcon = toolIcons[m.tool ?? ''] ?? Wrench
            const firstLine = (m.content || '').split('\n')[0]
            const preview = running
              ? (firstLine ? `参数: ${firstLine}` : '执行中…')
              : (firstLine || '(无输出)')
            const toggle = () => setOpenSteps(s => ({ ...s, [i]: !open }))
            return (
              <div
                key={i}
                className={`step-card${open ? ' open' : ''}${running ? ' running' : ''}`}
                role="button"
                tabIndex={0}
                aria-expanded={open}
                aria-label={`工具调用 ${m.tool || '未知工具'}${running ? '（执行中）' : ''}`}
                onClick={toggle}
                onKeyDown={e => {
                  if (e.key === 'Enter' || e.key === ' ') {
                    e.preventDefault()
                    toggle()
                  }
                }}
              >
                <div className="step-head">
                  <span className="step-icon"><StepIcon className="size-3.5" /></span>
                  <span className="step-name">{m.tool}</span>
                  {running && <span className="step-state">执行中</span>}
                  <span className="step-preview">{preview.length > 60 ? preview.slice(0, 60) + '…' : preview}</span>
                  <span className="step-caret">{open ? '▾' : '▸'}</span>
                </div>
                {open && <pre className="step-body">{(m.content || '').length > 2000 ? m.content.slice(0, 2000) + '\n… (已截断)' : m.content}</pre>}
              </div>
            )
          }
          return <div key={i} className={`msg ${m.role}`}>{m.content}</div>
        })}
        {awaiting && (
          <div className="msg assistant thinking" role="status" aria-live="polite" aria-label="模型思考中">
            <div className="avatar">AI</div>
            <div className="body thinking-body">
              <span className="thinking-dots" aria-hidden="true"><i /><i /><i /></span>
              <span className="thinking-label">思考中…</span>
            </div>
          </div>
        )}
        {pendingApprovals.map(a => (
          <ApprovalCard
            key={a.id}
            approval={a}
            onDone={id => onApprovalDone(id)}
          />
        ))}
        </div>
        {!atBottom && (
          <Button
            variant="secondary"
            size="icon-sm"
            className="scroll-bottom"
            title="回到底部"
            aria-label="回到底部"
            onClick={() => scrollToBottom('smooth')}
          >
            <ArrowDown />
          </Button>
        )}
      </div>

      <div className="composer">
      {picker && pickerCount > 0 && (
        <div className="composer-picker" role="listbox" aria-label={picker.kind === 'at' ? '文件与目录' : '命令'}>
          {picker.kind === 'at'
            ? picker.paths.map((p, i) => (
                <button
                  key={p.path}
                  type="button"
                  role="option"
                  aria-selected={i === picker.index}
                  className={`composer-picker-item${i === picker.index ? ' is-active' : ''}`}
                  onMouseDown={e => { e.preventDefault(); applyPicker(p) }}
                >
                  {p.isDir ? <Folder className="size-3.5" /> : <FileText className="size-3.5" />}
                  <span className="picker-name">{p.path}</span>
                  <span className="picker-hint">{p.isDir ? '目录' : ''}</span>
                </button>
              ))
            : picker.commands.map((c, i) => (
                <button
                  key={c.name}
                  type="button"
                  role="option"
                  aria-selected={i === picker.index}
                  className={`composer-picker-item${i === picker.index ? ' is-active' : ''}`}
                  onMouseDown={e => { e.preventDefault(); applyPicker(c) }}
                >
                  <Terminal className="size-3.5" />
                  <span className="picker-name">/{c.name}</span>
                  <span className="picker-hint">{c.desc}</span>
                </button>
              ))}
        </div>
      )}
      <div className="composer-box">
          <Textarea
            ref={textareaRef}
            className="chat-input"
            rows={2}
            value={input}
            placeholder={running ? 'Agent 执行中…' : '输入需求，Enter 发送，Shift+Enter 换行'}
            onChange={e => {
              const v = e.target.value
              setInput(v)
              const caret = e.target.selectionStart ?? v.length
              const trig = currentTrigger(v, caret)
              if (!trig) { setPicker(null); return }
              if (trig.kind === 'slash') {
                const q = trig.query.toLowerCase()
                const cmds = SLASH_COMMANDS.filter(c => c.name.startsWith(q))
                setPicker(cmds.length ? { kind: 'slash', start: trig.start, query: trig.query, index: 0, paths: [], commands: cmds } : null)
              } else {
                setPicker({ kind: 'at', start: trig.start, query: trig.query, index: 0, paths: [], commands: [] })
              }
            }}
            onCompositionStart={() => { composingRef.current = true }}
            onCompositionEnd={() => { composingRef.current = false }}
            onKeyDown={e => {
              if (picker && pickerCount > 0) {
                if (e.key === 'ArrowDown') {
                  e.preventDefault()
                  setPicker(p => p ? { ...p, index: (p.index + 1) % pickerCount } : p)
                  return
                }
                if (e.key === 'ArrowUp') {
                  e.preventDefault()
                  setPicker(p => p ? { ...p, index: (p.index - 1 + pickerCount) % pickerCount } : p)
                  return
                }
                if (e.key === 'Enter' || e.key === 'Tab') {
                  // 输入法合成中的 Enter 用于确认候选词，不能当选择
                  if (composingRef.current || e.nativeEvent.isComposing) return
                  e.preventDefault()
                  const item = picker.kind === 'at' ? picker.paths[picker.index] : picker.commands[picker.index]
                  if (item) applyPicker(item)
                  return
                }
              }
              if (picker && e.key === 'Escape') {
                e.preventDefault()
                setPicker(null)
                return
              }
              if (e.key !== 'Enter' || e.shiftKey) return
              // 输入法合成中的 Enter 用于确认候选词，不能当发送
              if (composingRef.current || e.nativeEvent.isComposing) return
              e.preventDefault()
              send()
            }}
          />
          <div className="composer-toolbar">
            {models.length > 0 && (
              <Select value={activeModelId} onValueChange={switchModel}>
                <SelectTrigger size="sm" className="max-w-48 min-w-0" title="切换模型（下一轮生效）">
                  <SelectValue placeholder="选择模型" />
                </SelectTrigger>
                <SelectContent>
                  {models.map((m: any) => (
                    <SelectItem key={m.id} value={m.id}>
                      {m.name === m.model ? m.name : `${m.name} · ${m.model}`}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
            <span className="spacer" />
            {running
              ? <Button variant="destructive" size="sm" onClick={cancel}><Square className="size-3" /> 中断</Button>
              : <Button size="sm" onClick={send} disabled={!input.trim()}>发送 <SendHorizontal className="size-3.5" /></Button>}
          </div>
        </div>
      </div>
    </div>
  )
}
