import { CloudUpload, Film, Radio, Scissors, Sparkles } from 'lucide-react'
import { BrandLogo } from './brand-logo'

export type PipelineStageData = {
  dark: boolean
  step: number
  image: string
  running: boolean
  mode?: 'overview' | 'inspector' | 'login'
  anchorName?: string
  meta?: string
  activeRooms?: number
  watchingRooms?: number
  uploadingCount?: number
  waitingCount?: number
  upSpeed?: string
  hlPending?: number
}

const STAGE_META = [
  { key: 'rec', tag: '录制采集', label: 'FFmpeg 直拉流写入', accent: 'is-mint' },
  { key: 'cut', tag: '分段切片', label: '无损切分 · 自动收尾', accent: 'is-blue' },
  { key: 'hl', tag: '高光筛选', label: '双因子打分 · 姿态门', accent: 'is-amber' },
  { key: 'up', tag: '云端归档', label: '多线程直传 · 校验收尾', accent: 'is-blue' },
] as const

const HIGHLIGHT_BARS = [18, 26, 22, 34, 62, 86, 94, 78, 46, 30, 52, 74, 88, 66, 36, 24, 20, 28]

/**
 * 登录页左侧品牌视觉区：以永久 Logo + 克制的四阶段自动化管线图示替代旧版 3D 卡通云朵插画。
 */
function LoginBrandStage() {
  const nodes = [
    { icon: Radio, title: '录制', sub: '多平台直拉' },
    { icon: Scissors, title: '切片', sub: '无损分段' },
    { icon: Sparkles, title: '高光', sub: '姿态门精筛' },
    { icon: CloudUpload, title: '归档', sub: '自动上传' },
  ]
  return (
    <div className="ps-login">
      <div className="ps-login-grid" aria-hidden="true" />
      <div className="ps-login-brand">
        <BrandLogo size={54} className="ps-login-mark" />
        <div className="ps-login-wordmark">Uploader</div>
        <div className="ps-login-tagline">7×24 无人值守直播录制与智能归档</div>
      </div>

      <div className="ps-login-pipe" aria-hidden="true">
        {nodes.map((n, idx) => {
          const Icon = n.icon
          return (
            <div key={n.title} className="ps-login-node-wrap">
              {idx > 0 ? <span className="ps-login-link" /> : null}
              <div className="ps-login-node">
                <span className="ps-login-ic">
                  <Icon size={16} strokeWidth={1.9} />
                </span>
                <b>{n.title}</b>
                <small>{n.sub}</small>
              </div>
            </div>
          )
        })}
      </div>

      <div className="ps-login-foot">
        <span>多平台录制</span>
        <i>·</i>
        <span>姿态门高光</span>
        <i>·</i>
        <span>MCP / OpenAPI</span>
      </div>
    </div>
  )
}

/**
 * 总览与流程详情的精密管线舞台：有真实封面时展示简洁监看画面，无封面时呈现当前阶段的工程矢量示意。
 */
export function PipelineStage({ state }: { state: PipelineStageData }) {
  if (state.mode === 'login') {
    return <LoginBrandStage />
  }

  const step = Math.max(0, Math.min(3, Number(state.step) || 0))
  const info = STAGE_META[step]
  const isInspector = state.mode === 'inspector'

  if (state.image) {
    return (
      <div className={`ps-stage is-media${isInspector ? ' is-lg' : ''}`}>
        <img src={state.image} alt={state.anchorName || '直播画面'} className="ps-cover" />
        <div className="ps-cover-scrim" />
        <div className="ps-stage-top">
          <span className={`ps-chip ${info.accent}${state.running ? ' is-live' : ''}`}>
            <i />
            {info.tag}
          </span>
        </div>
        <div className="ps-cover-foot">
          <b>{state.anchorName || info.label}</b>
          {state.meta ? <span>{state.meta}</span> : null}
        </div>
      </div>
    )
  }

  return (
    <div className={`ps-stage is-schematic${isInspector ? ' is-lg' : ''}${state.running ? ' is-active' : ''}`}>
      <div className="ps-grid-bg" aria-hidden="true" />
      <div className="ps-stage-top">
        <span className={`ps-chip ${info.accent}${state.running ? ' is-live' : ''}`}>
          <i />
          {info.tag}
        </span>
        <span className="ps-stage-sub">{info.label}</span>
      </div>

      <div className="ps-visual" key={step} aria-hidden="true">
        {step === 0 ? (
          <div className="ps-rec-viz">
            <div className={`ps-rec-ring${state.running ? ' is-pulse' : ''}`}>
              <Radio size={isInspector ? 24 : 19} strokeWidth={1.9} />
            </div>
            <div className="ps-viz-copy">
              <strong>
                {state.activeRooms ? `${state.activeRooms} 路正在录制` : '等待开播信号'}
              </strong>
              <span>
                {state.watchingRooms ? `已监控 ${state.watchingRooms} 路直播间` : '内置录制引擎就绪'}
              </span>
            </div>
          </div>
        ) : null}

        {step === 1 ? (
          <div className="ps-cut-viz">
            <div className="ps-film-strip">
              <span className="ps-seg is-done">01</span>
              <span className="ps-seg is-done">02</span>
              <span className={`ps-seg is-cur${state.running ? ' is-live' : ''}`}>
                <Film size={12} />
                03
              </span>
              <span className="ps-seg">04</span>
            </div>
            <div className="ps-cut-caption">TS 分段写入 → 无损封装 MP4</div>
          </div>
        ) : null}

        {step === 2 ? (
          <div className="ps-hl-viz">
            <div className={`ps-wave${state.running ? ' is-live' : ''}`}>
              {HIGHLIGHT_BARS.map((h, i) => {
                const hit = (i >= 4 && i <= 8) || (i >= 11 && i <= 13)
                return (
                  <i
                    key={i}
                    className={hit ? 'is-hit' : ''}
                    style={{ height: `${h}%` }}
                  />
                )
              })}
            </div>
            <div className="ps-cut-caption">
              {state.hlPending ? `队列待分析 ${state.hlPending} 片 · 双因子 + 姿态门` : '运动量 × 音频能量 · 姿态语义门'}
            </div>
          </div>
        ) : null}

        {step === 3 ? (
          <div className="ps-up-viz">
            <div className="ps-up-track">
              <span className="ps-up-node">
                <Film size={15} strokeWidth={1.9} />
              </span>
              <span className={`ps-up-line${state.running ? ' is-flowing' : ''}`}>
                <i />
              </span>
              <span className="ps-up-node is-dest">
                <CloudUpload size={15} strokeWidth={1.9} />
              </span>
            </div>
            <div className="ps-up-metrics">
              <strong>{state.upSpeed && state.upSpeed !== '—' ? state.upSpeed : '传输就绪'}</strong>
              <span>
                {state.uploadingCount
                  ? `${state.uploadingCount} 上传中 · ${state.waitingCount || 0} 等待`
                  : state.waitingCount
                    ? `${state.waitingCount} 个文件排队`
                    : '完成后自动校验归档'}
              </span>
            </div>
          </div>
        ) : null}
      </div>
    </div>
  )
}
