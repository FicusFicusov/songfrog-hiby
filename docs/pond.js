// Each point on the pond is one physical pixel in the artwork.
// Static layers are painted once. A playing track supplies the animation clock.
const Pond = (() => {
  const W = 224, H = 128, water = 76;
  const rnd = seed => () => ((seed = (Math.imul(seed,1664525) + 1013904223)>>>0) / 4294967296);
  const {round,sin,cos,floor,sqrt,PI,max,min} = Math;
  const palettes = [
    // Sky, clouds, four ridgelines, water, reflection, reed and flower colors.
    ['141632 262654 51417d 925386 d76b8b ffb183','b86999 ef8d9f','744772 523862 322955 211e43','885188 46366c 292b55 171e42','ffdaa3 ff939d fff2c5','0f1831 1a3650 258476 78c685','ae3869 ff7292 ffb6aa fff2aa'],
    ['201939 562852 ad485e eb6f60 ffa259 ffdf92','f87976 ffc788','aa4f65 7e3452 4a294c 291c40','be5571 713659 38264e 211d3b','ffea92 ffa465 fff7b0','151631 2b3350 397164 96c375','b35835 ff984c ffcc60 fffbc4'],
    ['081d36 123561 1f5a77 478699 8dbba4 f4d995','498694 84b9b7','426480 325078 283b63 142e50','477991 244963 153755 111f3c','9de3e0 66c4c3 e2ffdb','0b1a33 1a435a 258673 72c098','985392 d281ea fdb0f9 ffe693']
  ].map(group=>group.map(ramp=>ramp.split(' ').map(s=>parseInt(s,16))));
  const mix=(a,b,t)=>{
    const k=max(0,min(256,round(t*256))), j=256-k;
    return (((a&0xff00ff)*j+(b&0xff00ff)*k)>>>8 & 0xff00ff) | (((a&0xff00)*j+(b&0xff00)*k)>>>8 & 0xff00);
  };
  function ramp(colors,f){
    const k=max(0,min(colors.length-1.001,f*(colors.length-1))), i=floor(k);
    return mix(colors[i],colors[i+1],k-i);
  }
  class Art {
    constructor(w=W,h=H){this.w=w;this.h=h;this.a=new Int32Array(w*h).fill(-1)}
    put(x,y,c){x=round(x);y=round(y);if(x>=0&&x<this.w&&y>=0&&y<this.h)this.a[x+y*this.w]=c}
    get(x,y){return this.a[round(x)+round(y)*this.w]}
    box(x,y,w,h,c){x=round(x);y=round(y);if(x+w<=0||x>=this.w)return;for(let i=max(0,y);i<min(y+h,this.h);i++)this.a.fill(c,i*this.w+max(0,x),i*this.w+min(this.w,x+w))}
    oval(x,y,rx,ry,c){
      for(let j=-ry;j<=ry;j++){
        const n=round(rx*sqrt(1-j*j/((ry+.25)*(ry+.25))));
        this.box(x-n,y+j,n*2+1,1,c);
      }
    }
    line(x,y,u,v,c){
      const n=max(Math.abs(x-u),Math.abs(y-v),1);
      for(let i=0;i<=n;i++)this.put(x+(u-x)*i/n,y+(v-y)*i/n,c);
    }
    poly(p,c){
      const ys=p.map(v=>v[1]);
      for(let y=min(...ys);y<=max(...ys);y++){
        const hits=[];
        for(let i=0;i<p.length;i++){
          const [a,b]=p[i],[d,e]=p[(i+1)%p.length];
          if((b<=y&&y<e)||(e<=y&&y<b)) hits.push(round(a+(y-b)*(d-a)/(e-b)));
        }
        hits.sort((a,b)=>a-b);
        for(let i=0;i+1<hits.length;i+=2)this.box(hits[i],y,hits[i+1]-hits[i]+1,1,c);
      }
    }
    glow(x,y,r,c,strength){
      for(let j=-r;j<=r;j++)for(let i=-r;i<=r;i++){
        const f=1-sqrt(i*i+j*j)/r;
        if(f>0)this.put(x+i,y+j,mix(this.get(x+i,y+j),c,f*f*strength));
      }
    }
    show(canvas){
      if(canvas.width!==this.w||canvas.height!==this.h){canvas.width=this.w;canvas.height=this.h}
      const g=canvas.getContext('2d');
      if(!this.data){
        this.data=g.createImageData(this.w,this.h);
        this.pixels=new Uint32Array(this.data.data.buffer);
      }
      const out=this.pixels;
      for(let i=0;i<this.a.length;i++){
        const c=this.a[i];
        out[i]=c<0?0:0xff000000 | ((c&255)<<16) | (c&0xff00) | (c>>>16);
      }
      g.putImageData(this.data,0,0);
    }
  }
  function sparkle(a,x,y,k,c=0xfffacc){
    if(k>0){a.line(x-k,y,x+k,y,c);a.line(x,y-k-1,x,y+k+1,c)}
    a.put(x,y,0xffffe3);
  }
  function landscape(id) {
    const a=new Art(), r=rnd(196+id*17), [sky,cloud,peaks,lake,sheen,plants]=palettes[id];
    const X=[168,46,166][id], Y=[24,48,26][id];
    for(let y=0;y<H;y++)for(let x=0;x<W;x++){
      const d=((x+y)&1)*.32+r()*.45;
      const f=y<water?(y+d)/70:(y-water+d)/49;
      a.put(x,y,ramp(y<water?sky:lake,round(f*32)/32));
    }
    for(let i=0;i<111;i++){
      const x=floor(r()*W),y=floor(r()*50);
      const c=mix(a.get(x,y),0xfffce1,(1-y/54)*(.24+r()*.8));
      a.put(x,y,c);
      if(i%13===0&&y<36){a.glow(x,y,6,0xffe3d5,.25);sparkle(a,x,y,1,c)}
    }
    a.glow(X,Y,32,sheen[0],.6);
    if(id===1)a.oval(X,Y,13,13,0xfff0b3);
    else {
      for(let y=-10;y<=10;y++)for(let x=-10;x<=10;x++){
        if(x*x+y*y<95&&(id===2||(x-4)**2+(y+3)**2>72))
          a.put(X+x,Y+y,y>6?sheen[0]:0xfff2c7);
      }
    }
    // Long low clouds, with the undersides lit by the last daylight.
    for(let i=0;i<30;i++){
      const y=29+floor(r()*35),x=floor(r()*236)-10;
      if(Math.abs(x-X)<26&&Math.abs(y-Y)<12) continue;
      const c=mix(a.get(x,y+1)||sky[3],cloud[i%2],.15+r()*.38);
      for(let j=0;j<7;j++){
        const xx=x+round((r()-.5)*32),yy=y+floor(r()*4);
        a.box(xx,yy,round(3+r()*19),1,c);
        if(j<4)a.box(xx+4,yy-1,round(r()*12),1,c);
      }
    }
    for(let k=0;k<4;k++){
      let noise=0;
      const knots=Array.from({length:18},()=>r()*8);
      for(let x=0;x<W;x++){
        const u=x/15, index=floor(u),f=u-index;
        noise=noise*.7+r()*1.7-.85;
        const slope=Math.abs(x-W/2)/(W/2);
        const h=round(58+5*k-slope*(10+2*k)+knots[index]*(1-f)+knots[index+1]*f+3*sin(x*.09+k*2.7)+noise);
        let c=peaks[k];
        a.box(x,h,1,water-h,c);
        if(k===0&&x%3!==0)a.box(x,h,1,1+floor(r()*3),mix(c,cloud[1],.19));
        if(k>=2&&r()<.53){
          const n=round((.1+r()*.92)*(3+9*slope));
          for(let j=0;j<n;j++){
            const l=floor(j*.22*r()+.3);
            a.box(x-l,h-n+j,1+2*l,1,c);
          }
        }
      }
    }
    // A few windows on the far shore and their reflections.
    for(let i=0;i<11;i++){
      const x=4+floor(r()*216);
      a.put(x,73-r()*3,0xffbb79);
      a.put(x,76+r()*2,0xe98a7d);
    }
    for(let y=water;y<H;y++){
      const j=y-water;
      for(let x=0;x<W;x++){
        const base=a.get(x,y), echo=a.get(x,water-1-floor(j*(.73+r()*.24)));
        const d=Math.abs(x-X+.2*j+sin(j*2.5)*2);
        const sh=max(0,1-d/(9+j*.62));
        a.put(x,y,mix(mix(base,echo,.36*(1-j/60)),sheen[1],sh*.23));
      }
      for(let i=0;i<32;i++){
        const x=floor(r()*W), len=1+floor(r()**3*(4+j*.22));
        a.box(x,y,len,1,mix(a.get(x,y),r()>.5?cloud[1]:peaks[3],r()*.41));
      }
      if(r()<.84){
        const x=X+round((r()-.5)*(5+j*.43)),d=1+floor(r()*(2+j*.26));
        a.box(x-floor(d/2),y,d,1,mix(a.get(x,y),sheen[iColor(r)],.28+r()*.55));
      }
    }
    function iColor(r){return floor(r()*3)}
    for(let i=0;i<25;i++){
      const x=r()<.5?round(r()*67):W-1-round(r()*68), y=80+floor(r()*47),l=2+floor(r()*(y-64)/4);
      a.oval(x,y,l,ceil(l/5),plants[0]);a.oval(x,y-1,l,ceil(l/5),plants[1]);
      a.box(x-l+1,y-2,l,1,plants[2]);
    }
    for(const [x,y] of [[37,94],[64,119],[186,111],[203,86]])lily(a,x,y,id,.6);
    // Reed silhouettes frame the lake without covering the central pad.
    for(let i=0;i<54;i++){
      const dir=i%2?1:-1, x=dir===1?floor(r()*46):223-floor(r()*46);
      const bottom=133-floor(r()*7), y=round(73+(dir===1?x:223-x)*.9+r()*32);
      const tip=x+round((r()-.29)*dir*25),c=plants[i%4===0?1:0];
      a.poly([[x-3,bottom],[x-2,round(y*.37+bottom*.63)],[tip,y],[x+2,bottom]],c);
      if(i%4===0)a.line(tip,y,x-1,bottom-1,plants[2]);
      if(i%9===0){a.line(x,bottom,tip,y+1,plants[1]);a.box(tip-1,y-6,3,8,0x4b2c4a);a.box(tip-1,y-6,1,6,0xbb6c69)}
    }
    return a;
  }
  const ceil=Math.ceil;
  function lily(a,x,y,id,scale=1){
    const [low,mid,hi,sun]=palettes[id][6];
    for(const angle of [-1,1,-.58,.58,0]){
      const dx=round(angle*10*scale), dy=round((11-Math.abs(angle)*6)*scale);
      a.poly([[x,y+1],[x+dx-3,y-3],[x+dx,y-dy],[x+dx+3,y-3]],low);
      a.line(x,y-1,x+dx,y-dy,mid);a.line(x+1,y-1,x+dx+1,y-dy,hi);
    }
    a.oval(x,y,3,1,mid);a.box(x-1,y-2,3,2,sun);a.put(x+2,y-3,hi);
  }
  // Orthographic camera. World Y points up, Z points toward the listener.
  // Intersect camera rays with each solid. One z-buffer resolves the entire
  // scene, including the far ear cup, eyes, fingers and the flower.
  const pitch=.245, elev=sin(pitch), flat=cos(pitch);
  const depth=new Float32Array(W*H), surface=new Int32Array(W*H);
  const colors=s=>s.split(' ').map(x=>parseInt(x,16));
  const ink=0x11172f;
  const green=colors('0e4b4a 14745c 30ad62 6dd64e ade951 e6fc86');
  const tummy=colors('8b7752 cda65b e9d779 fff0a4 fff6bb fffbd0');
  const lid=colors('235945 48976c 8fca7e d9ee88 f6ffb9 fffdd3');
  const iris=colors('100f2b 161529 241b3b 26203e 1e1834 17172f');
  const blush=colors('b7445b da5962 f0786a ff9077 ff9f79 ffc692');
  const shell=colors('13172e 201b3e 30255c 443273 705798 9980bc');
  const cups=['45236f 583391 7449bd 9762f7 be91ff fbdafe',
              '792843 a13a4b d04551 ff6859 ff9e69 ffe78c',
              '1b3273 214d99 1e85bb 4dc4df 87fff4 eafffe'].map(colors);
  const pad=colors('0b403a 116349 1f8050 33a462 68c564 b6e366');
  const solid=c=>Array(6).fill(c);
  const black=solid(ink), white=solid(0xffffe5);
  function model(a,angle,bob,nod,blink,id,t,label){
    const c=cos(angle),s=sin(angle),waterY=98+bob;
    depth.fill(-Infinity);
    surface.fill(-1);
    // A spheroid at (x,y,z) with radii (rx,ry,rz) is an implicit quadratic.
    // Transform its axes once, then solve only for the nearest visible Z.
    function oval(x,y,z,rx,ry,rz,palette,paint){
      const u=112+x*c+z*s, p=z*c-x*s;
      const v=waterY-flat*y+elev*p, w=elev*y+flat*p;
      const X=1/(rx*rx),Y=1/(ry*ry),Z=1/(rz*rz);
      const xx=c*c*X+s*s*Z, zz=s*s*X+c*c*Z, xz=s*c*(Z-X);
      const yy=flat*flat*Y+elev*elev*zz, dz=flat*flat*zz+elev*elev*Y;
      const xy=xz*elev, xw=xz*flat, yw=flat*elev*(zz-Y);
      const du=sqrt((c*rx)**2+(s*rz)**2);
      const dv=sqrt((elev*s*rx)**2+(flat*ry)**2+(elev*c*rz)**2);
      const x0=max(0,ceil(u-du)),x1=min(W-1,floor(u+du));
      for(let j=max(0,ceil(v-dv));j<=min(H-1,floor(v+dv));j++){
        const b=j-v;
        for(let i=x0;i<=x1;i++){
          const h=i-u, k=j*W+i;
          const m=xw*h+yw*b;
          const discriminant=m*m-dz*(xx*h*h+2*xy*h*b+yy*b*b-1);
          if(discriminant<0)continue;
          const nz=sqrt(discriminant), d=(nz-m)/dz;
          if(w+d<=depth[k])continue;
          const nx=xx*h+xy*b+xw*d,ny=xy*h+yy*b+yw*d;
          const light=(-.48*nx-.77*ny+.42*nz)/sqrt(nx*nx+ny*ny+nz*nz);
          const level=light<-.55?0:light<-.21?1:light<.07?2:light<.44?3:light<.88?4:5;
          let color=palette[level];
          if(paint){
            const q=b*elev+d*flat;
            color=paint(c*h-s*q, d*elev-b*flat, s*h+c*q,level,color);
            if(color<0)continue;
          }
          surface[k]=color;
          depth[k]=w+d;
        }
      }
    }
    function bead(x,y,z,r,color){oval(x,y,z,r,r,r,color)}
    // A notched lily pad. Its veins, contact shadows and lotus share its yaw.
    oval(0,0,0,51,2.3,46,pad,(x,y,z,k,color)=>{
      if(z>8&&Math.abs(x-.48*z)<(z-8)*.22)return -1;
      if(y<.28)return pad[0];
      if(y<.85)return pad[5];
      if((x/32)**2+(z/22)**2<1)return pad[1];
      if((x+38)**2+(z-4)**2<90)return pad[2];
      const vein=sin(Math.atan2(z,x)*7+.5);
      if(Math.abs(vein)<.095)return pad[2];
      return vein<0?pad[3]:pad[4];
    });
    const [lo,mid,hi,tip]=palettes[id][6];
    const petals=[lo,lo,mid,mid,hi,hi];
    for(let j=0;j<9;j++){
      const f=j*PI*2/9, h=j%2?8:6;
      for(let k=0;k<=6;k++){
        const r=1+1.7*sin(k*PI/6),d=k*(j%2?1:1.48);
        oval(-38+d*cos(f),3+h*k/6,4+d*sin(f),r,r*1.15,r,petals);
      }
    }
    bead(-38,10,4,3,solid(tip));
    // The hands and the record share a height. Keep the lower rim clear
    // of the leaf even when the head dips on a beat.
    const discY=23.8+nod*.4, discR=20.4, labelR=14.6;
    // Back, belly and folded legs. Dots lie on the back of the body.
    oval(0,18,-2,19,17,18,green,(x,y,z,l,color)=>{
      if(z>0&&x*x/181+(y+3)**2/169<1)return tummy[l];
      if(z<0&&((Math.abs(x)-8)**2+(y-2)**2<8 || x*x+(y+4)**2<11))return green[max(0,l-2)];
      return color;
    });
    for(const sign of [-1,1]){
      oval(sign*19,12,-2,11,10,14,green);
      oval(sign*20,5,-3,12,4,14,green);
      for(let n=0;n<3;n++)oval(sign*(23+n*3.2),4,8-n*2,2.6,2.2,4,green);
      // One pair of forelegs in either pose. Connect each wrist to the
      // shoulder through a folded elbow, including when viewed in profile.
      if(label){
        const wrist=discY-6;
        for(let n=0;n<=8;n++){
          const p=n/8;
          bead(sign*(14+7*p),26-11*p,8+6*p,4.4-p*.7,green);
          bead(sign*(21-1.6*p),15+(wrist-15)*p,14+8*p,3.7,green);
        }
        oval(sign*19.4,wrist,22,4.2,3.6,3.3,green);
        for(let f=0;f<3;f++)bead(sign*(16+f*2),wrist-1.6+f*1.45,25,1.85,green);
      }else{
        oval(sign*13,14,11,4.8,12,5,green);
        oval(sign*13,5.5,15,5.6,3.2,5,green);
        for(let n=-1;n<=1;n++)oval(sign*(13+3.7*n),4.4,19-Math.abs(n),1.95,2,3.6,green);
      }
    }
    const y=label ? 47+nod*.8 : 42+nod;
    const plastic=cups[id];
    // A curved headphone band behind the eye sockets.
    for(let n=0;n<=74;n++){
      const theta=n*PI/74;
      oval(cos(theta)*30,y+sin(theta)*31,-3,2.45,2.6,4.2,plastic);
    }
    oval(0,y,2,27,16,20,green,(x,b,z,l,color)=>{
      if(z>0){
        if(b< -2 && (x/17)**2+((b+11)/9)**2<1)return tummy[l];
        if(((Math.abs(x)-17)/4.8)**2+((b+2)/2.1)**2<1)return blush[l];
      } else if((Math.abs(x)-12)**2+(b-1)**2<8 || (Math.abs(x)-7)**2+(b-5)**2<4){
        return green[max(l-2,0)];
      }
      return color;
    });
    for(const sign of [-1,1]){
      const x=sign*13.4;
      oval(x,y+11,7,12,12.8,12,green);
      if(!blink){
        oval(x,y+11,13.6,9,9.8,8.6,lid);
        oval(x-sign*.9,y+10.8,19.2,6.4,7.6,4.8,iris);
        bead(x-sign*.9-2.1,y+14,23.1,2.05,white);
        bead(x-sign*.9+2.5,y+10,23.5,1.04,solid(0xb0f6ee));
      }else{
        oval(x,y+11,13.6,9,9.8,8.6,green);
        for(let n=-6;n<=6;n++)bead(x+n,y+10+n*n*.04,13.6+8.6*sqrt(1-(n/9)**2),.98,black);
      }
      bead(sign*3.7,y+4.1,21.26,1.1,solid(0x175a47));
      // Cushions, ear cups and a raised pixel note on the outward face.
      oval(sign*26.6,y,-1,5.1,12.4,12.4,shell);
      oval(sign*30,y,-1,5.1,10.7,10.7,plastic);
      oval(sign*33.2,y,-1,2.55,8.3,8.3,shell);
      oval(sign*34.8,y,-1,1.74,6.9,6.9,plastic);
      const icon=solid(plastic[5]);
      for(let n=0;n<7;n++)bead(sign*36.5,y+3.6-n,-1,.92,icon);
      for(let n=1;n<4;n++)bead(sign*36.3,y+3.8-n*.34,-1-sign*n,.97,icon);
      oval(sign*36.2,y-2.5,-1+sign*1.5,1.15,1.7,2.45,icon);
    }
    for(let n=-9;n<=9;n++){
      const b=-1.7+2.3*(n/9)**6;
      const z=2+20*sqrt(1-(n/27)**2-(b/16)**2);
      bead(n,y+b,z,1.12,black);
    }
    // The upper edge of the record is tucked under the lip. Rotate the
    // grooves and label in local coordinates, then resolve occlusion in 3D.
    if(label){
      const spin=t*.88, vx=cos(spin), vy=sin(spin), scale=15.5/labelR;
      oval(0,discY,23,discR,discR,1.8,shell,(x,b,z,k)=>{
        const r=x*x+b*b, u=x*vx-b*vy, v=x*vy+b*vx;
        if(r<1.1)return 0xffefd6;
        if(r<labelR*labelR){
          const q=4*(round(15.5+u*scale)+32*round(15.5-v*scale));
          return (label[q]<<16)|(label[q+1]<<8)|label[q+2];
        }
        if(r>(discR-.9)**2)return k>=3?0x827592:0x342b4b;
        if(r<(labelR+.85)**2)return 0xded894;
        if(Math.abs(u+.52*v)<1.5)return 0x776f92;
        return (floor(sqrt(r)*1.65)%2?0x2e2947:0x15162b);
      });
    }
    // Mirror the moving silhouette in rippled water. Ink the outer edge and
    // large depth steps without drawing hidden contours through the body.
    for(let j=waterY+10;j<H;j++){
      const d=j-waterY, offset=round(1.8*sin(d*1.8+2*t)+sin(d*6+t));
      for(let x=58;x<166;x++){
        const p=surface[(waterY-round(d*.85))*W+x+offset];
        if(p>=0)a.put(x,j,mix(a.get(x,j),p,(j%3===0?.13:.32)*(1-d/45)));
      }
    }
    for(let j=15;j<115;j++)for(let i=57;i<168;i++){
      const k=j*W+i;
      const nearest=max(depth[k-1],depth[k+1],depth[k-W],depth[k+W]);
      if(nearest>depth[k]+9)a.a[k]=ink;
      else if(surface[k]>=0)a.a[k]=surface[k];
    }
  }
  function note(a,x,y,c){
    a.oval(x,y,2,1,c);a.box(x+1,y-6,1,7,c);
    a.box(x+2,y-6,2,2,c);a.put(x+4,y-4,c);
  }
  function frame(a,base,id,t,moving,progress,angle,label,beat){
    a.a.set(base.a);
    const [,,,,sheen]=palettes[id];
    const center=112;
    const bob=moving?round(1.15*sin(3*t)-beat*2):0;
    const nod=moving?round(1.3*sin(3*t)-beat*3):0;
    const blink=moving&&((t+1.22)%4.7)<.2;
    const shimmer=moving?((t*.55)%1):.3;
    for(let k=0;k<3;k++){
      const q=(shimmer+k/3)%1, rx=48+round(q*30);
      for(let i=0;i<224;i++){
        const theta=PI*i/112, u=round(center+rx*cos(theta)),v=round(96+(10+q*15)*sin(theta));
        if((i+k*51)%21>15||v<82)continue;
        const c=mix(a.get(u,v),sheen[k%2],(.5-q*.4));
        a.box(u,v,2,1,c);
      }
    }
    model(a,angle,bob,nod,blink,id,t,label);
    const r=rnd(503+id);
    for(let j=0;j<23;j++){
      const u=round(r()*W)+round(sin(t*.8+2*j)*2);
      const v=round(76+r()*52+cos(t*1.5+j)*1.2);
      if(u>63&&u<164&&v<108)continue;
      if(sin(t*2+j*2)>.25){a.glow(u,v,6,0xffed69,.53);sparkle(a,u,v,j%11===0?1:0)}
    }
    if(moving){
      for(let k=0;k<3;k++){
        const life=(t*.57+k*.333)%1;
        const side=k===1?-1:1;
        note(a,round(112+side*(41+life*9+sin(life*7)*3)),round(55-life*30),mix(0xfff499,0xff9ec9,life));
      }
      for(let i=0;i<16;i++){
        const x=round(r()*W), y=round(r()*35);
        if(sin(t*2.8+i*2)>.55)sparkle(a,x,y,0);
      }
      if(id===2)for(let i=0;i<46;i++){
        const x=round(r()*W),y=round((r()*126+t*42)%126);
        if(x<73||x>150)a.line(x,y,x-1,y+2,mix(a.get(x,y),0x89d3ff,.38));
      }
    }
    if(progress>0&&moving){
      const x=round(26+172*progress),y=114+round(3*sin(12*progress));
      a.glow(x,y,7,0xfaf773,.58);sparkle(a,x,y,1,0xfaff9c);
    }
  }
  // frame() overwrites every pixel from the immutable backdrop. Reuse
  // the drawing surface and the display buffer on every turn.
  const backdrops=[], scene=new Art();
  function render(canvas,id=0,time=0,moving=false,progress=0,angle=0,label=null,beat=0){
    const k=id%3;
    frame(scene,backdrops[k]??(backdrops[k]=landscape(k)),k,time,moving,progress,angle,label,beat);
    scene.show(canvas);
  }
  function sleeve(canvas,id) {
    const a=landscape(id%3);
    if(id===1 || id===4){
      const r=rnd(712+id);
      for(let x=0;x<W;){
        const w=7+floor(r()*18),top=45+floor(r()*28);
        a.box(x,top,w,80-top,0x241e3c);
        a.box(x,top-3,w-4,4,0x362344);
        if(r()>.5)a.box(x+1,top-12,1,12,ink);
        for(let i=3;i<w-2;i+=4)for(let j=top+2;j<78;j+=4)
          if(r()>.53)a.box(x+i,j,2,2,r()>.4?0xffc386:0xb05b68);
        x+=w;
      }
    }
    if(id===4){
      for(let y=0;y<128;y++)for(let x=0;x<W;x++){
        const q=a.get(x,y);
        a.put(x,y,(q&0xff00)|((q&255)<<16)|(q>>>16));
      }
      for(let x=0;x<53;x++){
        const h=round(52*Math.sqrt(1-((x-26)/26)**2));
        a.box(70+x,53-h*.72,1,2,0xf3fbae);
        if(x%5===1)a.box(70+x,53-h*.72,1,h*.65,0x7ccfcc);
      }
    }
    if(id===5){
      a.poly([[80,84],[151,84],[139,92],[88,92]],ink);
      a.box(94,72,43,12,0x4a517a);
      a.box(107,64,21,10,ink);a.box(114,48,2,22,ink);
      for(let i=0;i<7;i++)a.box(96+i*6,75,4,4,0xffdb84);
      a.glow(115,48,11,0xffed83,.8);sparkle(a,115,48,1);
    }
    if(id===6){
      for(let x=0;x<105;x++){
        const y=round(85+8*sin(x*.063));
        a.box(55+x,y,1,2,0xffd677);a.box(55+x,y+4,1,2,0xff9977);
      }
    }
    a.show(canvas);
  }
  return {render,sleeve};
})();
