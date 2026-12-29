import{r as Ze,j as Mt}from"./console-CgPe67Gf.js";const tn=["TopLeft","TopRight","BottomRight","BottomLeft"];function Ea(o,e,r){const d=o.borderRadius;if(d&&!d.includes("%")&&!d.includes(" ")&&!d.includes("/"))return Math.min(parseFloat(d)||0,e/2,r/2);const l=o.borderTopLeftRadius;return!l.includes("%")&&!l.includes(" ")&&l===o.borderTopRightRadius&&l===o.borderBottomRightRadius&&l===o.borderBottomLeftRadius?Math.min(parseFloat(l)||0,e/2,r/2):tn.map(g=>{const[u="0",b=u]=o[`border${g}Radius`].split(" ");return{x:Math.max(0,To(u,e)),y:Math.max(0,To(b,r))}})}const Ha=o=>typeof o=="number"?o>0:o.some(e=>e.x>0&&e.y>0),on=(o,e)=>typeof o=="number"?Math.max(0,o-e):o.map(r=>({x:Math.max(0,r.x-e),y:Math.max(0,r.y-e)})),Vo=o=>!!o&&o!=="transparent"&&!/rgba\(.*,\s*0\)$/.test(o)&&!/\/\s*0\)$/.test(o);function ro(o,e){const r=[];let d=0,l=0;for(let g=0;g<o.length;g++){const u=o[g];u==="("?d++:u===")"?d--:u===e&&d===0&&(r.push(o.slice(l,g)),l=g+1)}return r.push(o.slice(l)),r.map(g=>g.trim()).filter(Boolean)}const To=(o,e)=>o.endsWith("%")?e*parseFloat(o)/100:parseFloat(o)||0;function Po(o,e){if(!o)return e/2;const r=/^calc\(([-\d.]+)% ([+-]) ([\d.]+)px\)$/.exec(o);return r?e*Number(r[1])/100+(r[2]==="-"?-1:1)*Number(r[3]):/^-?[\d.]/.test(o)?To(o,e):o==="left"||o==="top"?0:o==="right"||o==="bottom"?e:e/2}function pa(o,e,r){let[d,l,g,u]=ro(o," ");return u?[d==="right"?e-Po(l,e):Po(l,e),g==="bottom"?r-Po(u,r):Po(u,r)]:((d==="top"||d==="bottom"||l==="left"||l==="right")&&([d,l]=[l,d]),[Po(d,e),Po(l,r)])}const Ta=new WeakMap;function zo(o,e=""){const r=Ta.get(o);if(r&&r.key===e)return r.ok;let d=!1;try{const l=document.createElement("canvas");l.width=l.height=1;const g=l.getContext("2d",{willReadFrequently:!0});g&&(g.drawImage(o,0,0,1,1),g.getImageData(0,0,1,1),d=!0)}catch{}return Ta.set(o,{key:e,ok:d}),d}const ia=new WeakMap;function wa(o,e){if(o.complete)return o.naturalWidth>0;if(!e)return!1;let r=ia.get(o);if(!r){const d=r=new Set;ia.set(o,d),o.addEventListener("load",()=>{ia.delete(o),d.forEach(l=>l())},{once:!0})}return r.add(e),!1}const an=o=>{try{const e=new URL(o,location.href);return e.protocol==="data:"||e.protocol==="blob:"||e.origin===location.origin}catch{return!1}},ea=new Map;function Ya(o){let e=ea.get(o);return e||(ea.size>200&&ea.clear(),e=new Image,an(o)||(e.crossOrigin="anonymous"),e.decoding="async",e.src=o,ea.set(o,e)),e}function Ra(o,e,r,d,l,g,u){const b=u.objectFit;let y=l.w,E=l.h;if(b!=="fill"){const C=Math.min(l.w/r,l.h/d),U=b==="cover"?Math.max(l.w/r,l.h/d):b==="none"?1:b==="scale-down"?Math.min(1,C):C;y=r*U,E=d*U}const[h,f]=pa(u.objectPosition,l.w-y,l.h-E),S=Ha(g)||y>l.w+.5||E>l.h+.5;S&&(o.save(),o.beginPath(),o.roundRect(l.x,l.y,l.w,l.h,g),o.clip()),o.drawImage(e,l.x+h,l.y+f,y,E),S&&o.restore()}const ka=new WeakMap;let Ba=!1;function nn(o,e,r,d,l,g){if(Ba)return;const u=`${r}|${g}|${Math.round(d.w)}x${Math.round(d.h)}`;let b=ka.get(e);if(!b||b.key!==u){const y=e.cloneNode(!0),E=[e,...e.querySelectorAll("*")],h=[y,...y.querySelectorAll("*")];E.forEach((S,C)=>{const U=getComputedStyle(S),V=h[C];V.removeAttribute("class"),V.style.fill=U.fill,V.style.stroke=U.stroke,V.style.animation="none"}),y.setAttribute("xmlns","http://www.w3.org/2000/svg"),y.setAttribute("width",String(d.w)),y.setAttribute("height",String(d.h)),y.style.color=r;const f=new Image;f.src=`data:image/svg+xml;charset=utf-8,${encodeURIComponent(new XMLSerializer().serializeToString(y))}`,b={key:u,image:f},ka.set(e,b)}wa(b.image,l)&&(zo(b.image)?o.drawImage(b.image,d.x,d.y,d.w,d.h):Ba=!0)}function Ca(o,e){const r=[];for(const d of o){const l=ro(d," "),g=[];for(;l.length&&/^-?[\d.]+(%|px)$/.test(l[l.length-1]);)g.unshift(l.pop());if(!l.length)continue;const u=l.join(" ").replace(/currentcolor/gi,e);g.length||r.push({color:u,at:null,px:!1});for(const b of g)r.push({color:u,at:parseFloat(b),px:b.endsWith("px")})}return r.length>1?r:null}function qa(o,e){const r=/^url\((['"]?)(.*)\1\)$/.exec(o);if(r)return{kind:"url",src:r[2]};const d=/^(repeating-)?(linear|radial)-gradient\(([\s\S]*)\)$/.exec(o);if(!d)return null;const l=!!d[1],g=ro(d[3],","),u=g[0]??"",b=u.replace(/\bin\s+[\w-]+(\s+\w+\s+hue)?/i,"").trim(),y=b===""&&u!=="";if(d[2]==="linear"){let U=Math.PI,V="",Y=y;if(/^to\s/.test(b)){const q=/top/.test(b)?"t":/bottom/.test(b)?"b":"",T=/left/.test(b)?"l":/right/.test(b)?"r":"";q&&T?V=q+T:U={t:0,r:Math.PI/2,b:Math.PI,l:Math.PI*1.5}[q||T]??Math.PI,Y=!0}else if(/^-?[\d.]+(deg|grad|rad|turn)$/.test(b)){const q=parseFloat(b);U=b.endsWith("turn")?q*Math.PI*2:b.endsWith("grad")?q*Math.PI/200:b.endsWith("rad")?q:q*Math.PI/180,Y=!0}const oe=Ca(Y?g.slice(1):g,e);return oe&&{kind:"linear",repeating:l,stops:oe,angle:U,corner:V}}const E=y||/^(circle|ellipse|closest-|farthest-|at\s|-?[\d.]+(px|%))/.test(b),[h="",f="center"]=E?b.split(/\s*\bat\s+/):[],S=h.match(/-?[\d.]+(px|%)/g)??[],C=Ca(E?g.slice(1):g,e);return C&&{kind:"radial",repeating:l,stops:C,circle:/circle/.test(h)||S.length===1,extent:/(closest|farthest)-(side|corner)/.exec(h)?.[0]??"farthest-corner",size:S,at:f}}const ta=new Map;function sn(o){const e=o.backgroundImage,r=/currentcolor/i.test(e)?`${e}|${o.color}`:e;let d=ta.get(r);return d||(ta.size>300&&ta.clear(),d=ro(e,",").map(l=>qa(l,o.color)),ta.set(r,d)),d}function La(o){const e=/^rgba?\(\s*([\d.]+)\s*,\s*([\d.]+)\s*,\s*([\d.]+)/.exec(o);if(e)return`rgba(${e[1]}, ${e[2]}, ${e[3]}, 0)`;const r=/^([a-z-]+\([^/)]+?)\s*(\/[^)]*)?\)$/.exec(o);return r?`${r[1]} / 0)`:o}function Fa(o,e,r,d=1){const l=o.map(h=>h.at===null?null:h.px?h.at/Math.max(e,1e-6):h.at/100);l[0]===null&&(l[0]=0),l[l.length-1]===null&&(l[l.length-1]=1);for(let h=1;h<l.length;h++){if(l[h]===null){let f=h;for(;l[f]===null;)f++;const S=l[h-1],C=Math.max(l[f],S);for(let U=h;U<f;U++)l[U]=S+(C-S)*(U-h+1)/(f-h+1)}l[h]=Math.max(l[h],l[h-1])}let g=[];o.forEach((h,f)=>{const S=l[f],C=o[f-1],U=o[f+1],V=!Vo(h.color),Y=V&&!!C&&Vo(C.color),oe=V&&!!U&&Vo(U.color);Y&&g.push([S,La(C.color)]),oe&&g.push([S,La(U.color)]),!Y&&!oe&&g.push([S,h.color])});let u=g[0][0],b=g[g.length-1][0];const y=b-u;if(r&&y>1e-4){const h=Math.floor(-u/y),f=Math.ceil((d-u)/y)-h;if(f>200)return null;const S=g;g=[];for(let C=h;C<h+f;C++)for(const[U,V]of S)g.push([U+C*y,V]);u+=h*y,b=u+f*y}const E=Math.max(b-u,.02/Math.max(e,1e-6));return{from:u,to:u+E,stops:g.map(([h,f])=>[Math.min(1,Math.max(0,(h-u)/E)),f])}}function ja(o,e,r,d){if(e.kind==="linear"){let U=e.angle;if(e.corner){const I=Math.atan2(d,r);U={tr:I,br:Math.PI-I,bl:Math.PI+I,tl:-I}[e.corner]??I}const V=Math.sin(U),Y=Math.cos(U),oe=Math.abs(r*V)+Math.abs(d*Y),q=Fa(e.stops,oe,e.repeating);if(!q)return;const T=I=>r/2+V*oe*(I-.5),v=I=>d/2-Y*oe*(I-.5),te=o.createLinearGradient(T(q.from),v(q.from),T(q.to),v(q.to));for(const[I,xe]of q.stops)te.addColorStop(I,xe);o.fillStyle=te,o.fillRect(0,0,r,d);return}const[l,g]=pa(e.at,r,d),u=[Math.abs(l),Math.abs(r-l)],b=[Math.abs(g),Math.abs(d-g)],y=e.extent.startsWith("closest")?Math.min:Math.max;let E=y(...u),h=y(...b);if(e.size.length?(E=To(e.size[0],r),h=e.size[1]?To(e.size[1],d):E):e.circle?E=h=e.extent.endsWith("corner")?Math.hypot(E,h):y(E,h):e.extent.endsWith("corner")&&(E*=Math.SQRT2,h*=Math.SQRT2),E<.01||h<.01)return;const f=Fa(e.stops,E,e.repeating,Math.hypot(Math.max(...u)/E,Math.max(...b)/h));if(!f)return;const S=Math.max(0,E*f.from),C=o.createRadialGradient(0,0,S,0,0,Math.max(E*f.to,S+.001));for(const[U,V]of f.stops)C.addColorStop(U,V);o.save(),o.translate(l,g),o.scale(1,h/E),o.fillStyle=C,o.fillRect(-l,-g*E/h,r,d*E/h),o.restore()}function rn(o,e,r,d,l){const g=sn(e),u=ro(e.backgroundSize,","),b=ro(e.backgroundPosition,","),y=ro(e.backgroundRepeat,",");for(let E=g.length-1;E>=0;E--){const h=g[E];if(!h)continue;let f=null,S=r.w,C=r.h;if(h.kind==="url"){if(f=Ya(h.src),!wa(f,l)||!zo(f))continue;S=f.naturalWidth,C=f.naturalHeight}const U=u[E%u.length]??"auto";if(U==="cover"||U==="contain"){const ee=(U==="cover"?Math.max:Math.min)(r.w/S,r.h/C);S*=ee,C*=ee}else{const[ee="auto",L="auto"]=ro(U," "),fe=S/C;ee!=="auto"&&(S=To(ee,r.w)),L!=="auto"&&(C=To(L,r.h)),f&&ee!=="auto"&&L==="auto"&&(C=S/fe),f&&ee==="auto"&&L!=="auto"&&(S=C*fe)}if(!(S>=.5&&C>=.5))continue;const[V,Y]=pa(b[E%b.length]??"0% 0%",r.w-S,r.h-C),oe=y[E%y.length]??"repeat",[q,T=q]=oe.split(" "),v=oe!=="repeat-y"&&q!=="no-repeat",te=oe!=="repeat-x"&&T!=="no-repeat",I=r.x+V,xe=r.y+Y,he=v?Math.floor((d.x-I)/S):0,re=v?Math.floor((d.x+d.w-I-.01)/S):0,ve=te?Math.floor((d.y-xe)/C):0,Se=te?Math.floor((d.y+d.h-xe-.01)/C):0;if(!((re-he+1)*(Se-ve+1)>400))try{for(let ee=ve;ee<=Se;ee++)for(let L=he;L<=re;L++)o.save(),o.translate(I+L*S,xe+ee*C),f?o.drawImage(f,0,0,S,C):ja(o,h,S,C),o.restore()}catch{o.restore()}}}function ln(o,e,r,d,l,g,u,b){const y=e.textContent??"";let E=y.replace(/\s+/g," ").trim();if(!E)return;b.selectNodeContents(e);const h=[...b.getClientRects()].filter(T=>T.width>.5);if(!h.some(u))return;const f=r.textTransform;f==="uppercase"?E=E.toLocaleUpperCase(g):f==="lowercase"?E=E.toLocaleLowerCase(g):f==="capitalize"&&(E=E.replace(/(^|\s)(\S)/g,(T,v,te)=>v+te.toUpperCase()));const S=r.direction==="rtl";o.font=`${r.fontStyle} ${r.fontWeight} ${r.fontSize} ${r.fontFamily}`,"letterSpacing"in o&&(o.letterSpacing=r.letterSpacing==="normal"?"0px":r.letterSpacing),o.direction=S?"rtl":"ltr",o.textAlign="left",o.fillStyle=r.color,o.textBaseline="alphabetic";const C=o.measureText("Hgİş"),U=C.fontBoundingBoxAscent,V=C.fontBoundingBoxDescent,Y=o.measureText(" ").width,oe=E.split(" ");let q=0;h.forEach((T,v)=>{let te="";if(v===h.length-1)te=oe.slice(q).join(" ");else for(;q<oe.length;){const he=te?`${te} ${oe[q]}`:oe[q];if(te&&o.measureText(he).width>T.width+1)break;te=he,q++}if(!te||!u(T))return;const I=v===0&&!S&&/^\s/.test(y)&&T.width-o.measureText(te).width>Y*.5?Y:0,xe=T.top-l+(T.height-(U+V))/2+U;o.fillText(te,T.left-d+I,xe)})}let so;function cn(o,e,r,d){const l=o.getTransform(),g=l.a,u=l.d,b=Math.max(0,Math.floor(e.x*g+l.e)),y=Math.max(0,Math.floor(e.y*u+l.f)),E=Math.min(o.canvas.width,Math.ceil((e.x+e.w)*g+l.e))-b,h=Math.min(o.canvas.height,Math.ceil((e.y+e.h)*u+l.f))-y;if(E<1||h<1)return;const f=Math.ceil(d*g*3);so??(so=document.createElement("canvas")),so.width=E+2*f,so.height=h+2*f;const S=so.getContext("2d");S&&(S.imageSmoothingEnabled=!1,S.drawImage(o.canvas,b,y,E,h,f,f,E,h),S.drawImage(so,f,f,1,h,0,f,f,h),S.drawImage(so,f+E-1,f,1,h,f+E,f,f,h),S.drawImage(so,0,f,E+2*f,1,0,0,E+2*f,f),S.drawImage(so,0,f+h-1,E+2*f,1,0,f+h,E+2*f,f),o.save(),o.beginPath(),o.roundRect(e.x,e.y,e.w,e.h,r),o.clip(),o.setTransform(1,0,0,1,0,0),o.globalAlpha=1,o.clearRect(b,y,E,h),o.filter=`blur(${d*g}px)`,o.drawImage(so,b-f,y-f),o.restore())}function hn(o,e){const r=o.maskImage||o.webkitMaskImage;if(!r||r==="none"||!r.includes("gradient(")||ro(r,",").length!==1)return null;const d=o.maskSize||"auto",l=o.maskPosition||"0% 0%";if(d!=="auto"&&d!=="auto auto"||!/^(0%|0px) (0%|0px)$/.test(l))return null;const u=/gradient\(\s*(to\s+(left|right)\s*,|(90|270|-90)deg)/.test(r)?e.w:e.h,b=r.replace(/calc\(\s*(-?[\d.]+)%\s*([+-])\s*([\d.]+)px\s*\)/g,(E,h,f,S)=>`${u*Number(h)/100+(f==="-"?-1:1)*Number(S)}px`);if(b.includes("calc("))return null;const y=qa(b,o.color);return y&&y.kind!=="url"?y:null}const la=[];let Yo=0;function dn(o,e,r,d){const l=o.getTransform(),g=Math.max(0,Math.floor(e.x*l.a+l.e)),u=Math.max(0,Math.floor(e.y*l.d+l.f)),b=Math.min(o.canvas.width,Math.ceil((e.x+e.w)*l.a+l.e))-g,y=Math.min(o.canvas.height,Math.ceil((e.y+e.h)*l.d+l.f))-u;if(b<1||y<1)return;const E=la[Yo]??(la[Yo]=[document.createElement("canvas"),document.createElement("canvas")]),h=E.map(C=>(C.width=b,C.height=y,C.getContext("2d"))),[f,S]=h;if(!f||!S)return void d();f.drawImage(o.canvas,g,u,b,y,0,0,b,y),o.save(),o.beginPath(),o.rect(e.x,e.y,e.w,e.h),o.clip(),Yo++;try{d()}finally{Yo--,o.restore()}S.drawImage(o.canvas,g,u,b,y,0,0,b,y);try{for(const[C,U]of[[f,"destination-out"],[S,"destination-in"]])C.globalCompositeOperation=U,C.setTransform(l.a,0,0,l.d,l.e-g+e.x*l.a,l.f-u+e.y*l.d),ja(C,r,e.w,e.h),C.setTransform(1,0,0,1,0,0),C.globalCompositeOperation="source-over"}catch{return}o.save(),o.setTransform(1,0,0,1,0,0),o.globalAlpha=1,o.filter="none",o.clearRect(g,u,b,y),o.drawImage(E[0],g,u),o.globalCompositeOperation="lighter",o.drawImage(E[1],g,u),o.restore()}function un(o,e){const r=o.position!=="static",d=(r||e)&&o.zIndex!=="auto"&&parseInt(o.zIndex,10)||0;return d?[d<0?0:3,d]:[r||o.opacity!=="1"||o.transform!=="none"||o.filter!=="none"||o.isolation==="isolate"||(o.backdropFilter||"none")!=="none"?2:1,0]}function fn(o,e){if(!o||o==="none")return null;const r=/^path\((?:[a-z-]+\s*,\s*)?["'](.*)["']\)$/s.exec(o);if(r){const V=new Path2D;return V.addPath(new Path2D(r[1]),new DOMMatrix().translate(e.x,e.y)),V}const d=/^inset\((.*)\)$/s.exec(o);if(!d)return null;const[l,g=""]=d[1].split(/\s+round\s+/),u=(V,Y)=>V.endsWith("%")?parseFloat(V)/100*Y:parseFloat(V)||0,b=l.trim().split(/\s+/),y=u(b[0],e.h),E=u(b[1]??b[0],e.w),h=u(b[2]??b[0],e.h),f=u(b[3]??b[1]??b[0],e.w),S=Math.max(0,e.w-f-E),C=Math.max(0,e.h-y-h),U=new Path2D;return U.roundRect(e.x+f,e.y+y,S,C,Math.min(g?u(g.trim().split(/\s+/)[0],Math.min(S,C)):0,S/2,C/2)),U}const gn=["Top","Right","Bottom","Left"],Do=(o,e)=>[2*o[0]-e[0],2*o[1]-e[1]],Aa=o=>o.width<=0||o.height<=0||o.width<=1&&o.height<=1;let ca;function mn(o){if(ca?.of===o)return ca.is;let e;try{e=Intl.getCanonicalLocales(o)[0]}catch{}return ca={of:o,is:e},e}function Va(o,e,r){const{origin:d,region:l,pinnedIn:g,skip:u,onStale:b,cacheKey:y=document.documentElement.className,found:E}=r,h=d.left,f=d.top,S=[],C=T=>!l||T.right>l.left&&T.left<l.right&&T.bottom>l.top&&T.top<l.bottom,U=mn(document.documentElement.lang),V=document.createRange(),Y=(T,v,te=!1,I=getComputedStyle(T),xe)=>{if(u?.(T))return;const he=I.display;if(he==="none"||I.visibility==="hidden")return;const re=v*Number(I.opacity);if(re<.01)return;const ve=te||T===e?"":I.position;if(ve==="fixed"||ve==="sticky"){S.push({element:T,opacity:v}),E?.pinned.push(T);return}const Se=()=>{const W=/flex|grid/.test(he),Z=[];if(I.contentVisibility==="hidden")return;const j=T instanceof HTMLDetailsElement&&!T.open?T.querySelector(":scope > summary"):void 0;for(const z of T.childNodes){if(j!==void 0&&z!==j)continue;if(!(z instanceof Element)){Z.push({node:z,childStyle:null,layer:1,z:0});continue}const ae=getComputedStyle(z);let ue;const De=ae.position;if(De!=="fixed"&&De!=="sticky"&&ae.display!=="contents"&&(ue=z.getBoundingClientRect(),Aa(ue)||!C(ue)))continue;const[Ee,Je]=un(ae,W);Z.push({node:z,childStyle:ae,layer:Ee,z:Je,rect:ue})}Z.sort((z,ae)=>z.layer-ae.layer||z.z-ae.z);for(const{node:z,childStyle:ae,rect:ue}of Z)ae?Y(z,re,!1,ae,ue):z.nodeType===Node.TEXT_NODE&&(o.globalAlpha=re,ln(o,z,I,h,f,U,C,V))};if(he==="contents"){Se();return}const ee=xe??T.getBoundingClientRect();if(Aa(ee)||!C(ee))return;if(E){if(te)E.touched=!0;else if(!E.loose){const W=T.style;E.loose=I.animationName!=="none"||I.backgroundImage!=="none"&&I.backgroundAttachment.includes("fixed")||!!W&&!!(W.transform||W.translate||W.rotate||W.scale)}}const L={x:ee.left-h,y:ee.top-f,w:ee.width,h:ee.height},fe=fn(I.clipPath,L);fe&&(o.save(),o.clip(fe));try{const W=hn(I,L);W?dn(o,L,W,()=>q(T,I,ee,L,re,Se,he==="inline")):q(T,I,ee,L,re,Se,he==="inline")}finally{fe&&o.restore()}},oe=(T,v,te)=>{const I=T.backgroundClip!=="text",xe=I?T.backgroundColor:"";if(I&&Vo(xe)&&(o.beginPath(),o.roundRect(v.x,v.y,v.w,v.h,te()),o.fillStyle=xe,o.fill()),I&&T.backgroundImage!=="none"){const he={...v};l&&(he.x=Math.max(v.x,l.left-h),he.y=Math.max(v.y,l.top-f),he.w=Math.min(v.x+v.w,l.right-h)-he.x,he.h=Math.min(v.y+v.h,l.bottom-f)-he.y);const re=T.backgroundAttachment.includes("fixed")?{x:-h,y:-f,w:innerWidth,h:innerHeight}:v;o.save(),o.beginPath(),o.roundRect(v.x,v.y,v.w,v.h,te()),o.clip(),rn(o,T,re,he,b),o.restore()}if(T.borderWidth!=="0px"){const he=gn.map(Z=>({width:parseFloat(T[`border${Z}Width`])||0,line:T[`border${Z}Style`],color:T[`border${Z}Color`]})),[re,ve,Se,ee]=he.map(Z=>Z.width),L=he.every(Z=>Z.width===re&&Z.line===he[0].line&&Z.color===he[0].color),fe=[[v.x,v.y],[v.x+v.w,v.y],[v.x+v.w,v.y+v.h],[v.x,v.y+v.h]],W=[[v.x+ee,v.y+re],[v.x+v.w-ve,v.y+re],[v.x+v.w-ve,v.y+v.h-Se],[v.x+ee,v.y+v.h-Se]];he.forEach(({width:Z,line:j,color:z},ae)=>{if(!(!(Z>0)||j==="none"||!Vo(z)||L&&ae>0)){if(o.save(),o.beginPath(),L)o.roundRect(v.x+Z/2,v.y+Z/2,v.w-Z,v.h-Z,on(te(),Z/2));else{const[ue,De,Ee,Je]=[fe[ae],fe[(ae+1)%4],W[(ae+1)%4],W[ae]];Ha(te())&&(o.roundRect(v.x,v.y,v.w,v.h,te()),o.clip(),o.beginPath());for(const[ct,$t]of[Do(ue,Je),Do(De,Ee),Do(Ee,De),Do(Je,ue)])o.lineTo(ct,$t);o.clip(),o.beginPath();const Xe=[(ue[0]+Je[0])/2,(ue[1]+Je[1])/2],Dt=[(De[0]+Ee[0])/2,(De[1]+Ee[1])/2];o.moveTo(...Do(Xe,Dt)),o.lineTo(...Do(Dt,Xe))}o.lineWidth=Z,o.strokeStyle=z,o.setLineDash(j==="dashed"?[4,3]:[]),o.stroke(),o.restore()}})}},q=(T,v,te,I,xe,he,re)=>{let ve;const Se=()=>ve??(ve=Ea(v,te.width,te.height)),ee=/blur\(([\d.]+)px\)/.exec(v.backdropFilter);ee&&cn(o,I,Se(),Number(ee[1])),o.globalAlpha=xe;const L=re?T.getClientRects():void 0;if(L&&L.length>1){const W=(v.boxDecorationBreak||v.getPropertyValue("-webkit-box-decoration-break"))==="clone",Z=v.direction==="rtl";let j=0;for(const ae of L)j+=ae.width;let z=0;for(const ae of L){const ue={x:ae.left-h,y:ae.top-f,w:ae.width,h:ae.height};o.save(),o.beginPath(),o.rect(ue.x,ue.y,ue.w,ue.h),o.clip(),W||(ue.x-=Z?j-z-ae.width:z,ue.w=j),z+=ae.width;let De;oe(v,ue,()=>De??(De=Ea(v,ue.w,ue.h))),o.restore()}}else oe(v,I,Se);if(T instanceof SVGSVGElement){nn(o,T,v.color,I,b,y);return}if(T instanceof HTMLCanvasElement){T.width&&T.height&&zo(T)&&o.drawImage(T,I.x,I.y,I.w,I.h);return}if(T instanceof HTMLImageElement){const W=T.currentSrc||T.src;if(!W)return;const Z=T.complete&&T.naturalWidth&&zo(T,W)?T:Ya(W);wa(Z,b)&&zo(Z,W)&&Ra(o,Z,Z.naturalWidth,Z.naturalHeight,I,Se(),v);return}if(T instanceof HTMLVideoElement){T.readyState>=2&&T.videoWidth&&zo(T,T.currentSrc)&&Ra(o,T,T.videoWidth,T.videoHeight,I,Se(),v);return}const fe=T!==e&&v.overflow!=="visible"&&T!==document.body&&T!==document.documentElement;fe&&(o.save(),o.beginPath(),o.roundRect(I.x,I.y,I.w,I.h,Se()),o.clip()),he(),fe&&o.restore()};Y(e,1);for(let T=0;T<S.length;T++){if(g){const v=S[T].element.getBoundingClientRect();if(!(v.right>g.left&&v.left<g.right&&v.bottom>g.top&&v.top<g.bottom))continue}Y(S[T].element,S[T].opacity,!0)}o.globalAlpha=1}function Ka(o,e,r,d,l){Va(o,e,{...l,origin:r,region:{left:r.left-d,top:r.top-d,right:r.left+r.width+d,bottom:r.top+r.height+d}})}function st(o,e,{omega:r,zeta:d},l){const g=o.x-e;if(d>.9995){const y=o.v+r*g,E=Math.exp(-r*l);o.x=e+(g+y*l)*E,o.v=(o.v-r*y*l)*E}else{const y=r*Math.sqrt(1-d*d),E=(o.v+d*r*g)/y,h=Math.exp(-d*r*l),f=Math.cos(y*l),S=Math.sin(y*l),C=(g*f+E*S)*h;o.x=e+C,o.v=h*y*(E*f-g*S)-d*r*C}const u=Math.max(1,Math.abs(e)),b=Math.abs(o.x-e)<5e-4*u&&Math.abs(o.v)<.005*u;return b&&(o.x=e,o.v=0),!b}const Ko={amount:3.55,stack:3,select:.45,selectReach:1.6,selectSpread:1.2,selectLeave:.5,reach:1.65,spread:3,hold:.2,riseSpeed:60,fadeSpeed:5.5,spreadSpeed:5,cover:.9,coverUntil:.1,coverFadeSpeed:10,halo:.35},pe={line:1,band:.7,depth:.58,fall:1,soft:1,gain:1.8,dim:.65,under:.08,underFull:.24,reach:.55,reachMin:24,reachMax:96,near:.25,mid:.35,far:.4,bounce:.6,tint:1,fade:600},ga={...Ko,reach:.7,spread:.7,riseSpeed:24,coverUntil:.5},pn={hold:.05,riseSpeed:90,fadeSpeed:11,spreadSpeed:10};({...Ko});({...ga});const Kt={strength:.3,strengthDark:.16,press:1,size:.9,sizeMin:36,sizeMax:180,rise:.24,riseBounce:.2,fade:.42},yt={press:{omega:16,zeta:.6},hoverX:{omega:17,zeta:.42},hoverY:{omega:12,zeta:.34},dropletOut:{omega:5,zeta:.72},dropletIn:{omega:13,zeta:.7},budBody:{omega:9,zeta:.6},budOut:{omega:10.8,zeta:.75},budIn:{omega:31.46,zeta:1},slide:{omega:14,zeta:.75},drag:{omega:40,zeta:.999}},Pe={smallUntil:72,smallReach:4,smallReachPerPx:.15,reach:3,reachPerPx:.04,reachMax:10,resistance:.55,follow:.18,followPerPx:5e-4,release:.5,releaseBounce:.42,stretch:.5,stretchPerSpeed:7e-5,stretchPerDrift:5e-5,smallStretchMax:.2,stretchMax:.12,driftIn:12,driftOut:10},wo={on:!0,reach:1.2,reachMin:2,reachMax:6,light:.07,lightFade:1};function Ja(o){return Math.min(Math.max(wo.reach*o,wo.reachMin),Math.max(wo.reachMin,wo.reachMax))}const Jt={wait:.117,lead:.05,stagger:.02,from:.5,seed:.35,grown:.55,grownStep:.05,overshoot:.06,softness:.26},ha=new WeakSet,wn=`[data-glass-tempo=quick]{--glass-swap-time:.25s;--glass-swap-ease:cubic-bezier(0.23,1,0.32,1);--glass-letter-time:.25s;--glass-letter-ease:cubic-bezier(0.23,1,0.32,1)}
[data-glass-tempo=default]{--glass-swap-time:.38s;--glass-swap-ease:cubic-bezier(.2,.8,.2,1);--glass-letter-time:.4s;--glass-letter-ease:ease-out}`;function Na(o,e,r=.55){return e>0?Math.sign(o)*e*(1-1/(Math.abs(o)*r/e+1)):0}const Me=(o,e,r)=>o+(e-o)*r,$=(o,e=0,r=1)=>Math.max(e,Math.min(r,o)),Qt=(o,e,r)=>{const d=$((r-o)/(e-o));return d*d*(3-2*d)},Io=(o,e,r)=>[Me(o[0],e[0],r),Me(o[1],e[1],r),Me(o[2],e[2],r)],xn=o=>`rgb(${Math.round(o[0]*255)} ${Math.round(o[1]*255)} ${Math.round(o[2]*255)})`,bn=o=>!!o&&o!=="transparent"&&!/rgba\(.*,\s*0\)$/.test(o)&&!/\/\s*0\)$/.test(o);function Qa(o){for(let e=o;e;e=e.parentElement){const r=getComputedStyle(e).backgroundColor;if(bn(r))return r}return getComputedStyle(document.documentElement).colorScheme.includes("dark")?"black":"white"}const jo=120,Pa=["uDrops[0]","uDrops[1]","uDrops[2]","uDrops[3]"],vn=`#version 300 es
in vec2 a;
void main() { gl_Position = vec4(a, 0.0, 1.0); }
`,yn=`#version 300 es
precision highp float;
uniform sampler2D uWas, uNext;
uniform vec4 uMix;
out vec4 o;
void main() {
  vec2 st = gl_FragCoord.xy / vec2(textureSize(uNext, 0)) + uMix.xy;
  o = mix(textureLod(uWas, st, 0.0), texelFetch(uNext, ivec2(gl_FragCoord.xy), 0), uMix.z);
}
`,Mn=`#version 300 es
precision highp float;
uniform vec2 uSize, uCenter, uHalf, uLightDir, uRoom;
uniform float uUnit, uDevicePx, uRadius, uBevel, uBodyX, uBand, uFieldRadius;
// The body's four corners, where they differ (GlassLens.corners): top left, top right, bottom
// right, bottom left. uCorners is their radius, uFieldCorners the radius the bend follows at each
// (as uRadius and uFieldRadius, which all four equal on every other glass).
uniform vec4 uCorners, uFieldCorners;
uniform vec3 uDrop;
// More droplets (GlassLens.droplets), four at most: centre, radius, bridge softness.
uniform vec4 uDrops[4];
uniform float uDropCount;
uniform vec4 uBlob;
uniform vec2 uBlobShape, uBlobNeck, uBlobFade;
uniform float uRim, uCaustic, uInner, uTopRefl, uTopBase, uRimWidth, uFresnel;
uniform float uShadow, uShadowSoft, uShadowOffset, uShadowFlush;
uniform float uLightMix, uEdgeClear;
uniform vec3 uSurface, uColor, uBorder;
uniform float uBorderWidth, uBorderAlpha;
// An outline (GlassLens.outline): its colour and opacity, and its width.
uniform vec4 uOutline;
uniform float uOutlineWidth;
uniform sampler2D uBack, uFront;
uniform float uTextured, uRefract, uMag, uDisp, uBlurCenter, uBlurEdge, uBlurShift, uFrost, uFrostBlur, uFrostMix;
uniform float uFrostEdge, uSaturation, uBendCurve, uEdgeBand;
uniform vec2 uRadial;
uniform vec4 uBezel;
uniform float uBezelShine;
uniform vec4 uGlow;
uniform vec2 uGlowHalo;
uniform float uGlowBlob;
uniform vec4 uLight;
uniform vec4 uBlobMat;
uniform vec4 uBlobLine;
uniform vec4 uBlobLook;
// The frost of large glass, worked out beforehand at a fraction of the size (FROST_PASS in the
// engine). uFrostPass.x: 0 = no such picture, the frost is worked out here as ever; 1 = this draw
// is that picture; 2 = this draw reads it. Then how many pixels one of its texels covers each
// way, and 1 / (that x the picture's size), to find a pixel in it.
uniform sampler2D uFrostPic;
uniform vec4 uFrostPass;
// How many halvings smaller the picture of the page was painted (BACK_SKIP in the engine): its
// mip levels are read that many lower.
uniform float uBackSkip;
uniform float uCssPx;
uniform sampler2D uAround;
uniform vec4 uAroundBox;
uniform float uAroundScale, uReach;
uniform vec4 uMirror, uSeen;
uniform vec2 uBounce;
uniform float uFall, uSoft;
uniform vec2 uUnder;
// The glass this one melts into (COHESION), up to four, in this glass's design units. uNear: centre
// (from the lens centre) and half size. uNearShape: corner radius, the radius its bend follows (as
// uFieldRadius), the bridge's softness, bevel. What the two share across the bridge: uNearTint
// (tint colour and how much of it covers clear glass, or the colour of tinted glass), uNearLine
// (rim line colour and opacity), uNearLook (bend, 1 = clear, rim line width, cursor light angle),
// uNearShade (shadow, its softness and offset, its design unit in this glass's), uNearMirror (as
// uMirror.z, uReach and uSoft, and how much it mirrors, × this glass's) and the light of a press,
// uNearGlow and uNearLight (as uGlow and uLight).
// uNearPair: 1 = that glass's canvas lies over this one's; how joined the two are (0 = apart, 1 =
// the bridge between them has some body: the light of a press on either fills both).
uniform float uNearCount;
uniform vec4 uNear[4], uNearShape[4], uNearTint[4], uNearLine[4], uNearLook[4], uNearShade[4], uNearMirror[4], uNearGlow[4], uNearLight[4];
uniform vec2 uNearPair[4];
// How far the light of a press runs into the glass it reaches before it has faded (× its half height).
uniform float uNearFade;
out vec4 outColor;

// design units -> texture uv (textures are uploaded flipped: top row at v = 1)
vec2 toUv(vec2 d) {
  vec2 q = d * uUnit;
  return clamp(vec2(q.x / uSize.x, 1.0 - q.y / uSize.y), vec2(0.0005), vec2(0.9995));
}
vec3 backdrop(vec2 st, float lod) {
  vec4 c = textureLod(uBack, st, max(lod - uBackSkip, 0.0));
  return c.rgb + (1.0 - c.a) * uSurface;
}
// What surrounds the glass (GlassLens.reflection), at a point of the canvas in design units and
// blurred over spread. Where the picture is empty, or there is none, it is the surface colour.
vec3 around(vec2 d, float spread) {
  vec2 st = clamp((d - uAroundBox.xy) / uAroundBox.zw, vec2(0.002), vec2(0.998));
  vec4 c = textureLod(uAround, vec2(st.x, 1.0 - st.y), log2(max(spread * uAroundScale, 1.0)));
  return c.rgb + (1.0 - c.a) * uSurface;
}
// Frosted glass: the backdrop under a gaussian blur of deviation sigma (design units),
// gathered from 32 taps on a golden-angle spiral out to 2.5 deviations. Each tap reads a
// mip about as wide as the gap between taps, so the frost stays smooth while the backdrop moves.
vec3 frosted(vec2 p, float sigma) {
  float lod = max(log2(sigma * 0.8 * uUnit) - 0.5, 0.0);
  vec3 sum = vec3(0.0);
  float total = 0.0;
  for (int i = 0; i < 32; i++) {
    float f = float(i) + 0.5;
    float r = sqrt(f / 32.0) * 2.5 * sigma;
    float a = f * 2.39996323;
    float w = exp(-0.5 * r * r / (sigma * sigma));
    sum += backdrop(toUv(p + r * vec2(cos(a), sin(a))), lod) * w;
    total += w;
  }
  return sum / total;
}
// The sharp bend: the backdrop at p pushed by bend, its colours split slightly.
vec3 bent(vec2 p, vec2 bend, float split, float lod) {
  return vec3(
    backdrop(toUv(p + bend * (1.0 + split)), lod).r,
    backdrop(toUv(p + bend), lod).g,
    backdrop(toUv(p + bend * (1.0 - split)), lod).b);
}
float roundRect(vec2 p, vec2 b, float r) {
  vec2 q = abs(p) - b + r;
  return length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - r;
}
// The body: a rounded box with a radius of its own in each corner. (The four distances agree
// where the quadrants meet: away from a corner, a rounded box does not depend on its radius.)
float bodyRect(vec2 p, vec4 r) {
  return roundRect(p, uHalf, p.x < 0.0 ? (p.y < 0.0 ? r.x : r.w) : (p.y < 0.0 ? r.y : r.z));
}
float melt(float a, float b, float k) {
  float h = clamp(0.5 + 0.5 * (a - b) / k, 0.0, 1.0);
  return mix(a, b, h) - k * h * (1.0 - h);
}
// The glass shape: a pill body, smoothly unioned with a separating droplet.
float bodyShape(vec2 p) {
  float body = bodyRect(p - vec2(uBodyX, 0.0), uCorners);
  if (uDrop.y > 0.0) {
    float d = length(p - vec2(uDrop.x, 0.0)) - uDrop.y;
    float k = max(uDrop.z, 1e-3);
    float h = clamp(0.5 + 0.5 * (d - body) / k, 0.0, 1.0);
    body = mix(d, body, h) - k * h * (1.0 - h);
  }
  // A row of droplets: each melts into the body and the droplets before it, so they leave as a chain.
  for (int i = 0; i < 4; i++) {
    if (float(i) >= uDropCount) break;
    body = melt(length(p - uDrops[i].xy) - uDrops[i].z, body, max(uDrops[i].w, 1e-3));
  }
  return body;
}
// ...and with the optional second box (uBlobShape.y = its bridge softness, 0 = none).
float blobSoft(vec2 p) {
  float k = uBlobShape.y;
  if (uBlobNeck.y > 0.0) {
    float n = (p.x - uBlobNeck.x) / uBlobNeck.y;
    // A peaked falloff: as the softness drops, the bridge thins into a thread before it breaks.
    k *= exp(0.2 - sqrt(n * n + 0.04));
  }
  // On a small body the bridge belongs to the side that faces the second box: towards the far
  // edge the softness fades out (uBlobFade: how much, and how far in), or it raises a ridge there.
  if (uBlobFade.x > 0.0) {
    float back = smoothstep(-uHalf.y, -uHalf.y + 2.0 * uHalf.y * max(uBlobFade.y, 0.01), p.y * sign(uBlob.y));
    k *= mix(1.0, back, uBlobFade.x);
  }
  return max(k, 1e-3);
}
// The glass's own shape: the body, its droplet and its blob.
float selfShape(vec2 p) {
  float s = bodyShape(p);
  if (uBlobShape.y <= 0.0) return s;
  return melt(roundRect(p - uBlob.xy, uBlob.zw, uBlobShape.x), s, blobSoft(p));
}
// A glass this one melts into (COHESION): a rounded box.
float nearBox(int i, vec2 p) {
  return roundRect(p - uNear[i].xy, uNear[i].zw, uNearShape[i].x);
}
// The shape: its own, melted into every glass within reach.
float shape(vec2 p) {
  float s = selfShape(p);
  for (int i = 0; i < 4; i++) {
    if (float(i) >= uNearCount) break;
    s = melt(nearBox(i, p), s, max(uNearShape[i].z, 1e-3));
  }
  return s;
}
// What casts the drop shadow: the body alone once a blob has a glass of its own.
float caster(vec2 p) {
  return uBlobShape.y > 0.0 && uBlobLine.z > 0.5 ? bodyShape(p) : shape(p);
}
// The body with corners at least as round as the bend is deep (see uBand in main).
float field(vec2 p) {
  float f = bodyRect(p - vec2(uBodyX, 0.0), uFieldCorners);
  if (uBlobShape.y > 0.0) f = melt(roundRect(p - uBlob.xy, uBlob.zw, uBlobShape.x), f, blobSoft(p));
  for (int i = 0; i < 4; i++) {
    if (float(i) >= uNearCount) break;
    f = melt(roundRect(p - uNear[i].xy, uNear[i].zw, uNearShape[i].y), f, max(uNearShape[i].z, 1e-3));
  }
  return f;
}
// The reference darkens linear colour; on sRGB values the same factor is k^(1/2.2).
float dim(float k) { return pow(clamp(k, 0.0, 1.0), 1.0 / 2.2); }
vec3 dim(vec3 k) { return pow(clamp(k, 0.0, 1.0), vec3(1.0 / 2.2)); }
float height(vec2 p, float bevel) {
  float t = pow(clamp(-shape(p) / bevel, 0.0, 1.0), 1.0 / 1.4);
  return sqrt(1.0 - (1.0 - t) * (1.0 - t));
}
// Radial bend (the SVG card's): towards the centre, strongest at the rim, fading over the
// half size. uRadial is the full bend per axis (design units); uEdgeBand / 0.35 = bendDepth.
float radialRatio(float d) {
  return clamp(1.0 - abs(d) / (min(uHalf.x, uHalf.y) * uEdgeBand / 0.35), 0.0, 1.0);
}
// d = shape(q): the caller has it already.
vec2 radialBend(vec2 q, float d) {
  vec2 c = q - vec2(uBodyX, 0.0);
  float k = pow(radialRatio(d), uBendCurve) * smoothstep(1.5 * uCssPx, -0.5 * uCssPx, d);
  return -c / max(length(c), 1e-4) * k * uRadial;
}
// Frost after the bend: every tap is bent on its own, and taps outside the glass are left
// out (the SVG filter saw nothing beyond the card), so the rim keeps its colour.
vec3 frostedRadial(vec2 q, float dq, float sigma) {
  float lod = max(log2(sigma * 0.8 * uUnit) - 0.5, 0.0);
  vec3 sum = vec3(0.0);
  float total = 0.0;
  for (int i = 0; i < 32; i++) {
    float f = float(i) + 0.5;
    float r = sqrt(f / 32.0) * 2.5 * sigma;
    float a = f * 2.39996323;
    vec2 t = q + r * vec2(cos(a), sin(a));
    // One shape per tap: it masks the tap and bends it.
    float dt = shape(t);
    float w = exp(-0.5 * r * r / (sigma * sigma)) * step(dt, 0.0);
    sum += backdrop(toUv(uCenter + t + radialBend(t, dt)), lod) * w;
    total += w;
  }
  return total > 1e-4 ? sum / total : backdrop(toUv(uCenter + q + radialBend(q, dq)), lod);
}
// How much of the frost this deep in the glass is read from the picture (0 = worked out here).
// Within four of the picture's texels of the rim it is worked out in full: it changes too fast
// there for a smaller picture. The picture fades in over the inner half of that band.
float frostDeep(float d) {
  if (uFrostPass.x < 1.5) return 0.0;
  float band = 4.0 * uFrostPass.y * uDevicePx;
  return 1.0 - smoothstep(-band, -0.5 * band, d);
}
vec3 frostPicture() {
  return texture(uFrostPic, gl_FragCoord.xy * uFrostPass.zw).rgb;
}

void main() {
  // The frost's own pass draws one texel for every uFrostPass.y pixels each way, and a little
  // past the rim, so that a pixel on the rim finds its neighbours in the picture.
  bool pre = uFrostPass.x > 0.5 && uFrostPass.x < 1.5;
  vec2 fc = pre ? gl_FragCoord.xy * uFrostPass.y : gl_FragCoord.xy;
  float frostReach = pre ? 1.0 + 2.0 * uFrostPass.y * uDevicePx : 1.0;
  vec2 px = vec2(fc.x, uSize.y - fc.y);
  vec2 local = px / uUnit - uCenter;
  float dist = shape(local);

  // Melted into other glass (COHESION), both canvases draw one body: each its own side of the line
  // where the two glasses are as near (side: how much nearer the nearest neighbour is here). What
  // the look depends on is shared across the bridge: a neighbour takes r / (1 + Σ r) of it, none
  // deep in this glass, half on that line, all of it deep in its own glass. Both canvases work out
  // the same values on the line, so it does not show. Without neighbours, each is this glass's own.
  float side = -1.0;
  float share = 1.0;
  float mine = dist;
  float nearTotal = 1.0;
  float nearT[4] = float[4](0.0, 0.0, 0.0, 0.0);
  float nearD[4] = float[4](0.0, 0.0, 0.0, 0.0);
  float scale = 1.0;
  float bevel = uBevel;
  float refract = uRefract;
  float blurShift = uBlurShift;
  float shadowAmount = uShadow;
  float shadowSoft = uShadowSoft;
  float shadowOffset = uShadowOffset;
  float ny = local.y / uHalf.y;
  float nx = (local.x - uBodyX) / uHalf.x;
  float ly = local.y;
  vec2 lightDir = uLightDir;
  vec3 lineColor = uBorder;
  float lineAlpha = step(1e-4, uBorderWidth) * uBorderAlpha;
  float lineWidth = uBorderWidth;
  vec3 mirrorShape = vec3(uMirror.z, uReach, uSoft);
  float glowNear = 0.0;
  float lightNear = 0.0;
  float ownLight = 1.0;
  if (uNearCount > 0.0) {
    mine = selfShape(local);
    float nearest = 1e9;
    float sumScale = 1.0;
    float sumBevel = uBevel;
    float sumRefract = uRefract;
    vec3 sumShadow = vec3(uShadow, uShadowSoft, uShadowOffset);
    vec3 sumPlace = vec3(ny, nx, ly);
    vec2 sumDir = uLightDir;
    vec3 sumLine = uBorder * lineAlpha;
    float sumAlpha = lineAlpha;
    float sumWidth = uBorderWidth * lineAlpha;
    vec3 sumMirror = mirrorShape;
    float apartAll = 0.0;
    float glowJoined = 0.0;
    float lightJoined = 0.0;
    for (int i = 0; i < 4; i++) {
      if (float(i) >= uNearCount) break;
      float d = nearBox(i, local);
      nearD[i] = d;
      nearest = min(nearest, d);
      // How far this point has gone over to the neighbour: 0 to 1 across the bridge's softness.
      float t = clamp(0.5 + (mine - d) / max(uNearShape[i].z, 1e-3), 0.0, 1.0);
      nearT[i] = t;
      float r = t / max(1.0 - t, 1e-4);
      nearTotal += r;
      vec4 n = uNear[i];
      sumScale += r * uNearShade[i].w;
      sumBevel += r * uNearShape[i].w;
      sumRefract += r * uNearLook[i].x;
      sumShadow += r * uNearShade[i].xyz;
      sumPlace += r * vec3((local.y - n.y) / n.w, (local.x - n.x) / n.z, local.y - n.y);
      sumDir += r * vec2(cos(uNearLook[i].w), sin(uNearLook[i].w));
      float a = uNearLine[i].w;
      sumLine += r * a * uNearLine[i].rgb;
      sumAlpha += r * a;
      sumWidth += r * a * uNearLook[i].z;
      sumMirror += r * uNearMirror[i].xyz;
      // The light of a press on either glass: shared like the rest while they are apart, and all of
      // it everywhere once they are joined, so it runs on through the whole body.
      // ...fading as it goes deeper into this glass from the line between them, as a reflection would.
      float join = uNearPair[i].y * exp(-max(d - mine, 0.0) / max(uHalf.y * uNearFade, 0.5));
      float apart = r * (1.0 - join);
      apartAll += apart;
      vec2 gd = (local - uNearGlow[i].xy) / max(uNearGlow[i].z, 1.0);
      float glow = uNearGlow[i].w * exp(-dot(gd, gd));
      float light = uNearLight[i].w * max(1.0 - length(local - uNearLight[i].xy) / max(uNearLight[i].z, 1e-3), 0.0);
      glowNear += apart * glow;
      lightNear += apart * light;
      glowJoined += join * glow;
      lightJoined += join * light;
    }
    side = mine - nearest;
    share = clamp(0.5 - side / (4.0 * uDevicePx), 0.0, 1.0);
    // Lengths built into the look (in design units) follow the shared design unit.
    scale = sumScale / nearTotal;
    bevel = sumBevel / nearTotal;
    refract = sumRefract / nearTotal;
    blurShift = uBlurShift + log2(max(scale, 1e-3));
    shadowAmount = sumShadow.x / nearTotal;
    shadowSoft = sumShadow.y / nearTotal;
    shadowOffset = sumShadow.z / nearTotal;
    ny = sumPlace.x / nearTotal;
    nx = sumPlace.y / nearTotal;
    ly = sumPlace.z / nearTotal;
    if (dot(sumDir, sumDir) > 1e-6) lightDir = normalize(sumDir);
    lineAlpha = sumAlpha / nearTotal;
    if (sumAlpha > 1e-4) {
      lineColor = sumLine / sumAlpha;
      lineWidth = sumWidth / sumAlpha;
    }
    mirrorShape = sumMirror / nearTotal;
    glowNear = glowNear / nearTotal + glowJoined;
    lightNear = lightNear / nearTotal + lightJoined;
    ownLight = 1.0 - apartAll / nearTotal;
  }

  // Drop shadow: tight + ambient, kept near the glass, faded before the canvas edge.
  float vFade = smoothstep(-0.1, 0.9, ny) * 0.92 + 0.08;
  // (uShadowFlush: the shadow is whole from the edge on, with no lighter band between it and the glass.)
  float outside = mix(smoothstep(-4.0 * scale, 14.0 * scale, dist), 1.0, uShadowFlush);
  float near = 1.0 - smoothstep(-6.0 * scale, shadowSoft, caster(local - vec2(0.0, shadowOffset)));
  float far = 1.0 - smoothstep(-10.0 * scale, shadowSoft * 1.5, caster(local - vec2(0.0, shadowOffset * 1.6)));
  // (uRoom: what the canvas keeps at its sides and top for the glass alone. The shadow ends before it.)
  float border = min(min(px.x - uRoom.x, px.y - uRoom.y), min(uSize.x - px.x - uRoom.x, uSize.y - px.y));
  float sh = clamp((near + far) * shadowAmount * vFade * outside, 0.0, 0.85) * smoothstep(0.0, 14.0, border);
  // One glass over the other, the upper one's shadow falls across the line between the two, onto
  // the lower one's side, and the shared place (ny) there says "above my middle: no shadow": the
  // shadow would stop at the line. So stacked glasses each cast their own shadow whole, on both
  // sides of the line, as two that have not melted do (see share below). stacked: 0 for glasses
  // side by side, where nothing of this is done, to 1 for one right over the other.
  float stacked = 0.0;
  if (uNearCount > 0.0) {
    for (int i = 0; i < 4; i++) {
      if (float(i) >= uNearCount) break;
      vec4 n = uNear[i];
      float gapX = abs(n.x - uBodyX) - uHalf.x - n.z;
      float gapY = abs(n.y) - uHalf.y - n.w;
      stacked = max(stacked, smoothstep(0.0, 1.0, (gapY - gapX) / max(min(uHalf.y, n.w), 1e-3)));
    }
    if (stacked > 0.0) {
      bool alone = uBlobShape.y > 0.0 && uBlobLine.z > 0.5;
      vec2 nearAt = local - vec2(0.0, uShadowOffset);
      vec2 farAt = local - vec2(0.0, uShadowOffset * 1.6);
      float ownNear = 1.0 - smoothstep(-6.0, uShadowSoft, alone ? bodyShape(nearAt) : selfShape(nearAt));
      float ownFar = 1.0 - smoothstep(-10.0, uShadowSoft * 1.5, alone ? bodyShape(farAt) : selfShape(farAt));
      float ownFade = smoothstep(-0.1, 0.9, local.y / uHalf.y) * 0.92 + 0.08;
      float ownOutside = mix(smoothstep(-4.0, 14.0, mine), 1.0, uShadowFlush);
      float own = clamp((ownNear + ownFar) * uShadow * ownFade * ownOutside, 0.0, 0.85) * smoothstep(0.0, 14.0, border);
      sh = mix(sh, own, stacked);
    }
  }
  vec4 outsideCol = vec4(0.0, 0.0, 0.0, 1.0 - dim(1.0 - sh));

  // Glow (see below): its strength here. It stays inside the glass unless a halo is asked for
  // (uGlowHalo: 1 = around the body, 2 = around the blob; and how much).
  float glowAt = 0.0;
  if (uGlow.w > 0.0) {
    vec2 gd = (local - uGlow.xy) / max(uGlow.z, 1.0);
    glowAt = uGlow.w * exp(-dot(gd, gd));
    if (uGlowHalo.x > 0.5) {
      // Past that edge it brightens the page the same way: the page's own colour at its
      // brightest, laid over just thick enough to lift the surface colour to L^(1 / (1 + halo)).
      float edgeDist = uGlowHalo.x > 1.5 ? roundRect(local - uBlob.xy, uBlob.zw, uBlobShape.x) : bodyRect(local - vec2(uBodyX, 0.0), uCorners);
      float halo = glowAt * uGlowHalo.y * exp(-max(edgeDist, 0.0) / 28.0) * smoothstep(0.0, 14.0, border);
      float pageL = max(dot(uSurface, vec3(0.2126, 0.7152, 0.0722)), 1e-4);
      float pageMax = max(max(uSurface.r, uSurface.g), uSurface.b);
      float cover = clamp((pow(pageL, 1.0 / (1.0 + halo)) / pageL - 1.0) * pageMax / max(1.0 - pageMax, 1e-3), 0.0, 1.0);
      outsideCol = vec4(uSurface / max(pageMax, 1e-3) * cover, cover + outsideCol.a * (1.0 - cover));
    }
  }

  // Outside the glass the shadow (and the halo) is the whole pixel: about half of every canvas
  // stops here, before the bevel, the bend and the light are worked out.
  float aa = max(fwidth(dist), 1e-4);
  float mask = 1.0 - smoothstep(-aa, aa, dist);
  // Past the line, the neighbour's own canvas draws the body: here only this glass's share of the
  // shadow the two cast together. Along the line the two canvases cross-fade over a few px: the
  // one beneath draws its glass a little past the line, and the one above fades in over it, so
  // what little the two pictures differ by (each blurs its own picture of the page) does not show
  // as a line. cover: how much of the glass this canvas draws here.
  float cover = 1.0;
  if (uNearCount > 0.0) {
    // (Stacked, each casts its own shadow on both sides: see stacked above.)
    outsideCol *= stacked > 0.0 ? mix(share, 1.0, stacked) : share;
    float fade = 4.0 * uCssPx;
    for (int i = 0; i < 4; i++) {
      if (float(i) >= uNearCount) break;
      float s = mine - nearD[i];
      if (uNearPair[i].x > 0.5) cover *= step(s, fade + 2.0 * uDevicePx);
      else cover *= smoothstep(fade, -fade, s);
    }
    if (cover <= 0.0 && !pre) {
      outColor = outsideCol * (1.0 - mask);
      return;
    }
  }
  if (mask <= 0.0 && !pre) {
    outColor = outsideCol;
    return;
  }

  // The lighting belongs to the body. A melted blob takes none of it (no reflection, inner
  // shading, rim light or caustic): its face stays flat, and the light fades out where it begins.
  float lit = 1.0;
  if (uBlobShape.y > 0.0) lit = 1.0 - smoothstep(-2.0, 8.0, bodyRect(local - vec2(uBodyX, 0.0), uCorners));
  // A blob with a glass of its own: its tint, frost and bend take over where the light leaves.
  float own = (1.0 - lit) * uBlobLine.z;
  float frostCover = mix(uFrost, uBlobMat.x, own);
  float frostBlur = mix(uFrostBlur, uBlobMat.y, own);
  float bendCurve = mix(uBendCurve, uBlobMat.z, own);
  float edgeBand = mix(uEdgeBand, uBlobMat.w, own);

  // Surface normal from the bevel height field.
  float e = 1.25 * scale;
  float h = height(local, bevel);
  vec2 grad = vec2(height(local + vec2(e, 0.0), bevel) - h, height(local + vec2(0.0, e), bevel) - h) / e;
  vec3 normal = normalize(vec3(-grad * 42.0 * scale, 1.0));
  float depth = clamp(1.0 - h, 0.0, 1.0);
  float edge = 1.0 - smoothstep(0.0, bevel * edgeBand, -dist);
  vec2 dir = normalize(vec2(shape(local + vec2(e, 0.0)) - dist, shape(local + vec2(0.0, e)) - dist) + 1e-6);

  vec3 glass;
  if (uTextured > 0.5 && uBezel.x > 0.0) {
    // Bezel bend (Glisse's optics, MIT). uBezel: the bevel's width, the pull at the very edge
    // (design units), the zoom, and how far apart the colours are read along the pull.
    // The way in from the rim turns smoothly round each corner: that of a shape whose corners
    // are at least as round as the bevel is wide (the field; see uFieldRadius).
    float fd = field(local);
    vec2 way = normalize(vec2(field(local + vec2(e, 0.0)) - fd, field(local + vec2(0.0, e)) - fd) + 1e-6);
    float x = clamp(-dist / uBezel.x, 0.0, 1.0);
    float pull = uBezel.y * (1.0 - sqrt((2.0 - x) * x));
    vec2 middle = uCenter + vec2(uBodyX, 0.0);
    vec2 base = middle + (local - vec2(uBodyX, 0.0)) / uBezel.z - way * pull;
    vec2 spread = way * pull * uBezel.w;
    // (Read apart by under a fifth of a device px, the colours are one reading.)
    bool split = dot(spread, spread) * uUnit * uUnit >= 0.04;
    if (frostBlur > 0.0 && dist < frostReach) {
      // Frosted: each colour gathers its own patch, where the weight of its readings lies.
      // (Deep in large glass it is read from the frost's own picture, as on every other bend.)
      float deep = frostDeep(dist);
      vec3 frost = deep > 0.0 ? frostPicture() : vec3(0.0);
      if (deep < 1.0) {
        vec3 here = split
          ? vec3(frosted(base + spread * 0.7778, frostBlur).r, frosted(base, frostBlur).g, frosted(base - spread * 0.7778, frostBlur).b)
          : frosted(base, frostBlur);
        frost = mix(here, frost, deep);
      }
      if (pre) {
        outColor = vec4(frost, 1.0);
        return;
      }
      glass = frost;
    } else if (split) {
      // Seven readings along the bend: red weighted to the far end, blue to the near, green
      // between, each as soft as the readings are apart, so the colours run into each other.
      float wide = max(log2(max(length(spread) * uUnit / 3.0, 1.0)), 0.0);
      vec3 a = backdrop(toUv(base + spread), wide);
      vec3 b = backdrop(toUv(base + spread * 0.6667), wide);
      vec3 c = backdrop(toUv(base + spread * 0.3333), wide);
      vec3 d = backdrop(toUv(base), wide);
      vec3 f = backdrop(toUv(base - spread * 0.3333), wide);
      vec3 g = backdrop(toUv(base - spread * 0.6667), wide);
      vec3 k = backdrop(toUv(base - spread), wide);
      glass = vec3(
        (a.r + b.r * 0.6667 + c.r * 0.3333) * 0.5,
        (b.g * 0.3333 + c.g * 0.6667 + d.g + f.g * 0.6667 + g.g * 0.3333) / 3.0,
        (f.b * 0.3333 + g.b * 0.6667 + k.b) * 0.5);
    } else {
      glass = backdrop(toUv(base), 0.0);
    }
    if (uSaturation != 1.0) glass = max(mix(vec3(dot(glass, vec3(0.2126, 0.7152, 0.0722))), glass, uSaturation), 0.0);
  } else if (uTextured > 0.5 && (uRadial.x > 0.0 || uRadial.y > 0.0)) {
    // Radial bend, then frost: the old SVG card's rim.
    float ratio = radialRatio(dist);
    float sharpLod = max(uBlurShift, 0.0);
    if (uFrostBlur > 0.0 && dist < frostReach) {
      float deep = frostDeep(dist);
      vec3 frost = deep > 0.0 ? frostPicture() : vec3(0.0);
      if (deep < 1.0) frost = mix(frostedRadial(local, dist, uFrostBlur * mix(1.0, uFrostEdge, pow(ratio, 1.3))), frost, deep);
      if (pre) {
        outColor = vec4(frost, 1.0);
        return;
      }
      glass = uFrostMix < 1.0 ? mix(bent(uCenter + local, radialBend(local, dist), uDisp * 0.35, sharpLod), frost, uFrostMix) : frost;
    } else {
      glass = bent(uCenter + local, radialBend(local, dist), uDisp * 0.35, sharpLod);
    }
    if (uSaturation != 1.0) glass = max(mix(vec3(dot(glass, vec3(0.2126, 0.7152, 0.0722))), glass, uSaturation), 0.0);
  } else if (uTextured > 0.5) {
    // Refraction: magnify the middle, bend inwards at the rim, split colours slightly.
    // A lens with square corners (uBand > 0) bends deeper than its corner radius. The
    // bend then follows a shape whose corners are at least that round: on the real
    // shape its direction would break along the diagonals. Mask and light keep the real shape.
    float bendEdge = edge;
    vec2 bendDir = dir;
    if (uBand > 0.0) {
      float fd = field(local);
      bendDir = normalize(vec2(field(local + vec2(e, 0.0)) - fd, field(local + vec2(0.0, e)) - fd) + 1e-6);
      bendEdge = 1.0 - smoothstep(0.0, uBand, -fd);
    }
    vec2 magnified = local / (uMag * h + 1.0);
    vec2 bend = -bendDir * refract * pow(bendEdge, bendCurve);
    float split = uDisp * 0.35 * (1.0 - own);
    float lod = max(mix(uBlurCenter, uBlurEdge, pow(bendEdge, 1.3)) + blurShift, 0.0);
    vec2 at = uCenter + magnified;
    if (frostBlur > 0.0 && dist < frostReach) {
      // Frosted (inside the glass only: outside, nothing of it shows). The frost hides the
      // colour split, so one bent point is enough; uFrostMix lets the sharp bend show through.
      float deep = frostDeep(dist);
      vec3 frost = deep > 0.0 ? frostPicture() : vec3(0.0);
      if (deep < 1.0) frost = mix(frosted(at + bend, frostBlur * mix(1.0, uFrostEdge, pow(bendEdge, 1.3))), frost, deep);
      if (pre) {
        outColor = vec4(frost, 1.0);
        return;
      }
      glass = uFrostMix < 1.0 ? mix(bent(at, bend, split, lod), frost, uFrostMix) : frost;
    } else {
      glass = bent(at, bend, split, lod);
    }
    // Vibrancy: what shows through, more (or less) saturated; a blob's own glass has its own.
    float vivid = mix(uSaturation, uBlobLook.w, own);
    if (vivid != 1.0) glass = max(mix(vec3(dot(glass, vec3(0.2126, 0.7152, 0.0722))), glass, vivid), 0.0);
  } else {
    // Tinted glass: its own colour in the middle, thinning towards the rim.
    glass = mix(uSurface, uColor, 1.0 - edge * uEdgeClear);
  }

  // (The frost's own pass ends here: where there is no frost, its picture is empty.)
  if (pre) {
    outColor = vec4(0.0);
    return;
  }

  // Top reflection.
  float top = ((1.0 - smoothstep(-0.05, 0.75, ny)) * (1.0 - nx * 0.12) * uTopRefl * 0.6 + uTopBase) * lit;
  vec3 topDim = dim(1.0 - vec3(1.0, 1.0, 0.72) * top);
  glass *= topDim;
  vec3 seenThrough = glass;

  // Frosted resting state: a still lens is the flat highlight colour.
  glass = mix(glass, mix(uColor, uBlobLook.rgb, own), frostCover * step(0.5, uTextured));
  // Melted into a neighbour (COHESION), the glass turns into that one's tint or colour across the
  // bridge. Clear glass beside tinted turns all the way by the line, for the tinted side cannot
  // draw what lies behind: that one keeps its own look, and the clear side meets it there.
  float mirrorShare = 1.0;
  if (uNearCount > 0.0) {
    vec3 sumLook = glass;
    float sumW = 1.0;
    float sumMirrors = 1.0;
    for (int i = 0; i < 4; i++) {
      if (float(i) >= uNearCount) break;
      bool clearNear = uNearLook[i].y > 0.5;
      float t = clearNear == (uTextured > 0.5) ? nearT[i] : (clearNear ? 0.0 : min(1.0, 2.0 * nearT[i]));
      float w = t / max(1.0 - t, 1e-4);
      vec3 look = clearNear ? mix(seenThrough, uNearTint[i].rgb, uNearTint[i].a) : mix(uSurface, uNearTint[i].rgb, 1.0 - edge * uEdgeClear) * topDim;
      sumLook += w * look;
      sumW += w;
      sumMirrors += w * uNearMirror[i].w;
    }
    glass = sumLook / sumW;
    // What it mirrors is shared the same way: towards tinted glass, which mirrors nothing, it fades
    // out. Each canvas mirrors its own picture of the surroundings, so the mirror fades out across
    // the bridge too, to nothing on the line: the middle of one body mirrors nothing anyway.
    mirrorShare = sumMirrors / sumW;
    for (int i = 0; i < 4; i++) {
      if (float(i) >= uNearCount) break;
      mirrorShare *= 1.0 - 4.0 * nearT[i] * (1.0 - nearT[i]);
    }
  }

  // Inner shading: just inside the rim, a wide band on the left, a deep ring.
  float up = clamp(-dir.y, 0.0, 1.0);
  float right = clamp(dir.x, 0.0, 1.0);
  float left = clamp(-dir.x, 0.0, 1.0);
  float down = clamp(dir.y, 0.0, 1.0);
  float inner = uInner * lit;
  float innerBand = smoothstep(bevel * -0.19, bevel * -0.024, dist);
  glass *= dim(1.0 - innerBand * (up + left * 0.6 + right * 0.3 + down * 0.15) * inner * 2.2);
  float deepBand = smoothstep(bevel * -0.73, bevel * -0.13, dist);
  glass *= dim(1.0 - deepBand * left * inner * 2.0);
  float hx = (dist + bevel * 0.45) / (bevel * 0.26);
  float ring = exp(-hx * hx);
  glass *= dim(1.0 - ring * (right * 0.9 + up * 0.5 + left * 0.4 + down * 0.3) * inner * 1.5);

  // Rim light + fresnel; leans a little towards the cursor when there is one.
  float fresnel = pow(clamp(1.0 - normal.z, 0.0, 1.0), 6.0);
  float rimW = max(uDevicePx * 1.1, scale) * uRimWidth;
  float rimLine = 1.0 - smoothstep(0.0, rimW * 1.6, abs(dist + rimW * 1.8));
  float fall = exp(-(ly / (30.0 * scale)) * (ly / (30.0 * scale)));
  float studio = right * right * fall * 0.9 + down * down * 0.2 + left * left * 0.55;
  float lightCos = dot(dir, lightDir);
  float facing = clamp(lightCos, 0.0, 1.0);
  float away = clamp(-lightCos, 0.0, 1.0);
  float aimed = facing * facing * 0.9 + away * away * 0.55;
  float lean = uLightMix * 0.4;
  float rimDir = mix(studio, aimed, lean);
  float front = mix(right, facing, lean);
  float back = mix(left, away, lean);
  // What this point of the glass mirrors. The bevel is a curved mirror: its very edge looks far
  // out, the way the rim faces there, and the look shortens with depth, down to nothing at the
  // band's inner end (uMirror.z). So a neighbour's picture is squeezed into the rim, deepest
  // where it is nearest and thinner as the rim turns away from it: a crescent on a round glass,
  // on a pill a band that tapers round the ends. Each point gathers a soft patch of the
  // surroundings (uSoft wide) at three places along its look, so the picture has no hard edge.
  // What the glass lies on is gathered the same way on the rim's inner side, as far in as the
  // look goes out (no further than the glass's shorter half): the mirror shows what differs from
  // that, so a picture the glass lies on is not taken for a neighbour. It counts once it differs
  // from the page's surface by more than a neighbour's colour can reach in through those soft
  // patches (uUnder: from where, and where in full): on a plain page it is the surface itself.
  float into = clamp(-dist / mirrorShape.x, 0.0, 1.0);
  float look = mirrorShape.y * (1.0 - into);
  vec2 rimAt = uCenter + local - dir * dist;
  vec2 across = vec2(-dir.y, dir.x) * mirrorShape.z * 0.7;
  bool mirrors = uMirror.x + uMirror.y > 0.0 && into < 1.0;
  float inside = min(uHalf.x, uHalf.y);
  vec3 seen = vec3(0.0);
  vec3 under = mirrors ? vec3(0.0) : uSurface;
  for (int i = 0; i < 3; i++) {
    float ahead = look * (0.4 + 0.3 * float(i));
    vec2 at = rimAt + dir * ahead;
    seen += (around(at, mirrorShape.z) * 0.4 + around(at + across, mirrorShape.z) * 0.3 + around(at - across, mirrorShape.z) * 0.3) * uSeen[i];
    if (mirrors) {
      vec2 below = rimAt - dir * min(ahead, inside);
      under += (around(below, mirrorShape.z) * 0.4 + around(below + across, mirrorShape.z) * 0.3 + around(below - across, mirrorShape.z) * 0.3) * uSeen[i];
    }
  }
  vec3 lies = abs(under - uSurface);
  under = mix(uSurface, under, smoothstep(uUnder.x, uUnder.y, max(max(lies.r, lies.g), lies.b)));
  // The light is white where it lands; the far side and the bottom are lit by what bounces back
  // from the surroundings, and take their colour (white from anything dark or grey).
  float seenMax = max(max(seen.r, seen.g), seen.b);
  vec3 bounce = mix(vec3(1.0), seen / max(seenMax, 1e-3), smoothstep(0.08, 0.5, seenMax) * uBounce.y);
  vec3 rimCol = mix(vec3(1.0), bounce, down * 0.6);
  rimCol = mix(rimCol, bounce * uBounce.x, back * 0.85);
  glass += rimCol * (rimLine * rimDir * uRim + fresnel * front * uFresnel * step(0.001, uRim)) * lit;

  // Reflection: the rim mirrors what differs from what the glass lies on (the page's surface, or
  // the picture under it). A neighbour of another colour shows on the rim that faces it; a darker
  // one dims it a little. What lies under the glass itself shows through it and is mirrored
  // nowhere: the tint covers the glass to its edge.
  // (uMirror: on the line, in the band inside it, that band's depth, the dimming. uSeen.w: the gain.)
  // much: how far what is seen differs from what is under; hue: that difference at full strength.
  vec3 differs = (seen - under) * uSeen.w;
  float much = max(max(abs(differs.r), abs(differs.g)), abs(differs.b));
  vec3 hue = differs / max(much, 1e-4);
  much = min(much, 1.0);
  // On the rim it is the rim light's own line, no thicker; the band begins inside that line.
  float band = pow(1.0 - into, uFall) * uMirror.y * smoothstep(0.0, rimW * 1.8, -dist);
  float mirror = min(lit * max(rimLine * uMirror.x, band), 1.0) * much * mirrorShare;
  // What it lacks of the colour under the glass is taken out of the glass; then the glass is
  // lifted towards the neighbour's colour: dark glass mirrors it on any page.
  glass *= 1.0 - max(-hue, 0.0) * mirror * uMirror.w;
  glass += max(clamp(under + hue, 0.0, 1.0) - glass, 0.0) * mirror;

  // Glow: light let in at one point, fading smoothly with distance. It brightens whatever glass
  // is near, evenly from the middle to the rim, a melted blob included (the halo is above),
  // unless the light is kept to the body (uGlowBlob: how much of it the blob takes).
  // Melted, the light of a press on a neighbour runs on into this side of the bridge.
  float glassL = max(dot(glass, vec3(0.2126, 0.7152, 0.0722)), 1e-4);
  float glowHere = glowAt * mix(uGlowBlob, 1.0, lit);
  if (uNearCount > 0.0) glowHere = glowHere * ownLight + glowNear;
  glass *= pow(glassL, 1.0 / (1.0 + glowHere)) / glassL;

  // Pointer light (LIGHT): white laid over the glass, strongest where the press landed and falling
  // off evenly to nothing at its radius. (uLight: its centre, its radius, how white.)
  float white = uLight.w > 0.0 ? uLight.w * max(1.0 - length(local - uLight.xy) / max(uLight.z, 1e-3), 0.0) : 0.0;
  if (uNearCount > 0.0) white = white * ownLight + lightNear;
  if (white > 0.0) glass = mix(glass, vec3(1.0), min(white, 1.0));

  // Caustic: warm light gathering inside the bottom edge.
  glass += vec3(1.0, 0.92, 0.86) * smoothstep(0.72, 0.98, depth) * down * uCaustic * lit;

  // Bordered body (outline buttons): a flat line just inside the edge.
  glass = mix(glass, lineColor, smoothstep(-lineWidth - aa, -lineWidth + aa, dist) * lineAlpha);
  // An outline on the very edge, over that line: what is left of the line shows just inside it.
  if (uOutlineWidth > 0.0) glass = mix(glass, uOutline.rgb, smoothstep(-uOutlineWidth - aa, -uOutlineWidth + aa, dist) * uOutline.a);
  // The light on a bezel's rim (Glisse's, as iOS draws it): a line brightest at the very edge
  // and gone 1.22px in, slightly bowed. A light from the upper left lights the left side and the
  // top, its echo the right side and the bottom; it fades out over the corners between and is a
  // little wider on the two it faces.
  if (uBezelShine > 0.0) {
    float toLight = abs(dir.x + dir.y);
    float along = max(-dist, 0.0) / (1.22 * uCssPx * sqrt(max(1.0, toLight)));
    if (along < 1.0) glass = mix(glass, vec3(1.0), uBezelShine * pow(min(1.0, toLight), 1.5) * (1.0 - pow(along, 1.5)));
  }
  // ...and the line of a blob with its own glass, in its own shade.
  glass = mix(glass, vec3(uBlobLine.w), smoothstep(-uBlobLine.x - aa, -uBlobLine.x + aa, dist) * uBlobLine.y * own);
  vec4 col = mix(outsideCol, vec4(clamp(glass, 0.0, 1.0), 1.0), mask * cover);
  // Front layer (selected labels) sits on the frosted pill and fades as the lens clears.
  vec4 fg = texture(uFront, gl_FragCoord.xy / uSize) * mask * cover * uFrost * step(0.5, uTextured);
  outColor = fg + col * (1.0 - fg.a);
}
`;function Sn(){const o=document.createElement("canvas"),e=o.getContext("webgl2",{alpha:!0,premultipliedAlpha:!0,antialias:!1,depth:!1,stencil:!1});if(!e)return null;const r=(t,a)=>{const s=e.createShader(t);return s?(e.shaderSource(s,a),e.compileShader(s),s):null},d=r(e.VERTEX_SHADER,vn),l=r(e.FRAGMENT_SHADER,Mn),g=e.createProgram();if(!d||!l||!g)return null;if(e.attachShader(g,d),e.attachShader(g,l),e.linkProgram(g),!e.getProgramParameter(g,e.LINK_STATUS)){for(const t of[d,l])e.getShaderParameter(t,e.COMPILE_STATUS)||console.warn("[liquid-glass] shader failed to compile",e.getShaderInfoLog(t));return null}e.useProgram(g),e.bindBuffer(e.ARRAY_BUFFER,e.createBuffer()),e.bufferData(e.ARRAY_BUFFER,new Float32Array([-1,-1,3,-1,-1,3]),e.STATIC_DRAW);const u=e.getAttribLocation(g,"a");e.enableVertexAttribArray(u),e.vertexAttribPointer(u,2,e.FLOAT,!1,0,0);const b=()=>{const t=document.createElement("canvas");return{canvas:t,ctx:t.getContext("2d")}},y=t=>{e.texParameteri(e.TEXTURE_2D,e.TEXTURE_WRAP_S,e.CLAMP_TO_EDGE),e.texParameteri(e.TEXTURE_2D,e.TEXTURE_WRAP_T,e.CLAMP_TO_EDGE),e.texParameteri(e.TEXTURE_2D,e.TEXTURE_MAG_FILTER,e.LINEAR),e.texParameteri(e.TEXTURE_2D,e.TEXTURE_MIN_FILTER,t?e.LINEAR_MIPMAP_LINEAR:e.LINEAR)},E=t=>{const a=e.createTexture();return e.bindTexture(e.TEXTURE_2D,a),e.texImage2D(e.TEXTURE_2D,0,e.RGBA,1,1,0,e.RGBA,e.UNSIGNED_BYTE,new Uint8Array(4)),y(t),t&&e.generateMipmap(e.TEXTURE_2D),a},h=b(),f=(t,a,s,i)=>t.tex&&t.w===a&&t.h===s?(e.bindTexture(e.TEXTURE_2D,t.tex),!1):(t.tex&&e.deleteTexture(t.tex),t.tex=e.createTexture(),e.bindTexture(e.TEXTURE_2D,t.tex),y(i),e.texStorage2D(e.TEXTURE_2D,i?Math.floor(Math.log2(Math.max(a,s)))+1:1,e.RGBA8,a,s),t.w=a,t.h=s,!0),S=(t,a,s,i)=>{const w=a.width,c=a.height;if(f(t,w,c,s)&&(i=null),i&&h.ctx){const n=Math.min(w,Math.max(h.canvas.width,i.w)),p=Math.min(c,Math.max(h.canvas.height,i.h));(h.canvas.width!==n||h.canvas.height!==p)&&(h.canvas.width=n,h.canvas.height=p),i={x:Math.min(i.x,w-n),y:Math.min(i.y,c-p),w:n,h:p};const F=h.ctx;F.globalCompositeOperation="copy",F.imageSmoothingEnabled=!1,F.drawImage(a,i.x,i.y,i.w,i.h,0,0,i.w,i.h),e.texSubImage2D(e.TEXTURE_2D,0,i.x,c-i.y-i.h,e.RGBA,e.UNSIGNED_BYTE,h.canvas)}else i=null,e.texSubImage2D(e.TEXTURE_2D,0,0,0,e.RGBA,e.UNSIGNED_BYTE,a);return s&&e.generateMipmap(e.TEXTURE_2D),i??null},C=b(),U=b();if(!C.ctx||!U.ctx)return null;const V=12,Y=new Map;let oe=0;const q=(t,a)=>{const s=b();return s.canvas.width=t,s.canvas.height=a,s},T=(t,a,s,i)=>{const w=`${t}x${a}|${s}x${i}`;let c=Y.get(w);if(!c){if(Y.size>=V){let n="",p=1/0;for(const[O,J]of Y)J.used<p&&([n,p]=[O,J.used]);const F=Y.get(n);for(const O of F?[F.back,F.front]:[])O&&(O.canvas.width=O.canvas.height=0);Y.delete(n)}Y.set(w,c={back:q(t,a),front:null,used:0})}return s&&!c.front&&(c.front=q(s,i)),c.used=++oe,c},v={most:2},te=(t,a)=>{const s=t.refraction;if(!s||t.blob?.material||$(s.blurMix??1)<1)return 0;const i=Math.max(0,s.blur??0)*Math.min(1,Math.max(.05,t.tune?.frostEdge??1))*a;return i>0?$(Math.floor(Math.log2(i*.8)-.5),0,v.most):0},I=new Map,xe=b();if(!xe.ctx)return null;const he=[],re=new Map,ve=.5,Se=new Set,ee=.25,L=2,fe=document.createElement("canvas"),W=fe.getContext("2d",{willReadFrequently:!0}),Z=t=>{if(!W)return null;const a=Math.max(1,Math.round(t.width*ee)),s=Math.max(1,Math.round(t.height*ee));return(fe.width<a||fe.height<s)&&(fe.width=Math.max(fe.width,a),fe.height=Math.max(fe.height,s)),W.globalCompositeOperation="copy",W.imageSmoothingQuality="high",W.drawImage(t,0,0,t.width,t.height,0,0,a,s),W.getImageData(0,0,a,s).data},j=(t,a)=>{if(t.length!==a.length)return!0;for(let s=0;s<t.length;s++)if(Math.abs(t[s]-a[s])>L)return!0;return!1};let z;const ae=()=>{if(z!==void 0)return z;z=null;const t=r(e.FRAGMENT_SHADER,yn),a=e.createProgram(),s=e.createFramebuffer();return!t||!a||!s||(e.attachShader(a,d),e.attachShader(a,t),e.bindAttribLocation(a,u,"a"),e.linkProgram(a),!e.getProgramParameter(a,e.LINK_STATUS))?null:(e.useProgram(a),e.uniform1i(e.getUniformLocation(a,"uWas"),4),e.uniform1i(e.getUniformLocation(a,"uNext"),5),e.useProgram(g),z={program:a,at:e.getUniformLocation(a,"uMix"),fbo:s,sure:!1})},ue=t=>{[t.pic,t.next]=[t.next,t.pic],t.since=0},De=(t,a,s,i)=>{const w=ae();if(!w)return ue(t);if(e.activeTexture(e.TEXTURE4),e.bindTexture(e.TEXTURE_2D,t.was.tex),e.activeTexture(e.TEXTURE5),e.bindTexture(e.TEXTURE_2D,t.next.tex),e.activeTexture(e.TEXTURE2),f(t.pic,t.w,t.h,!0),e.bindFramebuffer(e.FRAMEBUFFER,w.fbo),e.framebufferTexture2D(e.FRAMEBUFFER,e.COLOR_ATTACHMENT0,e.TEXTURE_2D,t.pic.tex,0),!w.sure&&(w.sure=!0,e.checkFramebufferStatus(e.FRAMEBUFFER)!==e.FRAMEBUFFER_COMPLETE))return e.bindFramebuffer(e.FRAMEBUFFER,null),z=null,ue(t);e.viewport(0,0,t.w,t.h),e.useProgram(w.program),e.uniform4f(w.at,t.dx,t.dy,a,0),e.drawArrays(e.TRIANGLES,0,3),e.bindFramebuffer(e.FRAMEBUFFER,null),e.useProgram(g),e.viewport(0,0,s,i),e.generateMipmap(e.TEXTURE_2D)},Ee=400,Je=2e3;let Xe=!1,Dt=!1;const ct={back:E(!0),front:E(!1)};e.activeTexture(e.TEXTURE3),e.bindTexture(e.TEXTURE_2D,ct.front),e.activeTexture(e.TEXTURE0);const $t=120,He={reach:48,after:600};e.pixelStorei(e.UNPACK_FLIP_Y_WEBGL,!0),e.pixelStorei(e.UNPACK_PREMULTIPLY_ALPHA_WEBGL,!0),e.uniform1i(e.getUniformLocation(g,"uBack"),0),e.uniform1i(e.getUniformLocation(g,"uFront"),1),e.uniform1i(e.getUniformLocation(g,"uAround"),2);const pt={area:15e4,sigma:5,texel:2.5,most:3};e.uniform1i(e.getUniformLocation(g,"uFrostPic"),3);const Lt=e.getUniformLocation(g,"uFrostPass");let Ft=0;const ne={tex:null,fbo:null,w:0,h:0,broken:!1},io=(t,a)=>{if(ne.broken)return!1;if(ne.tex&&ne.w>=t&&ne.h>=a)return!0;const s=Math.max(ne.w,t),i=Math.max(ne.h,a);return ne.tex&&e.deleteTexture(ne.tex),ne.tex=e.createTexture(),e.activeTexture(e.TEXTURE3),e.bindTexture(e.TEXTURE_2D,ne.tex),y(!1),e.texStorage2D(e.TEXTURE_2D,1,e.RGBA8,s,i),ne.fbo??(ne.fbo=e.createFramebuffer()),e.bindFramebuffer(e.FRAMEBUFFER,ne.fbo),e.framebufferTexture2D(e.FRAMEBUFFER,e.COLOR_ATTACHMENT0,e.TEXTURE_2D,ne.tex,0),ne.broken=e.checkFramebufferStatus(e.FRAMEBUFFER)!==e.FRAMEBUFFER_COMPLETE,e.bindFramebuffer(e.FRAMEBUFFER,null),ne.w=s,ne.h=i,!ne.broken},k=new Map,It=t=>(k.has(t)||k.set(t,e.getUniformLocation(g,t)),k.get(t)??null),Ce=[],Ye=[],St=[],R=(t,a,s,i,w)=>{Ye.push(t),St.push(s===void 0?1:i===void 0?2:w===void 0?3:4),Ce.push(a,s??0,i??0,w??0)},be=new Map,lo=()=>{for(let t=0;t<Ye.length;t++){const a=t*4,s=Ce[a],i=Ce[a+1],w=Ce[a+2],c=Ce[a+3];let n=be.get(Ye[t]);if(n&&n[0]===s&&n[1]===i&&n[2]===w&&n[3]===c)continue;n?[n[0],n[1],n[2],n[3]]=[s,i,w,c]:be.set(Ye[t],n=[s,i,w,c]);const p=It(Ye[t]);St[t]===1?e.uniform1f(p,s):St[t]===2?e.uniform2f(p,s,i):St[t]===3?e.uniform3f(p,s,i,w):e.uniform4f(p,s,i,w,c)}},co=new WeakMap,_e=new Set,Gt=window.matchMedia("(prefers-reduced-motion: reduce)");let Et=!1;const Ht=document.createElement("canvas");Ht.width=Ht.height=1;const Tt=Ht.getContext("2d",{willReadFrequently:!0}),Yt=/^(?:#[0-9a-f]{3,8}|(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color)\([^()]*\)|black|white|transparent)$/i,Rt=new Map,qt=t=>{if(!Tt)return[1,1,1,1];const a=Yt.test(t)&&!/currentcolor/i.test(t),s=a?Rt.get(t):void 0;if(s)return[s[0],s[1],s[2],s[3]];const i=document.createElement("span");i.style.color=t,document.body.appendChild(i);const w=getComputedStyle(i).color;i.remove(),Tt.clearRect(0,0,1,1),Tt.fillStyle=w,Tt.fillRect(0,0,1,1);const[c,n,p,F]=Tt.getImageData(0,0,1,1).data;return a&&(Rt.size>400&&Rt.clear(),Rt.set(t,[c/255,n/255,p/255,F/255])),[c/255,n/255,p/255,F/255]},x={x:0,y:0,active:!1,moved:!1,mix:0},N={x:0,y:0,over:null,id:-1},B=new Map;let X=!1;const G=t=>t.canvas.parentElement,Le=t=>!!t.blob&&Math.abs(N.x-(t.sx-t.bodyX+t.blob.x))<=t.blob.hx&&Math.abs(N.y-(t.sy+t.blob.y))<=t.blob.hy,ge=(t,a)=>{if((Math.abs(N.x-a.sx)>a.hx||Math.abs(N.y-a.sy)>a.hy)&&!Le(a))return!1;if(a.free)return!0;const s=G(t);return!!s&&N.over instanceof Node&&s.contains(N.over)&&!s.matches(':disabled, [data-disabled], [aria-disabled="true"]')},et=t=>{const a=G(t);for(const[s,i]of B){const w=G(s);if(s!==t&&!i.free&&s.visible&&a&&w&&w!==a&&a.contains(w)&&ge(s,i))return!1}return!0},rt=(t,a,s)=>{const i=B.get(t);if(!i)return!1;const w=i.press||i.key,c=w?Kt.press:0;if(s){const n=i.glow.x!==c;return i.glow.x=c,i.glow.v=0,n}return st(i.glow,c,w?{omega:2*Math.PI/Math.max(Kt.rise,.01),zeta:$(1-Kt.riseBounce,.05,1)}:{omega:2*Math.PI/Math.max(Kt.fade,.01),zeta:1},a)},me=":is([role=option],[role=menuitem],[data-glass-item],[data-glass-pick])",Ie=new Map,ze=(t,a=!1)=>{if(a)return{...ze(t),...pn};if(t<=0)return Ko;if(t>=1)return ga;const s={...Ko};for(const i of Object.keys(s))s[i]=Me(Ko[i],ga[i],t);return s},At=(t,a,s,i,w,c=!1,n=!1)=>{const p=G(t);if(!p)return null;let F=Ie.get(t);F||Ie.set(t,F={glow:{x:0,v:0},spread:{x:0,v:0},x:0,y:0,hold:0,level:0,small:0,height:0,by:-1,key:!1,choice:!1,halo:!1,brief:!1});const O=p.getBoundingClientRect();F.glow.x<.08&&(F.spread.x=F.spread.v=0),F.x=a===void 0?0:$(a-(O.left+O.width/2),-O.width/2,O.width/2),F.y=s===void 0?0:$(s-(O.top+O.height/2),-O.height/2,O.height/2),F.choice=!!i,F.halo=c,F.brief=n,F.height=(i??w??p).offsetHeight,F.small=i?0:1-Qt(2,2.4,(w??p).offsetWidth/Math.max(F.height,1));const J=ze(F.small,F.brief);return F.level=Math.min(Math.max(F.glow.x,0)+(i?J.select:1),J.stack),F.hold=J.hold,Te(),F},jt=(t,a,s)=>{const i=Ie.get(t);if(!i)return!1;if(s){const O=i.glow.x!==0;return i.glow.x=i.glow.v=i.spread.x=i.spread.v=i.hold=0,O}const w=i.by!==-1||i.key||i.hold>0,c=i.hold>0;i.hold=Math.max(0,i.hold-a);const n=ze(i.small,i.brief),p=st(i.glow,w?i.level:0,{omega:w?n.riseSpeed:n.fadeSpeed,zeta:1},a),F=st(i.spread,w||i.glow.x>.004?1:0,{omega:n.spreadSpeed,zeta:1},a);return c||p||F&&i.glow.x>.004},wt=t=>{const a=Ie.get(t);if(!a||a.glow.x<=.004)return;const s=ze(a.small,a.brief),i=Math.max(.5,t.grow??1),w=$(a.spread.x),c=a.choice?s.selectReach+s.selectSpread*w:s.reach+s.spread*w;return{x:a.x/i,y:a.y/i,r:a.height*c,amount:Math.max(0,a.glow.x)*s.amount,blob:1,halo:a.halo?{around:"body",amount:s.halo}:void 0}},qe=new Map,kt=t=>{let a=qe.get(t);return a||qe.set(t,a={x:{x:0,v:0},y:{x:0,v:0},by:null,driftX:0,driftY:0,own:null,moved:"",scaled:""}),a},Oe=(t,a)=>{const s=t.getBoundingClientRect();return{x:s.left+s.width/2-a.x.x,y:s.top+s.height/2-a.y.x}},zt=(t,a)=>{a.by=null,t.held=!1},Jo=(t,a,s)=>{const i=qe.get(t);if(!i&&t.grow===void 0)return!1;const w=G(t);if(!w)return!1;const c=i??kt(t);c.by&&t.pull!==!0&&zt(t,c);let n=1,p=1,F=!1;if(s)c.x.x=c.x.v=c.y.x=c.y.v=c.driftX=c.driftY=0;else if(c.by||c.x.x!==0||c.y.x!==0||c.x.v!==0||c.y.v!==0||c.driftX!==0||c.driftY!==0){const ie=Math.max(w.offsetWidth,1),ce=Math.max(w.offsetHeight,1),we=Math.max(ie,ce),ye=we<=Pe.smallUntil;let K=0,se=0;const _=c.by;if(_){const Ae=Oe(w,c),Nt=ye?_.nowX-_.x-(Ae.x-_.cx):_.nowX-$(_.nowX,Ae.x-ie/2,Ae.x+ie/2),Xt=ye?_.nowY-_.y-(Ae.y-_.cy):_.nowY-$(_.nowY,Ae.y-ce/2,Ae.y+ce/2),Pt=ye?Pe.smallReach+Pe.smallReachPerPx*we:Math.min(Pe.reachMax,Pe.reach+Pe.reachPerPx*we);K=Na(Nt,Pt,Pe.resistance),se=Na(Xt,Pt,Pe.resistance),a>0&&(c.driftX+=((Ae.x-_.lastX)/a-c.driftX)*Math.min(1,a*Pe.driftIn),c.driftY+=((Ae.y-_.lastY)/a-c.driftY)*Math.min(1,a*Pe.driftIn)),_.lastX=Ae.x,_.lastY=Ae.y}else c.driftX=Math.abs(c.driftX)<1?0:c.driftX*Math.exp(-a*Pe.driftOut),c.driftY=Math.abs(c.driftY)<1?0:c.driftY*Math.exp(-a*Pe.driftOut);const Re=_?{omega:2*Math.PI/(Pe.follow+Pe.followPerPx*_.size),zeta:1}:{omega:2*Math.PI/Pe.release,zeta:1-Pe.releaseBounce},ot=st(c.x,K,Re,a),at=st(c.y,se,Re,a),nt=ye?Pe.smallStretchMax:Pe.stretchMax,Q=(Ae,Nt,Xt)=>Math.min(nt,Pe.stretch*Math.abs(Ae.x)/Nt+Pe.stretchPerSpeed*Math.abs(Ae.v)+Pe.stretchPerDrift*Math.abs(Xt)),Ue=Q(c.x,ie,c.driftX),Ut=Q(c.y,ce,c.driftY);n=(1+Ue)/Math.sqrt(1+Ut),p=(1+Ut)/Math.sqrt(1+Ue),F=!!_||ot||at||c.driftX!==0||c.driftY!==0}const O=Math.abs(c.x.x)>.01||Math.abs(c.y.x)>.01,J=`${c.x.x.toFixed(3)}px`,D=`${c.y.x.toFixed(3)}px`,m=O?c.own?`calc(${c.own[0]} + ${J}) calc(${c.own[1]??"0px"} + ${D})`:`${J} ${D}`:"",P=t.grow??1,A=Math.abs(n-1)<1e-4&&Math.abs(p-1)<1e-4,H=A?P===1?"":P.toFixed(4):`${(P*n).toFixed(5)} ${(P*p).toFixed(5)}`;(m!==c.moved||H!==c.scaled)&&(F=!0),m!==c.moved&&(w.style.translate=c.moved=m),H!==c.scaled&&(w.style.scale=c.scaled=H);const de=t.pulled??(t.pulled={x:0,y:0,sx:1,sy:1});return de.x=O?c.x.x:0,de.y=O?c.y.x:0,de.sx=A?1:n,de.sy=A?1:p,F},Oo=t=>{const a=x.x-t.screenX,s=x.y-t.screenY,i=Math.hypot(a,s),w=t.cursorLight?x.mix:0;return{aim:w>0&&i>.5?Math.round(Math.atan2(s,a)*(360/Math.PI))*Math.PI/360:-Math.PI/2,mix:w}},Uo=(t,a)=>{const s=a.pointerLight!==!1?$(t.glow.x):0;if(s<=0)return null;const i=.2126*a.surface[0]+.7152*a.surface[1]+.0722*a.surface[2],w=t.onBlob&&t.blob?Math.max(t.blob.hx,t.blob.hy):Math.max(a.hx,a.hy),c=$(Kt.size*2*w,Kt.sizeMin,Math.max(Kt.sizeMin,Kt.sizeMax));return[t.x,t.y,c,s*$(Me(Kt.strengthDark,Kt.strength,Qt(.25,.6,i)))]},le=4,ft=Array.from({length:le},(t,a)=>["uNear","uNearShape","uNearTint","uNearLine","uNearLook","uNearShade","uNearMirror","uNearGlow","uNearLight"].map(s=>`${s}[${a}]`)),Qe=Array.from({length:le},(t,a)=>`uNearPair[${a}]`),Fe=ft[0].length*4+2,it=t=>t.refraction?t.strength*Math.max(0,t.tune?.mirror??1)*$((1-t.refraction.frost)/.4):0,gt=t=>{const a=t.reflection?$(t.reflection.height*pe.reach,pe.reachMin,Math.max(pe.reachMin,pe.reachMax)):0;return{deep:Math.max(.01,pe.depth)*Math.max(1,Math.min(t.hx,t.hy,a||1/0)),reach:it(t)>0&&t.reflection?a:0,soft:Math.max(0,pe.soft)*a}},je=new Map;let Zt=new Set,Vt=!1;const Ro=(t,a)=>{const s=G(t);if(!s||!a||a.width<2||a.height<2)return null;const i=a.scale&&a.scale>0?a.scale:1,w=Math.max(0,Math.min(a.radius,a.hx-.5,a.hy-.5)),c=a.refraction?(a.band??0)*a.unit:0;return{v:t,m:a,host:s,g:i,sx:a.screenX,sy:a.screenY,x:a.screenX+a.bodyX*i,y:a.screenY,hx:Math.max(a.hx,.5*a.unit)*i,hy:Math.max(a.hy,.5*a.unit)*i,r:w*i,fr:Math.min(Math.max(w,c),Math.max(0,Math.min(a.hx,a.hy)-.5))*i,rest:jo*a.unit*i,du:a.unit*i}},ko=t=>Number.parseInt(getComputedStyle(t).zIndex)||0,ht=(t,a,s,i,w)=>{const c=1/t.du,n=a.m,p=n.refraction,F=n.border?Math.max(0,n.borderWidth??1):0,O=n.border??n.color;w.push((a.x-t.sx)*c,(a.y-t.sy)*c,a.hx*c,a.hy*c),w.push(a.r*c,a.fr*c,Math.max(s*c,.001),Math.max(n.bevel,2)*a.du*c),w.push(n.color[0],n.color[1],n.color[2],p?$(p.frost):0),w.push(O[0],O[1],O[2],F>0?$(n.borderAlpha??1):0),w.push((p?.refract??0)*a.du*c,p?1:0,F*a.g*c,Oo(n).aim),w.push(n.shadow*n.strength,n.shadowSoftness*a.du*c,n.shadowOffset*a.du*c,a.du*c);const J=gt(n),D=it(t.m);w.push(J.deep*a.g*c,J.reach*a.g*c,J.soft*a.g*c,D>0?it(n)/D:0);const m=n.glow??wt(a.v);m?w.push((a.sx+m.x*a.g-t.sx)*c,(a.sy+m.y*a.g-t.sy)*c,m.r*a.g*c,Math.max(0,m.amount)):w.push(0,0,1,0);const P=B.get(a.v),A=P?Uo(P,n):null;A?w.push((a.sx+A[0]*a.g-t.sx)*c,(a.sy+A[1]*a.g-t.sy)*c,A[2]*a.g*c,A[3]):w.push(0,0,1,0);const[H,de]=[ko(t.host),ko(a.host)];w.push((H!==de?de>H:t.host.compareDocumentPosition(a.host)&Node.DOCUMENT_POSITION_FOLLOWING)?1:0,i)},Bt=t=>{const a=[],s=new Set;for(const n of _e){if(n.button!==!0||!n.visible)continue;s.add(n);let p=t.get(n);p===void 0&&t.set(n,p=n.lens(!1));const F=Ro(n,p);F&&a.push(F)}Zt=s;const i=new Set,w=new Set,c=new Set;for(const n of a){const p=[];for(const m of a){if(m===n||n.host.contains(m.host)||m.host.contains(n.host))continue;const P=Ja(Math.min(n.rest,m.rest));if(P<=0)continue;const A=Math.max(Math.abs(m.x-n.x)-n.hx-m.hx,Math.abs(m.y-n.y)-n.hy-m.hy),H=P*(1-Qt(.5,1,A/P));H>.05&&p.push({b:m,gap:A,k:H,join:(1-Qt(P/4,P/2,A))*$(wo.light)})}p.sort((m,P)=>m.gap-P.gap);const F=[],O=[];for(const{b:m,k:P,join:A}of p.slice(0,le))ht(n,m,P,A,F),O.push(m.host);const J=je.get(n.v);((J?.length??0)!==F.length||F.some((m,P)=>m!==J[P]))&&i.add(n.v),F.length?(je.set(n.v,F),c.add(n.v)):je.delete(n.v);const D=n.v.near??[];(D.length!==O.length||O.some(m=>!D.includes(m)))&&(n.v.near=O.length?O:void 0,w.add(n.v))}for(const n of[...je.keys()])c.has(n)||(je.delete(n),i.add(n));return{changed:i,regrouped:w}},eo={grain:32,most:.85},Bo=(t,a,s,i,w,c)=>{const n=a.refraction;if(!n?.part||c||(n.blur??0)>0||(n.radial??0)>0||n.bezel&&n.bezel.depth>0||n.magnify<=-1||a.blob||a.droplet&&a.droplet.r>0||a.droplets?.length||t.button===!0&&wo.on&&je.get(t)?.length)return null;const p=a.unit,F=n.magnify>=0?1:1/(1+n.magnify),O=Math.max(a.hx,p/2)+2,J=Math.max(a.hy,p/2)+2,D=Math.abs(n.refract)*(1+.35*Math.abs(n.dispersion))*p,m=Math.max(n.blurCenter,n.blurEdge)+Math.log2(Math.max(p*s/2.27,.001)),P=2**(Math.ceil(Math.max(m,0))+2)+4,A=(we,ye,K)=>{const se=Math.max(0,Math.floor($(we*s,0,K)-P)),_=Math.min(K,Math.ceil($(ye*s,0,K)+P)),Re=Math.min(K,Math.ceil((_-se)/eo.grain)*eo.grain);return[Math.max(0,Math.min(se,K-Re)),Re]},[H,de]=A(a.cx+Math.min(0,F*(a.bodyX-O))-D,a.cx+Math.max(0,F*(a.bodyX+O))+D,i),[ie,ce]=A(a.cy-F*J-D,a.cy+F*J+D,w);return de*ce<eo.most*i*w?{x:H,y:ie,w:de,h:ce}:null},Co=(t,a)=>!t||!!a&&t.x<=a.x&&t.y<=a.y&&t.x+t.w>=a.x+a.w&&t.y+t.h>=a.y+a.h,ke={pad:3,most:.85},xt=(t,a,s,i,w,c)=>{if(w||c||t.blob||t.droplet&&t.droplet.r>0||t.droplets?.length)return null;const n=t.unit,p=Math.max(t.hx/n,.5),F=Math.max(t.hy/n,.5);let O=p,J=F,D=F;if(t.shadow*t.strength>0){const we=t.shadowSoftness,ye=t.shadowOffset;if(!(we>0)||!Number.isFinite(ye))return null;O=p+1.5*we,J=F+Math.max(0,we-ye,1.5*we-1.6*ye),D=F+Math.max(0,we+ye,1.5*we+1.6*ye)}const m=n*a,P=(t.cx+t.bodyX)/n,A=t.cy/n,H=Math.max(0,Math.floor((P-O)*m)-ke.pad),de=Math.min(s,Math.ceil((P+O)*m)+ke.pad),ie=Math.max(0,Math.floor((A-J)*m)-ke.pad),ce=Math.min(i,Math.ceil((A+D)*m)+ke.pad);return de>H&&ce>ie&&(de-H)*(ce-ie)<ke.most*s*i?{x:H,y:ie,w:de-H,h:ce-ie}:null},xo=(t,a,s,i,w=!1,c=!1)=>{const n=i!==void 0?i:t.lens(a);let p=co.get(t);if(p||co.set(t,p={sent:[],box:""}),!n||n.width<2||n.height<2){t.ctx.clearRect(0,0,t.canvas.width,t.canvas.height),p.sent.length=0;return}const F=`${n.left}|${n.top}|${n.width}|${n.height}`;if(F!==p.box){p.box=F;const M=t.canvas.style;M.left=`${n.left}px`,M.top=`${n.top}px`,M.width=`${n.width}px`,M.height=`${n.height}px`}const O=Math.min(window.devicePixelRatio||1,2),J=Math.max(2,Math.round(n.width*O)),D=Math.max(2,Math.round(n.height*O));(t.canvas.width!==J||t.canvas.height!==D)&&(t.canvas.width=J,t.canvas.height=D,p.sent.length=0);const m=n.unit,P=n.refraction;let A=!0,H,de;const ie=!!P&&P.paint.length>1,ce=te(n,O),we=P?.part?Bo(t,n,O,J,D,ce):null;if(P){H=I.get(t),H||I.set(t,H={back:{tex:null,w:0,h:0},front:{tex:null,w:0,h:0},w:0,h:0,skip:0,at:0,held:null,near:-1/0});const M=performance.now(),ut=H.w===J&&H.h===D&&H.skip===ce,lt=Co(H.held,we);x.active&&Math.abs(x.x-n.screenX)<=n.width/2+He.reach&&Math.abs(x.y-n.screenY)<=n.height/2+He.reach&&(H.near=M);const vt=c&&M-H.near>He.after;if(A=!s&&ut&&lt&&(w||vt||M-H.at<$t),!A){const Wt=ce?Math.max(2,Math.ceil(J/2**ce)):J,_t=ce?Math.max(2,Math.ceil(D/2**ce)):D,Ge=T(Wt,_t,ie?J:0,ie?D:0);Ge.back.ctx.setTransform(1,0,0,1,0,0),Ge.back.ctx.clearRect(0,0,Wt,_t),ce?Ge.back.ctx.setTransform(Wt/n.width,0,0,_t/n.height,0,0):Ge.back.ctx.setTransform(O,0,0,O,0,0),ie&&Ge.front&&(Ge.front.ctx.setTransform(1,0,0,1,0,0),Ge.front.ctx.clearRect(0,0,J,D),Ge.front.ctx.setTransform(O,0,0,O,0,0)),A=P.paint(Ge.back.ctx,(Ge.front??U).ctx)===!1&&ut&&lt,A||(de=Ge,H.w=J,H.h=D,H.skip=ce,H.at=M)}}Ce.length=Ye.length=St.length=0;const ye=P?$((1-P.frost)/.4):0,K=n.strength*Math.max(0,n.tune?.mirror??1)*ye,se=K>.001?n.reflection:void 0;if(a&&n.reflection&&!se){const M=re.get(t);M&&(M.due=!0)}let _,Re=!1,ot,at=-1;if(se){let M=re.get(t);M||(ae(),re.set(t,M={pic:{tex:null,w:0,h:0},was:{tex:null,w:0,h:0},next:{tex:null,w:0,h:0},since:0,over:0,even:!1,dx:0,dy:0,glance:null,w:0,h:0,at:0,left:0,top:0,reach:0,due:!0,timer:0,busy:!1})),ot=M;const ut=M,lt=$(se.height*pe.reach,pe.reachMin,Math.max(pe.reachMin,pe.reachMax)),vt=Math.max(2,Math.ceil((n.width+2*lt)*ve)),Wt=Math.max(2,Math.ceil((n.height+2*lt)*ve)),_t=performance.now();if((a||se.live&&s||M.w!==vt||M.h!==Wt||M.reach!==lt)&&(M.due=!0),!(M.due&&M.w&&t.around==="moving"&&!se.live)){if(M.due&&M.w&&Xe&&!se.live&&_t-M.at<Je)M.busy=!0;else if(M.due&&M.w&&_t-M.at<Ee)M.timer||(M.timer=window.setTimeout(()=>{ut.timer=0,re.get(t)===ut&&(t.repaint=!0,Te())},Ee-(_t-M.at)));else if(M.due){M.due=!1,(xe.canvas.width!==vt||xe.canvas.height!==Wt)&&(xe.canvas.width=vt,xe.canvas.height=Wt);const Ge=xe.ctx;Ge.setTransform(1,0,0,1,0,0),Ge.clearRect(0,0,vt,Wt),Ge.setTransform(ve,0,0,ve,lt*ve,lt*ve),se.paint(Ge,lt),_=M,M.since&&_t-M.since>=M.over&&ue(M);const Ma=Math.max(0,se.live?Math.min(pe.fade,Ee):pe.fade),Sa=M.pic.tex!==null&&M.w===vt&&M.h===Wt&&M.reach===lt,ra=Ma>0?Z(xe.canvas):null;Sa&&ra&&M.glance&&j(ra,M.glance)&&ae()?(Re=!0,M.since=_t,M.over=Ma,M.even=!!se.live,M.dx=(n.left-M.left)*ve/vt,M.dy=-(n.top-M.top)*ve/Wt):Sa||(M.since=0),M.glance=ra,M.w=vt,M.h=Wt,M.at=_t,M.left=n.left,M.top=n.top,M.reach=lt,he.push(M),A=!1}}if(M.since){A=!1;const Ge=(_t-M.since)/M.over;at=Ge>=1?1:M.even?Ge:.5-.5*Math.cos(Math.PI*Ge),Ge<1&&Se.add(t)}R("uAroundBox",(M.left-n.left-M.reach)/m,(M.top-n.top-M.reach)/m,M.w/ve/m,M.h/ve/m),R("uAroundScale",ve*m),R("uReach",lt/m)}else R("uAroundBox",0,0,1,1),R("uAroundScale",1),R("uReach",0);R("uTextured",P?1:0),R("uRefract",P?.refract??0),R("uMag",P?.magnify??0),R("uDisp",P?.dispersion??0),R("uBlurCenter",P?.blurCenter??0),R("uBlurEdge",P?.blurEdge??0),R("uBlurShift",Math.log2(Math.max(m*O/2.27,.001))),R("uFrost",P?.frost??0),R("uBackSkip",ce),R("uFrostBlur",Math.max(0,P?.blur??0)/m),R("uFrostMix",$(P?.blurMix??1));const nt=Math.max(0,P?.radial??0);R("uRadial",nt*window.innerWidth/m,nt*window.innerHeight/m);const Q=P?.bezel&&P.bezel.depth>0?P.bezel:void 0;R("uBezel",Q?Q.depth/m:0,Q?Q.bend/m:0,Q?$(Q.zoom??1,.25,8):1,Q?Math.max(0,Q.split??0):0),R("uBezelShine",Q?$(Q.shine??0):0),R("uCssPx",1/m),R("uSize",J,D),R("uRoom",Math.max(0,n.room?.x??0)*O,Math.max(0,n.room?.top??0)*O),R("uUnit",m*O),R("uDevicePx",1/(m*O)),R("uCenter",n.cx/m,n.cy/m),R("uHalf",Math.max(n.hx/m,.5),Math.max(n.hy/m,.5));const Ue=Math.max(0,Math.min(n.radius,n.hx-.5,n.hy-.5)/m);R("uRadius",Ue);const Ut=P?Q?Q.depth/m:n.band??0:0;R("uBand",Ut);const Ae=M=>Math.min(Math.max(M,Ut),Math.max(0,(Math.min(n.hx,n.hy)-.5)/m));R("uFieldRadius",Ae(Ue));const[Nt,Xt,Pt,Mo]=n.corners?n.corners.map(M=>Math.max(0,Math.min(M,n.hx-.5,n.hy-.5)/m)):[Ue,Ue,Ue,Ue];R("uCorners",Nt,Xt,Pt,Mo),R("uFieldCorners",Ae(Nt),Ae(Xt),Ae(Pt),Ae(Mo)),R("uBodyX",n.bodyX/m),R("uDrop",(n.droplet?.x??0)/m,(n.droplet?.r??0)/m,(n.droplet?.k??0)/m);const oo=n.droplets,$o=oo?Math.min(Pa.length,oo.length):0;R("uDropCount",$o);for(let M=0;M<$o;M++)R(Pa[M],oo[M].x/m,oo[M].y/m,oo[M].r/m,oo[M].k/m);const $e=n.blob;R("uBlob",($e?.x??0)/m,($e?.y??0)/m,($e?.hx??0)/m,($e?.hy??0)/m),R("uBlobShape",($e?.r??0)/m,($e?.k??0)/m),R("uBlobNeck",($e?.neck?.x??0)/m,($e?.neck?.w??0)/m),R("uBlobFade",$e?.fade?.amount??0,$e?.fade?.reach??.5);const Ct=$e?.material;R("uBlobMat",$(Ct?.frost??0),Math.max(0,Ct?.blur??0)/m,Math.max(.05,Ct?.bendCurve??1.6),.35*Math.max(.05,Ct?.bendDepth??1)),R("uBlobLine",Math.max(0,Ct?.borderWidth??0)/m,$(Ct?.borderAlpha??0),Ct?1:0,$(Ct?.borderShade??1));const Ve=Ct?.color??n.color;R("uBlobLook",Ve[0],Ve[1],Ve[2],Math.max(0,Ct?.saturation??n.tune?.saturation??1)),R("uBevel",Math.max(n.bevel,2));const Be=n.tune??{};R("uRim",.55*n.strength*(Be.rim??1)),R("uCaustic",.08*n.strength*(Be.caustic??1)),R("uInner",.1*n.strength*(Be.inner??1)),R("uTopRefl",.3*n.strength*(Be.reflection??1)),R("uTopBase",.02*n.strength*(Be.reflection??1)),R("uRimWidth",Math.max(.05,Be.rimWidth??1)),R("uFresnel",.02*(Be.fresnel??1));const So=n.reflection?$(n.reflection.height*pe.reach,pe.reachMin,Math.max(pe.reachMin,pe.reachMax)):0,No=Math.max(.01,pe.depth)*Math.max(1,Math.min(n.hx,n.hy,So||1/0))/m;R("uMirror",$(pe.line)*K,pe.band*K,No,$(pe.dim)),R("uSoft",Math.max(0,pe.soft)*So/m);const Go=Math.max(pe.near+pe.mid+pe.far,.001);R("uSeen",pe.near/Go,pe.mid/Go,pe.far/Go,Math.max(0,pe.gain)),R("uBounce",Math.max(0,pe.bounce),$(pe.tint)*ye),R("uFall",Math.max(.05,pe.fall)),R("uUnder",Math.max(0,pe.under),Math.max(pe.under+.001,pe.underFull)),R("uBendCurve",Math.max(.05,Be.bendCurve??1.6)),R("uEdgeBand",.35*Math.max(.05,Be.bendDepth??1)),R("uSaturation",Math.max(0,Be.saturation??1)),R("uFrostEdge",Math.max(.05,Be.frostEdge??1)),R("uShadow",n.shadow*n.strength),R("uShadowSoft",n.shadowSoftness),R("uShadowOffset",n.shadowOffset),R("uShadowFlush",n.shadowFlush?1:0),R("uSurface",...n.surface),R("uColor",...n.color),R("uEdgeClear",n.edgeClear),R("uBorder",...n.border??n.color);const go=n.outline&&n.outline.alpha>0?Math.max(0,n.outline.width):0;R("uBorderWidth",n.border?(Math.max(0,n.borderWidth??1)+go)/m:0),R("uOutline",...n.outline?.color??n.color,go?$(n.outline.alpha):0),R("uOutlineWidth",go/m),R("uBorderAlpha",$(n.borderAlpha??1));const{aim:mo,mix:ao}=Oo(n);R("uLightDir",Math.cos(mo),Math.sin(mo)),R("uLightMix",ao);const Ke=n.glow??wt(t);R("uGlow",(Ke?.x??0)/m,(Ke?.y??0)/m,(Ke?.r??0)/m,Math.max(0,Ke?.amount??0)),R("uGlowHalo",Ke?.halo?Ke.halo.around==="blob"&&$e?2:1:0,$(Ke?.halo?.amount??0)),R("uGlowBlob",$(Ke?.blob??1));let Ne=B.get(t);const Eo=n.lightOf&&n.lightOf!==t?B.get(n.lightOf):void 0;if(Eo)Ne={...Eo,x:Eo.x+Eo.sx-Eo.bodyX-n.screenX,y:Eo.y+Eo.sy-n.screenY};else if(n.pointerLight!==!1){if(!Ne){const ut=G(t);Ne={glow:{x:0,v:0},x:0,y:0,press:!1,key:!1,free:!!ut&&getComputedStyle(ut).pointerEvents==="none",sx:0,sy:0,hx:0,hy:0,bodyX:0,blob:null,onBlob:!1},B.set(t,Ne)}Ne.sx=n.screenX+n.bodyX,Ne.sy=n.screenY,Ne.hx=n.hx,Ne.hy=n.hy,Ne.bodyX=n.bodyX,Ne.blob=$e?{x:$e.x,y:$e.y,hx:$e.hx,hy:$e.hy}:null;const M=Ne.press||N.id!==-1&&ge(t,Ne)&&et(t);M!==Ne.press&&(X=!0,M&&(Ne.x=N.x-n.screenX,Ne.y=N.y-n.screenY,Ne.onBlob=Le(Ne)&&(Math.abs(N.x-Ne.sx)>Ne.hx||Math.abs(N.y-Ne.sy)>Ne.hy))),Ne.press=M}const Ho=Ne?Uo(Ne,n):null;Ho?R("uLight",Ho[0]/m,Ho[1]/m,Ho[2]/m,Ho[3]):R("uLight",0,0,1,0);const po=t.button===!0&&wo.on?je.get(t):void 0,Zo=po?Math.min(le,po.length/Fe):0;R("uNearCount",Zo),Zo&&R("uNearFade",Math.max(.01,wo.lightFade));for(let M=0;M<Zo;M++){const ut=ft[M];for(let lt=0;lt<ut.length;lt++){const vt=M*Fe+lt*4;R(ut[lt],po[vt],po[vt+1],po[vt+2],po[vt+3])}R(Qe[M],po[M*Fe+Fe-2],po[M*Fe+Fe-1])}if(A&&p.sent.length===Ce.length&&Ce.every((M,ut)=>M===p.sent[ut]))return;p.sent=Ce.slice(),(o.width<J||o.height<D)&&(o.width=Math.max(o.width,J),o.height=Math.max(o.height,D)),e.viewport(0,0,J,D),e.activeTexture(e.TEXTURE0),H&&de?H.held=S(H.back,de.back.canvas,!0,we):e.bindTexture(e.TEXTURE_2D,H?.back.tex??ct.back),e.activeTexture(e.TEXTURE1),H&&de?.front&&ie?S(H.front,de.front.canvas,!1):e.bindTexture(e.TEXTURE_2D,ie&&H?.front.tex||ct.front),_&&Re?([_.pic,_.was]=[_.was,_.pic],e.activeTexture(e.TEXTURE5),S(_.next,xe.canvas,!0)):_&&(e.activeTexture(_.since?e.TEXTURE5:e.TEXTURE2),S(_.since?_.next:_.pic,xe.canvas,!0)),ot?.since&&(at>=1?ue(ot):De(ot,at,J,D)),e.activeTexture(e.TEXTURE2),e.bindTexture(e.TEXTURE_2D,ot?.pic.tex||ct.back),lo();const ba=P&&!$e?.material?Math.max(0,P.blur??0)*Math.min(1,Math.max(.05,Be.frostEdge??1))*O:0,no=ba>=pt.sigma&&4*n.hx*n.hy*O*O>=pt.area?Math.min(pt.most,Math.floor(ba/pt.texel)):0,va=no>=2?Math.ceil(J/no)+1:0,ya=no>=2?Math.ceil(D/no)+1:0;if(no>=2&&io(va,ya)){const M=1/(no*ne.w),ut=1/(no*ne.h);e.activeTexture(e.TEXTURE3),e.bindTexture(e.TEXTURE_2D,ct.front),e.bindFramebuffer(e.FRAMEBUFFER,ne.fbo),e.invalidateFramebuffer(e.FRAMEBUFFER,[e.COLOR_ATTACHMENT0]),e.viewport(0,0,va,ya),e.uniform4f(Lt,1,no,M,ut),e.drawArrays(e.TRIANGLES,0,3),e.bindFramebuffer(e.FRAMEBUFFER,null),e.viewport(0,0,J,D),e.bindTexture(e.TEXTURE_2D,ne.tex),e.uniform4f(Lt,2,no,M,ut),Ft=2}else Ft&&(e.uniform4f(Lt,0,1,0,0),Ft=0);const mt=xt(n,O,J,D,Zo,!!Ke?.halo);mt&&(e.enable(e.SCISSOR_TEST),e.scissor(mt.x,D-mt.y-mt.h,mt.w,mt.h)),e.drawArrays(e.TRIANGLES,0,3),t.ctx.clearRect(0,0,J,D),mt?(e.disable(e.SCISSOR_TEST),t.ctx.drawImage(o,mt.x,o.height-D+mt.y,mt.w,mt.h,mt.x,mt.y,mt.w,mt.h)):t.ctx.drawImage(o,0,o.height-D,J,D,0,0,J,D),t.drawn?.()},ho=new Set,bt=t=>{let a=!1;for(const s of[...ho])s(t)?a=!0:ho.delete(s);return a};let bo=!1,vo=0;const Qo=t=>{const a=vo?Math.min((t-vo)/1e3,.03333333333333333):.016666666666666666;vo=t,bo=bt(a),bo?requestAnimationFrame(Qo):vo=0},Lo=()=>{bo||!ho.size||(bo=!0,requestAnimationFrame(Qo))};let uo=0,to=0;const Xo=t=>{if(uo=0,Et)return;const a=to?Math.min((t-to)/1e3,1/30):1/60;to=t;const s=Gt.matches,i=x.active&&!s?1:0,w=x.mix;x.mix+=(i-x.mix)*Math.min(1,a*6),Math.abs(x.mix-i)<.002&&(x.mix=i);const c=x.moved||x.mix!==w;x.moved=!1;let n=x.mix!==i;Xe=Dt||n,bt(a)&&(n=Xe=!0);const p=[];let F=!1,O=!1,J=Vt;Vt=!1;for(const D of _e){const m=D.step(a,s),P=Jo(D,a,s),A=m||P,H=rt(D,a,s),de=jt(D,a,s),ie=H||de;(A||ie)&&(n=Xe=!0);const ce=D.button===!0;ce&&D.visible!==Zt.has(D)&&(J=!0);let we=Se.delete(D);if(!D.visible)continue;const ye=D.repaint===!0;if(D.around==="changed"){const K=re.get(D);K&&F?O=!0:(D.around=void 0,K&&(F=we=K.due=!0))}if(A||ie||D.dirty||ye||c||we){const K=!(A||ie||D.dirty||ye||c),se=D.dirty;D.dirty=!1,D.repaint=!1;const _=!(A||ie||se||ye);ce?p.push({v:D,refresh:se,repaint:A||se||ye,kept:K,lightOnly:_}):xo(D,se,A||se||ye,void 0,K,_)}}if(p.length||J){const D=new Map;for(const A of p)D.set(A.v,A.v.lens(A.refresh));const{changed:m,regrouped:P}=Bt(D);for(const A of p)xo(A.v,A.refresh,A.repaint||P.has(A.v),D.get(A.v),A.kept,A.lightOnly&&!m.has(A.v)&&!P.has(A.v));for(const A of m)A.visible&&!p.some(H=>H.v===A)&&xo(A,!1,P.has(A),D.get(A))}if(X&&(n=!0),X=!1,n)for(const D of he)D.busy=!0;if(he.length=0,Dt=n,n)Te();else{uo||(to=0);let D=!1;for(const[m,P]of re)P.busy&&(P.busy=!1,P.due=!0,P.at=0,m.repaint=!0,D=!0);D&&Te()}(Se.size||O)&&Te()},Te=()=>{!uo&&!Et&&(uo=requestAnimationFrame(Xo))},yo=()=>{for(const t of _e)t.dirty=!0;Te()},We=120,tt={at:0,timer:0,boxes:new Set,beside:new Set},Ot=()=>{const t=We-(performance.now()-tt.at);if(t>1){tt.timer=window.setTimeout(Ot,t);return}tt.timer=0,tt.boxes.clear();let a=!1;for(const s of tt.beside)_e.has(s)&&(s.around="changed",a=!0);tt.beside.clear(),a&&Te()};window.addEventListener("scroll",t=>{const a=t.target instanceof Element?t.target:null;if(!(!a||!re.size)){if(!tt.boxes.has(a)){tt.boxes.add(a);let s;for(const[i,w]of re){if(!i.visible||!w.w||tt.beside.has(i)||a.contains(i.canvas))continue;s??(s=a.getBoundingClientRect());const c=i.canvas.getBoundingClientRect();s.right>c.left-w.reach&&s.left<c.right+w.reach&&s.bottom>c.top-w.reach&&s.top<c.bottom+w.reach&&(tt.beside.add(i),i.around="moving")}}tt.at=t.timeStamp,tt.timer||(tt.timer=window.setTimeout(Ot,We))}},{passive:!0,capture:!0}),window.addEventListener("pointermove",t=>{t.pointerType==="mouse"&&(x.x=t.clientX,x.y=t.clientY,x.active=!0,x.moved=!0,Te())},{passive:!0}),document.documentElement.addEventListener("pointerleave",()=>{x.active=!1,x.moved=!0,Te()}),window.addEventListener("pointerdown",t=>{if(t.button!==0||Gt.matches||!(t.target instanceof Node)||ha.has(t))return;let a=null,s=null;for(const c of _e){const n=G(c);if(!(c.pull!==!0||!n||!n.contains(t.target)||n.matches(':disabled, [data-disabled], [aria-disabled="true"]'))){if(qe.get(c)?.by)return;(!s||s.contains(n))&&(a=c,s=n)}}if(!a||!s)return;const i=kt(a);if(!i.moved){const c=getComputedStyle(s).translate;i.own=!c||c==="none"?null:c.split(" ")}const w=Oe(s,i);i.by={id:t.pointerId,x:t.clientX,y:t.clientY,nowX:t.clientX,nowY:t.clientY,cx:w.x,cy:w.y,lastX:w.x,lastY:w.y,size:Math.max(s.offsetWidth,s.offsetHeight)},i.driftX=i.driftY=0,a.held=!0,Te()},{passive:!0,capture:!0}),window.addEventListener("pointermove",t=>{for(const a of qe.values())a.by?.id===t.pointerId&&(a.by.nowX=t.clientX,a.by.nowY=t.clientY,Te())},{passive:!0,capture:!0});const dt=t=>{for(const[a,s]of qe)s.by?.id===t.pointerId&&(zt(a,s),Te())};window.addEventListener("pointerup",dt,{passive:!0,capture:!0}),window.addEventListener("pointercancel",dt,{passive:!0,capture:!0});const Wo=()=>{x.moved=!0,Te()};window.addEventListener("pointermove",t=>{t.pointerId===N.id&&(N.x=t.clientX,N.y=t.clientY,N.over=t.target,Wo())},{passive:!0,capture:!0}),window.addEventListener("pointerdown",t=>{t.button!==0||ha.has(t)||(N.x=t.clientX,N.y=t.clientY,N.over=t.target,N.id=t.pointerId,Wo())},{passive:!0,capture:!0});const Fo=t=>{if(t.pointerId===N.id){N.id=-1;for(const a of B.values())a.press=!1;Wo()}};window.addEventListener("pointerup",Fo,{passive:!0,capture:!0}),window.addEventListener("pointercancel",Fo,{passive:!0,capture:!0}),window.addEventListener("pointerdown",t=>{if(t.button!==0||ha.has(t)||!(t.target instanceof Node))return;const a=t.target instanceof Element?t.target.closest(me):null,s=a&&!a.matches('[data-disabled], [aria-disabled="true"]')?a:null;let i=null,w=null;for(const n of _e){const p=G(n);!p||p.matches(':disabled, [data-disabled], [aria-disabled="true"]')||(n.button===!0?!(n.pressArea??p).contains(t.target):!s||n.choices===!1||!n.visible||!p.contains(s))||(!w||w.contains(p))&&(i=n,w=p)}const c=i&&At(i,t.clientX,t.clientY,i.button===!0?void 0:s??void 0);c&&(c.by=t.pointerId)},{passive:!0,capture:!0});const _o=t=>{for(const a of Ie.values())a.by===t.pointerId&&(a.by=-1,Te())};window.addEventListener("pointerup",_o,{passive:!0,capture:!0}),window.addEventListener("pointercancel",_o,{passive:!0,capture:!0});const Ao=t=>{if(t.key!==" "&&t.key!=="Enter")return;const a=t.type==="keydown";if(a&&t.repeat)return;if(!a){for(const p of Ie.values())p.key=!1;return Te()}const s=document.activeElement;if(!s)return;const i=s.closest(me),w=i&&!i.matches('[data-disabled], [aria-disabled="true"]')?i:null;let c=null,n=null;for(const p of _e){const F=G(p);if(!(!F||F.matches(':disabled, [data-disabled], [aria-disabled="true"]')))if(p.button===!0){if(!s.contains(p.canvas))continue;const O=At(p);O&&(O.key=!0)}else w&&p.choices!==!1&&p.visible&&F.contains(w)&&(!n||n.contains(F))&&(c=p,n=F)}if(c&&w){const p=w.getBoundingClientRect(),F=At(c,p.left+p.width/2,p.top+p.height/2,w);F&&(F.key=!0)}Te()};window.addEventListener("keydown",Ao,!0),window.addEventListener("keyup",Ao,!0),window.addEventListener("focusout",()=>{for(const t of Ie.values())t.key=!1;Te()},!0);const fo=t=>{if(t.key!==" "&&t.key!=="Enter")return;const a=t.type==="keydown";if(a&&t.repeat)return;const s=document.activeElement;for(const[i,w]of B){const c=a&&!w.free&&!!s&&s.contains(i.canvas);c&&!w.key&&!w.press&&(w.x=w.bodyX,w.y=0),w.key=c}Te()};return window.addEventListener("keydown",fo,!0),window.addEventListener("keyup",fo,!0),window.addEventListener("focusout",()=>{for(const t of B.values())t.key=!1;Te()},!0),new MutationObserver(yo).observe(document.documentElement,{attributes:!0,attributeFilter:["class","data-theme","style"]}),new MutationObserver(yo).observe(document.body,{attributes:!0,attributeFilter:["data-theme"],subtree:!0}),window.matchMedia("(prefers-color-scheme: dark)").addEventListener("change",yo),window.addEventListener("resize",yo,{passive:!0}),o.addEventListener("webglcontextlost",()=>{Et=!0;for(const t of _e)t.lost(),t.ctx.clearRect(0,0,t.canvas.width,t.canvas.height);for(const[t,a]of qe){const s=G(t);t.held=!1,s&&a.moved&&(s.style.translate=""),s&&a.scaled&&(s.style.scale="")}qe.clear(),Lo(),na=void 0}),{add:t=>{_e.add(t),Vt=!0,Te()},remove:t=>{_e.delete(t),B.delete(t),Ie.delete(t),t.button===!0&&(Vt=!0,Te()),je.delete(t),Zt.delete(t),t.near=void 0;const a=qe.get(t);if(a){qe.delete(t),t.held=!1;const w=G(t);w&&a.moved&&(w.style.translate=""),w&&a.scaled&&(w.style.scale="")}const s=re.get(t);s&&(re.delete(t),Se.delete(t),clearTimeout(s.timer),e.deleteTexture(s.pic.tex),e.deleteTexture(s.was.tex),e.deleteTexture(s.next.tex));const i=I.get(t);i&&(I.delete(t),e.deleteTexture(i.back.tex),e.deleteTexture(i.front.tex))},wake:Te,light:(t,a)=>{t.button===!0||a?.press?At(t,void 0,void 0,void 0,a?.on,a?.press===!0&&t.button!==!0,a?.brief):At(t,void 0,void 0,a?.on??G(t)??void 0,void 0,!1,a?.brief)},lit:t=>(Ie.get(t)?.glow.x??0)>.004||(B.get(t)?.glow.x??0)>.004,drive:t=>(ho.add(t),Et?Lo():Te(),()=>void ho.delete(t)),resolveColor:qt}}let na;function xa(){return typeof window>"u"?null:(na===void 0&&(na=Sn()),na)}const Da=1.08,En=1.04,Ia=.08,Tn=6,Rn=.25,za=new WeakMap,Oa=.16,Ua=.15,oa={x:24,y:20},qo={amount:.5,in:30,out:5,even:4,back:12},sa={after:120,apart:50};let Xa=0,Za=0;function kn(o,e){const r=()=>{const d=Math.max(Xa,Za+sa.after)-performance.now();if(d>0)return o(window.setTimeout(r,d));Xa=performance.now()+sa.apart,o(0),e()};o(window.setTimeout(r,sa.after))}const da=24,ua=128,Bn=`
${wn}
/* Layered, so a utility class on the host (absolute, fixed) still wins over relative. */
@layer components{:where([data-glass-host]){position:relative;isolation:isolate}}
/* Unlayered on purpose: once the glass draws, it must beat the host's own fill utilities. */
/* No grey flash on a tap: the glass answers the press itself. */
[data-glass-host],[data-glass-anchor]{-webkit-tap-highlight-color:transparent}
[data-glass-host][data-glass-ready]{background:transparent!important;border-color:transparent!important;box-shadow:none!important;-webkit-backdrop-filter:none!important;backdrop-filter:none!important}
@keyframes glass-marquee{to{transform:translateX(-50%)}}
[data-glass-marquee]{animation:glass-marquee var(--glass-marquee-duration,5s) linear infinite}
/* Swapped labels and icons rise from a soft blur; a check draws itself in. */
@keyframes glass-in{from{opacity:0;filter:blur(3px);transform:translateY(4px)}}
[data-glass-in]{animation:glass-in var(--glass-swap-time,.38s) var(--glass-swap-ease,cubic-bezier(.2,.8,.2,1)) both}
/* What a button says changes letter by letter, each letter out of a blur and the dark (GlassSwap). */
@keyframes glass-letter{from{opacity:0;filter:blur(10px) brightness(0)}}
[data-glass-letter]{animation:glass-letter var(--glass-letter-time,.4s) var(--glass-letter-ease,ease-out) both;animation-delay:calc(var(--glass-c,0) * .01s)}
@keyframes glass-draw{from{stroke-dashoffset:25}}
[data-glass-draw]{stroke-dasharray:25;animation:glass-draw .42s cubic-bezier(.65,0,.35,1) .12s both}
@keyframes glass-spin{to{transform:rotate(1turn)}}
[data-glass-spin]{animation:glass-spin .8s linear infinite}
[data-glass-ready] [data-glass-fallback]{visibility:hidden}
/* A hidden fallback stops moving too. Its marquee ran on unseen, on the main thread, and made the browser work out the page's layers again on every frame of anything else on the page. */
[data-glass-ready] [data-glass-fallback] [data-glass-marquee]{animation:none}
/* Reduced motion keeps what is not movement: a swap fades, a spinner breathes instead of turning. */
@keyframes glass-fade{from{opacity:0}}
@keyframes glass-breathe{50%{opacity:.35}}
@media (prefers-reduced-motion:reduce){[data-glass-marquee],[data-glass-draw]{animation:none}[data-glass-in],[data-glass-letter]{animation:glass-fade .15s ease-out both}[data-glass-spin]{animation:glass-breathe 1.6s ease-in-out infinite}}
`,fa=new WeakSet;function Cn(o){const e=xa();if(!e||fa.has(o))return;fa.add(o);const r=new Map;let d=0;e.drive(l=>{let g=!1;const u=o.querySelectorAll("[data-glass-host]");for(const b of o.matches("[data-glass-host]")?[o,...u]:u){const y=b.getBoundingClientRect(),E=`${y.left.toFixed(2)}|${y.top.toFixed(2)}|${y.width.toFixed(2)}|${y.height.toFixed(2)}`;E!==r.get(b)&&(r.set(b,E),b.dispatchEvent(new Event("glass-measure")),g=!0)}return d=g?0:d+l,d<.25&&o.isConnected?!0:(fa.delete(o),!1)})}function en(){return Mt.jsx("style",{href:"liquid-glass",precedence:"default",children:Bn})}function Ln({material:o="clear",droplet:e="none",tint:r=.6,blur:d=0,backdrop:l,live:g=!1,slack:u=0,except:b,trigger:y,disabled:E=!1,swell:h=!0,pulse:f,pulseHold:S,pull:C=!0,restHeight:U,optics:V}){const Y=Ze.useRef(null),oe=Ze.useRef(e);oe.current=e;const q=Math.max(0,typeof u=="number"?u:u.x??0),T=Math.max(0,typeof u=="number"?u:u.y??0),v=typeof u=="object"&&!!u.fixedWidth,te=Ze.useRef({tint:r,blur:d,optics:V,restHeight:U});te.current={tint:r,blur:d,optics:V,restHeight:U};const I=Ze.useRef(null);Ze.useEffect(()=>I.current?.(),[e,r,d,V,U]);const xe=Ze.useRef(null),he=Ze.useRef(S);he.current=S;const re=Ze.useRef(null),ve=Ze.useRef(e);Ze.useEffect(()=>{const ee=ve.current;ve.current=e,ee!==e&&ee!=="none"&&e!=="none"&&re.current?.()},[e]);const Se=Ze.useRef(f);return Ze.useEffect(()=>{Object.is(Se.current,f)||(Se.current=f,xe.current?.())},[f]),Ze.useEffect(()=>{const ee=Y.current,L=ee?.parentElement,fe=ee?.getContext("2d"),W=E?null:xa();if(!ee||!L||!fe||!W)return;const Z=o==="clear";let j=0,z=0,ae=!1,ue=null,De=null,Ee=[1,1,1],Je=[[1,1,1],[1,1,1]],Xe=null,Dt=1,ct=null,$t=!1,He=1,pt=!1,Lt=!1,Ft=!1,ne=!1,io=!1;const k={canvas:document.createElement("canvas"),ctx:null,key:"",at:0,stale:!0,fill:"",size:"",lx:0,ly:0,sx:0,sy:0,pinned:[],painted:[],pins:[],rigid:!1,ex:0,ey:0,a:1,d:1,e:0,f:0,box:{left:0,top:0,right:0,bottom:0},read:"",scrolled:!1,timer:0,near:void 0},It={x:0,v:0},Ce={x:0,v:0},Ye={x:0,v:0},St={x:1,v:0},R={x:0,v:0};let be=[];const lo=[],co=(le,ft,Qe,Fe)=>{const it=`${ft.toFixed(1)}|${Qe.toFixed(3)}|${Fe.toFixed(3)}`;if(lo[le]===it)return;lo[le]=it;const gt=be[le].el.style;gt.setProperty("--glass-drop-x",`${ft.toFixed(1)}px`),gt.setProperty("--glass-drop-size",Qe.toFixed(3)),gt.setProperty("--glass-drop-out",Fe.toFixed(3))};let _e=0,Gt=0,Et=0,Ht=0;const Tt=[];let Yt=0,Rt=0,qt=0,x=!1;const N=()=>{x=!1,ne?(Ce.v+=oa.x,Ye.v+=oa.y):qt=Oa};let B=0,X=0,G="",Le="",ge="";const et=le=>{G!==le&&(G=le,le?L.style.setProperty("--glass-bend",le):L.style.removeProperty("--glass-bend"))},rt=()=>1+2*Tn/Math.max(j,1),me={canvas:ee,ctx:fe,dirty:!0,visible:!1,button:h,pull:C&&h,grow:1,step:(le,ft)=>{if(ft){It.x=Ce.x=Ye.x=It.v=Ce.v=Ye.v=0,R.x=ae&&oe.current==="apart"?1:0,R.v=0;for(const ke of Tt)ke.x=R.x,ke.v=0;return Yt=R.x?0:1,X=ne?1:0,Rt=qt=B=0,x=!1,et(""),St.x=1,me.grow=1,He!==1&&(me.dirty=!0),He=1,!1}const Qe=Rt>0;Rt=Math.max(0,Rt-le);const Fe=qt>0;qt=Math.max(0,qt-le);const it=ne||Qe||Fe?1:0,gt=Ft||h&&me.held===!0||Qe,je=gt?Math.min(Da,rt()):it?Math.min(En,rt()):1,Zt=st(It,gt?1:0,yt.press,le),Vt=st(Ce,it,yt.hoverX,le),Ro=st(Ye,it,yt.hoverY,le),ko=st(St,je,yt.press,le),ht=oe.current==="apart"&&me.visible&&!Ft,Bt=be.length>0;let eo=ae?st(R,ht?1:0,Bt?ht?yt.budBody:yt.budIn:ht?yt.dropletOut:yt.dropletIn,le):!1;Ht=Bt&&ht?Ht+le:0;for(let ke=0;ke<be.length;ke++){const xt=ht&&Ht>=Jt.wait+(ke?Jt.lead+(ke-1)*Jt.stagger:0);(st(Tt[ke]??(Tt[ke]={x:0,v:0}),xt?1:0,xt?yt.budOut:yt.budIn,le)||ht&&!xt)&&(eo=!0)}Yt=$(Yt+(ht?-1:1)*le*12),x&&(ht||R.x<Ua)&&N(),B=$(B+((Qe?1:0)-B)*Math.min(1,le*(Qe?qo.in:qo.out))),!Qe&&B<.004&&(B=0),X=$(X+(it-X)*Math.min(1,le*(it>X?qo.even:qo.back)));const Bo=B*qo.amount*2*Ia;et(B?`${(1+Bo*(Ce.x-X)*z/Math.max(j,1)).toFixed(4)} ${(1+Bo*(Ye.x-X)).toFixed(4)}`:""),me.grow=St.x;const Co=1-He>.004;return He=Co?He+(1-He)*Math.min(1,le*14):1,Zt||Vt||Ro||ko||eo||Qe||Fe||x||B>0||Co||Z&&g&&me.visible},lens:le=>{if(le){j=L.offsetWidth,z=L.offsetHeight;const m=getComputedStyle(L),P=K=>K.endsWith("%")?Math.min(j,z)*parseFloat(K)/100:parseFloat(K)||0,A=P(m.borderTopLeftRadius);ue=A>=Math.min(j,z)/2-.5?null:A;const H=[A,P(m.borderTopRightRadius),P(m.borderBottomRightRadius),P(m.borderBottomLeftRadius)];De=ue!==null&&H.some(K=>Math.abs(K-A)>.01)?H:null;const de=ae,ie=oe.current==="none"?[]:[...L.children].filter(K=>K.hasAttribute("data-glass-drop"));ae=ie.length>0;const ce=ie.length===1?ie[0].dataset.glassDrop:"",we=ce==="above"||ce==="beside";be=ie.length>1||we?ie.map(K=>({x:K.offsetLeft+L.clientLeft+K.offsetWidth/2-j/2,y:K.offsetTop+L.clientTop+K.offsetHeight/2-z/2,r:K.offsetWidth/2,el:K})).sort((K,se)=>K.x-se.x).slice(0,4):[],lo.length=0,_e=be.length>1?Math.max(0,j/2-(be[0].x-be[0].r-Math.max(0,be[1].x-be[1].r-be[0].x-be[0].r))):0,Gt=ce==="above"?Math.max(0,-z/2-(be[0].y-be[0].r)):0,Et=ce!=="beside"?0:be[0].x<0?-Math.max(0,-j/2-(be[0].x-be[0].r)):Math.max(0,be[0].x+be[0].r-j/2),ae!==de&&W.wake();const ye=W.resolveColor(Qa(L.parentElement));if(Ee=[ye[0],ye[1],ye[2]],Z){const K=te.current.optics,se=.2126*Ee[0]+.7152*Ee[1]+.0722*Ee[2],_=K?.tintColor||getComputedStyle(L).getPropertyValue("--glass-tint").trim()||(se>.5?"":K?.dark?.tintColor??""),Re=_?W.resolveColor(_):null,ot=Re?[Re[0],Re[1],Re[2]]:se>.5?[1,1,1]:[0,0,0],at=.2126*ot[0]+.7152*ot[1]+.0722*ot[2]>.5?"light":"dark";L.dataset.glassTone!==at&&(L.dataset.glassTone=at),$t=at==="dark",Je=[ot,ot];const nt=$t?{...K,...K?.dark}:K,Q=nt?.borderColor&&(nt.borderAlpha??0)>0?W.resolveColor(nt.borderColor):null;Xe=Q?[[Q[0],Q[1],Q[2]],[Q[0],Q[1],Q[2]]]:null,Dt=Q?$((nt?.borderAlpha??0)*Q[3]):1;const Ue=(nt?.outlineAlpha??0)>0?W.resolveColor(nt?.outlineColor||"#000000"):null;ct=Ue?{color:[Ue[0],Ue[1],Ue[2]],alpha:$((nt?.outlineAlpha??0)*Ue[3])}:null,He=1,Lt=!0}else{const K="glassReady"in L.dataset,se=L.style.transition;L.style.transition="none",K&&delete L.dataset.glassReady;const _=getComputedStyle(L),Re=W.resolveColor(_.backgroundColor),ot=_.borderTopStyle==="solid"&&parseFloat(_.borderTopWidth)||0,at=W.resolveColor(_.borderTopColor),nt=_.backgroundImage!=="none"||_.borderTopStyle!=="solid"&&_.borderTopStyle!=="none";K&&(L.dataset.glassReady="",getComputedStyle(L).backgroundColor),L.style.transition=se;const Q=Io(Ee,[Re[0],Re[1],Re[2]],Re[3]),Ue=ot>0&&at[3]>.02?Io(Q,[at[0],at[1],at[2]],at[3]):null;pt=nt||Re[3]<.02&&!Ue;const Ut=Lt?Io(Je[0],Je[1],He):Q,Ae=Lt&&Xe?Io(Xe[0],Xe[1],He):Ue??Q,Nt=Lt&&(Ut.some((Xt,Pt)=>Math.abs(Xt-Q[Pt])>.004)||!!Xe!=!!Ue);Je=[Ut,Q],Xe=Ue?[Ae,Ue]:null,He=Nt?0:1,Lt=!0,Nt&&W.wake()}}if(j<2||z<2)return null;if(pt)return io&&(io=!1,delete L.dataset.glassReady),null;const ft=$(It.x,-.12,1.15),Qe=Math.max(.5,St.x),Fe=Me(1,Math.min(Da,rt()),ft)/Qe,it=z*Ia/Qe,gt=be.length>0,je=ae?$(R.x,0,gt?1.2:1.06):0,Zt=gt?_e*je:z*(1+Rn)*je,Vt=Gt*(1-je),Ro=Math.abs(Et)*(1-je),ko=Math.sign(Et),ht=Math.max(1,te.current.restHeight??z),Bt=z/2*Fe+it*Ye.x,eo=(j/2-z/2)*Fe+it*Me(Ce.x-Ye.x,Ce.x*.5,Qt(0,.15,je)),Bo=gt?Math.ceil((be[be.length-1].x-(j/2-_e))*Jt.overshoot)+2:0,Co=Math.max(j/2*Fe+it*Ce.x,!gt&&je>.001?eo+Bt:0),ke=me.pulled?.sx??1,xt=me.pulled?.sy??1,xo=ke===1&&xt===1?0:Math.max(j,z)<=Pe.smallUntil?Pe.smallStretchMax:Pe.stretchMax,ho=h?Math.ceil(Ja(z)/4)+3:0,bt=te.current.optics,bo=(bt?.shadow??1)>0,vo=(h?34:34*.6)*Math.max(.05,bt?.shadowSoftness??1)*1.5,Qo=((h?22:22*.5)*Math.max(0,bt?.shadowOffset??1)*1.6+vo)/jo,Lo=bo&&(bt?.shadowSoftness??1)>1?Math.ceil(ht*vo/jo)+8:0,uo=bt?.bendMode!=="bezel"?0:bt.bendDepth===void 0?Math.min(.3*Math.min(j,z),36):$(bt.bendDepth)*Math.min(j,z)/2,to=uo>0?{depth:uo,bend:(bt?.refraction??2)*.5*uo,zoom:bt?.zoom,split:.2*Math.max(0,bt?.dispersion??.6),shine:bt?.rimShine}:void 0,Xo=to&&to.bend<0?Math.ceil(-to.bend)+2:0,Te=m=>Math.max(8,Math.ceil(Co*(1+m)-j/2+2),ho,Bo,Lo,Xo,Et?Math.ceil(Math.abs(Et))+10:0),yo=m=>Math.max(10,Math.ceil(Bt*(1+m)-z/2+2),ho,Math.ceil(Lo/3),Xo,Gt?Math.ceil(Gt)+10:0),We=Te(xo),tt=yo(xo),Ot=Math.max(bo?Math.round(ht*Math.max(.8,Qo+.08)+4)+(Lo?8:0):tt,Xo),dt=tt+(q>0||T>0?(da-(Math.ceil(z)+tt+Ot)%da)%da:0),Wo=xo?{x:We-Te(0),top:tt-yo(0)}:void 0,Fo=q>0&&!v?(ua-(Math.ceil(j)+2*We)%ua)%ua:0,_o=`${We+j/2}px ${dt+z/2}px`,Ao=ke===1&&xt===1?"":`${(1/ke).toFixed(6)} ${(1/xt).toFixed(6)}`;(Ao!==Le||Ao&&_o!==ge)&&(ee.style.transformOrigin=ge=_o,ee.style.scale=Le=Ao);const fo=L.getBoundingClientRect(),t=$(It.x),a=ht/jo,s=Me(jo*.42,62,t),i=ue===null?999:ue*(Bt/(z/2)),w=De?De.map(m=>m*(Bt/(z/2))):void 0,{tint:c,blur:n,optics:p}=te.current,F=Math.max($(p?.light??1,0,3),1e-4),O=z*.34*xt*Qt(0,.15,je)*(1-Qt(.8,1,je)),J=Math.hypot(Bt*xt,Zt*Fe*ke/2)-Bt*xt,D=gt?be.flatMap((m,P)=>{const A=Math.min(Tt[P]?.x??0,1+Jt.overshoot),H=Me(Jt.seed,1,Qt(0,Math.min(1,Jt.grown+P*Jt.grownStep),A)),de=Me(Me(be[0].x,m.x,$(Jt.from)),m.x,A);if(co(P,de-m.x,H,$(A)),A<=.001)return[];const ie=ht*Jt.softness*Qt(0,.15,A)*(1-Qt(.8,1,A));return[{x:de,y:m.y+Vt/2,r:m.r*H,k:ie*(1-.6*Yt)}]}):void 0;return{left:-We-L.clientLeft,top:-dt-L.clientTop,width:j+2*We+Fo,height:z+dt+Ot,room:Wo,unit:a,cx:We+j/2,cy:dt+z/2-Vt/2,hx:((j/2-Zt/2)*Fe+it*Ce.x)*ke+Ro/2,hy:Bt*xt+Vt/2,radius:i,corners:w,bodyX:-Zt/2*Fe*ke+ko*Ro/2,droplets:D,droplet:!gt&&je>.001?{x:eo*ke,r:Bt*xt,k:Me(O,Math.min(O,4*J),Yt)}:void 0,bevel:(ue===null?s:Math.min(s,i/a*1.2))*Math.max(.05,p?.bevel??1),band:ue===null||ae?void 0:s*.35*Math.max(.05,p?.bendDepth??1),shadow:.12*Me(.55,1,t)*Math.max(0,p?.shadow??1)/F,shadowSoftness:34*Me(.6,1,t)*Math.max(.05,p?.shadowSoftness??1),shadowOffset:22*Me(.5,1,t)*Math.max(0,p?.shadowOffset??1),shadowFlush:p?.shadowFlush,strength:F,tune:p&&{rim:p.rim,rimWidth:p.rimWidth,fresnel:p.fresnel,inner:p.inner,reflection:p.reflection,caustic:p.caustic,mirror:p.mirror,bendCurve:p.bendCurve,bendDepth:p.bendDepth,saturation:p.saturation,frostEdge:p.frostEdge},color:Io(Je[0],Je[1],He),border:Xe?Io(Xe[0],Xe[1],He):void 0,borderAlpha:Z?Dt:void 0,borderWidth:Z?p?.borderWidth:void 0,outline:Z&&ct?{...ct,width:Math.max(0,p?.outlineWidth??1)}:void 0,surface:Ee,edgeClear:.2,cursorLight:p?.cursorLight??!0,pointerLight:!0,reflection:Z?{height:ht,live:g,paint:(m,P)=>{const A=L.getBoundingClientRect(),H={left:A.left+(A.width-j)/2-We,top:A.top+(A.height-z)/2-dt,width:j+2*We+Fo,height:z+dt+Ot};Ka(m,(l?L.closest(l):null)??document.body,H,P,{skip:de=>de===L||de.hasAttribute("data-glass-skip")||!!b&&de.matches(b),onStale:ze})}}:void 0,refraction:Z?{paint:m=>{m.translate(We,dt);const P=xn(Ee),A=P!==k.fill;k.fill=P,m.fillStyle=P,m.fillRect(-We,-dt,j+2*We+Fo,z+dt+Ot);const H=(l?L.closest(l):null)??document.body,de=L.getBoundingClientRect(),ie=de.left+(de.width-j)/2,ce=de.top+(de.height-z)/2,we=m.canvas,ye=`${we.width}:${we.height}:${Math.round(ie*2)}:${Math.round(ce*2)}:${Math.round(scrollX)}:${Math.round(scrollY)}`,K=performance.now();k.ctx||(k.ctx=k.canvas.getContext("2d"));const se={left:ie-We,top:ce-dt,right:ie+j+We,bottom:ce+z+Ot},_=ie-k.lx+scrollX-k.sx,Re=ce-k.ly+scrollY-k.sy,ot=k.pinned.filter(Ve=>{const Be=Ve.getBoundingClientRect();return Be.width>0&&Be.height>0&&Be.right>se.left&&Be.left<se.right&&Be.bottom>se.top&&Be.top<se.bottom}),at=scrollX===k.sx&&scrollY===k.sy?ot.every(Ve=>k.painted.includes(Ve)):k.rigid&&!ot.length&&!k.pins.some(Ve=>Ve.right>_-We&&Ve.left<_+j+We&&Ve.bottom>Re-dt&&Ve.top<Re+z+Ot),nt=!g&&at&&k.size===`${we.width}:${we.height}`&&Math.abs(_)<.05&&Math.abs(Re)<.05,Q=m.getTransform(),Ue=ye!==k.key,Ut=!g&&k.ex+k.ey>0&&at&&Q.a===k.a&&Q.d===k.d&&_-We>k.box.left-.05&&Re-dt>k.box.top-.05&&_+j+We<k.box.right+.05&&Re+z+Ot<k.box.bottom+.05,Ae=k.scrolled;k.scrolled=!1,k.near!==me.near&&(k.near=me.near,k.stale=!0);const Nt=K-k.at>(g?12:120),Xt=nt&&Ae,Pt=!!k.ctx&&(k.stale||(Ut?A:Ue&&!nt||Nt&&!Xt));if(clearTimeout(k.timer),k.timer=0,k.ctx&&Pt){k.stale=!1,k.key=ye,k.at=K,k.size=`${we.width}:${we.height}`,k.lx=ie,k.ly=ce,k.sx=scrollX,k.sy=scrollY;const Ve=g?0:q,Be=g?0:T,So=Math.round(Ve*Q.a),No=Math.round(Be*Q.d);k.ex=So,k.ey=No,k.a=Q.a,k.d=Q.d,k.e=Q.e,k.f=Q.f,k.box={left:-We-Ve,top:-dt-Be,right:j+We+Ve,bottom:z+Ot+Be};const Go={left:se.left-Ve,top:se.top-Be,right:se.right+Ve,bottom:se.bottom+Be};(k.canvas.width!==we.width+2*So||k.canvas.height!==we.height+2*No)&&(k.canvas.width=we.width+2*So,k.canvas.height=we.height+2*No);const go=k.ctx;go.setTransform(1,0,0,1,0,0),go.clearRect(0,0,k.canvas.width,k.canvas.height),go.setTransform(Q.a,Q.b,Q.c,Q.d,Q.e+So,Q.f+No);const mo={pinned:[],touched:!1,loose:!1};Va(go,H,{origin:{left:ie,top:ce},region:Go,pinnedIn:se,skip:ao=>ao===L||ao.hasAttribute("data-glass-skip")||!!me.near?.includes(ao)||!!b&&ao.matches(b),onStale:()=>{k.stale=!0,me.dirty=!0,W.wake()},found:mo}),k.pinned=mo.pinned,k.rigid=!mo.loose,k.painted=[],k.pins=[];for(const ao of mo.touched?mo.pinned:[]){const Ke=ao.getBoundingClientRect();Ke.width>0&&Ke.height>0&&Ke.right>se.left&&Ke.left<se.right&&Ke.bottom>se.top&&Ke.top<se.bottom&&(k.painted.push(ao),k.pins.push({left:Ke.left-ie,top:Ke.top-ce,right:Ke.right-ie,bottom:Ke.bottom-ce}))}}m.save(),m.setTransform(1,0,0,1,0,0);const Mo=Ut&&!Pt,oo=Mo?-Math.round(k.ex+k.a*_+k.e-Q.e):-k.ex,$o=Mo?-Math.round(k.ey+k.d*Re+k.f-Q.f):-k.ey;m.drawImage(k.canvas,oo,$o),m.restore(),(Mo?!nt||!Ae&&K-k.at>sa.after:Xt&&Nt&&!Pt)&&kn(Ve=>k.timer=Ve,()=>{k.stale=!0,me.repaint=!0,W.wake()});const $e=`${we.width}:${we.height}:${oo}:${$o}`,Ct=$e!==k.read;return k.read=$e,Mo&&Ct&&(Za=K),Pt||A||Ct},refract:Me(44,37,t)*Math.max(0,p?.refraction??1),magnify:Math.max(0,p?.magnify??0),dispersion:Math.max(0,p?.dispersion??.12),blurCenter:Math.max(0,p?.clearBlur??.35),blurEdge:Math.max(0,p?.clearBlurEdge??2.2),frost:$($t?p?.dark?.tint??c:c),blur:n,blurMix:p?.frostMix,radial:p?.bendMode==="radial"?.065*Math.max(0,p?.refraction??1):void 0,bezel:to}:void 0,screenX:fo.left+fo.width/2,screenY:fo.top+fo.height/2,scale:fo.width/Math.max(j*ke,.001)}},drawn:()=>{io||(io=!0,L.dataset.glassReady="")},lost:()=>{delete L.dataset.glassReady,me.grow=1}},Ie=()=>L.matches(":disabled, [aria-disabled='true']"),ze=()=>{me.dirty=!0,W.wake()};I.current=ze,re.current=()=>{!h||L.matches(":disabled")||(ae&&oe.current==="merged"&&R.x>=Ua?x=!0:N(),ze())},xe.current=()=>{!h||L.matches(":disabled")||(ne&&(Ce.v+=oa.x,Ye.v+=oa.y),Rt=Math.max(0,he.current??Oa),W.light(me),ze())},za.set(L,()=>{W.light(me),ze()});const At=()=>za.delete(L),jt=()=>{!h||Ie()||(Ft=!0,W.wake())},wt=()=>{Ft=!1,W.wake()},qe=le=>{!h||le.pointerType!=="mouse"||Ie()||(ne=!0,ze())},kt=()=>{Ft=!1,ne=!1,ze()},Oe=(y?L.closest(y):null)??L;Oe!==L&&(me.pressArea=Oe),Oe.addEventListener("pointerdown",jt),Oe.addEventListener("pointerup",wt),Oe.addEventListener("pointercancel",wt),Oe.addEventListener("pointerenter",qe),Oe.addEventListener("pointerleave",kt);const zt=new IntersectionObserver(([le])=>{me.visible=le.isIntersecting,ze()});zt.observe(L);const Jo=new ResizeObserver(ze);Jo.observe(L),L.addEventListener("glass-measure",ze);const Oo=new MutationObserver(ze);Oo.observe(L,{childList:!0,attributes:!0,attributeFilter:["class","disabled","aria-pressed","aria-checked","aria-selected","aria-expanded","data-state"]});const Uo=le=>{const ft=le.target instanceof Element?le.target:null;if(!ft)k.scrolled=!0;else if(ft.contains(L))k.stale=!0;else{const Qe=ft.getBoundingClientRect(),Fe=ee.getBoundingClientRect();if(!(Qe.right>Fe.left&&Qe.left<Fe.right&&Qe.bottom>Fe.top&&Qe.top<Fe.bottom))return}me.repaint=!0,W.wake()};return Z&&addEventListener("scroll",Uo,{passive:!0,capture:!0}),W.add(me),()=>{W.remove(me),clearTimeout(k.timer),fe.clearRect(0,0,ee.width,ee.height),zt.disconnect(),Jo.disconnect(),L.removeEventListener("glass-measure",ze),Oo.disconnect(),removeEventListener("scroll",Uo,{capture:!0}),Oe.removeEventListener("pointerdown",jt),Oe.removeEventListener("pointerup",wt),Oe.removeEventListener("pointercancel",wt),Oe.removeEventListener("pointerenter",qe),Oe.removeEventListener("pointerleave",kt),delete L.dataset.glassReady,delete L.dataset.glassTone,L.style.removeProperty("--glass-bend");for(const le of be)for(const ft of["--glass-drop-x","--glass-drop-size","--glass-drop-out"])le.el.style.removeProperty(ft);ee.style.scale="",I.current=null,xe.current=null,re.current=null,At()}},[o,l,g,q,T,v,b,y,E,h,C]),Mt.jsxs(Mt.Fragment,{children:[Mt.jsx(en,{}),Mt.jsx("canvas",{ref:Y,"aria-hidden":!0,style:{position:"absolute",zIndex:-1,maxWidth:"none",pointerEvents:"none",width:0,height:0}})]})}const ma=80,aa=ma*1.35/120,Fn=.12,An=.35,Nn=100,Pn=80;function Wa(o,e,r){const d=getComputedStyle(o).borderTopLeftRadius;return d.endsWith("%")?Math.min(e,r)*parseFloat(d)/100:parseFloat(d)||0}const _a=new WeakMap;function $a(o,e,r,d,l,g,u,b){let y=_a.get(e);y||_a.set(e,y=new Map);let E=y.get(r);if(!E){const h=e.cloneNode(!0);h.removeAttribute("class"),h.setAttribute("xmlns","http://www.w3.org/2000/svg"),h.setAttribute("width",String(g)),h.setAttribute("height",String(u)),h.style.color=r,E=new Image,E.onload=b,E.src=`data:image/svg+xml;charset=utf-8,${encodeURIComponent(new XMLSerializer().serializeToString(h))}`,y.set(r,E)}E.complete&&E.naturalWidth&&o.drawImage(E,d,l,g,u)}const Ga=o=>!!o&&o!=="transparent"&&!/rgba\(.*,\s*0\)$/.test(o)&&!/\/\s*0\)$/.test(o);function Dn(o,e,r,d,l,g,u){const b=r.getBoundingClientRect();if(u&&u.width>0){const h=u.getBoundingClientRect();o.drawImage(u,h.left-b.left,h.top-b.top,h.width,h.height)}let y;try{y=Intl.getCanonicalLocales(document.documentElement.lang)[0]}catch{}const E=h=>{if(h instanceof HTMLCanvasElement||h.hasAttribute("data-glass-highlight"))return;const f=getComputedStyle(h);if(f.display==="none"||f.visibility==="hidden")return;const S=h.getBoundingClientRect(),C=S.left-b.left,U=S.top-b.top;if(h instanceof SVGSVGElement){if(S.width<1||S.height<1)return;$a(o,h,l(f.color),C,U,S.width,S.height,g),$a(e,h,d,C,U,S.width,S.height,g);return}if(f.display!=="contents"&&S.width>1&&S.height>1){const V=Math.min(parseFloat(f.borderTopLeftRadius)||0,S.width/2,S.height/2);Ga(f.backgroundColor)&&(o.beginPath(),o.roundRect(C,U,S.width,S.height,V),o.fillStyle=f.backgroundColor,o.fill());const Y=parseFloat(f.borderTopWidth)||0;Y>0&&f.borderTopStyle!=="none"&&Ga(f.borderTopColor)&&(o.beginPath(),o.roundRect(C+Y/2,U+Y/2,S.width-Y,S.height-Y,Math.max(0,V-Y/2)),o.lineWidth=Y,o.strokeStyle=f.borderTopColor,o.stroke())}for(const V of h.childNodes)if(V instanceof Element)E(V);else if(V.nodeType===Node.TEXT_NODE&&V.textContent?.trim()){const Y=document.createRange();Y.selectNodeContents(V);const oe=Y.getBoundingClientRect();if(oe.width<1)continue;const q=V.textContent.trim(),T=f.textTransform==="uppercase"?q.toLocaleUpperCase(y):f.textTransform==="lowercase"?q.toLocaleLowerCase(y):q;for(const[v,te]of[[o,l(f.color)],[e,d]]){v.font=`${f.fontStyle} ${f.fontWeight} ${f.fontSize} ${f.fontFamily}`,v.letterSpacing=f.letterSpacing==="normal"?"0px":f.letterSpacing,v.textAlign="left",v.textBaseline="alphabetic";const I=v.measureText(T);v.fillStyle=te,v.fillText(T,oe.left-b.left,oe.top-b.top+(oe.height-I.fontBoundingBoxAscent-I.fontBoundingBoxDescent)/2+I.fontBoundingBoxAscent)}}};E(r)}function In({value:o,orientation:e,disabled:r=!1}){const d=Ze.useRef(null),l=Ze.useRef(null);return Ze.useEffect(()=>{const g=d.current,u=g?.parentElement,b=g?.getContext("2d"),y=r?null:xa();if(!g||!u||!b||!y)return;const E=window.matchMedia("(prefers-reduced-motion: reduce)");let h=null,f=!1,S=!1,C=!1,U=-1,V=!1,Y=null,oe=null,q=!1,T=!1,v=0,te=0,I=null,xe=[0,0,0],he=[1,1,1],re="white",ve=[1,1,1];const Se=x=>{const[N,B,X]=x.map(G=>G<=.04045?G/12.92:((G+.055)/1.055)**2.4);return .2126*N+.7152*B+.0722*X},ee=x=>{const N=y.resolveColor(x),B=Se([0,1,2].map(G=>Me(ve[G],N[G],N[3]))),X=Se(ve);return(Math.max(B,X)+.05)/(Math.min(B,X)+.05)},L=x=>ee(re)>=ee(x)?re:x,fe={x:0,v:0},W={x:0,v:0},Z={x:0,v:0},j={x:0,v:0},z={x:0,v:0};let ae=1;const ue=()=>"glassReady"in u.dataset?[...u.children].find(x=>x instanceof HTMLCanvasElement&&x!==g)??null:null,De={x:0,v:0},Ee={x:1,v:0},Je=x=>{fe.x=x.x,W.x=x.y,Z.x=x.w,j.x=x.h,z.x=x.r??Math.min(x.w,x.h)/2,fe.v=W.v=Z.v=j.v=z.v=0},Xe=()=>[...u.querySelectorAll('[role="radio"], [role="tab"]')].map(x=>{const N=u.getBoundingClientRect(),B=x.getBoundingClientRect();return{el:x,x:B.left-N.left+B.width/2,y:B.top-N.top+B.height/2,w:B.width,h:B.height}}),Dt=x=>x.length>=2&&Math.min(...x.map(N=>N.x+N.w/2))>Math.max(...x.map(N=>N.x-N.w/2))&&Math.max(...x.map(N=>N.y))-Math.min(...x.map(N=>N.y))>.5,ct=()=>{if(e==="vertical"||e==="horizontal")S=e==="vertical";else{const x=u.getAttribute("aria-orientation")??u.getAttribute("data-orientation");S=x==="vertical"||x==="horizontal"?x==="vertical":Dt(Xe())}u.style.touchAction=S?"pan-x":"pan-y"},$t=(x,N,B,X,G)=>{if(S){const ge=B.map(et=>et.y);return{x:X.x,y:$(N,Math.min(...ge),Math.max(...ge)),w:X.w,h:X.h,r:G}}const Le=B.map(ge=>ge.x);return{x:$(x,Math.min(...Le),Math.max(...Le)),y:X.y,w:X.w,h:X.h,r:G}},He=(x,N,B=Xe())=>{const X=S&&Dt(B);let G=null,Le=1/0;for(const ge of B){const et=S?Math.abs(ge.y-N)+(X?0:Math.max(0,Math.abs(ge.x-x)-ge.w/2)*4):Math.abs(ge.x-x)+Math.abs(ge.y-N)*4;et<Le&&(Le=et,G=ge)}return G},pt=()=>{f=!1,De.x=De.v=0,q=T=!1,Ee.x=1,Ee.v=0,I?.cancel(),I=null,h&&Je(h),delete u.dataset.glassMoving,delete u.dataset.glassTraveling,ne.dirty=!0,setTimeout(()=>{const x=u.querySelector("[data-glass-highlight]")?.parentElement;!f&&x&&(re=getComputedStyle(x).color)},400)};let Lt=!1;const Ft=()=>{f||!h||(Je(h),f=!0)},ne={canvas:g,ctx:b,dirty:!1,visible:!1,step:(x,N)=>{if(!f||!h)return!1;if(N)return pt(),!1;let B=h;const X=Y!==null||oe!==null;if(X){const qe=Xe(),kt=Y??fe.x,Oe=oe??W.x,zt=He(kt,Oe,qe);zt&&qe.length&&(B=$t(kt,Oe,qe,zt,h.r))}else q&&(B={x:fe.x,y:W.x,w:Z.x,h:j.x,r:h.r});const G=X?yt.drag:yt.slide,Le=st(fe,B.x,G,x),ge=st(W,B.y,G,x),et=st(Z,B.w,G,x),rt=st(j,B.h,G,x),me=B.r!==null&&st(z,B.r,G,x),Ie=!X&&Math.hypot(fe.x-B.x,W.x-B.y)>(S?h.h:h.w)*.06;Lt&&!Ie&&!C&&!q&&!T&&y.light(ne,{brief:!0}),Lt=Ie;const ze=C||Ie||q;!ze||T?delete u.dataset.glassTraveling:"glassMoving"in u.dataset&&(u.dataset.glassTraveling="");const At=st(De,ze?1:0,yt.press,x),jt=st(Ee,T?0:1,yt.press,x);if(T&&Ee.x<.02)return pt(),!1;const wt=Le||ge||et||rt||At||me||jt;return!wt&&!C&&!q&&!y.lit(ne)&&pt(),wt},lens:()=>{if(!f||!h)return null;const x=$(Ee.x,0,1.15);if(x<.02)return null;const N=$(De.x,-.12,1.15),B=$(De.x),X=(1-B)*ae,G=16,Le=Math.max(h.h,j.x),ge=Math.round(Le*.3+6),et=Math.round(Le*1.1+8),rt=u.getBoundingClientRect(),me=j.x/ma*x,Ie=1+An*N,ze=Z.x/2*(1+Fn*N)*x,At=j.x/2*Ie*x,jt=Me(ma*.42,62*aa,B),wt=h.r===null,qe=wt?999:Math.min(z.x*Ie*x,ze,At);return{left:-G,top:-ge,width:u.offsetWidth+2*G,height:u.offsetHeight+ge+et,unit:me,cx:G+fe.x,cy:ge+W.x,hx:ze,hy:At,radius:qe,bodyX:0,bevel:wt?jt:Math.min(jt,qe/me*1.2),band:wt?void 0:jt*.35,shadow:.12*Me(.55,1,B)*(ae<1?.6:1),tune:ae<1?{inner:0,reflection:0,caustic:0}:void 0,shadowSoftness:34*aa*Me(.6,1,B),shadowOffset:22*aa*Me(.5,1,B),strength:B,color:xe,surface:he,edgeClear:0,refraction:{paint:(kt,Oe)=>{kt.translate(G,ge),Oe.translate(G,ge),Dn(kt,Oe,u,re,L,()=>{ne.dirty=!0,y.wake()},ae<1?ue():null)},refract:Me(6,37,B)*aa*Me(.06,1,B),magnify:.12*B,dispersion:.12*B,blurCenter:Me(.35,4,X),blurEdge:Me(2.2,4,X),frost:X},cursorLight:!0,pointerLight:!0,reflection:{height:Le,paint:(kt,Oe)=>{Ka(kt,document.body,{left:rt.left-G,top:rt.top-ge,width:u.offsetWidth+2*G,height:u.offsetHeight+ge+et},Oe,{skip:zt=>zt===g||zt.hasAttribute("data-glass-skip"),onStale:()=>{ne.dirty=!0,y.wake()}})}},screenX:rt.left+fe.x,screenY:rt.top+W.x}},drawn:()=>{!f||"glassMoving"in u.dataset||(u.dataset.glassMoving="",u.dataset.glassTraveling="")},lost:()=>{clearTimeout(v),clearTimeout(te),C=!1,U=-1,Y=oe=null,pt()}},io=()=>{const x=u.querySelector("[data-glass-highlight]"),N=x?.parentElement;if(!x||!N)return null;const B=u.getBoundingClientRect(),X=N.getBoundingClientRect();if(X.width<2||X.height<2)return null;const G=y.resolveColor(getComputedStyle(x).backgroundColor);xe=[G[0],G[1],G[2]],ae=G[3];const Le=y.resolveColor(Qa(u.parentElement));he=[Le[0],Le[1],Le[2]];const ge=y.resolveColor(getComputedStyle(u).backgroundColor);ve=[Me(Le[0],ge[0],ge[3]),Me(Le[1],ge[1],ge[3]),Me(Le[2],ge[2],ge[3])];const et=getComputedStyle(N);f||(re=et.color);let rt=Wa(x,X.width,X.height);(et.overflowX!=="visible"||et.overflowY!=="visible")&&(rt=Math.max(rt,Wa(N,X.width,X.height)));const me=X.width,Ie=X.height;return{x:X.left-B.left+me/2,y:X.top-B.top+Ie/2,w:me,h:Ie,r:rt>=Math.min(me,Ie)/2-.5?null:rt}},k=x=>{const N=re,B=h,X=io();if(!(X&&B&&Math.abs(X.x-B.x)<.5&&Math.abs(X.y-B.y)<.5&&Math.abs(X.w-B.w)<.5&&Math.abs(X.h-B.h)<.5&&X.r===B.r)){if(q&&(q=T=!1,clearTimeout(te),I?.cancel(),I=null),!x||V||!X||!B||!ne.visible||E.matches){h=X,f&&!C&&pt();return}re=N,Ft(),h=X,y.wake()}};l.current=k,k(!1);let It=0,Ce=0,Ye=!1;const St=x=>x.clientX-u.getBoundingClientRect().left,R=x=>x.clientY-u.getBoundingClientRect().top,be=()=>{if(v=0,!C||f||!h||!ne.visible)return;const x=Xe();if(!x.length)return;const N=Y??It,B=oe??Ce,X=He(N,B,x);if(!X)return;Je($t(N,B,x,X,h.r)),Ee.x=Ee.v=0,De.x=1,De.v=0,q=f=!0,Y=N,oe=B;const G=u.querySelector("[data-glass-highlight]");I=G?.animate([{opacity:getComputedStyle(G).opacity},{opacity:0}],{duration:140,easing:"ease-out",fill:"both"})??null,y.wake()},lo=()=>{te=0,!(!q||C)&&(T=!0,I?.reverse(),y.wake())},co=x=>{if(x.pointerId!==U)return;const N=St(x),B=R(x);!Ye&&Math.abs(S?B-Ce:N-It)<4||(Ye=!0,S?oe=B:Y=N,v&&(clearTimeout(v),be()),y.wake())},_e=x=>{if(x.pointerId===U){if(U=-1,removeEventListener("pointermove",co),removeEventListener("pointerup",_e),removeEventListener("pointercancel",_e),clearTimeout(v),v=0,C=!1,Ye&&(Y!==null||oe!==null)&&x.type==="pointerup"){const N=He(Y??fe.x,oe??W.x);N&&!N.el.querySelector("[data-glass-highlight]")?(N.el.dispatchEvent(new MouseEvent("mousedown",{bubbles:!0,cancelable:!0,button:0})),N.el.click()):q=!1}q&&(x.type==="pointercancel"?lo():te=window.setTimeout(lo,Pn)),Y=oe=null,y.wake()}},Gt=x=>{if(V=!1,x.button!==0||U!==-1||E.matches||!h||!ne.visible)return;const N=x.target instanceof Element?x.target.closest('[role="radio"], [role="tab"]'):null;if(!N)return;clearTimeout(v),clearTimeout(te),T&&pt(),f||k(!1),ct(),C=!0,U=x.pointerId,Ye=!1,It=St(x),Ce=R(x),!f&&!N.querySelector("[data-glass-highlight]")&&!N.matches(':disabled, [aria-disabled="true"], [data-disabled]')?v=window.setTimeout(be,Nn):Ft(),addEventListener("pointermove",co),addEventListener("pointerup",_e),addEventListener("pointercancel",_e),y.wake()},Et=()=>{V=!0},Ht=x=>{U!==-1&&x.preventDefault()};u.addEventListener("pointerdown",Gt),u.addEventListener("keydown",Et,{capture:!0}),u.addEventListener("dragstart",Ht);const Tt=u.style.touchAction;ct();const Yt=new MutationObserver(()=>ct());Yt.observe(u,{attributes:!0,attributeFilter:["aria-orientation","data-orientation"]});const Rt=new IntersectionObserver(([x])=>{ne.visible=x.isIntersecting});Rt.observe(u);const qt=new ResizeObserver(()=>{ct(),f||k(!1)});return qt.observe(u),y.add(ne),()=>{y.remove(ne),b.clearRect(0,0,g.width,g.height),Rt.disconnect(),qt.disconnect(),Yt.disconnect(),u.removeEventListener("pointerdown",Gt),u.removeEventListener("keydown",Et,{capture:!0}),u.removeEventListener("dragstart",Ht),removeEventListener("pointermove",co),removeEventListener("pointerup",_e),removeEventListener("pointercancel",_e),clearTimeout(v),clearTimeout(te),I?.cancel(),u.style.touchAction=Tt,l.current=null,delete u.dataset.glassMoving,delete u.dataset.glassTraveling}},[r,e]),Ze.useEffect(()=>{l.current?.(!0)},[o]),Mt.jsxs(Mt.Fragment,{children:[Mt.jsx(en,{}),Mt.jsx("canvas",{ref:d,"aria-hidden":!0,style:{position:"absolute",zIndex:30,maxWidth:"none",pointerEvents:"none",width:0,height:0}})]})}function On({value:o}){const e=Ze.useRef(null);return Ze.useEffect(()=>{const r=e.current?.parentElement,d=document.querySelector(".mn");if(!r||!d)return;let l=0;function g(){l||(l=requestAnimationFrame(()=>{l=0,r&&Cn(r)}))}return d.addEventListener("scroll",g,{passive:!0}),g(),()=>{d.removeEventListener("scroll",g),cancelAnimationFrame(l)}},[o]),Mt.jsxs(Mt.Fragment,{children:[Mt.jsx(Ln,{backdrop:".shell",material:"clear",tint:.78,blur:9,pull:!1,optics:{bendMode:"bezel",bendDepth:.28,refraction:2.8,rimShine:.23,dispersion:.12,outlineAlpha:.09,dark:{tint:.83}}}),Mt.jsx(In,{value:o}),Mt.jsx("span",{ref:e,hidden:!0})]})}export{On as default};
