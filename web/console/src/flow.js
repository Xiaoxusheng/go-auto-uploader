/* Uploader · 在同一摄影机下完成录制、分片、高光和云端传输四态。 */
import * as T from 'three'

export function createFlow(host, {active=true,dark=false,reduced=false,image=''}={}) {
    const renderer=new T.WebGLRenderer({alpha:true,antialias:true,powerPreference:'low-power'});
    const canvas=renderer.domElement;
    canvas.setAttribute('role','img');
    canvas.style.cssText='display:block;width:100%;height:100%;pointer-events:none';
    const scene=new T.Scene(), camera=new T.PerspectiveCamera(13,1,.1,70);
    const motion=matchMedia('(prefers-reduced-motion:reduce)');
    const clamp=x=>Math.min(1,Math.max(0,x));
    const mix=(a,b,t)=>a+(b-a)*t;
    const smooth=x=>(x=clamp(x),x*x*(3-2*x));
    const still=()=>reduced||motion.matches;
    const W=4.12, H=2.495;
    const uniforms={
      art:{value:null}, ratio:{value:1.7}, loaded:{value:0},
      timer:{value:0}, play:{value:active?1:0}, stage:{value:new T.Vector4(1,0,0,0)},
      night:{value:dark?1:0}
    };
    function group(parent=scene){
      const g=new T.Group();parent.add(g);return g;
    }
    function mesh(parent,geo,mat,x=0,y=0,z=0){
      const m=new T.Mesh(geo,mat);
      parent.add(m);m.position.set(x,y,z);return m;
    }
    function bevel(shape, depth=.072, size=.024){
      const g=new T.ExtrudeGeometry(shape,{depth,curveSegments:10,bevelEnabled:true,bevelSegments:4,bevelThickness:size,bevelSize:size});
      g.translate(0,0,-depth/2);return g;
    }
    function rounded(w,h,r) {
      const x=w/2,y=h/2,s=new T.Shape();
      s.moveTo(-x+r,-y);s.lineTo(x-r,-y);s.quadraticCurveTo(x,-y,x,-y+r);
      s.lineTo(x,y-r);s.quadraticCurveTo(x,y,x-r,y);s.lineTo(-x+r,y);
      s.quadraticCurveTo(-x,y,-x,y-r);s.lineTo(-x,-y+r);s.quadraticCurveTo(-x,-y,-x+r,-y);return s;
    }
    // 标志的顶面使用柔光反射，侧面使用更深的饱和色。
    function enamel(color,shade=.62){
      return new T.ShaderMaterial({
        uniforms:{paint:{value:new T.Color(color).convertLinearToSRGB()},shade:{value:shade}},
        vertexShader:`varying vec3 N,P;
          void main(){
            N=normalMatrix*normal; P=position;
            gl_Position=projectionMatrix*modelViewMatrix*vec4(position,1.);
          }`,
        fragmentShader:`varying vec3 N,P;
          uniform vec3 paint;uniform float shade;
          void main(){
            vec3 n=normalize(N);
            float bright=max(0.,dot(n,normalize(vec3(-.35,.46,.88))));
            vec3 c=paint*(shade+(1.-shade)*bright+.105*P.y);
            c+=.34*pow(max(0.,dot(n,normalize(vec3(-.18,.59,.794)))),47.)+.024;
            gl_FragColor=vec4(c,1.);
          }`
      });
    }
    const frost=enamel(0xffffff,.76),blue=enamel(0x1371ff,.62),pale=enamel(0x80cfff),
          sun=enamel(0xffb108), glint=enamel(0xffdd35,.75),foil=enamel(0xe8f4ff);
    const hero=group(),front=group(hero),layers=[];
    // 一道材质处理相片、胶片孔、播放刻度、动态波形与切片高光。
    const vert=`
      varying vec3 P,N;
      void main(){
        N=normalMatrix*normal;P=position;
        gl_Position=projectionMatrix*modelViewMatrix*vec4(position,1.);
      }`;
    const frag=`
      varying vec3 P,N;
      uniform sampler2D art;
      uniform float timer,ratio,loaded,layer,idx,play,night,width;
      uniform vec4 stage;
      float sat(float a){return clamp(a,0.,1.);}
      float rr(vec2 p,vec2 b,float r){vec2 d=abs(p)-b+r;return length(max(d,vec2(0.)))+min(max(d.x,d.y),0.)-r;}
      float fill(float d){float aa=clamp(fwidth(d)*.67,.003,.038);return 1.-smoothstep(-aa,aa,d);}
      float circle(vec2 p,float r){return fill(length(p)-r);}
      float sq(float x){return x*x;}
      void main() {
        vec3 n=normalize(N);
        float rec=stage.x, cut=stage.y, hi=stage.z, up=stage.w;
        vec2 p=P.xy;
        vec2 size=vec2(width,2.495);
        float l=sat(dot(n,normalize(vec3(-.288,.516,.806))));
        float bevel=pow(sat(dot(n,normalize(vec3(-.14,.625,.768)))),34.);
        float spec=bevel*.56+.34*pow(sat(dot(n,normalize(vec3(-.313,.169,.935)))),11.);
        float side=1.-smoothstep(.033,.074,P.z);
        float border=rr(p,size*.5-.038,.201);
        float shine=pow(sat(1.-abs(p.x*.46+p.y*.26+1.22)),6.);
        vec3 c;
        float opacity=1.;
        if(layer>0.) {
          vec3 base=layer<1.5?vec3(.045,.345,.99):vec3(.27,.756,1.);
          float soft=exp(-1.85*max(0.,.49-p.y*1.6-.53*p.x));
          c=mix(base*.72,base*1.12,soft*.84+.145);
          c+=.037*p.y+.048*p.x+.24*shine;
          c=mix(c,vec3(.70,.935,1.),.23*smoothstep(-.36,.01,border));
          float holes=rr(vec2(mod(p.x+.178,.342)-.171,abs(p.y)-1.05),vec2(.086,.051),.019);
          float rails=fill(holes)*step(abs(p.x),1.91);
          float gate=rr(vec2(abs(p.x)-1.9,mod(p.y+.158,.311)-.155),vec2(.046,.079),.017);
          rails=max(rails,fill(gate)*step(abs(p.y),.85));
          c=mix(c,vec3(.82,.96,1.),rails*.915);
          c=mix(c,vec3(.95,1.,1.),fill(abs(border+.003)-.013)*.77);
          c=mix(c,base*(.66+.34*l)+spec,.89*side);
          opacity=layer<1.5?.945:.766;
        } else {
          vec2 q=vec2(p.x+idx*4.12/3.,p.y);
          vec2 uv=q/vec2(4.12,2.495)+.5;
          float z=1.+.15*hi+.025*(1.+sin(timer*.76))*rec;
          vec2 factor=min(vec2(1.),vec2(1.651/ratio,ratio/1.651));
          vec3 rgb=texture2D(art,(uv-.5)*factor/z+.5).rgb;
          // 无可用封面时使用程序绘制的山形胶片，不展示虚构的录制画面。
          float dusk=smoothstep(.25,.90,uv.y);
          vec3 sky=mix(vec3(.99,.62,.41),vec3(.10,.40,.79),dusk);
          float sun=circle((uv-vec2(.74,.54))*vec2(1.65,1.),.097);
          sky=mix(sky,vec3(1.,.91,.73),sun);
          for(int i=0;i<4;i++){
            float k=float(i);
            float x=uv.x+.16*k;
            float ridge=.46-.093*k+.09*sin(7.*x+1.)+.052*sin(17.*x)+.02*cos(48.*x);
            vec3 mountain=mix(vec3(.25,.42,.66),vec3(.04,.12,.26),k/3.);
            sky=mix(sky,mountain,1.-smoothstep(ridge-.004,ridge+.004,uv.y));
          }
          c=mix(sky,rgb,loaded);
          c=mix(vec3(dot(c,vec3(.2126,.7152,.0722))),c,1.18);
          c+=.07*shine-.044*smoothstep(.31,.619,length(uv-.5));
          c*=1.-.32*smoothstep(.58,1.21,-p.y);
          float gleam=pow(sat(1.-abs(p.x*.42+p.y*.23-2.7*fract(timer*.37)+1.39)),9.);
          c+=hi*gleam*vec3(.37,.313,.201);
          // 白色标尺和磁吸进度头，录制时随时间推进。
          float ph=fract(timer*.094+.556);
          float head=3.462*(ph-.5);
          float shown=sat(rec+up+hi);
          vec3 accent=mix(vec3(.16,.69,1.),vec3(1.,.76,.12),hi);
          float bar=rr(vec2(p.x,p.y+.977),vec2(1.735,.020),.019);
          c=mix(c,vec3(1.),.445*fill(bar)*shown);
          c=mix(c,accent,fill(bar)*shown*step(p.x,head));
          c=mix(c,vec3(1.),shown*circle(p-vec2(head,-.977),.063));
          // 录制指示与实时音量条。
          vec2 led=p-vec2(-1.665,.901);
          float beat=play*(.50+.5*sin(timer*4.74));
          c=mix(c,vec3(.995,.98,.98),rec*circle(led,.135+.012*beat));
          c=mix(c,mix(vec3(.63),vec3(1.,.131,.213),play),rec*circle(led,.102+.009*beat));
          vec2 audio=p-vec2(1.50,.86);
          float f=floor(audio.x/.066+.5);
          float h=.047+play*(.082+.047*cos(f*.81+timer*5.)+.045*sin(f*2.36-timer*5.3));
          float vu=rr(vec2(mod(audio.x+.033,.066)-.033,audio.y),vec2(.018,h),.016);
          c=mix(c,vec3(1.),rec*fill(vu)*step(abs(f),3.01));
          float holes=rr(vec2(mod(p.x+.143,.263)-.131,abs(p.y)-1.067),vec2(.065,.038),.014);
          c=mix(c,vec3(.93,.984,1.),cut*fill(holes)*step(abs(p.x),.56));
          vec3 edge=mix(vec3(.73,.876,.985),vec3(.995,.701,.087),hi);
          c=mix(c,edge*(.94+.06*p.y)+.10,fill(-border));
          c=mix(c,vec3(1.),.65*fill(abs(border)-.008));
          c=mix(c,edge*(.36+.64*l)+spec,side);
        }
        c*=1.-night*.052;
        gl_FragColor=vec4(c,opacity);
      }`;
    function tile(root, layer=0, idx=0, split=false){
      const width=split?W/3-.04:W;
      const mat=new T.ShaderMaterial({uniforms:{...uniforms,width:{value:width},layer:{value:layer},idx:{value:idx}},
        transparent:layer>0,depthWrite:!layer,vertexShader:vert,fragmentShader:frag});
      const m=mesh(root,bevel(rounded(width,H,split?.166:.236),.118,.039),mat);
      m.renderOrder=layer?4-layer:0;return m;
    }
    const cover=tile(front);
    const strips=[-1,0,1].map(i=>tile(front,0,i,true));
    for(let i=1;i<=2;i++)layers.push(tile(hero,i));
    function shadow(parent,x,y,z,w,h,weight,soft=false){
      const mat=new T.ShaderMaterial({transparent:true,depthWrite:false,
        uniforms:{night:uniforms.night,weight:{value:weight},soft:{value:soft?1:0}},
        vertexShader:`varying vec2 p; void main(){p=uv-.5;gl_Position=projectionMatrix*modelViewMatrix*vec4(position,1.);}`,
        fragmentShader:`varying vec2 p; uniform float weight,night,soft;
          void main(){float d=dot(p,p);
          float a=weight*(1.+night*.8)*mix(exp(-18.*d),.65*exp(-19.*d)+.35*exp(-46.*d),soft);
          gl_FragColor=vec4(.019,.114,.285,a*(1.-smoothstep(.4,.5,sqrt(d))));}`});
      const m=mesh(parent,new T.PlaneGeometry(w,h),mat,x,y,z);
      m.renderOrder=soft?-1:6;
      return m;
    }
    const contact=shadow(scene,.036,-1.568,-1.66,7.42,.954,.33,true);
    const emblem=group(front);
    const tri=new T.Shape();
    tri.moveTo(-.188,.368);tri.quadraticCurveTo(-.31,.435,-.31,.265);
    tri.lineTo(-.31,-.265);tri.quadraticCurveTo(-.31,-.435,-.188,-.368);
    tri.lineTo(.342,-.09);tri.quadraticCurveTo(.492,0,.342,.09);tri.closePath();
    mesh(emblem,bevel(tri,.055,.021),frost,.067,.033,.21);
    shadow(emblem,.053,-.003,.129,2.13,1.883,.56);
    // 双刃交错完成切片，蓝色柄相互靠拢。
    const shears=group(front), blades=[];
    for(const sign of [-1,1]) {
      const blade=group(shears);
      const tip=new T.Shape();
      tip.moveTo(-.072,-.343);tip.lineTo(.057,-.343);tip.lineTo(.047,.724);
      tip.quadraticCurveTo(-.11,.68,-.104,.455);tip.lineTo(-.072,-.343);
      mesh(blade,bevel(tip,.047,.017),foil);
      mesh(blade,new T.TorusGeometry(.157,.061,12,36),blue,0,-.491,0);
      blade.position.z=sign*.044;blades.push(blade);
    }
    mesh(shears,new T.SphereGeometry(.064,20,14),blue,0,0,.096);
    shadow(shears,0,-.092,-.133,1.704,1.89,.56);
    const star=group(front);
    function sparkle(parent,r,tips,ratio,mat,x,y,z) {
      const pts=Array.from({length:tips*2},(_,i)=>{
        const a=i*Math.PI/tips,rad=(i%2?ratio:1)*r;
        return new T.Vector2(rad*Math.sin(a),rad*Math.cos(a));
      });
      const path=new T.Shape(),a=pts[0].clone().lerp(pts.at(-1),.135);
      path.moveTo(a.x,a.y);
      pts.forEach((v,i)=>{
        const b=v.clone().lerp(pts[(i+1)%pts.length],.135);
        path.quadraticCurveTo(v.x,v.y,b.x,b.y);
        if(i<pts.length-1){
          const d=pts[i+1].clone().lerp(v,.135);path.lineTo(d.x,d.y);
        }
      });
      path.closePath();
      return mesh(parent,bevel(path,r*.196,r*.059),mat,x,y,z);
    }
    const large=sparkle(star,.731,5,.513,sun,0,0,.21);
    const small=sparkle(star,.233,4,.328,glint,.632,.518,.155);
    sparkle(star,.156,4,.299,glint,-.472,.599,.156);
    shadow(star,.036,-.072,.058,2.372,2.186,.427);
    const cloud=group(hero);
    const cloudPath=new T.Shape();
    cloudPath.moveTo(-.759,-.604);
    cloudPath.bezierCurveTo(-1.424,-.59,-1.473,.273,-.823,.385);
    cloudPath.bezierCurveTo(-.721,1.123,.362,1.188,.562,.506);
    cloudPath.bezierCurveTo(1.439,.595,1.523,-.61,.724,-.604);
    cloudPath.closePath();
    mesh(cloud,bevel(cloudPath,.262,.086),pale,0,0,0);
    mesh(cloud,bevel(cloudPath,.12,.057),frost,0,.036,.178);
    const arrowPath=new T.Shape();
    arrowPath.moveTo(-.084,-.344);arrowPath.lineTo(-.084,.173);
    arrowPath.lineTo(-.339,-.067);arrowPath.lineTo(-.448,.062);
    arrowPath.lineTo(0,.508);arrowPath.lineTo(.448,.062);
    arrowPath.lineTo(.339,-.067);arrowPath.lineTo(.084,.173);
    arrowPath.lineTo(.084,-.344);arrowPath.closePath();
    const arrow=mesh(cloud,bevel(arrowPath,.05,.029),blue,0,.013,.371);
    shadow(cloud,-.18,-.103,-.317,4.22,2.67,.37);
    const packets=group(hero);
    for(let i=0;i<10;i++)mesh(packets,new T.SphereGeometry(.07,12,10),blue);
    let elapsed=0,previous=0,dead=false,visible=true,width=0,height=0,requestId=0,timeout=0,source='';
    let target=0,transition=0;
    const before=uniforms.stage.value.clone(), goal=new T.Vector4(1,0,0,0);
    const titles=['录制直播画面','视频分片','提取高光片段','上传至云端'];
    canvas.setAttribute('aria-label',titles[0]);
    function request(){
      clearTimeout(timeout);
      if(!requestId&&!dead&&visible&&!document.hidden)requestId=requestAnimationFrame(draw);
    }
    function show(g,amount) {
      g.visible=amount>.002;
      if(g.visible)g.scale.setScalar(amount);
    }
    function draw(now) {
      requestId=0;
      if(dead||!visible||!width||!height||document.hidden)return;
      const freeze=still();
      const dt=Math.min(65,Math.max(0,now-previous));
      previous=now;
      if(active&&!freeze)elapsed+=dt/1000;
      const t=freeze?0:elapsed;
      uniforms.timer.value=t;
      const ratio=freeze||!transition?1:clamp((now-transition)/673);
      const phase=smooth(ratio);
      const weights=uniforms.stage.value.lerpVectors(before,goal,phase);
      const {x:rec,y:cut,z:hi,w:up}=weights;
      const lift=Math.sin(phase*Math.PI);
      const beat=Math.sin(t*1.82),shift=Math.sin(t*1.48);
      hero.position.set(-.029-.122*up,.023+.036*beat+.08*lift,0);
      front.position.set(-.285*rec-.122*hi-1.045*up,-.112*rec-.042*hi+.16*up,.083+.15*lift);
      front.rotation.set(.143-.09*cut+.049*shift,-.376*rec-.176*hi-.453*up+.024*beat,.078*rec+.116*hi+.12*up+.011*shift,'YXZ');
      front.scale.setScalar(1.-.086*cut-.144*hi-.341*up-.061*lift);
      const open=smooth(cut/.875);
      cover.visible=open<.006;
      strips.forEach((m,i)=>{
        m.visible=!cover.visible;
        const sign=i-1;
        const stagger=Math.sin(t*2.28+sign*2.171);
        m.position.set(sign*(W/3+.386*open),open*(.19-.355*Math.abs(sign)+stagger*.043),open*(.229-.233*Math.abs(sign)));
        m.rotation.set(.099*sign*open,-sign*.268*open,-sign*.099*open);
      });
      layers.forEach((card,i)=>{
        card.position.set(-.023+.319*i-.982*up+.158*hi,.115+.204*i-.172*cut+.107*up+.027*shift*(1+i),-.299-.332*i);
        card.rotation.set(.12+.046*beat,-.356+.042*i+.088*cut,.024-i*.126+.024*beat,'YXZ');
        card.scale.setScalar((1.-.324*up-.078*hi)*(1.-.373*open));
      });
      show(emblem,smooth(rec)); show(shears,smooth(cut));show(star,smooth(hi));
      shears.position.set(.849,-.865,.681);
      shears.rotation.z=-.23;
      blades.forEach((blade,i)=>blade.rotation.z=(i?1:-1)*(.49+.18*Math.sin(t*5.78)));
      star.position.set(1.751,.567,.434);
      large.rotation.z=-.181+.108*Math.sin(t*2.454);
      small.scale.setScalar(1.+.108*Math.sin(t*4.84));
      show(cloud,smooth(up));
      cloud.position.set(1.587,.197+.026*beat,1.048*up+.17*lift);
      cloud.rotation.set(-.045,-.23+.024*shift,-.023);
      arrow.position.y=.008+.099*Math.sin(t*3.868);
      show(packets,smooth(up));
      packets.children.forEach((dot,i)=>{
        const p=((t*.49+i*.10)%1);
        dot.position.set(-1.926+3.7*p,-.745-.44*Math.sin(p*Math.PI)+.48*p,.061);
        dot.scale.setScalar((.56+.828*p)*Math.sin(p*Math.PI));
      });
      contact.scale.set(1.+.066*beat+.101*cut,1.-.061*beat,1.);
      renderer.render(scene,camera);
      if(ratio<1)request();
      else if(active&&!freeze)timeout=setTimeout(request,36);
    }
    function setStep(i) {
      i=Math.floor(Number(i));
      if(!Number.isInteger(i)||i<0||i>3||target===i)return;
      before.copy(uniforms.stage.value);
      target=i;
      goal.set(0,0,0,0).setComponent(i,1);
      transition=performance.now();
      canvas.setAttribute('aria-label',titles[i]);
      request();
    }
    function setImage(url) {
      if (dead || source === url) return;
      source = url;
      uniforms.loaded.value = 0;
      request();
      if (!url || !/^\/covers\/[^/]|^data:image\/(jpeg|webp|png);base64,/i.test(url)) return;
      const img=new Image();
      img.onload=()=>{
        if(dead||source!==url)return;
        const tex=new T.Texture(img);
        tex.needsUpdate=true;
        tex.anisotropy=Math.min(4,renderer.capabilities.getMaxAnisotropy());
        uniforms.art.value?.dispose();
        uniforms.art.value=tex;
        uniforms.ratio.value=img.naturalWidth/img.naturalHeight;
        uniforms.loaded.value=1;request();
      };
      img.src=url;
    }
    function resize(){
      width=host.clientWidth;height=host.clientHeight;
      if(!width||!height)return;
      camera.aspect=width/height;
      camera.position.z=Math.max(3.88,6.64/camera.aspect)/(2*Math.tan(camera.fov*Math.PI/360));
      camera.updateProjectionMatrix();
      renderer.setPixelRatio(Math.min(2.6,Math.max(1.8,devicePixelRatio)));
      renderer.setSize(width,height,false);request();
    }
    host.appendChild(canvas);
    const sizes=new ResizeObserver(resize);
    const watcher=new IntersectionObserver(([entry])=>{visible=entry.isIntersecting;if(visible)request()});
    const events=[[motion,'change'],[document,'visibilitychange'],[canvas,'webglcontextrestored']];
    events.forEach(([el,name])=>el.addEventListener(name,request));
    sizes.observe(host);watcher.observe(host);
    setImage(image);resize();
    return {
      setStep,setImage,
      setActive(yes){active=!!yes;uniforms.play.value=active?1:0;request()},
      setDark(yes){dark=!!yes;uniforms.night.value=dark?1:0;request()},
      setReduced(yes){reduced=!!yes;request()},
      destroy() {
        if(dead)return;
        dead=true;cancelAnimationFrame(requestId);clearTimeout(timeout);
        events.forEach(([el,name])=>el.removeEventListener(name,request));
        sizes.disconnect();watcher.disconnect();
        const mats=new Set();
        scene.traverse(m=>{if(m.geometry)m.geometry.dispose();if(m.material)mats.add(m.material)});
        mats.forEach(m=>m.dispose());uniforms.art.value?.dispose();
        renderer.dispose();renderer.forceContextLoss();canvas.remove();
      }
    };
}
