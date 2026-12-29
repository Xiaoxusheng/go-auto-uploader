import { useEffect, useRef, useState } from 'react'
import { HardDrive, RefreshCw } from 'lucide-react'
import type { ConfirmOptions } from './overlays'

declare global {
  interface Window {
    uiConfirm: (opts: ConfirmOptions) => void
  }
}

type Preview = {
  eligible_clips: number
  eligible_frames: number
  eligible_bytes: number
  protected_clips: number
  missing_source_clips: number
  recent_clips: number
  deleted_frames: number
  deleted_bytes: number
}

type CleanupSettings = {
  enabled: boolean
  keep_days: number
  available: boolean
  running: boolean
  next_run?: string
  last_run?: string
  last_result?: Preview
  last_error?: string
}

const endpoint = '/pose_training/cleanup'

function space(bytes: number) {
  const units = ['B', 'KiB', 'MiB', 'GiB', 'TiB']
  let i = 0
  while (bytes >= 1024 && i < units.length - 1) {
    bytes /= 1024
    i++
  }
  return bytes.toLocaleString('zh-CN', { maximumFractionDigits: 2 }) + ' ' + units[i]
}

export function PoseCleanupPanel() {
  const [settings, setSettings] = useState<CleanupSettings>()
  const [days, setDays] = useState('90')
  const [preview, setPreview] = useState<Preview>()
  const [pending, setPending] = useState<'read' | 'scan' | 'save' | null>('read')
  const [error, setError] = useState('')
  const serial = useRef(0)
  const keepDays = Number(days)
  const valid = Number.isInteger(keepDays) && keepDays >= 7 && keepDays <= 3650
  const changed = !settings?.enabled || settings.keep_days !== keepDays

  // 离开分栏、关闭自动清理或重试时，丢弃之前的慢响应。
  async function request(action: 'read' | 'scan' | 'save', enabled = false) {
    const id = ++serial.current
    setPending(action)
    setPreview(undefined)
    setError('')
    try {
      const api = window.__uploaderApi
      if (!api) throw new Error('控制台尚未就绪')
      if (action === 'scan') {
        const { data } = await api.post(endpoint + '/preview', { keep_days: keepDays }, { timeout: 310000 })
        if (serial.current !== id) return
        const result = data as Preview
        if (!Number.isFinite(result?.eligible_bytes)) throw new Error('清理预览不完整')
        setPreview(result)
        return
      }
      const { data } = action === 'read'
        ? await api.get(endpoint)
        : await api.post(endpoint, {
            enabled,
            keep_days: enabled ? keepDays : settings?.keep_days,
            confirmed: enabled,
          })
      if (serial.current !== id) return
      const saved = data as CleanupSettings
      if (typeof saved?.enabled !== 'boolean' || !Number.isInteger(saved.keep_days)) {
        throw new Error('清理设置不完整')
      }
      setSettings(saved)
      setDays(String(saved.keep_days))
      if (action === 'save') {
        window.uiToast?.('success', saved.enabled ? '每日清理设置已保存' : '已关闭每日清理')
      }
    } catch (err) {
      if (serial.current !== id) return
      const actionName = { read: '读取设置失败', save: '未能确认保存结果', scan: '预览失败' }[action]
      const denied = (err as { response?: { status?: number } })?.response?.status === 403
      setError(denied ? '当前账号无权管理训练图片，请使用有权限的账号。' :
        actionName + (action === 'scan' ? '，请检查训练目录后重新预览。' : '，请重新读取清理设置。'))
    } finally {
      if (serial.current === id) setPending(null)
    }
  }

  useEffect(() => {
    void request('read')
    return () => { serial.current++ }
  }, [])

  useEffect(() => {
    if (!preview) return
    const id = serial.current
    const timeout = window.setTimeout(() => {
      if (id !== serial.current) return
      serial.current++
      setPreview(undefined)
      setError('预览已过期，请重新预览清理范围。')
    }, 15 * 60 * 1000)
    return () => window.clearTimeout(timeout)
  }, [preview])

  function confirmEnable() {
    if (!preview || !valid || !settings?.available || pending || settings.running) return
    const scanId = serial.current
    window.uiConfirm({
      title: settings.enabled ? '更改每日清理规则？' : '开启训练图片自动清理？',
      content: `保存 24 小时后首次运行，之后每天永久删除超过 ${keepDays} 天且符合条件的 JPG。当前预览有 ${preview.eligible_frames} 张，实际数量以运行时为准。删除后需从原片重新抽帧才能查看。原片、标注、特征和模型权重都会保留。`,
      okText: settings.enabled ? '确认更改' : '确认开启',
      danger: true,
      onOk: async () => {
        if (serial.current === scanId) await request('save', true)
      },
    })
  }

  const canScan = settings?.available && !settings.running
  return (
    <section className="card tw:tabular-nums" aria-label="训练图片自动清理">
      <div className="card-head">
        <div className="card-title">
          <HardDrive aria-hidden className="ic" />
          训练图片自动清理
          {settings && <span className={settings.enabled ? 'tag green' : 'tag gray'}>
            {settings.enabled ? `每日清理 · 保留 ${settings.keep_days} 天` : '已关闭'}
          </span>}
        </div>
        <div className="pg-tools">
          {settings?.enabled && (
            <button type="button" className="pill" disabled={pending === 'save'}
              onClick={() => request('save', false)}>关闭自动清理</button>
          )}
          <button type="button" className="icobtn" aria-label="重新读取清理设置"
            title="重新读取清理设置" disabled={!!pending} onClick={() => request('read')}>
            <RefreshCw aria-hidden size={16} />
          </button>
        </div>
      </div>
      {error && <div role="alert" className="studio-retry">
        {error}
        <button type="button" className="pill sm" onClick={() => request('read')}>重新读取</button>
      </div>}
      {pending === 'read' && <div className="card-sub" role="status">正在读取清理设置…</div>}
      {settings && <>
        <p className="tw:text-secondary tw:text-[13px]">
          只清理已提取特征、能找到本地同名原片的过期 JPG。保留人工标注和受保护片段的图片，原片、特征和模型权重不受影响。
        </p>
        {!settings.available && <p className="tw:mt-3 tw:text-muted" role="status">
          当前设备没有可用的训练目录。请在存放训练图片的设备上操作，或检查训练目录配置。
        </p>}
        {settings.running && <p className="tw:mt-3 tw:text-accent" role="status">
          正在检查或清理训练图片，请稍后刷新查看结果。
        </p>}
        {canScan && <>
          <div className="tw:mt-4 tw:flex tw:flex-wrap tw:items-center tw:gap-3">
            <label className="tw:flex tw:items-center tw:gap-2 tw:max-sm:w-full">
              保留天数
              <input type="number" min="7" max="3650" step="1" inputMode="numeric" value={days}
                className="inp tw:w-26 tw:max-sm:flex-1 tw:max-sm:min-h-10"
                disabled={!!pending} aria-invalid={!valid} aria-describedby="pose-cleanup-help"
                onChange={e => { setDays(e.target.value); setPreview(undefined) }} />
              天
            </label>
            <button type="button" className="pill tw:max-sm:min-h-10" disabled={!valid || !!pending}
              onClick={() => request('scan')}>{pending === 'scan' ? '正在统计…' : '预览清理范围'}</button>
            {changed && <button type="button" className="pill primary tw:max-sm:min-h-10"
              disabled={!valid || !preview || !!pending} onClick={confirmEnable}>
              {pending === 'save' ? '保存中…' : settings.enabled ? '保存新规则' : '开启每日清理'}
            </button>}
          </div>
          <p id="pose-cleanup-help" className={valid ? 'card-sub tw:mt-2' : 'tw:mt-2 tw:text-error'}>
            {valid ? '可设置 7 至 3650 天。请先预览再确认，预览有效期为 15 分钟，不会删除图片。' : '请输入 7 至 3650 之间的整数。'}
          </p>
          <div aria-live="polite">
            {preview && <div className="tw:mt-4 tw:rounded-control tw:bg-soft tw:p-4 tw:text-secondary">
              <strong className="tw:text-ink">
                {preview.eligible_frames > 0
                  ? `预计可释放 ${space(preview.eligible_bytes)}，共 ${preview.eligible_clips} 个片段、${preview.eligible_frames} 张图片`
                  : '目前没有符合清理条件的图片'}
              </strong>
              <p className="card-sub">受保护 {preview.protected_clips} 片 · 缺少原片 {preview.missing_source_clips} 片 · 未到期 {preview.recent_clips} 片</p>
            </div>}
          </div>
        </>}
        {settings.enabled && settings.next_run && !settings.running && <p className="card-sub tw:mt-4">
          下次运行 {new Date(settings.next_run).toLocaleString('zh-CN')}
        </p>}
        {settings.last_run && <p className="card-sub tw:mt-4">
          上次运行 {new Date(settings.last_run).toLocaleString('zh-CN')}
          {settings.last_result && ` · 删除 ${settings.last_result.deleted_frames} 张 · 释放 ${space(settings.last_result.deleted_bytes)}`}
        </p>}
        {settings.last_error && <p className="tw:mt-2 tw:text-error tw:break-all" role="alert">
          上次清理未完成，{settings.last_error}
        </p>}
      </>}
    </section>
  )
}
