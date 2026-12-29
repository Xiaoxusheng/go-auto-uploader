import { useCallback, useEffect, useMemo, useState } from 'react'
import * as AlertDialog from '@radix-ui/react-alert-dialog'
import * as Dialog from '@radix-ui/react-dialog'
import * as Tabs from '@radix-ui/react-tabs'
import {
  Check,
  Code2,
  Copy,
  History,
  KeyRound,
  Loader2,
  Plus,
  RefreshCw,
  RotateCcw,
  Search,
  ShieldAlert,
  Trash2,
  X,
} from 'lucide-react'
import { RadixSelect, RadixSwitch } from './radix-controls'

type AxiosLike = {
  get: (url: string, cfg?: Record<string, unknown>) => Promise<{ data?: unknown }>
  post: (url: string, data?: unknown, cfg?: Record<string, unknown>) => Promise<{ data?: unknown }>
  put: (url: string, data?: unknown) => Promise<{ data?: unknown }>
  patch: (url: string, data?: unknown) => Promise<{ data?: unknown }>
  delete: (url: string) => Promise<{ data?: unknown }>
}

type AIConfig = {
  mcp_enable: boolean
  rest_enable: boolean
  enable_bpublish: boolean
  confirm_ttl_seconds: number
  audit_retention_days: number
  key_count?: number
  action_count?: number
}

type AIKey = {
  id: string
  name: string
  key_prefix: string
  scope: 'read' | 'operate' | 'admin'
  require_confirm_for_destructive: boolean
  rate_limit_per_min: number
  enabled: boolean
  created_at: string
  expires_at?: string
  last_used_at?: string
}

type AIAction = {
  name: string
  domain: string
  title: string
  description: string
  scope: 'read' | 'operate' | 'admin'
  risk: 'read' | 'write' | 'destructive'
  input_schema?: Record<string, unknown>
  optional_feature?: string
}

type AuditEntry = {
  id: string
  time: string
  source: string
  key_id: string
  key_name: string
  scope: string
  action: string
  dry_run?: boolean
  ok: boolean
  error_code?: string
  summary?: string
  args_brief?: string
  duration_ms: number
  undoable?: boolean
}

type UndoSnapshot = {
  audit_id: string
  time: string
  action: string
  summary: string
  kind: string
}

export type AIPanelState = {
  active: boolean
  dark: boolean
}

declare global {
  interface Window {
    __uploaderApi?: AxiosLike
    uiToast?: (type: string, text: string) => void
  }
}

const DOMAIN_LABELS: Record<string, string> = {
  system: '系统与状态',
  upload: '上传队列',
  recorder: '内置录制',
  files: '录制文件',
  highlight: '高光分析',
  pose: '姿态训练',
  external: '外部引擎',
  audit: '审计与撤销',
  bilibili: 'B站投稿',
}

const SCOPE_LABELS: Record<string, string> = {
  read: '只读',
  operate: '日常操作',
  admin: '完全管理',
}

const RISK_LABELS: Record<string, string> = {
  read: '只读',
  write: '变更',
  destructive: '高危',
}

