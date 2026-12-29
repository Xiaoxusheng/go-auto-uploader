import { lazy, Suspense, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createRoot, type Root } from 'react-dom/client'
import * as Tooltip from '@radix-ui/react-tooltip'
import 'misans/lib/Normal/MiSansVF.min.css'
import Grid from 'kubai-icons-react/line/icons/layout-grid'
import Radio from 'kubai-icons-react/line/icons/radio'
import Cloud from 'kubai-icons-react/line/icons/cloud-upload'
import History from 'kubai-icons-react/line/icons/history'
import Scan from 'kubai-icons-react/line/icons/scan-line'
import More from 'kubai-icons-react/line/icons/grid'
import Search from 'kubai-icons-react/line/icons/search'
import Sun from 'kubai-icons-react/line/icons/sun'
import Moon from 'kubai-icons-react/line/icons/moon'
import Logout from 'kubai-icons-react/line/icons/log-out'
import Settings from 'kubai-icons-react/line/icons/sliders'
import ArrowUp from 'kubai-icons-react/line/icons/arrow-up'
import ArrowDown from 'kubai-icons-react/line/icons/arrow-down'
import { BrandLogo } from './brand-logo'
import { PipelineStage, type PipelineStageData } from './pipeline-stage'
import { Traffic, type TrafficData } from './traffic'
import {
  RadixDropdownMenu,
  RadixSelect,
  RadixSwitch,
  type RadixMenuProps,
  type RadixSelectProps,
  type RadixSwitchProps,
} from './radix-controls'
import {
  BatchAddDialog,
  BuiltinStatsDialog,
  DockerLogsDialog,
  RoomDetailDrawer,
  type BatchAddAction,
  type BatchAddDialogState,
  type BuiltinStatsDialogState,
  type DockerLogsDialogState,
  type RoomDrawerAction,
  type RoomDrawerState,
} from './radix-dialogs'
import { mountGlobalOverlays } from './overlays'
import { AIPanel, type AIPanelState } from './ai-panel'
import { PoseCleanupPanel } from './pose-cleanup'
import './console.css'

// 离线更新间隙旧页面可能拿不到新分包，保留导航按钮和 CSS 高亮。
const MobileGlass = lazy(() => import('./mobile-glass').catch(() => ({ default: () => <></> })))
const glyphs: Record<string, typeof Grid> = {
  overview: Grid,
  builtin_recorder: Radio,
  live: Cloud,
  history: History,
  pose_training: Scan,
  more: More,
}
type Action = (payload: unknown) => void
type NavData = {
  active: string
  dark: boolean
  menu: boolean
  signal: string
  connected: boolean
  hint: string
  items: Record<string, string>
}

function useMedia(query: string) {
  const [matches, set] = useState(() => window.matchMedia(query).matches)
  useEffect(() => {
    const listener = window.matchMedia(query)
    const update = () => set(listener.matches)
    listener.addEventListener('change', update)
    return () => listener.removeEventListener('change', update)
  }, [query])
  return matches
}

