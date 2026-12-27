import { useEffect, useMemo, useRef, useState } from 'react'
import * as Dialog from '@radix-ui/react-dialog'
import * as Tabs from '@radix-ui/react-tabs'
import {
  Activity,
  BarChart3,
  Check,
  Copy,
  ExternalLink,
  FolderOpen,
  Info,
  Loader2,
  Pause,
  Play,
  RefreshCw,
  Search,
  SlidersHorizontal,
  Terminal,
  Trash2,
  UploadCloud,
  Video,
  X,
  Zap,
} from 'lucide-react'
import { RadixSelect, RadixSwitch, type SelectOption } from './radix-controls'

/* ================================================================
   1. 主播任务详情侧滑抽屉（Radix Dialog Side-Sheet + Tabs + Switch + Select）
   ================================================================ */

export type RoomUploadRow = {
  id: string
  filename: string
  statusText: string
  statusKey: string
  barClass: string
  pct: number
}

export type RoomDrawerRecord = {
  platform: string
  platformLabel: string
  room_id: string
  anchor_name: string
  avatar?: string
  coverOk?: boolean
  liveUrl: string
  status: string
  statusLabel: string
  isLive: boolean
  is_paused: boolean
  switching?: boolean
  flagsSwitching?: boolean
  record: boolean
  screenshot: boolean
  durationText?: string
  update_time?: string
  live_title?: string
  bitrate?: string
  danmaku_count?: number
  reconnect_count?: number
  flaw_count?: number
  last_error?: string
  file_size?: string
  save_path?: string
}

export type RoomPolicyDraft = {
  quality: string
  segment_time: string
  max_duration: string
  window_start: string
  window_end: string
  title_block: string
  shot_interval: string
  watermark: number
  danmaku: number
  highlight: number
  highlight_only: number
}

export type RoomDrawerState = {
  visible: boolean
  record: RoomDrawerRecord | null
  policy: RoomPolicyDraft
  savingPolicy: boolean
  uploads: RoomUploadRow[]
}

export type RoomDrawerAction =
  | { type: 'close' }
  | { type: 'toggle_monitor'; value: boolean }
  | { type: 'toggle_record'; value: boolean }
  | { type: 'toggle_screenshot'; value: boolean }
  | { type: 'save_policy'; changed: Partial<RoomPolicyDraft>; full: RoomPolicyDraft }
  | { type: 'pause_or_resume' }
  | { type: 'probe' }
  | { type: 'cut' }
  | { type: 'copy_link' }
  | { type: 'delete' }

const QUALITY_OPTIONS: SelectOption[] = [
  { value: '', label: '跟随全局' },
  { value: 'uhd', label: '原画 / 蓝光' },
  { value: 'hd', label: '高清' },
  { value: 'sd', label: '标清' },
]

const OVERRIDE_OPTIONS: SelectOption[] = [
  { value: 0, label: '跟随全局' },
  { value: 1, label: '强制开启' },
  { value: 2, label: '强制关闭' },
]

const HIGHLIGHT_UPLOAD_OPTIONS: SelectOption[] = [
  { value: 0, label: '跟随全局' },
  { value: 1, label: '只传高光' },
  { value: 2, label: '原片也传' },
]