function fmtShortTime(iso?: string): string {
  if (!iso) return '从未'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso.slice(0, 16).replace('T', ' ')
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`
}

async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    try {
      const ta = document.createElement('textarea')
      ta.value = text
      ta.style.position = 'fixed'
      ta.style.opacity = '0'
      document.body.appendChild(ta)
      ta.select()
      const ok = document.execCommand('copy')
      ta.remove()
      return ok
    } catch {
      return false
    }
  }
}

/**
 * 获取管理端 REST 请求（复用 Vue Axios 加密信封），若尚未挂接则退回标准 fetch。
 */
async function mgmtRequest<T>(
  method: 'get' | 'post' | 'put' | 'patch' | 'delete',
  path: string,
  body?: unknown,
): Promise<T> {
  const api = window.__uploaderApi
  if (api) {
    const res =
      method === 'get' || method === 'delete'
        ? await api[method](path)
        : await api[method](path, body)
    return (res?.data ?? res) as T
  }
  const token = localStorage.getItem('upload_system_token') || ''
  const resp = await fetch(`/api/v1${path}`, {
    method: method.toUpperCase(),
    headers: {
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
    },
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  const json = await resp.json()
  if (!resp.ok || (json.code && json.code !== 200)) {
    throw new Error(json.message || `HTTP ${resp.status}`)
  }
  return (json.data ?? json) as T
}

async function plainAIRequest<T>(
  method: 'GET' | 'POST',
  path: string,
  body?: unknown,
  extraHeaders?: Record<string, string>,
): Promise<T> {
  const token = localStorage.getItem('upload_system_token') || ''
  const resp = await fetch(path, {
    method,
    headers: {
      ...(token ? { Authorization: `Bearer ${token}` } : {}),
      ...(body !== undefined ? { 'Content-Type': 'application/json' } : {}),
      ...(extraHeaders || {}),
    },
    body: body !== undefined ? JSON.stringify(body) : undefined,
  })
  const json = await resp.json()
  if (!resp.ok || json.ok === false) {
    throw new Error(json.message || `HTTP ${resp.status}`)
  }
  return json as T
}

export function AIPanel({ state }: { state: AIPanelState }) {
  const [tab, setTab] = useState<'keys' | 'actions' | 'audit'>('keys')
  const [snippetTab, setSnippetTab] = useState<'mcp' | 'ucli' | 'rest'>('mcp')
  const [copiedId, setCopiedId] = useState('')

  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  const [savedCfg, setSavedCfg] = useState<AIConfig | null>(null)
  const [cfg, setCfg] = useState<AIConfig>({
    mcp_enable: true,
    rest_enable: true,
    enable_bpublish: false,
    confirm_ttl_seconds: 180,
    audit_retention_days: 30,
  })
  const [savingCfg, setSavingCfg] = useState(false)

  const [keys, setKeys] = useState<AIKey[]>([])
  const [keyBusyId, setKeyBusyId] = useState('')
  const [newKeyDialog, setNewKeyDialog] = useState(false)
  const [creatingKey, setCreatingKey] = useState(false)
  const [newKeyName, setNewKeyName] = useState('')
  const [newKeyScope, setNewKeyScope] = useState<'read' | 'operate' | 'admin'>('operate')
  const [newKeyConfirm, setNewKeyConfirm] = useState(true)
  const [newKeyRate, setNewKeyRate] = useState(120)
  const [createdSecret, setCreatedSecret] = useState<{ name: string; secret: string } | null>(null)
  const [revokeTarget, setRevokeTarget] = useState<AIKey | null>(null)
  const [revoking, setRevoking] = useState(false)

  const [actions, setActions] = useState<AIAction[]>([])
  const [actionsLoading, setActionsLoading] = useState(false)
  const [actionQuery, setActionQuery] = useState('')
  const [actionDomain, setActionDomain] = useState('all')
  const [actionRisk, setActionRisk] = useState<'all' | 'read' | 'write' | 'destructive'>('all')
  const [schemaAction, setSchemaAction] = useState<AIAction | null>(null)

  const [auditEntries, setAuditEntries] = useState<AuditEntry[]>([])
  const [undoSnapshots, setUndoSnapshots] = useState<UndoSnapshot[]>([])
  const [auditLoading, setAuditLoading] = useState(false)
  const [undoConfirmOpen, setUndoConfirmOpen] = useState(false)
  const [undoing, setUndoing] = useState(false)

  const origin = typeof window !== 'undefined' ? window.location.origin : 'http://127.0.0.1:8080'

  const cfgDirty = useMemo(() => {
    if (!savedCfg) return false
    return (
      cfg.mcp_enable !== savedCfg.mcp_enable ||
      cfg.rest_enable !== savedCfg.rest_enable ||
      cfg.enable_bpublish !== savedCfg.enable_bpublish ||
      Number(cfg.confirm_ttl_seconds) !== Number(savedCfg.confirm_ttl_seconds) ||
      Number(cfg.audit_retention_days) !== Number(savedCfg.audit_retention_days)
    )
  }, [cfg, savedCfg])

  const loadCore = useCallback(async () => {
    setLoading(true)
    setError('')
    try {
      const [c, k] = await Promise.all([
        mgmtRequest<AIConfig>('get', '/ai/config'),
        mgmtRequest<AIKey[]>('get', '/ai/keys'),
      ])
      const normalized: AIConfig = {
        mcp_enable: c?.mcp_enable !== false,
        rest_enable: c?.rest_enable !== false,
        enable_bpublish: Boolean(c?.enable_bpublish),
        confirm_ttl_seconds: Number(c?.confirm_ttl_seconds) || 180,
        audit_retention_days: Number(c?.audit_retention_days) || 30,
        key_count: c?.key_count,
        action_count: c?.action_count,
      }
      setSavedCfg(normalized)
      setCfg(normalized)
      setKeys(Array.isArray(k) ? k : [])
    } catch (e) {
      setError(e instanceof Error ? e.message : '读取 AI 接口配置失败')
    } finally {
      setLoading(false)
    }
  }, [])

  const loadActions = useCallback(async () => {
    setActionsLoading(true)
    try {
      const res = await plainAIRequest<{ actions?: AIAction[] }>('GET', '/api/v1/ai/actions')
      setActions(Array.isArray(res?.actions) ? res.actions : [])
    } catch {
      // REST 端点关闭时静默置空，由提示文案引导
      setActions([])
    } finally {
      setActionsLoading(false)
    }
  }, [])

  const loadAudit = useCallback(async () => {
    setAuditLoading(true)
    try {
      const res = await mgmtRequest<{ entries?: AuditEntry[]; undo_snapshots?: UndoSnapshot[] }>(
        'get',
        '/ai/audit?limit=80',
      )
      setAuditEntries(Array.isArray(res?.entries) ? res.entries : [])
      setUndoSnapshots(Array.isArray(res?.undo_snapshots) ? res.undo_snapshots : [])
    } catch {
      setAuditEntries([])
      setUndoSnapshots([])
    } finally {
      setAuditLoading(false)
    }
  }, [])

  useEffect(() => {
    if (!state.active) return
    void loadCore()
    void loadActions()
    void loadAudit()
  }, [state.active, loadCore, loadActions, loadAudit])

  async function handleCopy(id: string, text: string, msg: string) {
    const ok = await copyText(text)
    if (ok) {
      setCopiedId(id)
      window.uiToast?.('success', msg)
      window.setTimeout(() => setCopiedId((cur) => (cur === id ? '' : cur)), 1800)
    } else {
      window.uiToast?.('error', '复制失败，请手动选中复制')
    }
  }

  async function saveConfig() {
    setSavingCfg(true)
    try {
      const updated = await mgmtRequest<AIConfig>('put', '/ai/config', {
        mcp_enable: cfg.mcp_enable,
        rest_enable: cfg.rest_enable,
        enable_bpublish: cfg.enable_bpublish,
        confirm_ttl_seconds: Math.max(30, Number(cfg.confirm_ttl_seconds) || 180),
        audit_retention_days: Math.max(1, Number(cfg.audit_retention_days) || 30),
      })
      const normalized: AIConfig = {
        mcp_enable: updated?.mcp_enable !== false,
        rest_enable: updated?.rest_enable !== false,
        enable_bpublish: Boolean(updated?.enable_bpublish),
        confirm_ttl_seconds: Number(updated?.confirm_ttl_seconds) || 180,
        audit_retention_days: Number(updated?.audit_retention_days) || 30,
        action_count: updated?.action_count,
      }
      setSavedCfg(normalized)
      setCfg(normalized)
      window.uiToast?.('success', 'AI 接入策略已保存')
      void loadActions()
    } catch (e) {
      window.uiToast?.('error', e instanceof Error ? e.message : '保存失败')
    } finally {
      setSavingCfg(false)
    }
  }

  async function createKey() {
    const name = newKeyName.trim()
    if (!name) {
      window.uiToast?.('warning', '请先填写密钥名称')
      return
    }
    setCreatingKey(true)
    try {
      const out = await mgmtRequest<{ key: AIKey; plaintext_key: string }>('post', '/ai/keys', {
        name,
        scope: newKeyScope,
        require_confirm_for_destructive: newKeyConfirm,
        rate_limit_per_min: Math.max(10, Number(newKeyRate) || 120),
      })
      if (out?.key) {
        setKeys((prev) => [out.key, ...prev])
      }
      if (out?.plaintext_key) {
        setCreatedSecret({ name: out.key?.name || name, secret: out.plaintext_key })
      }
      setNewKeyDialog(false)
      setNewKeyName('')
      setNewKeyScope('operate')
      setNewKeyConfirm(true)
      setNewKeyRate(120)
      window.uiToast?.('success', '已创建 AI 密钥，请立即复制保存')
    } catch (e) {
      window.uiToast?.('error', e instanceof Error ? e.message : '创建密钥失败')
    } finally {
      setCreatingKey(false)
    }
  }

  async function patchKey(
    key: AIKey,
    patch: Partial<Pick<AIKey, 'enabled' | 'require_confirm_for_destructive'>>,
    successMsg: string,
  ) {
    setKeyBusyId(key.id)
    try {
      const updated = await mgmtRequest<AIKey>('patch', `/ai/keys/${encodeURIComponent(key.id)}`, patch)
      setKeys((prev) => prev.map((k) => (k.id === key.id ? { ...k, ...updated } : k)))
      window.uiToast?.('success', successMsg)
    } catch (e) {
      window.uiToast?.('error', e instanceof Error ? e.message : '更新密钥失败')
    } finally {
      setKeyBusyId('')
    }
  }

  async function confirmRevokeKey() {
    if (!revokeTarget) return
    setRevoking(true)
    try {
      await mgmtRequest('delete', `/ai/keys/${encodeURIComponent(revokeTarget.id)}`)
      setKeys((prev) => prev.filter((k) => k.id !== revokeTarget.id))
      window.uiToast?.('success', `已吊销密钥「${revokeTarget.name}」`)
      setRevokeTarget(null)
    } catch (e) {
      window.uiToast?.('error', e instanceof Error ? e.message : '吊销失败')
    } finally {
      setRevoking(false)
    }
  }

  async function runUndoLastWrite() {
    setUndoing(true)
    try {
      const res = await plainAIRequest<{ summary?: string }>(
        'POST',
        '/api/v1/ai/actions/ai_undo_last_write',
        {},
        { 'X-Skip-Confirm': 'true' },
      )
      window.uiToast?.('success', res?.summary || '已撤销最近一次写操作')
      setUndoConfirmOpen(false)
      void loadAudit()
    } catch (e) {
      window.uiToast?.('error', e instanceof Error ? e.message : '撤销失败')
    } finally {
      setUndoing(false)
    }
  }

  const domainOptions = useMemo(() => {
    const set = new Set<string>()
    for (const a of actions) {
      if (a.domain) set.add(a.domain)
    }
    return [
      { value: 'all', label: '全部分类' },
      ...Array.from(set).map((d) => ({ value: d, label: DOMAIN_LABELS[d] || d })),
    ]
  }, [actions])

  const filteredActions = useMemo(() => {
    const q = actionQuery.trim().toLowerCase()
    return actions.filter((a) => {
      if (actionDomain !== 'all' && a.domain !== actionDomain) return false
      if (actionRisk !== 'all' && a.risk !== actionRisk) return false
      if (!q) return true
      return (
        a.name.toLowerCase().includes(q) ||
        (a.title || '').toLowerCase().includes(q) ||
        (a.description || '').toLowerCase().includes(q)
      )
    })
  }, [actions, actionQuery, actionDomain, actionRisk])

  const mcpSnippet = useMemo(
    () =>
      JSON.stringify(
        {
          mcpServers: {
            uploader: {
              url: `${origin}/mcp`,
              headers: {
                Authorization: 'Bearer <YOUR_AI_KEY>',
              },
            },
          },
        },
        null,
        2,
      ),
    [origin],
  )

  const ucliSnippet = useMemo(
    () =>
      JSON.stringify(
        {
          mcpServers: {
            uploader: {
              command: 'ucli',
              args: ['-s', origin, 'mcp'],
              env: {
                UPLOADER_AI_KEY: '<YOUR_AI_KEY>',
              },
            },
          },
        },
        null,
        2,
      ),
    [origin],
  )

  const restSnippet = useMemo(
    () =>
      `# 拉取 OpenAPI 3.1 描述\ncurl -H "Authorization: Bearer <YOUR_AI_KEY>" \\\n  ${origin}/api/v1/ai/openapi.json\n\n# 执行动作（示例：查询系统总览）\ncurl -X POST -H "Authorization: Bearer <YOUR_AI_KEY>" \\\n  -H "Content-Type: application/json" -d '{}' \\\n  ${origin}/api/v1/ai/actions/system_get_status`,
    [origin],
  )

  const currentSnippet =
    snippetTab === 'mcp' ? mcpSnippet : snippetTab === 'ucli' ? ucliSnippet : restSnippet

  const latestUndo = undoSnapshots[0]
  const enabledKeyCount = keys.filter((k) => k.enabled).length

  useEffect(() => {
    if (!state.active) return
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 's') {
        e.preventDefault()
        if (cfgDirty && !savingCfg) {
          void saveConfig()
        }
      }
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [state.active, cfgDirty, savingCfg, cfg, savedCfg])

  return (
    <div className="ai-wrap">
      <div className="pg-head">
        <div>
          <h1>AI 接口与密钥</h1>
          <div className="sub">
            通过标准 MCP 与 OpenAPI 接口，将录制、上传、高光与设置能力安全开放给外部 AI 客户端
          </div>
        </div>
        <div className="pg-tools">
          <span className={`ai-status-pill ${cfg.mcp_enable ? 'is-on' : ''}`}>
            <i />
            MCP {cfg.mcp_enable ? '已启用' : '已停用'}
          </span>
          <span className={`ai-status-pill ${cfg.rest_enable ? 'is-on' : ''}`}>
            <i />
            REST {cfg.rest_enable ? '已启用' : '已停用'}
          </span>
          <button
            type="button"
            className="pill sm"
            disabled={loading}
            onClick={() => {
              void loadCore()
              void loadActions()
              void loadAudit()
            }}
          >
            <RefreshCw size={14} className={loading ? 'spin' : ''} />
            刷新
          </button>
        </div>
      </div>

      {error ? (
        <div className="ai-error-bar" role="alert">
          <span>读取 AI 接口数据失败：{error}</span>
          <button type="button" className="linkish" onClick={() => void loadCore()}>
            重试
          </button>
        </div>
      ) : null}

      <div className="ai-layout">
        {/* 左栏：接入开关 + 快速接入片段（延续 引擎凭证 / 设置 页的左右双栏节奏） */}
        <aside className="ai-side">
          <div className="card ai-policy-card">
            <div className="ai-card-head">
              <h2>接入开关</h2>
              <span className="ai-meta-num">
                {enabledKeyCount} / {keys.length} 密钥启用
              </span>
            </div>

            <div className="ai-switch-list">
              <div className="ai-switch-row">
                <div>
                  <div className="ai-row-title">MCP 协议服务</div>
                  <div className="ai-row-desc">Streamable HTTP · POST /mcp</div>
                </div>
                <RadixSwitch
                  checked={cfg.mcp_enable}
                  ariaLabel="开关 MCP 协议服务"
                  onChange={(v) => setCfg((prev) => ({ ...prev, mcp_enable: v }))}
                />
              </div>

              <div className="ai-switch-row">
                <div>
                  <div className="ai-row-title">OpenAPI REST</div>
                  <div className="ai-row-desc">/api/v1/ai/actions 与 openapi.json</div>
                </div>
                <RadixSwitch
                  checked={cfg.rest_enable}
                  ariaLabel="开关 OpenAPI REST 接口"
                  onChange={(v) => setCfg((prev) => ({ ...prev, rest_enable: v }))}
                />
              </div>

              <div className="ai-switch-row">
                <div>
                  <div className="ai-row-title">B 站手动投稿动作</div>
                  <div className="ai-row-desc">默认关闭，按需开启 bili_publish_*</div>
                </div>
                <RadixSwitch
                  checked={cfg.enable_bpublish}
                  ariaLabel="允许 B 站手动投稿动作"
                  onChange={(v) => setCfg((prev) => ({ ...prev, enable_bpublish: v }))}
                />
              </div>
            </div>

            <div className="ai-num-grid">
              <label className="ai-field">
                <span>确认口令有效期 (秒)</span>
                <input
                  type="number"
                  min={30}
                  max={3600}
                  className="inp num-inp"
                  value={cfg.confirm_ttl_seconds}
                  onChange={(e) =>
                    setCfg((prev) => ({
                      ...prev,
                      confirm_ttl_seconds: Number(e.target.value) || 0,
                    }))
                  }
                />
              </label>
              <label className="ai-field">
                <span>审计保留天数</span>
                <input
                  type="number"
                  min={1}
                  max={365}
                  className="inp num-inp"
                  value={cfg.audit_retention_days}
                  onChange={(e) =>
                    setCfg((prev) => ({
                      ...prev,
                      audit_retention_days: Number(e.target.value) || 0,
                    }))
                  }
                />
              </label>
            </div>

            <div className="ai-policy-foot">
              <button
                type="button"
                className="linkish"
                disabled={!cfgDirty || savingCfg}
                onClick={() => savedCfg && setCfg(savedCfg)}
              >
                撤销改动
              </button>
              <button
                type="button"
                className={`pill sm ${cfgDirty ? 'primary' : ''}`}
                disabled={!cfgDirty || savingCfg}
                onClick={() => void saveConfig()}
              >
                {savingCfg ? <Loader2 size={13} className="spin" /> : null}
                保存策略
              </button>
            </div>
          </div>

          <div className="card ai-snippet-card">
            <div className="ai-card-head">
              <h2>客户端接入配置</h2>
              <button
                type="button"
                className="pill xs"
                onClick={() => void handleCopy('snippet', currentSnippet, '已复制接入配置')}
              >
                {copiedId === 'snippet' ? <Check size={12} className="rx-check-pop" /> : <Copy size={12} />}
                {copiedId === 'snippet' ? '已复制' : '复制'}
              </button>
            </div>
            <Tabs.Root
              value={snippetTab}
              onValueChange={(v) => setSnippetTab(v as 'mcp' | 'ucli' | 'rest')}
            >
              <Tabs.List className="rx-tabs-list is-compact" aria-label="接入方式">
                <Tabs.Trigger value="mcp" className="rx-tabs-trigger">
                  MCP HTTP
                </Tabs.Trigger>
                <Tabs.Trigger value="ucli" className="rx-tabs-trigger">
                  ucli stdio
                </Tabs.Trigger>
                <Tabs.Trigger value="rest" className="rx-tabs-trigger">
                  REST
                </Tabs.Trigger>
              </Tabs.List>
            </Tabs.Root>
            <pre className="ai-code">
              <code>{currentSnippet}</code>
            </pre>
            <p className="ai-snippet-hint">
              匿名请求一律返回 401；请先在右侧创建独立密钥替换占位符。
            </p>
          </div>
        </aside>

        {/* 右栏：密钥管理 / 动作目录 / 审计与撤销 */}
        <div className="card ai-main">
          <Tabs.Root
            value={tab}
            onValueChange={(v) => setTab(v as 'keys' | 'actions' | 'audit')}
          >
            <div className="ai-main-head">
              <Tabs.List className="rx-tabs-list" aria-label="AI 接口模块">
                <Tabs.Trigger value="keys" className="rx-tabs-trigger">
                  <KeyRound size={14} />
                  API 密钥
                  <span className="rx-tab-count">{keys.length}</span>
                </Tabs.Trigger>
                <Tabs.Trigger value="actions" className="rx-tabs-trigger">
                  <Code2 size={14} />
                  动作目录
                  <span className="rx-tab-count">{actions.length || cfg.action_count || 0}</span>
                </Tabs.Trigger>
                <Tabs.Trigger value="audit" className="rx-tabs-trigger">
                  <History size={14} />
                  审计与撤销
                  <span className="rx-tab-count">{auditEntries.length}</span>
                </Tabs.Trigger>
              </Tabs.List>

              {tab === 'keys' ? (
                <button
                  type="button"
                  className="pill primary sm"
                  onClick={() => setNewKeyDialog(true)}
                >
                  <Plus size={14} />
                  创建密钥
                </button>
              ) : null}

              {tab === 'audit' ? (
                <button
                  type="button"
                  className="pill sm"
                  disabled={!latestUndo || undoing}
                  onClick={() => setUndoConfirmOpen(true)}
                >
                  <RotateCcw size={13} />
                  撤销最近一次写操作
                </button>
              ) : null}
            </div>

            {/* Tab 1: API 密钥 */}
            <Tabs.Content value="keys" className="ai-tab-body">
              {createdSecret ? (
                <div className="ai-secret-banner" role="status">
                  <div className="ai-secret-top">
                    <div>
                      <strong>密钥「{createdSecret.name}」已创建</strong>
                      <span>此明文仅展示一次，服务端仅保存 SHA-256 哈希，关闭后无法再次查看。</span>
                    </div>
                    <button
                      type="button"
                      className="icobtn"
                      aria-label="关闭密钥提示"
                      onClick={() => setCreatedSecret(null)}
                    >
                      <X size={15} />
                    </button>
                  </div>
                  <div className="ai-secret-box">
                    <code>{createdSecret.secret}</code>
                    <button
                      type="button"
                      className="pill primary sm"
                      onClick={() =>
                        void handleCopy('secret', createdSecret.secret, '已复制 API 密钥')
                      }
                    >
                      {copiedId === 'secret' ? <Check size={13} className="rx-check-pop" /> : <Copy size={13} />}
                      {copiedId === 'secret' ? '已复制' : '复制密钥'}
                    </button>
                  </div>
                </div>
              ) : null}

              {loading && keys.length === 0 ? (
                <div className="ai-empty">
                  <Loader2 size={18} className="spin" />
                  <span>正在读取密钥列表…</span>
                </div>
              ) : keys.length === 0 ? (
                <div className="ai-empty">
                  <KeyRound size={24} className="ai-empty-ic" />
                  <strong>还没有签发 AI 访问密钥</strong>
                  <p>
                    为 Claude、Cursor、Codex 或自研 Agent 创建独立 API Key，可按需限制只读或操作权限，并随时单独吊销。
                  </p>
                  <button
                    type="button"
                    className="pill primary sm"
                    onClick={() => setNewKeyDialog(true)}
                  >
                    <Plus size={14} />
                    创建第一个密钥
                  </button>
                </div>
              ) : (
                <div className="ai-table-wrap">
                  <table className="tbl ai-tbl">
                    <thead>
                      <tr>
                        <th>密钥名称</th>
                        <th>权限</th>
                        <th>限流</th>
                        <th>高危确认</th>
                        <th>启用</th>
                        <th>最近使用</th>
                        <th style={{ textAlign: 'right' }}>操作</th>
                      </tr>
                    </thead>
                    <tbody>
                      {keys.map((k) => (
                        <tr key={k.id} className={k.enabled ? '' : 'is-muted'}>
                          <td>
                            <div className="ai-key-name">{k.name}</div>
                            <div className="ai-key-prefix">{k.key_prefix}</div>
                          </td>
                          <td>
                            <span
                              className={`tag ${
                                k.scope === 'admin'
                                  ? 'orange'
                                  : k.scope === 'operate'
                                    ? 'blue'
                                    : 'gray'
                              }`}
                            >
                              {SCOPE_LABELS[k.scope] || k.scope}
                            </span>
                          </td>
                          <td className="ai-mono-cell">{k.rate_limit_per_min}/分</td>
                          <td>
                            <RadixSwitch
                              small
                              checked={k.require_confirm_for_destructive}
                              loading={keyBusyId === k.id}
                              ariaLabel={`切换 ${k.name} 高危动作二次确认`}
                              onChange={(v) =>
                                void patchKey(
                                  k,
                                  { require_confirm_for_destructive: v },
                                  v ? '已开启高危二次确认' : '已关闭该密钥高危确认',
                                )
                              }
                            />
                          </td>
                          <td>
                            <RadixSwitch
                              small
                              checked={k.enabled}
                              loading={keyBusyId === k.id}
                              ariaLabel={`切换 ${k.name} 启用状态`}
                              onChange={(v) =>
                                void patchKey(
                                  k,
                                  { enabled: v },
                                  v ? `已启用「${k.name}」` : `已暂停「${k.name}」`,
                                )
                              }
                            />
                          </td>
                          <td className="ai-time-cell">{fmtShortTime(k.last_used_at)}</td>
                          <td style={{ textAlign: 'right' }}>
                            <button
                              type="button"
                              className="icobtn ext-trash"
                              title="吊销密钥"
                              aria-label={`吊销密钥 ${k.name}`}
                              onClick={() => setRevokeTarget(k)}
                            >
                              <Trash2 size={15} />
                            </button>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </Tabs.Content>

            {/* Tab 2: 动作目录 */}
            <Tabs.Content value="actions" className="ai-tab-body">
              <div className="ai-filter-bar">
                <label className="inp-wrap ai-search">
                  <Search size={14} className="ic" />
                  <input
                    type="search"
                    className="inp"
                    placeholder="搜索动作名称或说明…"
                    value={actionQuery}
                    onChange={(e) => setActionQuery(e.target.value)}
                  />
                </label>
                <div className="xsel" style={{ minWidth: 132 }}>
                  <RadixSelect
                    value={actionDomain}
                    options={domainOptions}
                    ariaLabel="按业务分类筛选"
                    onChange={(v) => setActionDomain(String(v))}
                  />
                </div>
                <div className="tr-filter ai-risk-filter" role="group" aria-label="风险等级筛选">
                  {(
                    [
                      ['all', '全部'],
                      ['read', '只读'],
                      ['write', '变更'],
                      ['destructive', '高危'],
                    ] as const
                  ).map(([val, label]) => (
                    <button
                      key={val}
                      type="button"
                      aria-pressed={actionRisk === val}
                      onClick={() => setActionRisk(val)}
                    >
                      {label}
                    </button>
                  ))}
                </div>
              </div>

              {actionsLoading ? (
                <div className="ai-empty">
                  <Loader2 size={18} className="spin" />
                  <span>正在加载动作目录…</span>
                </div>
              ) : filteredActions.length === 0 ? (
                <div className="ai-empty">
                  <strong>{cfg.rest_enable ? '没有匹配的动作' : 'OpenAPI REST 接口已停用'}</strong>
                  <p>
                    {cfg.rest_enable
                      ? '请尝试调整筛选关键词或切换分类。'
                      : '开启左侧「OpenAPI REST」并保存后即可在此浏览全部动作 Schema。'}
                  </p>
                </div>
              ) : (
                <div className="ai-table-wrap">
                  <table className="tbl ai-tbl ai-actions-tbl">
                    <thead>
                      <tr>
                        <th>动作名称</th>
                        <th>分类</th>
                        <th>说明</th>
                        <th>权限</th>
                        <th>风险</th>
                        <th style={{ textAlign: 'right' }}>定义</th>
                      </tr>
                    </thead>
                    <tbody>
                      {filteredActions.map((a) => (
                        <tr key={a.name}>
                          <td>
                            <code className="ai-action-code">{a.name}</code>
                          </td>
                          <td>
                            <span className="ai-domain-text">
                              {DOMAIN_LABELS[a.domain] || a.domain}
                            </span>
                          </td>
                          <td className="ai-desc-cell">
                            <div className="ai-action-title">{a.title}</div>
                            <div className="ai-action-desc">{a.description}</div>
                          </td>
                          <td>
                            <span className="tag gray">{SCOPE_LABELS[a.scope] || a.scope}</span>
                          </td>
                          <td>
                            <span
                              className={`tag ${
                                a.risk === 'destructive'
                                  ? 'red'
                                  : a.risk === 'write'
                                    ? 'blue'
                                    : 'green'
                              }`}
                            >
                              {RISK_LABELS[a.risk] || a.risk}
                            </span>
                          </td>
                          <td style={{ textAlign: 'right' }}>
                            <button
                              type="button"
                              className="pill xs"
                              onClick={() => setSchemaAction(a)}
                            >
                              Schema
                            </button>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </Tabs.Content>

            {/* Tab 3: 审计与撤销 */}
            <Tabs.Content value="audit" className="ai-tab-body">
              {latestUndo ? (
                <div className="ai-undo-strip">
                  <div>
                    <span className="ai-undo-label">最近可撤销写操作</span>
                    <b>{latestUndo.action}</b>
                    <span className="ai-undo-meta">
                      {fmtShortTime(latestUndo.time)} · {latestUndo.summary || latestUndo.kind}
                    </span>
                  </div>
                  <span className="ai-undo-count">共保留 {undoSnapshots.length} 个快照</span>
                </div>
              ) : null}

              {auditLoading ? (
                <div className="ai-empty">
                  <Loader2 size={18} className="spin" />
                  <span>正在读取审计记录…</span>
                </div>
              ) : auditEntries.length === 0 ? (
                <div className="ai-empty">
                  <History size={24} className="ai-empty-ic" />
                  <strong>暂无 AI 调用记录</strong>
                  <p>
                    外部 AI 客户端通过 MCP、REST 或 ucli ai 执行任意动作后，调用明细、耗时与结果会实时记录在此。
                  </p>
                </div>
              ) : (
                <div className="ai-audit-list">
                  {auditEntries.map((item) => (
                    <div key={item.id} className="ai-audit-row">
                      <span className="ai-audit-time">{fmtShortTime(item.time)}</span>
                      <span className="ai-audit-src">{(item.source || 'api').toUpperCase()}</span>
                      <div className="ai-audit-main">
                        <div className="ai-audit-head">
                          <code>{item.action}</code>
                          <span className="ai-audit-key">{item.key_name || item.key_id}</span>
                          {item.dry_run ? <span className="tag gray">预演</span> : null}
                          <span className={`tag ${item.ok ? 'green' : item.error_code === 'CONFIRMATION_REQUIRED' ? 'orange' : 'red'}`}>
                            {item.ok
                              ? '成功'
                              : item.error_code === 'CONFIRMATION_REQUIRED'
                                ? '待确认'
                                : item.error_code || '失败'}
                          </span>
                          <span className="ai-audit-ms">{item.duration_ms} ms</span>
                        </div>
                        {item.summary ? <div className="ai-audit-sum">{item.summary}</div> : null}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </Tabs.Content>
          </Tabs.Root>
        </div>
      </div>

      {/* Radix Dialog：创建新密钥 */}
      <Dialog.Root open={newKeyDialog} onOpenChange={setNewKeyDialog}>
        <Dialog.Portal>
          <Dialog.Overlay className="rx-overlay" />
          <Dialog.Content className="rx-dialog-content" style={{ width: 460 }}>
            <div className="rx-dialog-head">
              <div>
                <Dialog.Title className="rx-dialog-title">创建 AI API 密钥</Dialog.Title>
                <Dialog.Description className="rx-dialog-desc">
                  明文仅在创建成功时展示一次，请分配最小必要权限。
                </Dialog.Description>
              </div>
              <Dialog.Close asChild>
                <button type="button" className="xmod-x" aria-label="关闭">
                  <X size={14} />
                </button>
              </Dialog.Close>
            </div>

            <div className="rx-dialog-body ai-form">
              <label className="ai-field">
                <span>密钥名称</span>
                <input
                  className="inp"
                  placeholder="例如：Claude Desktop / 个人 Cursor"
                  value={newKeyName}
                  onChange={(e) => setNewKeyName(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') void createKey()
                  }}
                  autoFocus
                />
              </label>

              <div className="ai-form-row">
                <div className="ai-field" style={{ flex: 1 }}>
                  <span>权限范围</span>
                  <div className="xsel" style={{ width: '100%' }}>
                    <RadixSelect
                      value={newKeyScope}
                      ariaLabel="选择密钥权限范围"
                      options={[
                        { value: 'read', label: '只读 (read) · 仅查询与看图' },
                        { value: 'operate', label: '日常操作 (operate) · 增删主播与控流' },
                        { value: 'admin', label: '完全管理 (admin) · 含配置与凭证' },
                      ]}
                      onChange={(v) => setNewKeyScope(v as 'read' | 'operate' | 'admin')}
                    />
                  </div>
                </div>
                <label className="ai-field" style={{ width: 120 }}>
                  <span>限流 (次/分)</span>
                  <input
                    type="number"
                    min={10}
                    max={600}
                    className="inp num-inp"
                    value={newKeyRate}
                    onChange={(e) => setNewKeyRate(Number(e.target.value) || 60)}
                  />
                </label>
              </div>

              <div className="ai-switch-row is-boxed">
                <div>
                  <div className="ai-row-title">高危动作需 AI 二次确认</div>
                  <div className="ai-row-desc">
                    删除主播、清空队列、修改全局配置等操作须先返回影响清单并复述确认口令
                  </div>
                </div>
                <RadixSwitch
                  checked={newKeyConfirm}
                  ariaLabel="高危动作需二次确认"
                  onChange={setNewKeyConfirm}
                />
              </div>
            </div>

            <div className="rx-dialog-foot">
              <Dialog.Close asChild>
                <button type="button" className="pill" disabled={creatingKey}>
                  取消
                </button>
              </Dialog.Close>
              <button
                type="button"
                className="pill primary"
                disabled={creatingKey || !newKeyName.trim()}
                onClick={() => void createKey()}
              >
                {creatingKey ? <Loader2 size={14} className="spin" /> : null}
                立即创建
              </button>
            </div>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>

      {/* Radix Dialog：查看动作 Schema */}
      <Dialog.Root open={!!schemaAction} onOpenChange={(o) => !o && setSchemaAction(null)}>
        <Dialog.Portal>
          <Dialog.Overlay className="rx-overlay" />
          <Dialog.Content className="rx-dialog-content" style={{ width: 560 }}>
            <div className="rx-dialog-head">
              <div>
                <Dialog.Title className="rx-dialog-title">
                  {schemaAction?.title || schemaAction?.name}
                </Dialog.Title>
                <Dialog.Description className="rx-dialog-desc">
                  <code>{schemaAction?.name}</code> · {schemaAction?.description}
                </Dialog.Description>
              </div>
              <Dialog.Close asChild>
                <button type="button" className="xmod-x" aria-label="关闭">
                  <X size={14} />
                </button>
              </Dialog.Close>
            </div>
            <div className="rx-dialog-body">
              <div className="ai-schema-bar">
                <span>命令行调用示例</span>
                <button
                  type="button"
                  className="pill xs"
                  onClick={() =>
                    schemaAction &&
                    void handleCopy(
                      'cli-cmd',
                      `ucli ai run ${schemaAction.name} '{}'`,
                      '已复制命令行调用示例',
                    )
                  }
                >
                  {copiedId === 'cli-cmd' ? <Check size={12} /> : <Copy size={12} />}
                  复制命令
                </button>
              </div>
              <pre className="ai-code is-sm">
                <code>{schemaAction ? `ucli ai run ${schemaAction.name} '{}'` : ''}</code>
              </pre>
              <div className="ai-schema-bar" style={{ marginTop: 14 }}>
                <span>输入参数 JSON Schema</span>
              </div>
              <pre className="ai-code" style={{ maxHeight: 300 }}>
                <code>
                  {schemaAction
                    ? JSON.stringify(schemaAction.input_schema || { type: 'object', properties: {} }, null, 2)
                    : ''}
                </code>
              </pre>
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

      {/* Radix AlertDialog：吊销密钥 */}
      <AlertDialog.Root open={!!revokeTarget} onOpenChange={(o) => !o && !revoking && setRevokeTarget(null)}>
        <AlertDialog.Portal>
          <AlertDialog.Overlay className="rx-overlay" />
          <AlertDialog.Content className="rx-alert-content">
            <div className="rx-alert-head">
              <span className="rx-alert-badge is-danger" aria-hidden="true">
                <ShieldAlert size={17} strokeWidth={2} />
              </span>
              <div className="rx-alert-copy">
                <AlertDialog.Title className="rx-alert-title">
                  确认吊销密钥「{revokeTarget?.name}」？
                </AlertDialog.Title>
                <AlertDialog.Description className="rx-alert-desc">
                  吊销后该前缀（{revokeTarget?.key_prefix}）将立即失效，所有使用该密钥的外部 AI 客户端将无法再访问系统，此操作不可恢复。
                </AlertDialog.Description>
              </div>
            </div>
            <div className="rx-alert-foot">
              <AlertDialog.Cancel asChild>
                <button type="button" className="pill" disabled={revoking}>
                  取消
                </button>
              </AlertDialog.Cancel>
              <button
                type="button"
                className="pill danger-solid"
                disabled={revoking}
                onClick={() => void confirmRevokeKey()}
              >
                {revoking ? <Loader2 size={14} className="spin" /> : null}
                确认吊销
              </button>
            </div>
          </AlertDialog.Content>
        </AlertDialog.Portal>
      </AlertDialog.Root>

      {/* Radix AlertDialog：撤销最近一次写操作 */}
      <AlertDialog.Root open={undoConfirmOpen} onOpenChange={(o) => !undoing && setUndoConfirmOpen(o)}>
        <AlertDialog.Portal>
          <AlertDialog.Overlay className="rx-overlay" />
          <AlertDialog.Content className="rx-alert-content">
            <div className="rx-alert-head">
              <span className="rx-alert-badge is-danger" aria-hidden="true">
                <RotateCcw size={16} strokeWidth={2} />
              </span>
              <div className="rx-alert-copy">
                <AlertDialog.Title className="rx-alert-title">
                  撤销最近一次 AI 写操作？
                </AlertDialog.Title>
                <AlertDialog.Description className="rx-alert-desc">
                  将恢复到执行「{latestUndo?.action}」（{fmtShortTime(latestUndo?.time)}）之前自动留存的配置或名单快照。
                </AlertDialog.Description>
              </div>
            </div>
            <div className="rx-alert-foot">
              <AlertDialog.Cancel asChild>
                <button type="button" className="pill" disabled={undoing}>
                  取消
                </button>
              </AlertDialog.Cancel>
              <button
                type="button"
                className="pill primary"
                disabled={undoing}
                onClick={() => void runUndoLastWrite()}
              >
                {undoing ? <Loader2 size={14} className="spin" /> : null}
                确认恢复快照
              </button>
            </div>
          </AlertDialog.Content>
        </AlertDialog.Portal>
      </AlertDialog.Root>
    </div>
  )
}
