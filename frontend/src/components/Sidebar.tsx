import { useEffect, useMemo, useRef, useState } from 'react'
import { Activity, ChevronDown, FolderOpen, ListChecks, Plus, Search, Settings, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ObservabilityService } from '../../bindings/ai-dog-agent/internal/service/index.js'
import { ThreadInfo } from '../App'
import TaskPanel from './TaskPanel'

export type SideView = 'projects' | 'recent' | 'tasks'

interface Props {
  threads: ThreadInfo[]
  activeId: string
  wsPath: string
  workspaces: string[]
  sideView: SideView
  onSideView: (v: SideView) => void
  onSelect: (id: string) => void
  onNew: () => void
  onDelete: (id: string) => void
  onBrowseWorkspace: () => void
  onOpenSettings: () => void
}

const COLLAPSE_KEY = 'aidog.collapsedProjects'

function readCollapsed(): Record<string, boolean> {
  try {
    const raw = localStorage.getItem(COLLAPSE_KEY)
    return raw ? (JSON.parse(raw) as Record<string, boolean>) : {}
  } catch {
    return {}
  }
}

function shortPath(p: string): string {
  if (!p) return ''
  const parts = p.split(/[\\/]/).filter(Boolean)
  return parts.length > 1 ? parts[parts.length - 1] : p
}

function timeLabel(ms: number): string {
  if (!ms) return ''
  const d = new Date(ms)
  const today = new Date()
  const sameDay = d.toDateString() === today.toDateString()
  if (sameDay) return d.toTimeString().slice(0, 5)
  return `${d.getMonth() + 1}/${d.getDate()}`
}

function ThreadItem({ t, active, project, showProject, onSelect, onDelete }: {
  t: ThreadInfo
  active: boolean
  project: string
  showProject: boolean
  onSelect: (id: string) => void
  onDelete: (id: string) => void
}) {
  const title = t.title || '新会话'
  return (
    <div
      className={`thread-item${active ? ' active' : ''}`}
      role="button"
      tabIndex={0}
      data-thread-id={t.id}
      aria-current={active ? 'page' : undefined}
      title={project}
      onClick={() => onSelect(t.id)}
      onKeyDown={e => {
        if (e.key === 'Enter' || e.key === ' ') {
          e.preventDefault()
          onSelect(t.id)
        }
      }}
    >
      {active && <span className="thread-active-dot" />}
      <div className="thread-title">
        {t.running && <span className="running-dot" />}
        {title}
      </div>
      <div className="thread-meta">
        {showProject && project && <span className="thread-project">{shortPath(project)}</span>}
        <span className="thread-time">{timeLabel(t.lastActive)}</span>
        <Button
          variant="ghost"
          size="icon-xs"
          className="text-muted-foreground hover:text-destructive"
          title="删除会话"
          aria-label={`删除会话 ${title}`}
          onClick={e => { e.stopPropagation(); onDelete(t.id) }}
        ><X /></Button>
      </div>
    </div>
  )
}

