import { useEffect, useMemo, useState } from 'react'
import { createRoot } from 'react-dom/client'
import * as AlertDialog from '@radix-ui/react-alert-dialog'
import * as Dialog from '@radix-ui/react-dialog'
import { Command } from 'cmdk'
import { Toaster, toast } from 'sonner'
import {
  AlertTriangle,
  CheckCircle2,
  CornerDownLeft,
  Info,
  Loader2,
  Search,
  XCircle,
} from 'lucide-react'

export type ConfirmOptions = {
  title?: string
  content?: string
  html?: string
  okText?: string
  cancelText?: string
  danger?: boolean
  hideCancel?: boolean
  onOk?: () => void | Promise<unknown>
}

export type CmdkItem = {
  group: string
  key: string
  icon?: string
  label: string
  desc?: string
}

export type CmdkSyncState = {
  open: boolean
  items: CmdkItem[]
  onPick?: (item: CmdkItem) => void
  onClose?: () => void
}

type OverlayHandlers = {
  confirm: (opts: ConfirmOptions) => void
  syncCmdk: (state: CmdkSyncState) => void
}

let activeHandlers: OverlayHandlers | null = null
let pendingConfirm: ConfirmOptions | null = null
let pendingCmdk: CmdkSyncState | null = null

function useThemeName(): 'light' | 'dark' {
  const read = () =>
    document.documentElement.getAttribute('data-theme') === 'dark' ? 'dark' : 'light'
  const [theme, setTheme] = useState<'light' | 'dark'>(read)

  useEffect(() => {
    const obs = new MutationObserver(() => setTheme(read()))
    obs.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['data-theme'],
    })
    return () => obs.disconnect()
  }, [])
  return theme
}

function useIsMobile() {
  const [mobile, setMobile] = useState(() => window.matchMedia('(max-width:760px)').matches)
  useEffect(() => {
    const mq = window.matchMedia('(max-width:760px)')
    const onChange = () => setMobile(mq.matches)
    mq.addEventListener('change', onChange)
    return () => mq.removeEventListener('change', onChange)
  }, [])
  return mobile
}