function Navigation({ state, act }: { state: NavData; act: Action }) {
  const mobile = useMedia('(max-width:760px)')
  const reduced = useMedia('(prefers-reduced-motion:reduce)')
  const list = Object.keys(glyphs).filter((k) => !mobile || k !== 'pose_training')
  const active = list.includes(state.active) ? state.active : 'more'
  const bar = useRef<HTMLDivElement>(null)
  const [pos, move] = useState({ x: 0, w: 0 })
  useLayoutEffect(() => {
    const nav = bar.current!
    const resize = () => {
      const b = nav.querySelector<HTMLButtonElement>('[aria-selected=true]')
      if (b) move({ x: b.offsetLeft, w: b.offsetWidth })
    }
    resize()
    const obs = new ResizeObserver(resize)
    obs.observe(nav)
    return () => obs.disconnect()
  }, [mobile, active, state.active])
  const iconButton = (key: string, label: string, Icon: typeof Grid, shortcut?: string) => (
    <Tooltip.Root>
      <Tooltip.Trigger asChild>
        <button
          type="button"
          data-kubai-trigger=""
          className="ux-icon"
          aria-label={label}
          onClick={() => act(key)}
        >
          <Icon size={19} trigger={reduced ? 'none' : 'parent'} />
        </button>
      </Tooltip.Trigger>
      <Tooltip.Portal>
        <Tooltip.Content className="rx-tooltip" sideOffset={8} collisionPadding={10}>
          <span>{label}</span>
          {shortcut ? <kbd className="rx-tip-kbd">{shortcut}</kbd> : null}
        </Tooltip.Content>
      </Tooltip.Portal>
    </Tooltip.Root>
  )
  return (
    <Tooltip.Provider delayDuration={260} skipDelayDuration={120}>
    <div className="ux-header tw:flex tw:items-center">
      <button
        type="button"
        className="ux-brand"
        onClick={() => act('overview')}
        aria-label="Uploader 总览"
      >
        <BrandLogo size={32} />
        Uploader
      </button>
      <div
        className="ux-nav tw:relative tw:flex tw:items-center tw:self-stretch"
        ref={bar}
        role="tablist"
        aria-label="页面导航"
        data-glass-host={mobile ? '' : undefined}
        onKeyDown={(e) => {
          if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(e.key)) return
          e.preventDefault()
          const all = Array.from(bar.current!.querySelectorAll('button'))
          const idx = all.indexOf(document.activeElement as HTMLButtonElement)
          all[
            e.key === 'Home'
              ? 0
              : e.key === 'End'
                ? all.length - 1
                : (idx + (e.key === 'ArrowRight' ? 1 : -1) + all.length) % all.length
          ]?.focus()
        }}
      >
        {mobile && !reduced && (
          <Suspense fallback={null}>
            <MobileGlass value={active} />
          </Suspense>
        )}
        {!mobile && (
          <span
            className="ux-underline tw:absolute tw:bottom-0 tw:left-0 tw:h-[3px] tw:rounded-[5px] tw:bg-accent"
            style={{ width: pos.w, transform: 'translateX(' + pos.x + 'px)' }}
          />
        )}
        {list.map((key) => {
          const Icon = glyphs[key],
            more = key === 'more',
            selected = key === active
          const label = more
            ? selected && !mobile
              ? state.items[state.active]
              : '更多'
            : state.items[key]
          return (
            <button
              type="button"
              key={key}
              role="tab"
              data-kubai-trigger=""
              data-tab={key}
              aria-label={more ? '全部页面' : label}
              aria-expanded={more ? state.menu : undefined}
              aria-selected={selected}
              title={more ? '全部页面' : label}
              onClick={() => act(key)}
            >
              {mobile && selected && <i data-glass-highlight="" />}
              <Icon size={19} trigger={reduced ? 'none' : 'parent'} />
              <span>{label}</span>
              {more && !mobile && (
                <svg width="10" height="6" viewBox="0 0 10 6" aria-hidden="true">
                  <path d="m1 1 4 4 4-4" fill="none" stroke="currentColor" strokeWidth="1.5" />
                </svg>
              )}
            </button>
          )
        })}
      </div>
      <div className="ux-actions tw:ml-auto tw:flex tw:items-center tw:gap-1">
        <Tooltip.Root>
          <Tooltip.Trigger asChild>
            <span
              tabIndex={0}
              className={
                'ux-signal tw:flex tw:items-center tw:gap-[7px] tw:mr-[9px] tw:whitespace-nowrap tw:text-[12px] tw:text-muted' +
                (state.connected ? ' online' : '')
              }
            >
              <i />
              {state.signal}
            </span>
          </Tooltip.Trigger>
          <Tooltip.Portal>
            <Tooltip.Content className="rx-tooltip" sideOffset={8} collisionPadding={10}>
              <span>{state.hint}</span>
            </Tooltip.Content>
          </Tooltip.Portal>
        </Tooltip.Root>
        {iconButton('search', '全局搜索', Search, 'Ctrl K')}
        {iconButton('theme', state.dark ? '切换到浅色模式' : '切换到深色模式', state.dark ? Sun : Moon)}
        {iconButton('settings', '上传与引擎', Settings)}
        {!mobile && iconButton('logout', '退出登录', Logout)}
      </div>
    </div>
    </Tooltip.Provider>
  )
}

// 启动全局统一弹层（Sonner Toast + Radix AlertDialog 确认框 + cmdk 命令面板）
mountGlobalOverlays()

// 业务数据留在 Vue。独立的 React 组件与 Radix UI 原语通过不可变视图属性与业务层交互。
const roots = new WeakMap<HTMLElement, Root>()
const ui = {
  draw(host: HTMLElement, kind: string, data: unknown, act: Action) {
    let root = roots.get(host)
    if (!root) {
      root = createRoot(host)
      roots.set(host, root)
    }
    let view
    if (kind === 'nav') {
      view = <Navigation state={data as NavData} act={act} />
    } else if (kind === 'traffic') {
      view = <Traffic data={data as TrafficData} upIcon={ArrowUp} downIcon={ArrowDown} />
    } else if (kind === 'select') {
      const p = data as Omit<RadixSelectProps, 'onChange'>
      view = <RadixSelect {...p} onChange={(v) => act(v)} />
    } else if (kind === 'switch') {
      const p = data as Omit<RadixSwitchProps, 'onChange'>
      view = <RadixSwitch {...p} onChange={(v) => act(v)} />
    } else if (kind === 'menu') {
      const p = data as Omit<RadixMenuProps, 'onSelect'>
      view = <RadixDropdownMenu {...p} onSelect={(key) => act(key)} />
    } else if (kind === 'room_drawer') {
      view = (
        <RoomDetailDrawer
          state={data as RoomDrawerState}
          onAction={(a: RoomDrawerAction) => act(a)}
        />
      )
    } else if (kind === 'stats_dialog') {
      view = (
        <BuiltinStatsDialog
          state={data as BuiltinStatsDialogState}
          onClose={() => act('close')}
        />
      )
    } else if (kind === 'batch_dialog') {
      view = (
        <BatchAddDialog
          state={data as BatchAddDialogState}
          onAction={(a: BatchAddAction) => act(a)}
        />
      )
    } else if (kind === 'docker_logs_dialog') {
      view = (
        <DockerLogsDialog
          state={data as DockerLogsDialogState}
          onAction={(a) => act(a)}
        />
      )
    } else if (kind === 'ai_panel') {
      view = <AIPanel state={data as AIPanelState} />
    } else if (kind === 'pose_cleanup') {
      view = <PoseCleanupPanel />
    } else {
      view = <PipelineStage state={data as PipelineStageData} />
    }
    root.render(view)
  },
  release(host: HTMLElement) {
    roots.get(host)?.unmount()
    roots.delete(host)
  },
}
Object.assign(window, { UploaderUI: ui })
window.dispatchEvent(new Event('uploader-ui-ready'))
