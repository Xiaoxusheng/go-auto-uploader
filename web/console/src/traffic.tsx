import {useMemo,useRef,useState,useEffect, type ElementType} from 'react'

export type TransferSample={t:number,up:number,rec:number|null}
export type TrafficData={
  samples:TransferSample[],connected:boolean,waiting:number,uploading:number,
  time:number,up:string,recording:string,active:number,watching:number
}
function time(t:number){
  return new Date(t).toTimeString().slice(0,8)
}
function speed(n:number|null){
  if(n===null)return '—'
  if(n<1024)return n.toFixed(0)+' B/s'
  if(n<1048576)return (n/1024).toFixed(1)+' KB/s'
  return (n/1048576).toFixed(2)+' MB/s'
}
export function Traffic({data,upIcon:Up,downIcon:Down}:{data:TrafficData,upIcon:ElementType,downIcon:ElementType}){
  const [period,select]=useState(60)
  const [cursor,focus]=useState<number|null>(null)
  const [width,resize]=useState(760)
  const holder=useRef<HTMLDivElement>(null)
  useEffect(()=>{
    const obs=new ResizeObserver(([e])=>{if(e.contentRect.width>0)resize(e.contentRect.width)})
    obs.observe(holder.current!)
    return ()=>obs.disconnect()
  },[])
  const now=data.time, span=period*1000, start=now-span
  // 服务端每两秒推送一次，较长时间窗合并相邻样本。
  const count=Math.max(20,Math.min(period/2,Math.floor(width/6)))
  const chart=useMemo(()=>{
    const points=Array.from({length:count},()=>({n:0,up:0,rec:0,known:0,t:0}))
    for(const row of data.samples){
      if(row.t<=start||row.t>now)continue
      const p=points[Math.min(count-1,Math.floor((row.t-start)*count/span))]
      p.t=row.t; p.n++; p.up+=row.up
      if(row.rec!==null){p.rec+=row.rec;p.known++}
    }
    let max=1
    for(const p of points){
      if(p.n)p.up/=p.n
      if(p.known)p.rec/=p.known
      max=Math.max(max,p.up,p.rec)
    }
    return {points,max}
  },[data.samples,now,count,span,start])
  const i=cursor===null?null:Math.min(count-1,cursor)
  const selected=i===null?null:chart.points[i]
  const axis=width<500?3:5
  const stats=[
    {label:'上传速度',icon:<Up size={17} className="up-color" trigger="none"/>,text:data.up},
    {label:'录制码率折算',icon:<Down size={17} className="rec-color" trigger="none"/>,text:data.recording},
    {label:'上传中',text:data.uploading+' 个任务'},
    {label:'等待上传',text:data.waiting+' 个任务'}
  ]
  return <section className="ux-traffic">
    <div className="ux-between tw:flex tw:items-center tw:justify-between"><h2>实时传输</h2>
      <div role="group" aria-label="传输时间范围" className="ux-period">
        {[60,300,900].map(p=><button type="button" key={p} aria-pressed={period===p} onClick={()=>{select(p);focus(null)}}>{p/60} 分钟</button>)}
      </div>
    </div>
    <div className="ux-figures tw:grid tw:grid-cols-4">
      {stats.map(({label,icon,text})=>{
        const [value,unit]=text.split(' ')
        return <div key={label}><span>{icon}{label}</span><strong>{value} <small>{unit}</small></strong></div>
      })}
    </div>
    <div ref={holder} className="ux-graph tw:relative" tabIndex={0} role="group" aria-label="上方为上传速度，下方为录制码率折算。按左右方向键查看时间点"
      onPointerMove={e=>{const r=holder.current!.getBoundingClientRect();focus(Math.max(0,Math.floor((e.clientX-r.left)*count/r.width)))}}
      onPointerLeave={()=>focus(null)} onBlur={()=>focus(null)}
      onKeyDown={e=>{
        if(e.key==='Escape'){focus(null);return}
        if(e.key==='ArrowLeft'||e.key==='ArrowRight'){
          e.preventDefault();focus(Math.min(count-1,Math.max(0,(i??count)+(e.key==='ArrowRight'?1:-1))))
        }
      }}>
      <svg viewBox={'0 0 '+width+' 136'} preserveAspectRatio="none" aria-hidden="true">
        {[11,41,95,125].map(y=><path key={y} d={'M0 '+y+'H'+width} className="ux-dash"/>)}
        <path d={'M0 68H'+width} stroke="var(--line-strong)"/>
        <g className="ux-bars" key={period} strokeWidth={Math.min(8,width/count*.52)} strokeLinecap="round">
          {chart.points.map((p,j)=>{
            if(!p.n)return null
            const x=(j+.5)*width/count
            const cls=i===null?undefined:(i===j?'is-focus':'is-dim')
            return <g key={j} className={cls}>
              <path stroke="var(--blue)" d={'M'+x+' 63v-'+Math.max(.1,p.up/chart.max*56)}/>
              {p.known>0&&<path stroke="var(--mint)" d={'M'+x+' 73v'+Math.max(.1,p.rec/chart.max*56)}/>}
            </g>
          })}
        </g>
      </svg>
      <div className="ux-ticks">{Array.from({length:axis+1},(_,k)=><span key={k}>{k===axis?'现在':time(start+span*k/axis)}</span>)}</div>
      {!chart.points.some(p=>p.n)&&<span className="ux-warm">{data.connected?'正在等待第一条速率数据':'实时信道未连接'}</span>}
      {selected&&i!==null&&<div className="ux-cursor" style={{left:(i+.5)/count*100+'%'}}>
        <div role="status" className={i>=(count/2)?'right':''}>
          {time(selected.t||start+span*(i+.5)/count)}
          {selected.n?<><span className="up-color">上传 {speed(selected.up)}</span><span className="rec-color">录制 {speed(selected.known?selected.rec:null)}</span></>:<span>未采样</span>}
        </div>
      </div>}
    </div>
    <div className="ux-graph-note">{!data.connected?'连接断开，等待恢复':data.active&&data.recording==='—'?'录制码率尚未上报':!data.active?'当前没有正在录制的视频流':'录制速率按已上报码率折算'} · 空白时段未采样</div>
  </section>
}