function GlobalOverlays() {
  const theme = useThemeName()
  const mobile = useIsMobile()

  const [confirmState, setConfirmState] = useState<ConfirmOptions | null>(null)
  const [confirmOpen, setConfirmOpen] = useState(false)
  const [confirmBusy, setConfirmBusy] = useState(false)

  const [cmdk, setCmdk] = useState<CmdkSyncState>({ open: false, items: [] })
  const [query, setQuery] = useState('')

  useEffect(() => {
    activeHandlers = {
      confirm: (opts) => {
        setConfirmState(opts || {})
        setConfirmBusy(false)
        setConfirmOpen(true)
      },
      syncCmdk: (state) => {
        setCmdk((prev) => {
          if (state.open && !prev.open) {
            setQuery('')
          }
          return state
        })
      },
    }
    if (pendingConfirm) {
      activeHandlers.confirm(pendingConfirm)
      pendingConfirm = null
    }
    if (pendingCmdk) {
      activeHandlers.syncCmdk(pendingCmdk)
      pendingCmdk = null
    }
    return () => {
      activeHandlers = null
    }
  }, [])

  const groupedCmdk = useMemo(() => {
    const order: string[] = []
    const map: Record<string, CmdkItem[]> = {}
    for (const item of cmdk.items || []) {
      const g = item.group || '全部'
      if (!map[g]) {
        map[g] = []
        order.push(g)
      }
      map[g].push(item)
    }
    return order.map((label) => ({ label, items: map[label] }))
  }, [cmdk.items])

  async function handleConfirmOk() {
    if (!confirmState || confirmBusy) return
    if (!confirmState.onOk) {
      setConfirmOpen(false)
      return
    }
    setConfirmBusy(true)
    try {
      await confirmState.onOk()
      setConfirmOpen(false)
    } catch {
      // 错误提示交由业务层或 Axios 拦截器统一呈现，保持弹窗以便重试或取消
    } finally {
      setConfirmBusy(false)
    }
  }

  return (
    <>
      <Toaster
        theme={theme}
        position={mobile ? 'top-center' : 'bottom-right'}
        offset={mobile ? 64 : 18}
        gap={8}
        visibleToasts={4}
        closeButton
        toastOptions={{
          className: 'rx-toast',
          descriptionClassName: 'rx-toast-desc',
        }}
        icons={{
          success: <CheckCircle2 size={16} className="rx-toast-ic is-success" />,
          error: <XCircle size={16} className="rx-toast-ic is-error" />,
          warning: <AlertTriangle size={16} className="rx-toast-ic is-warning" />,
          info: <Info size={16} className="rx-toast-ic is-info" />,
        }}
      />

      <AlertDialog.Root
        open={confirmOpen}
        onOpenChange={(open) => {
          if (!open && confirmBusy) return
          setConfirmOpen(open)
        }}
      >
        <AlertDialog.Portal>
          <AlertDialog.Overlay className="rx-overlay" />
          <AlertDialog.Content className="rx-alert-content">
            {confirmState?.html ? (
              <>
                <AlertDialog.Title className="rx-sr-only">
                  {confirmState.title || '确认操作'}
                </AlertDialog.Title>
                <div
                  className="rx-alert-html"
                  dangerouslySetInnerHTML={{ __html: confirmState.html }}
                />
              </>
            ) : (
              <>
                <div className="rx-alert-head">
                  {confirmState?.danger ? (
                    <span className="rx-alert-badge is-danger" aria-hidden="true">
                      <AlertTriangle size={17} strokeWidth={2} />
                    </span>
                  ) : null}
                  <div className="rx-alert-copy">
                    <AlertDialog.Title className="rx-alert-title">
                      {confirmState?.title || '确认操作'}
                    </AlertDialog.Title>
                    {confirmState?.content ? (
                      <AlertDialog.Description className="rx-alert-desc">
                        {confirmState.content}
                      </AlertDialog.Description>
                    ) : null}
                  </div>
                </div>
              </>
            )}

            <div className="rx-alert-foot">
              {!confirmState?.hideCancel ? (
                <AlertDialog.Cancel asChild>
                  <button type="button" className="pill" disabled={confirmBusy}>
                    {confirmState?.cancelText || '取消'}
                  </button>
                </AlertDialog.Cancel>
              ) : null}
              <button
                type="button"
                className={`pill ${confirmState?.danger ? 'danger-solid' : 'primary'}`}
                disabled={confirmBusy}
                onClick={handleConfirmOk}
              >
                {confirmBusy ? <Loader2 size={14} className="spin" /> : null}
                {confirmState?.okText || '确定'}
              </button>
            </div>
          </AlertDialog.Content>
        </AlertDialog.Portal>
      </AlertDialog.Root>

      <Dialog.Root
        open={cmdk.open}
        onOpenChange={(open) => {
          if (!open) {
            cmdk.onClose?.()
          }
        }}
      >
        <Dialog.Portal>
          <Dialog.Overlay className="rx-overlay rx-cmdk-overlay" />
          <Dialog.Content className="rx-cmdk-dialog" aria-describedby={undefined}>
            <Dialog.Title className="rx-sr-only">全局搜索</Dialog.Title>
            <Command
              className="rx-cmdk"
              loop
              filter={(value, search) => {
                const q = search.trim().toLowerCase()
                if (!q) return 1
                const v = value.toLowerCase()
                if (v.includes(q)) return v.startsWith(q) ? 1 : 0.75
                return 0
              }}
            >
              <div className="rx-cmdk-head">
                <Search size={16} className="rx-cmdk-search-ic" />
                <Command.Input
                  className="cmdk-input rx-cmdk-input"
                  value={query}
                  onValueChange={setQuery}
                  placeholder="搜索页面、直播任务、设置项或操作…"
                  autoFocus
                />
                <kbd className="rx-kbd">ESC</kbd>
              </div>
              <Command.List className="rx-cmdk-list">
                <Command.Empty className="rx-cmdk-empty">没有匹配的结果</Command.Empty>
                {groupedCmdk.map((grp) => (
                  <Command.Group key={grp.label} heading={grp.label} className="rx-cmdk-group">
                    {grp.items.map((item) => (
                      <Command.Item
                        key={item.key}
                        value={`${item.label} ${item.desc || ''} ${item.group}`}
                        className="rx-cmdk-item"
                        onSelect={() => {
                          cmdk.onPick?.(item)
                        }}
                      >
                        {item.icon ? (
                          <svg className="ic rx-cmdk-item-ic" aria-hidden="true">
                            <use href={`#${item.icon}`} />
                          </svg>
                        ) : null}
                        <span className="rx-cmdk-label">{item.label}</span>
                        {item.desc ? <span className="rx-cmdk-desc">{item.desc}</span> : null}
                        <CornerDownLeft size={13} className="rx-cmdk-enter" aria-hidden="true" />
                      </Command.Item>
                    ))}
                  </Command.Group>
                ))}
              </Command.List>
              <div className="rx-cmdk-foot">
                <span>
                  <kbd className="rx-kbd">↑</kbd>
                  <kbd className="rx-kbd">↓</kbd> 选择
                </span>
                <span>
                  <kbd className="rx-kbd">↵</kbd> 执行
                </span>
                <span>
                  <kbd className="rx-kbd">ESC</kbd> 关闭
                </span>
              </div>
            </Command>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
    </>
  )
}

let mounted = false

/**
 * 在 body 挂载全局统一弹层根节点，并接管 window.uiToast / uiNotify / uiConfirm 与命令面板。
 */
export function mountGlobalOverlays() {
  if (mounted) return
  mounted = true

  let host = document.getElementById('ux-overlay-root')
  if (!host) {
    host = document.createElement('div')
    host.id = 'ux-overlay-root'
    document.body.appendChild(host)
  }
  createRoot(host).render(<GlobalOverlays />)

  const showToast = (type: string, text: string) => {
    const msg = String(text || '')
    if (!msg) return
    const dur = type === 'error' ? 4200 : 2800
    if (type === 'success') toast.success(msg, { duration: dur })
    else if (type === 'error') toast.error(msg, { duration: dur })
    else if (type === 'warning') toast.warning(msg, { duration: dur })
    else toast.info(msg, { duration: dur })
  }

  const showNotify = (
    level: string,
    opts?: { title?: string; content?: string; duration?: number },
  ) => {
    const o = opts || {}
    const title = String(o.title || '')
    const description = o.content ? String(o.content) : undefined
    const duration = o.duration === 0 ? Infinity : o.duration || 4500
    const common = { description, duration, closeButton: true }
    if (level === 'success') toast.success(title, common)
    else if (level === 'error') toast.error(title, common)
    else if (level === 'warning') toast.warning(title, common)
    else toast.info(title, common)
  }

  const showConfirm = (opts: ConfirmOptions) => {
    if (activeHandlers) {
      activeHandlers.confirm(opts)
    } else {
      pendingConfirm = opts
    }
  }

  const syncCmdk = (state: CmdkSyncState) => {
    if (activeHandlers) {
      activeHandlers.syncCmdk(state)
    } else {
      pendingCmdk = state
    }
  }

  Object.assign(window, {
    uiToast: showToast,
    uiNotify: showNotify,
    uiConfirm: showConfirm,
    UploaderOverlays: {
      confirm: showConfirm,
      syncCmdk,
      toast: showToast,
      notify: showNotify,
    },
  })
}