export function RoomDetailDrawer({
  state,
  onAction,
}: {
  state: RoomDrawerState
  onAction: (action: RoomDrawerAction) => void
}) {
  const [tab, setTab] = useState<'status' | 'policy' | 'uploads'>('status')
  const [draft, setDraft] = useState<RoomPolicyDraft>(state.policy)
  const [unsavedWarn, setUnsavedWarn] = useState(false)
  const recordKey = state.record ? `${state.record.platform}_${state.record.room_id}` : ''

  useEffect(() => {
    if (state.visible) {
      setDraft(state.policy)
      setUnsavedWarn(false)
    }
  }, [state.visible, recordKey, state.policy])

  useEffect(() => {
    if (state.visible) {
      setTab('status')
      setUnsavedWarn(false)
    }
  }, [recordKey, state.visible])

  const dirtyKeys = useMemo(() => {
    const keys: (keyof RoomPolicyDraft)[] = []
    const base = state.policy
    if (!base) return keys
    ;(Object.keys(base) as (keyof RoomPolicyDraft)[]).forEach((k) => {
      if (String(draft[k] ?? '') !== String(base[k] ?? '')) {
        keys.push(k)
      }
    })
    return keys
  }, [draft, state.policy])

  useEffect(() => {
    if (!dirtyKeys.length && unsavedWarn) setUnsavedWarn(false)
  }, [dirtyKeys.length, unsavedWarn])

  function requestClose() {
    if (dirtyKeys.length > 0 && !unsavedWarn) {
      setTab('policy')
      setUnsavedWarn(true)
      return
    }
    setUnsavedWarn(false)
    onAction({ type: 'close' })
  }

  function submitPolicy() {
    if (!dirtyKeys.length || state.savingPolicy) return
    const changed: Partial<RoomPolicyDraft> = {}
    for (const k of dirtyKeys) {
      ;(changed as Record<string, unknown>)[k] = draft[k]
    }
    onAction({ type: 'save_policy', changed, full: draft })
  }

  const rec = state.record
  const initialChar = rec ? Array.from(String(rec.anchor_name || rec.room_id || '—').trim())[0] : '—'

  return (
    <Dialog.Root
      open={Boolean(state.visible && rec)}
      onOpenChange={(open) => {
        if (!open) requestClose()
      }}
    >
      <Dialog.Portal>
        <Dialog.Overlay className="rx-overlay rx-sheet-overlay" />
        <Dialog.Content
          className="rx-sheet-content"
          aria-describedby={undefined}
          onEscapeKeyDown={(e) => {
            if (dirtyKeys.length > 0 && !unsavedWarn) {
              e.preventDefault()
              setTab('policy')
              setUnsavedWarn(true)
            }
          }}
          onInteractOutside={(e) => {
            if (dirtyKeys.length > 0 && !unsavedWarn) {
              e.preventDefault()
              setTab('policy')
              setUnsavedWarn(true)
            }
          }}
        >
          {rec ? (
            <>
              <div className="rx-sheet-head">
                <div className="rx-sheet-thumb">
                  {rec.coverOk && rec.avatar ? (
                    <img src={rec.avatar} alt={rec.anchor_name} />
                  ) : (
                    <span>{initialChar}</span>
                  )}
                </div>
                <div className="rx-sheet-id">
                  <div className="rx-sheet-title-row">
                    <Dialog.Title className="rx-sheet-title">{rec.anchor_name || rec.room_id}</Dialog.Title>
                    <span className={`rx-live-pill ${rec.isLive ? 'is-live' : rec.is_paused ? 'is-paused' : ''}`}>
                      <i />
                      {rec.statusLabel}
                    </span>
                  </div>
                  <div className="rx-sheet-meta">
                    <span>{rec.platformLabel}</span>
                    <span>·</span>
                    <span>房间 {rec.room_id}</span>
                    <a
                      href={rec.liveUrl}
                      target="_blank"
                      rel="noopener noreferrer"
                      className="rx-sheet-ext"
                    >
                      打开直播间
                      <ExternalLink size={12} />
                    </a>
                  </div>
                </div>
                <Dialog.Close asChild>
                  <button type="button" className="xmod-x" aria-label="关闭抽屉">
                    <X size={14} />
                  </button>
                </Dialog.Close>
              </div>

              <Tabs.Root
                value={tab}
                onValueChange={(v) => setTab(v as 'status' | 'policy' | 'uploads')}
                className="rx-sheet-tabs"
              >
                <div className="rx-sheet-tabbar">
                  <Tabs.List className="rx-tabs-list is-compact" aria-label="主播详情分页">
                    <Tabs.Trigger value="status" className="rx-tabs-trigger">
                      <Activity size={13} />
                      运行与控制
                    </Tabs.Trigger>
                    <Tabs.Trigger value="policy" className="rx-tabs-trigger">
                      <SlidersHorizontal size={13} />
                      单主播策略
                      {dirtyKeys.length > 0 ? <span className="rx-tab-count">{dirtyKeys.length}</span> : null}
                    </Tabs.Trigger>
                    <Tabs.Trigger value="uploads" className="rx-tabs-trigger">
                      <UploadCloud size={13} />
                      上传记录
                      <span className="rx-tab-count">{state.uploads.length}</span>
                    </Tabs.Trigger>
                  </Tabs.List>
                </div>

                <div className="rx-sheet-body">
                  {/* Tab 1: 运行与控制 */}
                  <Tabs.Content value="status" className="rx-sheet-pane">
                    <div className="rx-toggle-grid">
                      <div className="rx-toggle-box">
                        <div>
                          <div className="rx-toggle-lb">监听监控</div>
                          <div className="rx-toggle-sub">{rec.is_paused ? '已暂停轮询' : '开播自动触发'}</div>
                        </div>
                        <RadixSwitch
                          checked={!rec.is_paused}
                          loading={rec.switching}
                          ariaLabel="切换监听监控"
                          onChange={(v) => onAction({ type: 'toggle_monitor', value: v })}
                        />
                      </div>
                      <div className="rx-toggle-box">
                        <div>
                          <div className="rx-toggle-lb">视频录制</div>
                          <div className="rx-toggle-sub">{rec.record ? '开播直拉流' : '仅检测不录制'}</div>
                        </div>
                        <RadixSwitch
                          checked={rec.record}
                          loading={rec.flagsSwitching}
                          ariaLabel="切换视频录制"
                          onChange={(v) => onAction({ type: 'toggle_record', value: v })}
                        />
                      </div>
                      <div className="rx-toggle-box">
                        <div>
                          <div className="rx-toggle-lb">定时截图</div>
                          <div className="rx-toggle-sub">
                            {state.policy.shot_interval ? `每 ${state.policy.shot_interval} 秒` : '跟随全局间隔'}
                          </div>
                        </div>
                        <RadixSwitch
                          checked={rec.screenshot}
                          loading={rec.flagsSwitching}
                          ariaLabel="切换定时截图"
                          onChange={(v) => onAction({ type: 'toggle_screenshot', value: v })}
                        />
                      </div>
                    </div>

                    <div className="rx-kv-group">
                      <div className="rx-kv-title">实时遥测</div>
                      <div className="rx-kv-row">
                        <span>引擎状态</span>
                        <b>
                          {rec.status || '—'}
                          {rec.isLive && rec.durationText ? ` · 已持续 ${rec.durationText}` : ''}
                        </b>
                      </div>
                      {rec.live_title ? (
                        <div className="rx-kv-row">
                          <span>当前标题</span>
                          <b title={rec.live_title}>{rec.live_title}</b>
                        </div>
                      ) : null}
                      {rec.isLive && rec.bitrate ? (
                        <div className="rx-kv-row">
                          <span>实时码率</span>
                          <b className="rx-mono">{rec.bitrate}</b>
                        </div>
                      ) : null}
                      <div className="rx-kv-row">
                        <span>已写入体积</span>
                        <b className="rx-mono">{rec.file_size || '0 B'}</b>
                      </div>
                      {rec.danmaku_count && rec.danmaku_count > 0 ? (
                        <div className="rx-kv-row">
                          <span>已收弹幕</span>
                          <b className="rx-mono">{rec.danmaku_count} 条</b>
                        </div>
                      ) : null}
                      {(rec.reconnect_count || 0) > 0 || (rec.flaw_count || 0) > 0 ? (
                        <div className="rx-kv-row">
                          <span>本场自愈</span>
                          <b className="rx-mono">
                            重连 {rec.reconnect_count || 0} 次 · 花屏重录 {rec.flaw_count || 0} 次
                          </b>
                        </div>
                      ) : null}
                      {rec.last_error ? (
                        <div className="rx-kv-row">
                          <span>{rec.status === '标题已过滤' ? '过滤说明' : '最近异常'}</span>
                          <b className={rec.status === '标题已过滤' ? '' : 'rx-err-text'}>
                            {rec.last_error}
                          </b>
                        </div>
                      ) : null}
                      <div className="rx-kv-row">
                        <span>最近更新</span>
                        <b className="rx-mono">{rec.update_time || '—'}</b>
                      </div>
                      <div className="rx-kv-row">
                        <span>保存目录</span>
                        <b className="rx-mono">
                          <FolderOpen size={12} style={{ display: 'inline', marginRight: 4, verticalAlign: -2 }} />
                          {rec.save_path || './downloads'}
                        </b>
                      </div>
                    </div>
                  </Tabs.Content>

                  {/* Tab 2: 单主播策略 */}
                  <Tabs.Content value="policy" className="rx-sheet-pane">
                    <div className="rx-policy-sec">
                      <div className="rx-kv-title">画质与分片</div>
                      <div className="rx-form-grid">
                        <div className="rx-form-field">
                          <span>录制画质</span>
                          <div className="xsel" style={{ width: '100%' }}>
                            <RadixSelect
                              value={draft.quality}
                              options={QUALITY_OPTIONS}
                              ariaLabel="单主播录制画质"
                              onChange={(v) => setDraft((d) => ({ ...d, quality: String(v) }))}
                            />
                          </div>
                        </div>
                        <label className="rx-form-field">
                          <span>切片时长 (分钟)</span>
                          <input
                            type="number"
                            className="inp num-inp"
                            min={0}
                            max={1440}
                            placeholder="跟随全局"
                            value={draft.segment_time}
                            onChange={(e) => setDraft((d) => ({ ...d, segment_time: e.target.value }))}
                          />
                        </label>
                        <label className="rx-form-field">
                          <span>最长录制 (分钟)</span>
                          <input
                            type="number"
                            className="inp num-inp"
                            min={0}
                            max={43200}
                            placeholder="不限制"
                            value={draft.max_duration}
                            onChange={(e) => setDraft((d) => ({ ...d, max_duration: e.target.value }))}
                          />
                        </label>
                        <label className="rx-form-field">
                          <span>截图间隔 (秒)</span>
                          <input
                            type="number"
                            className="inp num-inp"
                            min={0}
                            max={86400}
                            placeholder="跟随全局"
                            value={draft.shot_interval}
                            onChange={(e) => setDraft((d) => ({ ...d, shot_interval: e.target.value }))}
                          />
                        </label>
                      </div>
                    </div>

                    <div className="rx-policy-sec">
                      <div className="rx-kv-title">时段与标题过滤</div>
                      <div className="rx-form-field">
                        <span>允许录制时段（留空表示全天可录）</span>
                        <div className="rx-time-range">
                          <input
                            type="time"
                            className="inp"
                            value={draft.window_start}
                            onChange={(e) => setDraft((d) => ({ ...d, window_start: e.target.value }))}
                          />
                          <span>至</span>
                          <input
                            type="time"
                            className="inp"
                            value={draft.window_end}
                            onChange={(e) => setDraft((d) => ({ ...d, window_end: e.target.value }))}
                          />
                        </div>
                      </div>
                      <label className="rx-form-field" style={{ marginTop: 10 }}>
                        <span>专属标题过滤词</span>
                        <input
                          type="text"
                          className="inp"
                          placeholder="逗号分隔，如 回放, 带货, 挂机"
                          value={draft.title_block}
                          onChange={(e) => setDraft((d) => ({ ...d, title_block: e.target.value }))}
                        />
                      </label>
                    </div>

                    <div className="rx-policy-sec">
                      <div className="rx-kv-title">单主播专项覆盖</div>
                      <div className="rx-form-grid">
                        <div className="rx-form-field">
                          <span>水印覆盖</span>
                          <div className="xsel" style={{ width: '100%' }}>
                            <RadixSelect
                              value={draft.watermark}
                              options={OVERRIDE_OPTIONS}
                              ariaLabel="单主播水印覆盖"
                              onChange={(v) => setDraft((d) => ({ ...d, watermark: Number(v) }))}
                            />
                          </div>
                        </div>
                        <div className="rx-form-field">
                          <span>弹幕录制</span>
                          <div className="xsel" style={{ width: '100%' }}>
                            <RadixSelect
                              value={draft.danmaku}
                              options={OVERRIDE_OPTIONS}
                              ariaLabel="单主播弹幕录制"
                              onChange={(v) => setDraft((d) => ({ ...d, danmaku: Number(v) }))}
                            />
                          </div>
                        </div>
                        <div className="rx-form-field">
                          <span>高光切片</span>
                          <div className="xsel" style={{ width: '100%' }}>
                            <RadixSelect
                              value={draft.highlight}
                              options={OVERRIDE_OPTIONS}
                              ariaLabel="单主播高光切片"
                              onChange={(v) => setDraft((d) => ({ ...d, highlight: Number(v) }))}
                            />
                          </div>
                        </div>
                        <div className="rx-form-field">
                          <span>高光上传策略</span>
                          <div className="xsel" style={{ width: '100%' }}>
                            <RadixSelect
                              value={draft.highlight_only}
                              options={HIGHLIGHT_UPLOAD_OPTIONS}
                              ariaLabel="单主播高光上传策略"
                              onChange={(v) => setDraft((d) => ({ ...d, highlight_only: Number(v) }))}
                            />
                          </div>
                        </div>
                      </div>
                    </div>

                    <div className={`rx-policy-bar${dirtyKeys.length ? ' is-dirty' : ''}${unsavedWarn ? ' is-warn' : ''}`}>
                      <span>
                        {unsavedWarn
                          ? `还有 ${dirtyKeys.length} 项未保存策略，请先保存或点「还原」；再次按 ESC/关闭可放弃`
                          : dirtyKeys.length
                            ? `已修改 ${dirtyKeys.length} 项单主播策略，保存后即时或重连生效`
                            : '所有策略均与当前配置同步'}
                      </span>
                      <div className="rx-policy-bar-acts">
                        <button
                          type="button"
                          className="linkish"
                          disabled={!dirtyKeys.length || state.savingPolicy}
                          onClick={() => setDraft(state.policy)}
                        >
                          还原
                        </button>
                        <button
                          type="button"
                          className={`pill sm${dirtyKeys.length ? ' primary' : ''}`}
                          disabled={!dirtyKeys.length || state.savingPolicy}
                          onClick={submitPolicy}
                        >
                          {state.savingPolicy ? <Loader2 size={13} className="spin" /> : null}
                          保存策略
                        </button>
                      </div>
                    </div>
                  </Tabs.Content>

                  {/* Tab 3: 上传记录 */}
                  <Tabs.Content value="uploads" className="rx-sheet-pane">
                    {state.uploads.length ? (
                      <div className="rx-upload-list">
                        {state.uploads.map((u) => (
                          <div key={u.id} className="rx-upload-item">
                            <div className="rx-upload-top">
                              <Video size={14} className="rx-upload-ic" />
                              <span className="rx-upload-name" title={u.filename}>
                                {u.filename}
                              </span>
                              <span className={`rx-upload-st is-${u.statusKey}`}>{u.statusText}</span>
                            </div>
                            <div className="rx-upload-bar">
                              <div>
                                <i className={u.barClass} style={{ width: `${u.pct}%` }} />
                              </div>
                              <span>{u.pct}%</span>
                            </div>
                          </div>
                        ))}
                      </div>
                    ) : (
                      <div className="ai-empty" style={{ padding: '36px 12px' }}>
                        <UploadCloud size={22} className="ai-empty-ic" />
                        <strong>暂无匹配该主播的上传记录</strong>
                        <p>录制分片完成并进入上传队列后，进度与归档结果会实时显示在此。</p>
                      </div>
                    )}
                  </Tabs.Content>
                </div>
              </Tabs.Root>

              <div className="rx-sheet-foot">
                <button
                  type="button"
                  className="pill sm"
                  disabled={rec.switching}
                  onClick={() => onAction({ type: 'pause_or_resume' })}
                >
                  {rec.is_paused ? <Play size={13} /> : <Pause size={13} />}
                  {rec.is_paused ? '恢复监控' : '暂停监控'}
                </button>
                {!rec.is_paused && !rec.isLive ? (
                  <button
                    type="button"
                    className="pill sm"
                    onClick={() => onAction({ type: 'probe' })}
                  >
                    <RefreshCw size={13} />
                    立即探测
                  </button>
                ) : null}
                {rec.isLive ? (
                  <button
                    type="button"
                    className="pill sm"
                    onClick={() => onAction({ type: 'cut' })}
                  >
                    <Zap size={13} />
                    手动切段
                  </button>
                ) : null}
                <button
                  type="button"
                  className="pill sm"
                  onClick={() => onAction({ type: 'copy_link' })}
                >
                  <Copy size={13} />
                  复制链接
                </button>
                <button
                  type="button"
                  className="pill sm danger rx-sheet-del"
                  onClick={() => onAction({ type: 'delete' })}
                >
                  <Trash2 size={13} />
                  删除任务
                </button>
              </div>
            </>
          ) : null}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

/* ================================================================
   2. 录制统计弹窗（Radix Dialog + Tabs）
   ================================================================ */

export type BuiltinStatsData = {
  total_size: string
  total_files: number
  generated_at: string
  daily: Array<{ date: string; bytes: number; files: number; sizeText: string }>
  anchors: Array<{ anchor: string; size: string; size_bytes: number; files: number }>
}

export type BuiltinStatsDialogState = {
  visible: boolean
  stats: BuiltinStatsData | null
}

export function BuiltinStatsDialog({
  state,
  onClose,
}: {
  state: BuiltinStatsDialogState
  onClose: () => void
}) {
  const [tab, setTab] = useState<'daily' | 'anchors'>('daily')
  const stats = state.stats

  const maxDaily = useMemo(
    () => Math.max(1, ...(stats?.daily || []).map((d) => d.bytes || 0)),
    [stats],
  )
  const maxAnchor = useMemo(
    () => Math.max(1, ...(stats?.anchors || []).slice(0, 12).map((a) => a.size_bytes || 0)),
    [stats],
  )

  return (
    <Dialog.Root open={state.visible} onOpenChange={(o) => !o && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className="rx-overlay" />
        <Dialog.Content className="rx-dialog-content" style={{ width: 640 }}>
          <div className="rx-dialog-head">
            <div>
              <Dialog.Title className="rx-dialog-title">录制统计</Dialog.Title>
              <Dialog.Description className="rx-dialog-desc">
                {stats?.generated_at
                  ? `统计时间 ${stats.generated_at} · 服务端缓存 60 秒 · 截图归档不计入`
                  : '汇总已落盘录像文件体积与近 14 天趋势'}
              </Dialog.Description>
            </div>
            <Dialog.Close asChild>
              <button type="button" className="xmod-x" aria-label="关闭">
                <X size={14} />
              </button>
            </Dialog.Close>
          </div>

          <div className="rx-dialog-body">
            {!stats ? (
              <div key="stats-loading" className="ai-empty" style={{ padding: '44px 12px' }}>
                <Loader2 size={20} className="spin" />
                <span>正在汇总统计数据…</span>
              </div>
            ) : (
              <div key="stats-ready">
                <div className="rx-stat-strip">
                  <div>
                    <span>累计录制体积</span>
                    <strong className="is-accent">{stats.total_size || '0 B'}</strong>
                  </div>
                  <div>
                    <span>录像文件数</span>
                    <strong>{Number(stats.total_files || 0).toLocaleString()}</strong>
                  </div>
                  <div>
                    <span>已录制主播</span>
                    <strong>{(stats.anchors || []).length}</strong>
                  </div>
                </div>

                <Tabs.Root value={tab} onValueChange={(v) => setTab(v as 'daily' | 'anchors')}>
                  <div style={{ marginBottom: 14 }}>
                    <Tabs.List className="rx-tabs-list" aria-label="统计维度">
                      <Tabs.Trigger value="daily" className="rx-tabs-trigger">
                        <BarChart3 size={13} />
                        近 14 天趋势
                        <span className="rx-tab-count">{(stats.daily || []).length}</span>
                      </Tabs.Trigger>
                      <Tabs.Trigger value="anchors" className="rx-tabs-trigger">
                        主播占用排行
                        <span className="rx-tab-count">{Math.min(12, (stats.anchors || []).length)}</span>
                      </Tabs.Trigger>
                    </Tabs.List>
                  </div>

                  <Tabs.Content value="daily" className="rx-bar-list">
                    {(stats.daily || []).length ? (
                      stats.daily.map((d) => (
                        <div key={d.date} className="rx-bar-row">
                          <span className="rx-bar-label rx-mono">{d.date.slice(5)}</span>
                          <span className="rx-bar-track">
                            <i
                              className="is-mint"
                              style={{ width: `${Math.max(2, Math.round((d.bytes / maxDaily) * 100))}%` }}
                            />
                          </span>
                          <span className="rx-bar-val rx-mono">
                            {d.sizeText} · {d.files} 片
                          </span>
                        </div>
                      ))
                    ) : (
                      <div className="ai-empty" style={{ padding: '28px 12px' }}>
                        <span>暂无近 14 天按日记录</span>
                      </div>
                    )}
                  </Tabs.Content>

                  <Tabs.Content value="anchors" className="rx-bar-list">
                    {(stats.anchors || []).length ? (
                      stats.anchors.slice(0, 12).map((a) => (
                        <div key={a.anchor} className="rx-bar-row">
                          <span className="rx-bar-label" title={a.anchor}>
                            {a.anchor}
                          </span>
                          <span className="rx-bar-track">
                            <i
                              className="is-blue"
                              style={{ width: `${Math.max(2, Math.round((a.size_bytes / maxAnchor) * 100))}%` }}
                            />
                          </span>
                          <span className="rx-bar-val rx-mono">
                            {a.size} · {a.files} 片
                          </span>
                        </div>
                      ))
                    ) : (
                      <div className="ai-empty" style={{ padding: '28px 12px' }}>
                        <span>暂无主播录制记录</span>
                      </div>
                    )}
                  </Tabs.Content>
                </Tabs.Root>
              </div>
            )}
          </div>

          <div className="rx-dialog-foot">
            <Dialog.Close asChild>
              <button type="button" className="pill">
                关闭
              </button>
            </Dialog.Close>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

/* ================================================================
   3. 批量添加弹窗（内置引擎 & 外部引擎复用统一 Radix Dialog）
   ================================================================ */

export type BatchAddDialogState = {
  visible: boolean
  mode: 'builtin' | 'external'
  platform?: string
  platformOptions?: SelectOption[]
  text: string
  loading: boolean
}

export type BatchAddAction =
  | { type: 'close' }
  | { type: 'change_platform'; value: string }
  | { type: 'change_text'; value: string }
  | { type: 'submit' }

export function BatchAddDialog({
  state,
  onAction,
}: {
  state: BatchAddDialogState
  onAction: (action: BatchAddAction) => void
}) {
  const isBuiltin = state.mode === 'builtin'
  const lineCount = useMemo(
    () =>
      String(state.text || '')
        .split('\n')
        .map((s) => s.trim())
        .filter(Boolean).length,
    [state.text],
  )
  const overLimit = lineCount > 50

  return (
    <Dialog.Root open={state.visible} onOpenChange={(o) => !o && !state.loading && onAction({ type: 'close' })}>
      <Dialog.Portal>
        <Dialog.Overlay className="rx-overlay" />
        <Dialog.Content className="rx-dialog-content" style={{ width: 560 }}>
          <div className="rx-dialog-head">
            <div>
              <Dialog.Title className="rx-dialog-title">
                {isBuiltin ? '批量添加内置引擎任务' : '批量导入外部引擎名单'}
              </Dialog.Title>
              <Dialog.Description className="rx-dialog-desc">
                {isBuiltin
                  ? '一行粘贴一个直播间链接，主播名由引擎自动抓取，单次最多 50 个。'
                  : '每行一条，支持「链接」或「链接,主播名字」，将安全追加到现有名单末尾。'}
              </Dialog.Description>
            </div>
            <Dialog.Close asChild>
              <button type="button" className="xmod-x" aria-label="关闭" disabled={state.loading}>
                <X size={14} />
              </button>
            </Dialog.Close>
          </div>

          <div className="rx-dialog-body ai-form">
            {isBuiltin ? (
              <div className="rx-form-field">
                <span>目标直播平台</span>
                <div className="xsel" style={{ width: '100%' }}>
                  <RadixSelect
                    value={state.platform || 'Douyin'}
                    options={state.platformOptions || []}
                    disabled={state.loading}
                    ariaLabel="选择批量添加的直播平台"
                    onChange={(v) => onAction({ type: 'change_platform', value: String(v) })}
                  />
                </div>
              </div>
            ) : (
              <div className="rx-info-note">
                <Info size={14} />
                <span>本次导入采用追加模式，不会覆盖已有主播或改动暂停状态。</span>
              </div>
            )}

            <label className="rx-form-field">
              <div className="rx-field-label-row">
                <span>{isBuiltin ? '直播间链接列表' : '主播名单内容'}</span>
                <span className={`rx-count-pill${overLimit ? ' is-err' : lineCount > 0 ? ' is-ok' : ''}`}>
                  已识别 {lineCount} / 50 条
                </span>
              </div>
              <textarea
                className="inp rx-mono-ta"
                rows={9}
                disabled={state.loading}
                aria-label={isBuiltin ? '每行一个直播间链接' : '每行一个主播信息'}
                value={state.text}
                onChange={(e) => onAction({ type: 'change_text', value: e.target.value })}
                placeholder={
                  isBuiltin
                    ? 'https://live.douyin.com/741234567890\nhttps://live.douyin.com/987654321098'
                    : 'https://live.douyin.com/12345678\nhttps://live.douyin.com/87654321,张三'
                }
              />
            </label>
          </div>

          <div className="rx-dialog-foot">
            <Dialog.Close asChild>
              <button type="button" className="pill" disabled={state.loading}>
                取消
              </button>
            </Dialog.Close>
            <button
              type="button"
              className="pill primary"
              disabled={state.loading || lineCount === 0 || overLimit}
              onClick={() => onAction({ type: 'submit' })}
            >
              {state.loading ? <Loader2 size={14} className="spin" /> : null}
              {state.loading ? '提交中…' : isBuiltin ? (lineCount > 0 ? `添加 ${lineCount} 个任务` : '确认添加') : '确认导入'}
            </button>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

/* ================================================================
   4. 外部录制引擎日志弹窗（Radix Dialog + 搜索/级别筛选/复制）
   ================================================================ */

export type DockerLogsDialogState = {
  visible: boolean
  lines: string[]
}

export function DockerLogsDialog({
  state,
  onAction,
}: {
  state: DockerLogsDialogState
  onAction: (action: 'close' | 'refresh') => void
}) {
  const [query, setQuery] = useState('')
  const [level, setLevel] = useState<'all' | 'error' | 'warn'>('all')
  const [copied, setCopied] = useState(false)
  const listRef = useRef<HTMLDivElement>(null)

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase()
    return (state.lines || []).filter((line) => {
      const low = line.toLowerCase()
      if (level === 'error' && !(low.includes('error') || low.includes('err ') || low.includes('fail'))) {
        return false
      }
      if (level === 'warn' && !(low.includes('warn') || low.includes('warning'))) {
        return false
      }
      if (q && !low.includes(q)) return false
      return true
    })
  }, [state.lines, query, level])

  useEffect(() => {
    if (state.visible && listRef.current) {
      listRef.current.scrollTop = listRef.current.scrollHeight
    }
  }, [state.visible, state.lines.length])

  async function copyLogs() {
    try {
      await navigator.clipboard.writeText(filtered.join('\n'))
      setCopied(true)
      window.setTimeout(() => setCopied(false), 1600)
    } catch {
      // 忽略剪贴板权限错误
    }
  }

  return (
    <Dialog.Root open={state.visible} onOpenChange={(o) => !o && onAction('close')}>
      <Dialog.Portal>
        <Dialog.Overlay className="rx-overlay" />
        <Dialog.Content className="rx-dialog-content" style={{ width: 860 }}>
          <div className="rx-dialog-head">
            <div>
              <Dialog.Title className="rx-dialog-title">外部录制引擎容器日志</Dialog.Title>
              <Dialog.Description className="rx-dialog-desc">
                显示最近 100 行标准输出 · 当前命中 {filtered.length} / {state.lines.length} 行
              </Dialog.Description>
            </div>
            <Dialog.Close asChild>
              <button type="button" className="xmod-x" aria-label="关闭">
                <X size={14} />
              </button>
            </Dialog.Close>
          </div>

          <div className="rx-dialog-body">
            <div className="rx-log-toolbar">
              <label className="inp-wrap" style={{ flex: 1, minWidth: 180 }}>
                <Search size={14} className="ic" />
                <input
                  type="search"
                  className="inp"
                  style={{ width: '100%' }}
                  placeholder="过滤日志关键字…"
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                />
              </label>
              <div className="tr-filter" style={{ margin: 0 }}>
                {(
                  [
                    ['all', '全部'],
                    ['error', '错误'],
                    ['warn', '警告'],
                  ] as const
                ).map(([v, label]) => (
                  <button
                    key={v}
                    type="button"
                    aria-pressed={level === v}
                    onClick={() => setLevel(v)}
                  >
                    {label}
                  </button>
                ))}
              </div>
              <button type="button" className="pill sm" disabled={!filtered.length} onClick={() => void copyLogs()}>
                {copied ? <Check size={13} /> : <Copy size={13} />}
                {copied ? '已复制' : '复制'}
              </button>
              <button type="button" className="pill primary sm" onClick={() => onAction('refresh')}>
                <RefreshCw size={13} />
                刷新
              </button>
            </div>

            <div className="rx-log-term" ref={listRef}>
              {filtered.length ? (
                filtered.map((line, idx) => {
                  const low = line.toLowerCase()
                  const cls =
                    low.includes('error') || low.includes('fatal') || low.includes('fail')
                      ? 'is-err'
                      : low.includes('warn')
                        ? 'is-warn'
                        : ''
                  return (
                    <div key={idx} className={`rx-log-line ${cls}`}>
                      <span>{line}</span>
                    </div>
                  )
                })
              ) : (
                <div className="ai-empty" style={{ padding: '40px 12px' }}>
                  <Terminal size={20} className="ai-empty-ic" />
                  <span>{state.lines.length ? '没有匹配筛选条件的日志行' : '暂无容器日志输出'}</span>
                </div>
              )}
            </div>
          </div>

          <div className="rx-dialog-foot">
            <Dialog.Close asChild>
              <button type="button" className="pill">
                关闭
              </button>
            </Dialog.Close>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