export default function Sidebar({ threads, activeId, wsPath, workspaces, sideView, onSideView, onSelect, onNew, onDelete, onBrowseWorkspace, onOpenSettings }: Props) {
  const [query, setQuery] = useState('')
  const [filter, setFilter] = useState<'all' | 'running'>('all')
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>(readCollapsed)
  const searchRef = useRef<HTMLInputElement>(null)

  // Ctrl/Cmd+K 聚焦会话搜索框（与截图快捷键一致）。
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault()
        searchRef.current?.focus()
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [])

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return threads.filter(t => {
      if (filter === 'running' && !t.running) return false
      if (!q) return true
      return (t.title || '新会话').toLowerCase().includes(q)
    })
  }, [threads, query, filter])

  // 按项目分组：当前工作区置顶，其余按最近使用顺序；只保留有会话的组。
  const groups = useMemo(() => {
    const order: string[] = []
    const add = (p: string) => {
      if (p && !order.includes(p)) order.push(p)
    }
    add(wsPath)
    workspaces.forEach(add)
    filtered.forEach(t => add(t.workspacePath || wsPath))
    const map = new Map<string, ThreadInfo[]>()
    order.forEach(p => map.set(p, []))
    for (const t of filtered) {
      const key = t.workspacePath || wsPath
      if (!map.has(key)) map.set(key, [])
      map.get(key)!.push(t)
    }
    return [...map.entries()].filter(([, list]) => list.length > 0)
  }, [filtered, workspaces, wsPath])

  const toggleGroup = (path: string) => {
    setCollapsed(prev => {
      const next = { ...prev, [path]: !prev[path] }
      try {
        localStorage.setItem(COLLAPSE_KEY, JSON.stringify(next))
      } catch { /* 忽略存储失败 */ }
      return next
    })
  }

  // 观测窗口由 Go 侧创建/聚焦；打开失败不应打断主窗口（错误已由 Wails 统一记录）
  const openObservability = () => {
    void ObservabilityService.OpenWindow().catch(() => { /* 忽略 */ })
  }

  const emptyText = query.trim()
    ? '没有匹配的会话'
    : filter === 'running'
      ? '没有运行中的会话'
      : '还没有会话'

  return (
    <aside className="sidebar">
      <div className="brand">
        <div className="brand-logo">
          <img src="/logo.svg" alt="ai-dog-agent" />
        </div>
        <div className="brand-name">
          ai-dog-agent
          <small>多 Agent 编码助手</small>
        </div>
      </div>

      <div className="side-section">
        <Button variant="outline" size="sm" className="side-new-btn" onClick={onNew}>
          <Plus className="size-3.5" />
          <span>新建会话</span>
          <kbd>Alt N</kbd>
        </Button>
        <div className="side-search">
          <Search className="size-3.5" />
          <input
            ref={searchRef}
            value={query}
            onChange={e => setQuery(e.target.value)}
            placeholder="搜索会话与操作"
            aria-label="搜索会话"
          />
          <kbd>Ctrl K</kbd>
        </div>
      </div>

      <div className="side-section threads-section">
        <div className="side-list-head">
          <Tabs value={sideView} onValueChange={v => onSideView(v as SideView)}>
            <TabsList variant="line">
              <TabsTrigger value="projects" className="px-2 text-xs">项目</TabsTrigger>
              <TabsTrigger value="recent" className="px-2 text-xs">最近</TabsTrigger>
            </TabsList>
          </Tabs>
          <div className="side-list-tools">
            <Select value={filter} onValueChange={v => setFilter(v as 'all' | 'running')}>
              <SelectTrigger size="sm" className="h-7 w-[70px] text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">全部</SelectItem>
                <SelectItem value="running">运行中</SelectItem>
              </SelectContent>
            </Select>
            <Button variant="ghost" size="icon-xs" onClick={onBrowseWorkspace} title="添加项目目录" aria-label="添加项目目录">
              <Plus />
            </Button>
          </div>
        </div>

        {sideView === 'tasks' ? (
          <TaskPanel onOpenThread={onSelect} />
        ) : filtered.length === 0 ? (
          <div className="side-placeholder">{emptyText}</div>
        ) : sideView === 'projects' ? (
          <div className="thread-groups">
            {groups.map(([path, list]) => {
              const isCollapsed = !!collapsed[path]
              return (
                <div className="thread-group" key={path}>
                  <button
                    type="button"
                    className={`thread-group-head${path === wsPath ? ' current' : ''}`}
                    onClick={() => toggleGroup(path)}
                    aria-expanded={!isCollapsed}
                    title={path}
                  >
                    <ChevronDown className={`thread-group-caret size-3.5${isCollapsed ? ' collapsed' : ''}`} />
                    <FolderOpen className="size-3.5" />
                    <span className="thread-group-name">{shortPath(path)}</span>
                    <span className="thread-group-count">{list.length}</span>
                  </button>
                  {!isCollapsed && (
                    <div className="thread-list">
                      {list.map(t => (
                        <ThreadItem
                          key={t.id}
                          t={t}
                          active={t.id === activeId}
                          project={path}
                          showProject={false}
                          onSelect={onSelect}
                          onDelete={onDelete}
                        />
                      ))}
                    </div>
                  )}
                </div>
              )
            })}
          </div>
        ) : (
          <div className="thread-list thread-list-flat">
            {filtered.map(t => (
              <ThreadItem
                key={t.id}
                t={t}
                active={t.id === activeId}
                project={t.workspacePath || wsPath}
                showProject
                onSelect={onSelect}
                onDelete={onDelete}
              />
            ))}
          </div>
        )}
      </div>

      <div className="side-footer">
        <div className="side-footer-actions">
          <Button
            variant="ghost"
            size="sm"
            className="flex-1 justify-start gap-1 px-1.5"
            onClick={openObservability}
            title="打开 Agent 协作观测台"
            aria-label="打开 Agent 协作观测台"
          >
            <Activity className="size-3.5" /> 观测
          </Button>
          <Button
            variant="ghost"
            size="sm"
            className={`flex-1 justify-start gap-1 px-1.5${sideView === 'tasks' ? ' text-foreground' : ''}`}
            onClick={() => onSideView('tasks')}
            title="任务列表"
            aria-label="任务列表"
          >
            <ListChecks className="size-3.5" /> 任务
          </Button>
          <Button variant="ghost" size="sm" className="flex-1 justify-start gap-1 px-1.5" onClick={onOpenSettings}>
            <Settings className="size-3.5" /> 设置
          </Button>
        </div>
        <span className="side-version">v0.2</span>
      </div>
    </aside>
  )
}
