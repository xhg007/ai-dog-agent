import { useState } from 'react'
import { Activity, Check, FolderOpen, MessageSquare, Plus, Settings, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { Tooltip, TooltipContent, TooltipTrigger } from '@/components/ui/tooltip'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ObservabilityService } from '../../bindings/ai-dog-agent/internal/service/index.js'
import { ThreadInfo } from '../App'
import TaskPanel from './TaskPanel'

export type SideView = 'threads' | 'tasks'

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
  onSelectWorkspace: (path: string) => void
  onRemoveWorkspace: (path: string) => void
  onOpenSettings: () => void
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

export default function Sidebar({ threads, activeId, wsPath, workspaces, sideView, onSideView, onSelect, onNew, onDelete, onBrowseWorkspace, onSelectWorkspace, onRemoveWorkspace, onOpenSettings }: Props) {
  const [wsOpen, setWsOpen] = useState(false)
  // 观测窗口由 Go 侧创建/聚焦；打开失败不应打断主窗口（错误已由 Wails 统一记录）
  const openObservability = () => {
    void ObservabilityService.OpenWindow().catch(() => { /* 忽略 */ })
  }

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
        <div className="side-label">项目</div>
        <DropdownMenu open={wsOpen} onOpenChange={setWsOpen}>
          <DropdownMenuTrigger asChild>
            <Button variant="outline" size="sm" className="w-full justify-start gap-2 px-3" aria-label={`切换项目目录：${wsPath || '未选择'}`}>
              <FolderOpen className="size-3.5 text-primary" />
              <span className="truncate font-normal">{wsPath ? shortPath(wsPath) : '选择项目目录'}</span>
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="start" className="w-64">
            <DropdownMenuLabel>最近项目</DropdownMenuLabel>
            {workspaces.length === 0 && <DropdownMenuItem disabled>还没有项目记录</DropdownMenuItem>}
            <div className="ws-list">
              {workspaces.map(p => (
                <div className="ws-item" key={p}>
                  <button type="button" className="ws-select" title={p} onClick={() => { onSelectWorkspace(p); setWsOpen(false) }}>
                    <Check className={`ws-check${p === wsPath ? ' on' : ''}`} />
                    <span className="truncate">{shortPath(p)}</span>
                  </button>
                  {p !== wsPath && (
                    <button
                      type="button"
                      className="ws-remove"
                      title="从列表移除"
                      aria-label={`从列表移除 ${shortPath(p)}`}
                      onClick={() => onRemoveWorkspace(p)}
                    ><X className="size-3" /></button>
                  )}
                </div>
              ))}
            </div>
            <DropdownMenuSeparator />
            <DropdownMenuItem onSelect={onBrowseWorkspace}>
              <FolderOpen className="size-3.5" /> 选择其他目录…
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
      </div>

      <div className="side-section threads-section">
        <div className="flex items-center gap-1">
          <Tabs value={sideView} onValueChange={v => onSideView(v as SideView)} className="flex-1">
            <TabsList className="w-full">
              <TabsTrigger value="threads" className="gap-1 px-3 text-xs">
                <MessageSquare className="size-3" /> 线程
              </TabsTrigger>
              <TabsTrigger value="tasks" className="gap-1 px-3 text-xs">任务</TabsTrigger>
            </TabsList>
          </Tabs>
          {sideView === 'threads' && (
            <Tooltip>
              <TooltipTrigger asChild>
                <Button variant="ghost" size="icon-sm" onClick={onNew} title="新建线程" aria-label="新建线程">
                  <Plus />
                </Button>
              </TooltipTrigger>
              <TooltipContent side="right">新建线程</TooltipContent>
            </Tooltip>
          )}
        </div>

        {sideView === 'threads' ? (
          <>
            <div className="thread-list">
              {threads.map(t => (
                <div
                  key={t.id}
                  className={`thread-item${t.id === activeId ? ' active' : ''}`}
                  role="button"
                  tabIndex={0}
                  data-thread-id={t.id}
                  aria-current={t.id === activeId ? 'page' : undefined}
                  onClick={() => onSelect(t.id)}
                  onKeyDown={e => {
                    if (e.key === 'Enter' || e.key === ' ') {
                      e.preventDefault()
                      onSelect(t.id)
                    }
                  }}
                >
                  <div className="thread-title">
                    {t.running && <span className="running-dot" />}
                    {t.title || '新线程'}
                  </div>
                  <div className="thread-meta">
                    <span>{timeLabel(t.lastActive)}</span>
                    <Button
                      variant="ghost"
                      size="icon-xs"
                      className="text-muted-foreground hover:text-destructive"
                      title="删除线程"
                      aria-label={`删除线程 ${t.title || '新线程'}`}
                      onClick={e => { e.stopPropagation(); onDelete(t.id) }}
                    ><X /></Button>
                  </div>
                </div>
              ))}
            </div>
          </>
        ) : (
          <TaskPanel onOpenThread={onSelect} />
        )}
      </div>

      <div className="side-footer">
        <div className="side-footer-actions">
          <Button
            variant="ghost"
            size="sm"
            className="flex-1 justify-start gap-1.5 px-2"
            onClick={openObservability}
            title="打开 Agent 协作观测台"
            aria-label="打开 Agent 协作观测台"
          >
            <Activity className="size-3.5" /> 观测
          </Button>
          <Button variant="ghost" size="sm" className="flex-1 justify-start gap-1.5 px-2" onClick={onOpenSettings}>
            <Settings className="size-3.5" /> 设置
          </Button>
        </div>
        <span className="side-version">v0.2</span>
      </div>
    </aside>
  )
}
