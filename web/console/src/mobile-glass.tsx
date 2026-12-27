import { useEffect, useRef } from 'react'
import { GlassLayer, followGlass } from './glass/glass-layer'
import GlassLens from './glass/glass-lens'

// 仅手机导航启用液态玻璃。背景取自控制台滚动区，合并同一帧的重绘。
export default function MobileGlass({value}:{value:string}){
  const anchor=useRef<HTMLSpanElement>(null)
  useEffect(()=>{
    const nav=anchor.current?.parentElement
    const main=document.querySelector('.mn')
    if(!nav||!main)return
    let id=0
    function refresh(){
      if(!id) id=requestAnimationFrame(()=>{id=0;if(nav)followGlass(nav)})
    }
    main.addEventListener('scroll',refresh,{passive:true})
    refresh()
    return ()=>{main.removeEventListener('scroll',refresh);cancelAnimationFrame(id)}
  },[value])
  return <>
    <GlassLayer backdrop=".shell" material="clear" tint={0.78} blur={9} pull={false}
      optics={{bendMode:'bezel',bendDepth:.28,refraction:2.8,rimShine:.23,dispersion:.12,outlineAlpha:.09,dark:{tint:.83}}}/>
    <GlassLens value={value}/>
    <span ref={anchor} hidden/>
  </>
}
