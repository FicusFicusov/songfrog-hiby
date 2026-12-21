(() => {
  'use strict';
  const byId=id=>document.getElementById(id);
  const {tracks,albums}=window.library;
  const pond=byId('pond'), audio=byId('audio'), seek=byId('seek'), play=byId('play');
  const transport=document.querySelector('.transport');
  const reduce=matchMedia('(prefers-reduced-motion: reduce)');
  const covers=albums.map((_,g)=>{
    const scene=document.createElement('canvas');
    scene.width=224;scene.height=128;
    if([0,2,3].includes(g)) Pond.render(scene,g,0,false,0,[.28,-.66,1.05,-1.3][g]);
    else Pond.sleeve(scene,g);
    const square=document.createElement('canvas');
    square.width=square.height=128;
    square.getContext('2d').drawImage(scene,-[48,10,48,54,48,53,81][g],0);
    const url=square.toDataURL();
    const label=document.createElement('canvas');
    label.width=label.height=32;
    const ctx=label.getContext('2d');
    ctx.drawImage(square,0,0,32,32);
    return {url,label:ctx.getImageData(0,0,32,32).data};
  });

  // Use the same daily rotation and time budget as the demo's Today’s mix.
  const start=Math.floor(Date.now()/86400000)%tracks.length;
  const mix=[], cards=new Map();
  let total=0;
  for(const t of tracks.slice(start).concat(tracks.slice(0,start))){
    if(mix.some(p=>p.g===t.g)||total+t.duration>1200) continue;
    mix.push(t);total+=t.duration;
    if(mix.length===8)break;
  }
  let current=tracks[0], queue=tracks, visible=true, past=false, started=false;
  let angle=.12, last=0, frameID=0, dragging=null, generation=0;
  const duration=()=>audio.duration||current.duration;
  const fraction=()=>Math.min(1,(audio.currentTime||0)/duration());
  function draw(){
    const moving=!audio.paused&&!reduce.matches;
    const seconds=audio.currentTime||0;
    const beat=(current.envelope.charCodeAt(Math.floor(seconds*20))||0)/255;
    Pond.render(pond,current.g,seconds,moving,fraction(),angle,covers[current.g].label,moving?beat:0);
    pond.setAttribute('aria-valuenow',Math.floor(((angle*180/Math.PI)%360+360)%360));
  }
  function frame(now){
    frameID=0;
    if(audio.paused||!visible||reduce.matches||document.hidden){last=0;return}
    if(now-last>=40){
      if(last&&!dragging)angle+=Math.min(now-last,100)*.00056;
      last=now;draw();
    }
    frameID=requestAnimationFrame(frame);
  }
  function refresh(){
    if(!frameID)frameID=requestAnimationFrame(frame);
    if(visible)draw();
  }
  function dock(){
    transport.classList.toggle('docked',past&&started);
  }
  function progress(){
    const n=fraction();
    seek.value=Math.round(n*1000);
    seek.style.setProperty('--progress',n*100+'%');
    seek.setAttribute('aria-valuetext',Math.floor(audio.currentTime||0)+' of '+Math.ceil(duration())+' seconds');
  }
  function state(){
    const on=!audio.paused;
    play.setAttribute('aria-label',on?'Pause':'Play');
    play.querySelector('use').setAttribute('href',on?'#bars':'#triangle');
    for(const [t,b] of cards){
      const active=on&&current===t;
      b.setAttribute('aria-pressed',String(active));
      b.setAttribute('aria-label',(active?'Pause ':'Play ')+t.title+' by '+t.artist);
      b.querySelector('use').setAttribute('href',active?'#bars':'#triangle');
    }
    progress();dock();refresh();
  }
  function select(t){
    generation++;
    current=t;
    byId('title').textContent=t.title;
    byId('by').textContent=t.artist;
    byId('small').src=covers[t.g].url;
    document.documentElement.style.setProperty('--light',['#735683','#864446','#266578'][t.g%3]);
    audio.src=t.url;angle=.12;
    state();
  }
  async function listen(){
    const request=++generation;
    byId('feedback').textContent='';
    try{await audio.play()}
    catch(e){
      if(request===generation&&e.name!=='AbortError'){
        byId('feedback').textContent='Can’t play this sample. Try another song.';
        state();
      }
    }
  }
  function toggle(){
    if(audio.paused)listen();
    else{generation++;audio.pause()}
  }
  function step(delta){
    select(queue[(queue.indexOf(current)+delta+queue.length)%queue.length]);
    listen();
  }
  for(const t of mix){
    const b=document.createElement('button');
    b.className='track';
    b.innerHTML='<img alt=""><strong></strong><span></span><i><svg class="fill" aria-hidden="true"><use href="#triangle"/></svg></i>';
    b.querySelector('img').src=covers[t.g].url;
    b.querySelector('strong').textContent=t.title;
    b.querySelector('span').textContent=t.artist;
    b.onclick=()=>{queue=mix;if(current===t)toggle();else{select(t);listen()}};
    byId('records').append(b);cards.set(t,b);
  }
  play.onclick=toggle;
  byId('next').onclick=()=>step(1);
  byId('prev').onclick=()=>step(-1);
  seek.oninput=()=>{
    if(!audio.readyState)audio.load();
    audio.currentTime=Number(seek.value)/1000*duration();
    progress();refresh();
  };
  audio.onplaying=()=>{started=true;state()};
  audio.onpause=state;audio.onplay=state;audio.ontimeupdate=progress;
  audio.onended=()=>{if(current!==queue.at(-1))step(1);else{started=false;dock()}};
  pond.onpointerdown=e=>{
    if(!e.isPrimary)return;
    pond.setPointerCapture(e.pointerId);dragging={x:e.clientX,angle};
  };
  pond.onpointermove=e=>{
    if(dragging&&e.isPrimary){angle=dragging.angle+(e.clientX-dragging.x)*Math.PI*2/pond.clientWidth;draw()}
  };
  pond.onlostpointercapture=()=>{dragging=null};
  pond.onkeydown=e=>{
    if(!['ArrowLeft','ArrowRight','Home','End'].includes(e.key))return;
    e.preventDefault();
    angle=e.key==='Home'?0:e.key==='End'?359*Math.PI/180:angle+(e.key==='ArrowLeft'?-1:1)*Math.PI/12;
    draw();
  };
  new IntersectionObserver(([entry])=>{visible=entry.isIntersecting;refresh()}).observe(pond);
  new IntersectionObserver(([entry])=>{past=entry.boundingClientRect.bottom<=0;dock()}).observe(document.querySelector('.floatAnchor'));
  document.addEventListener('visibilitychange',refresh);
  reduce.addEventListener('change',refresh);
  document.querySelector('.mix').hidden=false;
  transport.hidden=false;
  select(tracks[0]);
})();
// Keep the same four screenshots and captions in the wide grid and the phone shelf.
(() => {
  'use strict';
  const root=document.getElementById('explore');
  const shelf=root.querySelector('.screens'), choices=root.querySelector('.segments');
  const cards=[...shelf.children], titles=cards.map(c=>c.querySelector('h3').textContent);
  const mobile=matchMedia('(max-width:640px)');
  const preview=document.getElementById('preview'), picture=preview.querySelector('img');
  const [close,prev,next]=preview.querySelectorAll('button');
  let selected=0, viewing=0, startX=null;

  function mark(i){
    selected=i;
    [...choices.children].forEach((b,k)=>b.setAttribute('aria-pressed',String(k===i)));
  }
  function choose(i){
    mark(i);
    if(!mobile.matches)return;
    const dx=cards[i].getBoundingClientRect().left-shelf.getBoundingClientRect().left;
    shelf.scrollLeft+=dx;
  }
  for(const [i,card] of cards.entries()){
    const b=document.createElement('button');
    b.textContent=titles[i];
    b.setAttribute('aria-controls',card.id);
    b.onclick=()=>choose(i);
    choices.append(b);
    const shot=card.querySelector('.shot');
    if(!preview.showModal)continue;
    shot.setAttribute('aria-haspopup','dialog');
    shot.onclick=e=>{
      if(e.ctrlKey||e.metaKey||e.shiftKey||e.altKey)return;
      e.preventDefault();
      display(i);
      preview.showModal();
    };
  }
  choices.hidden=false;
  choose(0);
  shelf.addEventListener('scroll',()=>{
    // WebKit can reset scrollLeft for the wide grid before matchMedia updates.
    if(shelf.scrollWidth<=shelf.clientWidth)return;
    const left=shelf.getBoundingClientRect().left;
    const i=cards.findIndex(el=>Math.abs(el.getBoundingClientRect().left-left)<shelf.clientWidth/2);
    if(i>=0&&i!==selected)mark(i);
  },{passive:true});
  mobile.onchange=()=>choose(selected);
  function display(i){
    viewing=(i+cards.length)%cards.length;
    const img=cards[viewing].querySelector('img');
    picture.src=img.src;picture.alt=img.alt;
    document.getElementById('previewTitle').textContent=titles[viewing];
    preview.scrollTop=0;
  }
  close.onclick=()=>preview.close();
  prev.onclick=()=>display(viewing-1);
  next.onclick=()=>display(viewing+1);
  preview.onkeydown=e=>{
    if(e.key==='ArrowLeft'||e.key==='ArrowRight'){
      e.preventDefault();
      display(viewing+(e.key==='ArrowLeft'?-1:1));
    }
  };
  preview.onclick=e=>{if(e.target===preview)preview.close()};
  picture.onpointerdown=e=>{if(e.isPrimary){startX=e.clientX;picture.setPointerCapture(e.pointerId)}};
  picture.onpointercancel=()=>{startX=null};
  picture.onpointerup=e=>{
    if(e.isPrimary&&startX!==null&&Math.abs(e.clientX-startX)>48)display(viewing+(e.clientX<startX?1:-1));
    startX=null;
  };
  preview.onclose=()=>{
    choose(viewing);
    const shot=cards[viewing].querySelector('.shot');
    shot.focus({preventScroll:true});
    if(!mobile.matches)shot.scrollIntoView({block:'nearest'});
  };
})();
