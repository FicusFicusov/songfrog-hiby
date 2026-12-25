(() => {
  'use strict';
  const byId = id => document.getElementById(id);
  const audio = byId('sound');
  const deck = byId('deck');
  const seek = byId('seek');
  const play = byId('play');
  const search = byId('search');
  const find = byId('find');
  const list = byId('songs');
  const feedback=byId('feedback'), stage=document.querySelector('.stage');
  const {albums: records, tracks = [], viaPlayer = false, source = '', usb = '', readOnly = false} = window.library || {};
  // Keep the original bookmark when landing on the compatibility page after an update.
  if(viaPlayer&&location.pathname.endsWith('/index.html')){
    try{history.replaceState(history.state,'','./')}catch{}
  }
  let session;
  try{session=navigator.mediaSession}catch{}
  const revealLibrary=()=>document.documentElement.removeAttribute('data-starting');
  const format = t => Number.isFinite(t) && t >= 0 ?
    Math.floor(t / 60) + ':' + String(Math.floor(t % 60)).padStart(2, '0') : '–:––';
  const normalize = text => text.toLowerCase().normalize('NFC').replace(/\u0451/g,'\u0435');
  let request = 0, waiting, watchdog, scrubbing = false, failed = false;
  const albums = records || [];
  const $ = byId, motion = matchMedia('(prefers-reduced-motion: reduce)');
  const txt = (id,value) => { const e=$(id); if(e.textContent!==String(value)) e.textContent=value };
  const show = (id,on) => $(id).hidden = !on;
  const aria = (e,key,value) => e.setAttribute('aria-'+key, String(value));
  const make = (tag, cls='', name='') => {
    const e=document.createElement(tag); e.className=cls; e.textContent=name; return e;
  };
  const icon = name => {
    const svg=document.createElementNS('http://www.w3.org/2000/svg','svg');
    const use=document.createElementNS(svg.namespaceURI,'use');
    use.setAttribute('href','#'+name); svg.append(use); aria(svg,'hidden',true); return svg;
  };
  const clip = (x,lo,hi)=>Math.max(lo,Math.min(hi,x));
  const key='songfrog.'+(usb?'usb':viaPlayer?'device':'demo')+'.';
  const read=(n,f)=>{ try {return JSON.parse(localStorage.getItem(key+n))??f} catch{return f} };
  const save=(n,v)=>{ try {localStorage.setItem(key+n,JSON.stringify(v)); return true} catch{return false} };
  let view='home', position=0, selected=-1, now=null, queue=[], cursor=0, ordered=true;
  let stream='', chapters=[], offset=0, playTime=0, savedTime=0, lastMessage=0, showCover=read('cover',false);
  let liked=new Set(read('liked',[])), syncing=false, remote=false, historyList=read('recent',[]);
  const shelf=$('shelf'),flow=$('flow'),feed=$('feed'),sleeve=document.querySelector('.sleeve');
  const visible = ()=>!document.hidden && view==='player' && !showCover;
  const index = new Map(tracks.map(t=>[t.id,t]));
  albums.forEach((a,g)=>{a.g=g; a.list=[]});
  tracks.forEach(t=>albums[t.g]?.list.push(t));
  const order=(a,b)=>(a.d||0)-(b.d||0)||(a.n||10001)-(b.n||10001);
  for(const a of albums){
    a.list.sort(order);
    a.seconds=a.list.every(t=>t.duration)?a.list.reduce((n,t)=>n+t.duration,0):0;
  }
  // Keep presentation order independent of track IDs, album groups,
  // the artwork cache and the device's continuous playback program.
  const letters=new Intl.Collator('en',{numeric:true,sensitivity:'base',ignorePunctuation:true});
  const rank=s=>!s||/^various artists$/i.test(s)?2:/^\p{L}/u.test(s.trim())?0:1;
  const compare=(a,b)=>rank(a)-rank(b)||letters.compare(a||'',b||'');
  const byArtist=(a,b)=>compare(a.artist,b.artist)||compare(a.title,b.title)||a.g-b.g;
  const byTitle=(a,b)=>compare(a.title,b.title)||byArtist(a,b);
  const arrivals=a=>a.added||a.firstSeen||0;
  const orders={artist:byArtist,title:byTitle,year:(a,b)=>(+b.year||0)-(+a.year||0)||byArtist(a,b),
    added:(a,b)=>arrivals(b)-arrivals(a)||byArtist(a,b)};
  const bySleeve=[...albums].sort(byArtist);
  const positionOf=[];
  bySleeve.forEach((a,i)=>positionOf[a.g]=i);
  const resume=historyList.find(h=>index.has(h.id));
  if(resume)position=positionOf[index.get(resume.id).g];
  else if(!viaPlayer&&albums.length)position=positionOf[0];
  const heardKey=a=>a.id||a.list[0]?.id;
  const storedPlays=read('heard',[]);
  const heard=new Set(Array.isArray(storedPlays)?storedPlays:[]);
  const priorCount=heard.size;
  for(const h of historyList)if(h.at>0&&index.has(h.id))heard.add(heardKey(albums[index.get(h.id).g]));
  if(heard.size!==priorCount)save('heard',[...heard].slice(-5000));
  function markHeard(){
    if(!now||!running()||!audio.readyState)return;
    const id=heardKey(albums[now.g]);
    if(heard.has(id))return;
    heard.add(id);save('heard',[...heard].slice(-5000));
    if(view==='catalog'&&albumFilter===2)results();
  }
  function notice(message){
    clearTimeout(lastMessage);
    txt('toast',message); show('toast',true);
    lastMessage=setTimeout(()=>show('toast',false),3200);
  }
  if(!window.library){
    $('startup').querySelector('p').textContent='Couldn’t open your library.';
    return;
  }
  if(!albums.length || !tracks.length){
    ['home','feed','saved','find','more','search'].forEach(id=>show(id,false));
    show('shelf',true);show('noresults',true);
    txt('label','No music yet');
    txt('noresults','Add music to the card and reopen SongFrog.');
    revealLibrary();
    return;
  }
  // Artist pages refer to existing songs and records. Never infer that
  // punctuation in a band name (for example AC/DC) separates artists.
  const performers=new Map(), credits=new Map();
  const artistKey=name=>(name||'').trim().replace(/\s+/g,' ').normalize('NFC').toLowerCase();
  function performer(name){
    const id=artistKey(name);
    if(!id||/^(unknown artist|various artists)$/.test(id))return;
    if(!performers.has(id))performers.set(id,{id,name:name.trim(),records:[],songs:[]});
    return performers.get(id);
  }
  for(const a of albums)performer(a.artist)?.records.push(a);
  const leads=new Set(performers.keys());
  function credited(t,a){
    const name=(t.artist||a.artist||'').trim(), lead=(a.artist||'').trim();
    if(leads.has(artistKey(name)))return [performer(name)];
    // As in album grouping, only trust ambiguous guest separators directly
    // after a confirmed lead. A semicolon or "feat." is an explicit credit.
    const rest=name.slice(lead.length);
    const guests=lead&&artistKey(name.slice(0,lead.length))===artistKey(lead)
      && rest.match(/^(?:\s*[,;/]\s*|\s+(?:&|x|\+|with|\(?feat\.?|\(?ft\.?|featuring)\s+)(.+)$/i);
    const names=guests?[lead,...guests[1].replace(/\)$/,'').split(/;\s*|,\s+/)]:
      name.split(/\s*;\s*|\s+(?:feat\.?|ft\.?|featuring)\s+/i);
    return [...new Set(names.map(performer).filter(Boolean))];
  }
  for(const a of [...albums].sort(orders.year)){
    for(const t of a.list){
      const people=credited(t,a);
      credits.set(t,people);
      const lead=performers.get(artistKey(a.artist));
      for(const p of new Set([lead,...people]))if(p)p.songs.push(t);
    }
  }
  const roster=[...performers.values()].filter(p=>p.songs.length);
  for(const p of roster)p.records.sort(orders.year);
  let profile=null,songFilter=0;
  function openArtist(p){if(p)go('artist',undefined,p.id)}
  function credit(text,type,action){
    const b=make('button','credit');
    b.append(make('span','',text));aria(b,'label',type+' · '+text);
    b.onclick=action;return b;
  }
  function byline(t,a){
    const line=$('artist'), people=credits.get(t);
    line.replaceChildren();
    for(const p of people)line.append(credit(p.name,'Artist',()=>openArtist(p)));
    if(!people.length&&t.artist)line.append(make('span','',t.artist));
    if(a.title)line.append(credit(a.title,'Album',()=>openAlbum(a.g)));
  }
  function showAlbumByline(a){
    const line=$('albumArtist'),p=performers.get(artistKey(a.artist));
    if(p)line.replaceChildren(credit(a.artist,'Artist',()=>openArtist(p)));
    else line.textContent=a.artist||'Unknown artist';
  }

  // Listen to the media clock, not bytes downloaded or the seek bar. During
  // continuous albums one update can contain parts of two different songs.
  function createListening(){
    const times=new Map(), pending=new Map();
    let anchor=null, lastWrite=0, loaded='', reading=false, sending=false;
    let paintPending=false;
    let wantFlush=false, packet=null, retry=0, warned=false;
    const stamp=d=>[d.getFullYear(),String(d.getMonth()+1).padStart(2,'0'),String(d.getDate()).padStart(2,'0')].join('-');
    const amount=t=>times.get(t.id)||0;
    function add(t,ms,end){
      if(!ms)return;
      const before=amount(t);
      times.set(t.id,before+ms);
      if(before<1000&&before+ms>=1000&&!paintPending){
        paintPending=true;
        setTimeout(()=>{
          paintPending=false;
          if(view==='home'&&scrollY<100&&!finger&&!raf)discovery();
        },400);
      }
      if(!viaPlayer||readOnly)return;
      // Bucket by the listener's local calendar, including a midnight
      // crossed while the phone was locked. Keep only unsent deltas in RAM.
      while(ms>0){
        const date=new Date(end-1), day=stamp(date);
        const part=Math.min(ms,end-date.setHours(0,0,0,0));
        if(part<=0)break;
        if(!pending.has(day))pending.set(day,new Map());
        const counts=pending.get(day);
        counts.set(t.id,(counts.get(t.id)||0)+part);
        ms-=part;end-=part;
      }
    }
    function sample(stop=false){
      if(!anchor)return;
      const at=Math.round(audio.currentTime*1000), wall=Date.now(), from=anchor.at;
      const delta=at-from, elapsed=Math.max(wall-anchor.wall,performance.now()-anchor.clock);
      anchor=stop||audio.seeking?null:{at,wall,clock:performance.now()};
      if(audio.seeking||delta<=0||delta>elapsed*Math.max(1,audio.playbackRate)+350)return;
      if(!stream)add(now,delta,wall);
      else for(const part of chapters){
        const start=Math.round(part.start*1000),end=Math.min(at,Math.round((part.start+part.t.duration)*1000));
        if(start>=at)break;
        const ms=end-Math.max(from,start);
        if(ms>0)add(part.t,ms,wall-(at-end));
      }
      if(wall-lastWrite>=60000)flush();
    }
    function begin(){
      if(!running()||audio.seeking||!now)return;
      if(!anchor)anchor={at:Math.round(audio.currentTime*1000),wall:Date.now(),clock:performance.now()};
      if(!lastWrite)lastWrite=Date.now();
    }
    function pause(){
      sample(true);flush();
    }
    function later(){
      if(!retry)retry=setTimeout(()=>{retry=0;flush();load()},15000);
    }
    async function flush(){
      if(!viaPlayer||readOnly)return;
      if(sending||reading){wantFlush=true;return}
      wantFlush=false;
      if(!packet){
        if(!pending.size)return;
        const day=[...pending.keys()].sort()[0],counts=pending.get(day);
        const ms=Object.fromEntries([...counts].slice(0,128));
        for(const id of Object.keys(ms))counts.delete(id);
        if(!counts.size)pending.delete(day);
        const batch=Array.from(crypto.getRandomValues(new Uint8Array(12)),n=>n.toString(16).padStart(2,'0')).join('');
        packet=JSON.stringify({day,batch,ms});
      }
      wantFlush=pending.size>0;
      sending=true;lastWrite=Date.now();
      const stop=new AbortController(),timer=setTimeout(()=>stop.abort(),9000);
      try{
        const res=await fetch('stats',{method:'POST',headers:{'X-SongFrog':'1','Content-Type':'application/json'},
          body:packet,keepalive:true,signal:stop.signal});
        if(res.status!==204)throw Error();
        packet=null;warned=false;
      }catch{
        if(!warned&&!failed&&!disconnected){warned=true;notice('Couldn’t save listening time. Retrying…')}
        later();
      }finally{
        clearTimeout(timer);sending=false;
        if(!packet&&wantFlush)flush();
        else if(!packet&&loaded!==stamp(new Date()))load();
      }
    }
    async function load(){
      const day=stamp(new Date());
      if(!viaPlayer||loaded===day||reading||sending||packet)return;
      reading=true;
      const stop=new AbortController(),timer=setTimeout(()=>stop.abort(),6000);
      try{
        const res=await fetch('stats?day='+day,{cache:'no-store',signal:stop.signal});
        if(!res.ok)throw Error();
        const obj=await res.json();
        if(!obj||typeof obj!=='object'||Array.isArray(obj))throw Error();
        times.clear();
        for(const [id,ms] of Object.entries(obj))if(index.has(id)&&Number.isSafeInteger(ms)&&ms>0)times.set(id,ms);
        for(const counts of pending.values())for(const [id,ms] of counts)times.set(id,(times.get(id)||0)+ms);
        loaded=day;
        if(view==='home')discovery();
        if(view==='artist'){refreshProfile();if(songFilter===2)artistSongs()}
      }catch{later()}
      finally{clearTimeout(timer);reading=false;if(wantFlush)flush()}
    }
    // Native headset and lock-screen seeks need the same discontinuity
    // handling as a drag in the app. A stalled media clock adds nothing.
    audio.addEventListener('seeking',()=>{anchor=null});
    return {amount,begin,sample,pause,load,flush,idle:()=>!sending&&!packet&&!pending.size};
  }
  const listening=createListening();


  // Use the playback timeline. The device sends low-band levels separately
  // for already encoded segments, only when the scene is on screen.
  const levels=new Map();
  let polling=false, nextPoll=0, accent=0, lastFrame=-1;
  function beat(){
    if(!now)return 0;
    const frame=Math.floor(audio.currentTime*(usingAptx?48000:now.hz||44100)/1024);
    if(frame===lastFrame)return accent;
    lastFrame=frame;
    if(usingAptx){
      const data=transport?.levels;
      if(!data)return 0;
      let sum=0;
      for(let i=1;i<=12;i++)sum+=data.get(frame-i)||0;
      accent=Math.max(accent*.69,clip(((data.get(frame)||0)-sum/12-3)/22,0,1));
      return accent;
    }
    const n=Math.floor(frame/96), part=levels.get(n);
    if(stream && !polling && performance.now()>nextPoll && !levels.has(n+1)){
      const path=stream;
      nextPoll=performance.now()+1250;
      polling=true;
      fetch(path+'pulse?at='+n).then(r=>r.status===200?r.json():{}).then(samples=>{
        if(path!==stream)return;
        for(const k of levels.keys())if(k<n-1 || k>n+6)levels.delete(k);
        for(const [k,val] of Object.entries(samples))levels.set(+k,atob(val));
      }).catch(()=>{}).finally(()=>polling=false);
    }
    const samples=part||(!viaPlayer&&now.envelope?now.envelope:'');
    const i=part?frame%96:Math.floor(audio.currentTime*20);
    if(!samples || i>=samples.length)return 0;
    let avg=0, count=0;
    for(let k=Math.max(0,i-12);k<i;k++){avg+=samples.charCodeAt(k);count++}
    const diff=samples.charCodeAt(i)-avg/Math.max(1,count);
    accent=Math.max(accent*.69,clip((diff-3)/22,0,1));
    return accent;
  }
  let resumeAt = 0, dormant=false, refreshedAt=0;
  let disconnected=false, probe=null, nextProbe=0, delay=1000, resumeRequest=null;
  let resumeTimer=0;
  const canResume=()=>resumeRequest?.ticket===request&&failed&&!userPaused&&!dormant&&!completed&&Date.now()<resumeRequest.until;
  function cancelResume(){
    clearTimeout(resumeTimer);resumeTimer=0;resumeRequest=null;
  }

  // Manual rotation works on pause. The animation clock runs only when the
  // media is actually playing, so buffering and hidden tabs never move the view.
  function createScene(canvas) {
    const motion = matchMedia('(prefers-reduced-motion: reduce)');
    let id = 0, angle = 0, seconds = 0, last = 0, raf = 0, running = false;
    let drag = null, hold = 0, easeIn = 0, portion = 0, label=null, generation=0;
    function paint(){
      angle = (angle % 360 + 360) % 360;
      try{
        Pond.render(canvas, id, seconds, running && !motion.matches, portion, angle * Math.PI / 180,label,running && !motion.matches && visible()?beat():0);
      }catch{
        // iOS can reclaim a canvas while the audio element is still playing.
        useArtwork();
        return;
      }
      const deg = Math.round(angle) % 360;
      if (Number(canvas.getAttribute('aria-valuenow')) !== deg)
        canvas.setAttribute('aria-valuenow', String(deg));
    }
    function animate(now){
      if(!running || motion.matches || !visible()) return;
      if(!last || now-last >= 1000/30-1){
        const dt = last ? Math.min((now-last)/1000, .14) : 0;
        last = now;
        seconds += dt;
        // One continuous revolution. Linger over the sleeve, then turn
        // a little faster around the back. Ease out of a manual pose.
        if (!drag && now > hold) {
          easeIn = Math.min(1, easeIn + dt / .6);
          const speed = 40 - 22 * Math.cos(angle * Math.PI / 180);
          angle += speed * dt * easeIn * easeIn * (3 - 2 * easeIn);
        }
        paint();
      }
      if(visible())raf = requestAnimationFrame(animate);
    }
    function refresh(){
      cancelAnimationFrame(raf);
      last = 0;
      if (!visible() || !running || motion.matches) easeIn = 0;
      if (!visible()) return;
      paint();
      if (visible() && running && !motion.matches) raf = requestAnimationFrame(animate);
    }
    function turn(deg){
      angle = deg;
      easeIn = 0;
      hold = performance.now() + 3200;
      paint();
    }
    canvas.onpointerdown = event => {
      if (drag || !event.isPrimary || event.button !== 0) return;
      drag = {id:event.pointerId, x:event.clientX, y:event.clientY, angle, moving:false};
      canvas.setPointerCapture(event.pointerId);
    };
    canvas.onpointermove = event => {
      if (event.pointerId !== drag?.id) return;
      const dx = event.clientX - drag.x, dy = event.clientY - drag.y;
      // Let the browser handle a vertical scroll. Small finger movements
      // on a tap should leave the viewing angle exactly where it was.
      if (!drag.moving) {
        if (Math.abs(dx) < 6 || Math.abs(dx) < Math.abs(dy)) return;
        drag.moving = true;
      }
      turn(drag.angle + dx * 360 / canvas.getBoundingClientRect().width);
    };
    canvas.onpointercancel = canvas.onpointerup = canvas.onlostpointercapture = event => {
      if (event.pointerId !== drag?.id) return;
      if (drag.moving) hold = performance.now() + 3200;
      drag = null;
    };
    canvas.onkeydown = e => {
      const keys = {ArrowRight:angle+15, ArrowUp:angle+15, ArrowLeft:angle-15,
        ArrowDown:angle-15, Home:0, End:359, PageUp:angle+90, PageDown:angle-90};
      if (!Object.hasOwn(keys,e.key)) return;
      e.preventDefault();
      turn(keys[e.key]);
    };
    byId('turn').onclick = () => turn(angle+45);
    document.addEventListener('visibilitychange',refresh);
    motion.addEventListener?.('change',refresh);
    paint();
    return {
      refresh,
      picture(url){
        const ticket=++generation, img=new Image();
        img.onload=()=>{
          if(generation!==ticket)return;
          const c=document.createElement('canvas'); c.width=c.height=32;
          const context=c.getContext('2d');
          if(!context)return;
          try{
            context.drawImage(img,0,0,32,32);
            label=context.getImageData(0,0,32,32).data;
          }catch{return}
          if(visible())paint();
        };
        img.src=url;
      },
      track(n){if(id!==n){label=null; generation++} id=n; portion=0; refresh()},
      playing(value){if(value!==running){running=value;refresh()}},
      progress(value){portion=value}
    };
  }
  function useArtwork(){
    showCover=true;
    sleeve.hidden=true;
    show('flip',false);
    show('artwork',true);
  }
  function startScene(){
    try{
      if(typeof Pond!=='undefined' && byId('pond').getContext('2d')){
        const controller=createScene(byId('pond'));
        if(!$('flip').hidden)return controller;
      }
    }catch{}
    useArtwork();
    return {refresh(){},track(){},playing(){},progress(){},picture(){}};
  }
  const scene=startScene();

  txt('source',usb?source:source==='Simulation'?'Preview':viaPlayer?'HiBy':'Demo');
  $('source').classList.toggle('live',viaPlayer);
  // Only query a visible local player. Status reads never keep HiBy awake.
  let nextBattery=0,batteryRead=null,warned=false;
  function cancelBattery(){
    clearTimeout(nextBattery);batteryRead?.abort();batteryRead=null;
  }
  function showBattery(level){
    const status=$('source'), known=Number.isInteger(level?.percent)&&level.percent>=0&&level.percent<=100;
    const low=known&&!level.plugged&&level.percent<=10;
    status.classList.toggle('low',low);
    txt('source',known?'HiBy '+level.percent+'%':'HiBy');
    if(known){
      const label='HiBy battery '+level.percent+'%'+(level.plugged?', plugged in':'');
      status.setAttribute('aria-label',label);status.title=label;
      if(!low)warned=false;
      if(low&&!warned&&!document.hidden&&!failed){
        notice('HiBy battery at '+level.percent+'%. Plug in your player.');warned=true;
      }
    }else{status.removeAttribute('aria-label');status.removeAttribute('title')}
  }
  async function readBattery(){
    if(!viaPlayer||usb||source==='Simulation'||document.hidden||disconnected||batteryRead)return;
    clearTimeout(nextBattery);
    const job=batteryRead=new AbortController(),limit=setTimeout(()=>job.abort(),4000);
    let level;
    try{
      const r=await fetch('power',{cache:'no-store',redirect:'error',signal:job.signal});
      if(r.status===200)level=await r.json();
    }catch{}finally{clearTimeout(limit)}
    if(batteryRead!==job)return;
    batteryRead=null;showBattery(level);
    nextBattery=setTimeout(readBattery,level?.percent<=10?15000:60000);
  }
  const shades=['#735683','#89453d','#336573'];
  // A local sleeve for the three examples and distinct illustrations for
  // records without an image. These three small bitmaps are shared.
  const backupCover=document.querySelector('link[rel="apple-touch-icon"]').href;
  const fallback=Array.from({length:viaPlayer?3:7},(_,g)=>{
    if($('flip').hidden)return backupCover;
    try{
    const c=document.createElement('canvas'); c.width=224; c.height=128;
    if(g===0||g===2||g===3)Pond.render(c,g,0,false,0,[.28,-.66,1.05,-1.3][g]);
    else Pond.sleeve(c,g);
    const square=document.createElement('canvas');square.width=square.height=128;
    const ctx=square.getContext('2d');
    ctx.drawImage(c,-[48,10,48,54,48,53,81][g],0);
    return square.toDataURL();
    }catch{return backupCover}
  });
  // Store compressed bytes by version, independently of the display order
  // and private launch path. WebKit can use IndexedDB on the local HTTP site.
  const cache=new Map(), stored=new Map(), absent=new Set(), waitingArt=new Set();
  const activeArt=new Set(), retryAt=new Map(), checked=new Set();
  const validArt=url=>/^art\/[a-f0-9]{24}\.jpg$/.test(url);
  const maxBytes=4*1024*1024, maxItems=384;
  let db=null, used=0, artTimer=0, idleTimer=0, idleIndex=0;
  const idleStart=position;
  const versionIndex=new Map(albums.map(a=>[a.art,a.g]));
  function retain(g,bytes){
    if(stored.has(g)){used-=stored.get(g).byteLength;stored.delete(g)}
    stored.set(g,bytes);used+=bytes.byteLength;
    while(used>maxBytes||stored.size>maxItems){
      const k=stored.keys().next().value;
      used-=stored.get(k).byteLength;stored.delete(k);
    }
  }
  function warmArt(){
    return new Promise(resolve=>{
      let open;
      try{open=indexedDB.open('songfrog-art',1)}catch{return resolve()}
      open.onupgradeneeded=()=>{
        for(const name of ['covers','sizes'])open.result.createObjectStore(name,{keyPath:'id'});
      };
      open.onerror=open.onblocked=()=>resolve();
      open.onsuccess=()=>{
        db=open.result;
        db.onversionchange=()=>{db.close();db=null};
        try{
          const tx=db.transaction('covers','readonly');
          const request=tx.objectStore('covers').getAll();
          request.onsuccess=()=>{
            for(const item of request.result.sort((a,b)=>a.saved-b.saved)){
              const g=versionIndex.get(item.id), bytes=item.bytes;
              if(g!==undefined&&validArt(item.id)&&bytes instanceof ArrayBuffer&&bytes.byteLength>0&&
                bytes.byteLength<=262144&&!stored.has(g))retain(g,bytes);
            }
            scheduleArt();
          };
          tx.oncomplete=tx.onabort=()=>resolve();
        }catch{resolve()}
      };
    });
  }
  // Trim inside the same transaction, including simultaneous tabs. Do not
  // rewrite thumbnails on a hit. No song data ever enters this database.
  function persist(g,bytes){
    const id=albums[g].art;
    if(!db||!validArt(id))return;
    try{
      const tx=db.transaction(['covers','sizes'],'readwrite'), store=tx.objectStore('covers');
      const sizes=tx.objectStore('sizes'),saved=Date.now();
      store.put({id,bytes,saved});sizes.put({id,size:bytes.byteLength,saved});
      const request=sizes.getAll();
      request.onsuccess=()=>{
        let size=0,count=0;
        for(const row of request.result.sort((a,b)=>b.saved-a.saved)){
          if(++count>maxItems||(size+=row.size)>maxBytes){store.delete(row.id);sizes.delete(row.id)}
        }
      };
    }catch{}
  }
  const observer=new IntersectionObserver(changes=>{
    for(const {target,isIntersecting} of changes){
      if(isIntersecting&&target.isConnected)waitingArt.add(target);
      else waitingArt.delete(target);
    }
    scheduleArt();
  },{rootMargin:'140px 50px'});
  function fill(el,g,url){
    el.style.backgroundImage=url?'url("'+url+'")':'';
    el.classList.toggle('pending',!url);
    el.classList.toggle('pixel',url===fallback[g%fallback.length]);
    if(el.id==='smallArt'&&now?.g===g)scene.picture(url||backupCover);
  }
  function visibleArt(g){
    const src=cache.get(g);
    if(src){cache.delete(g);cache.set(g,src);return src}
    const bytes=stored.get(g);
    if(!bytes)return !albums[g].art||absent.has(g)?fallback[g%fallback.length]:'';
    const url=URL.createObjectURL(new Blob([bytes],{type:new Uint8Array(bytes)[0]===137?'image/png':'image/jpeg'}));
    cache.set(g,url);return url;
  }
  function repaintArt(g){
    const src=visibleArt(g);
    for(const el of document.querySelectorAll('[data-art="'+g+'"]'))fill(el,g,src);
    if(now?.g===g)mediaInfo(now);
  }
  function trimArt(){
    if(cache.size<=20)return;
    const keep=new Set([...waitingArt].map(e=>+e.dataset.art));
    keep.add(selected);keep.add(now?.g);
    if(view==='home')for(const k of tiles.keys())keep.add(k);
    for(const [g,src] of cache){
      if(cache.size<=20)break;
      if(keep.has(g))continue;
      for(const el of document.querySelectorAll('[data-art="'+g+'"]'))fill(el,g,'');
      URL.revokeObjectURL(src);cache.delete(g);
    }
  }
  function cover(el,g,immediate=false){
    if(el.dataset.art===String(g))return;
    el.dataset.art=g;
    const instant=immediate||el.id||g===selected;
    fill(el,g,instant?visibleArt(g):cache.get(g)||(!albums[g].art||absent.has(g)?fallback[g%fallback.length]:''));
    if(albums[g].art)observer.observe(el);
  }
  function empty(el){
    for(const node of el.querySelectorAll('[data-art]')){
      observer.unobserve(node);waitingArt.delete(node);
    }
    el.replaceChildren();
  }
  function scheduleArt(){
    if(!artTimer)artTimer=setTimeout(()=>{artTimer=0;loadArt()},24);
  }
  let artDeferred=false;
  function needArt(g){
    return albums[g]?.art&&!stored.has(g)&&!cache.has(g)&&!absent.has(g)&&!activeArt.has(g)&&!(retryAt.get(g)>Date.now());
  }
  function loadArt(){
    if(document.hidden)return;
    const todo=new Set();
    if(view==='home'||view==='album')todo.add(selected);
    if(now)todo.add(now.g);
    if(view==='home')for(let n=1;n<=3;n++){todo.add(albumAt(positionOf[selected]+n));todo.add(albumAt(positionOf[selected]-n))}
    for(const tile of waitingArt)if(tile.isConnected)todo.add(+tile.dataset.art);
    for(const g of todo){
      if(stored.has(g)&&!cache.has(g))repaintArt(g);
      else if(cache.has(g)){
        for(const el of waitingArt)if(+el.dataset.art===g&&el.classList.contains('pending'))fill(el,g,cache.get(g));
      }
    }
    trimArt();
    if(finger?.axis==='x'||raf){scheduleArt();return}
    // Repaint cached sleeves immediately. Keep the radio free for
    // audio until the first few seconds after a seek have arrived.
    artDeferred=!!stream&&running()&&!inBuffer(audio.currentTime,3);
    if(artDeferred||disconnected)return;
    for(const g of todo){
      if(activeArt.size>=(running()?1:2))return;
      if(needArt(g))downloadArt(g);
    }
    if(idleTimer||activeArt.size||running()||idleIndex>=total)return;
    // Warm one nearby sleeve at a time. Playback has priority over the
    // background pass and a large collection never loops through evictions.
    idleTimer=setTimeout(()=>{
      idleTimer=0;
      if(disconnected)return;
      if(document.hidden||running()||activeArt.size||raf||finger){scheduleArt();return}
      while(idleIndex<total&&used<maxBytes-65536&&stored.size<maxItems){
        const n=++idleIndex,g=albumAt(Math.round(idleStart)+(n%2?1:-1)*Math.ceil(n/2));
        if(validArt(albums[g].art)&&!checked.has(g)&&needArt(g)){downloadArt(g,true);break}
      }
    },250);
  }
  async function downloadArt(g,idle=false){
    activeArt.add(g);checked.add(g);
    const url=albums[g].art, stop=new AbortController(), timeout=setTimeout(()=>stop.abort(),15000);
    try{
      const r=await fetch(url,{cache:validArt(url)?'default':'no-store',signal:stop.signal});
      if(r.status===204){
        albums[g].suggestion=r.headers.get('X-SongFrog-Suggestion')==='1';
        absent.add(g);if(!idle||g===selected||g===now?.g)repaintArt(g);offerCover();return;
      }
      if(!r.ok||r.status!==200)throw Error();
      const bytes=await r.arrayBuffer(), b=new Uint8Array(bytes);
      if(!bytes.byteLength||bytes.byteLength>262144||!(b[0]===255&&b[1]===216||b[0]===137&&b[1]===80))throw Error();
      retain(g,bytes);persist(g,bytes);
      if(!idle||g===selected||g===now?.g||[...waitingArt].some(e=>+e.dataset.art===g))repaintArt(g);
    }catch{
      retryAt.set(g,Date.now()+12000);setTimeout(scheduleArt,12100);
      if(!disconnected&&!running())checkLibrary();
    }finally{
      clearTimeout(timeout);activeArt.delete(g);scheduleArt();
    }
  }

  // Discovery is separate from prefetch. Only an opened album or actual
  // playback can trigger a lookup, and only after HiBy has returned 204.
  const picker=$('coverPicker'), offered=new Set(read('offered',[]));
  let offer=null, chooser=null, offerTimer=0, lookupAt=0;
  const lookupEnabled=()=>window.library.onlineArt===true||read('onlineArt',false);
  function offerCover(){
    if(!viaPlayer||usb||document.hidden||picker.open)return;
    const detail=view==='album';
    const g=detail?selected:running()?now?.g:null;
    const a=albums[g], missing=a&&absent.has(g)&&!stored.has(g);
    show('findCover',missing&&detail);
    if(!missing){
      if(!detail&&offer?.g===now?.g&&!running())return;
      hideOffer();return;
    }
    if(offer?.g!==g){
      hideOffer();
      if(offered.has(a.art)&&!(detail&&a.suggestion))return;
      offered.add(a.art);save('offered',[...offered].slice(-384));
      offer={g};
      if(lookupEnabled()||a.suggestion)findPictures(offer);
    }
    if(detail){show('artOffer',false);return}
    txt('openPicker',offer.options?.length?'Choose a cover':'Find cover');
    show('artOffer',true);
    clearTimeout(offerTimer);offerTimer=setTimeout(()=>{if(!picker.open)hideOffer()},12000);
  }
  function hideOffer(){
    clearTimeout(offerTimer);show('artOffer',false);
    if(offer&&chooser!==offer)offer.cancel?.abort();
    offer=null;
    txt('findCover','Find cover');
  }
  function openPicker(g){
    if(!absent.has(g)||picker.open)return;
    chooser=offer?.g===g?offer:{g};
    clearTimeout(offerTimer);show('artOffer',false);
    const a=albums[g];
    txt('coverAlbum',[a.title,a.artist].filter(Boolean).join(' · '));
    picker.showModal();
    if((lookupEnabled()||a.suggestion)&&!chooser.started)findPictures(chooser);
    drawPicker(chooser);
  }
  $('findCover').onclick=()=>openPicker(selected);
  $('openPicker').onclick=()=>{if(offer)openPicker(offer.g)};
  $('skipCover').onclick=hideOffer;
  $('closePicker').onclick=()=>picker.close();
  picker.oncancel=e=>{if(chooser?.saving)e.preventDefault()};
  picker.onclose=()=>{
    chooser?.cancel?.abort();chooser=null;hideOffer();
    $('options').replaceChildren();$('photo').value='';
  };
  $('online').onclick=()=>{save('onlineArt',true);findPictures(chooser)};
  function drawPicker(task){
    if(!task)return;
    const count=task.options?.length||0;
    if(offer===task){
      const label=count?'Choose a cover':'Find cover';
      txt('findCover',label);txt('openPicker',label);
    }
    if(chooser!==task)return;
    const a=albums[task.g],picked=!!task.picked, busy=!!task.saving;
    txt('coverName',count>1?'Choose a cover':'Add a cover');
    const row=$('options');row.replaceChildren();show('options',count>0);
    for(const [i,art] of (task.options||[]).entries()){
      const button=make('button'), img=make('img');img.alt='';
      img.src=art.src;button.append(img);
      aria(button,'label','Cover '+(i+1));aria(button,'pressed',art===task.picked);
      button.disabled=busy;
      button.onclick=()=>{task.picked=art;task.error='';drawPicker(task);row.children[i]?.focus({preventScroll:true})};
      row.append(button);
    }
    const n=a.list.length;
    const effect=a.embed?'Adds this cover to '+(n===1?'one FLAC file':n+' FLAC files')+' on HiBy and saves it on this device.':'Saves this cover on this device.';
    txt('coverNote',busy?'Saving to HiBy… Keep SongFrog open.':task.error||
      (picked?effect:count?'Select the artwork for this album.':task.searching?'Looking for covers…':
        !task.started?'Search MusicBrainz by artist and album when a cover is missing.':
          task.offline?'Couldn’t reach the cover catalog.':'No matching covers found.'));
    show('online',!busy&&!task.searching&&!count);
    txt('online',task.started?'Try again':'Search automatically');
    show('pickPhoto',!busy);$('closePicker').disabled=busy;
    show('saveCover',!!count);$('saveCover').disabled=!picked||busy;
    txt('saveCover',busy?'Saving…':a.embed?'Save to HiBy':'Save cover');
  }
  function matchesRelease(record,a){
    const norm=v=>normalize(String(v||'')).normalize('NFKC').replace(/[^\p{L}\p{N}]/gu,'');
    const credits=record['artist-credit']||[];
    const names=credits.map(c=>(c.name||c.artist?.name||'')+(c.joinphrase||'')).join('');
    const unique=credits.length===1?[credits[0].name,credits[0].artist?.name]:[];
    return norm(a.artist)&&norm(a.title)&&norm(record.title)===norm(a.title)&&
      [names,...unique].some(v=>norm(v)===norm(a.artist))&&releaseID.test(record.id);
  }
  async function lookup(url,task){
    const stop=new AbortController(), parent=task.cancel.signal, cancel=()=>stop.abort();
    if(parent.aborted)throw Error();
    parent.addEventListener('abort',cancel,{once:true});
    const timer=setTimeout(cancel,7000);
    try{
      const r=await fetch(url,{signal:stop.signal,credentials:'omit',referrerPolicy:'no-referrer'});
      if(r.status===404)return null;
      if(r.status===503||r.status===429){
        const retry=Number(r.headers.get('Retry-After'));
        throw Object.assign(Error('Busy'),{retry:Math.max(2,retry||2)});
      }
      if(!r.ok||+r.headers.get('Content-Length')>1048576)throw Error();
      const data=await r.blob();
      if(!data.size||data.size>1048576)throw Error();
      return data;
    }finally{clearTimeout(timer);parent.removeEventListener('abort',cancel)}
  }
  // The phone strips photo metadata, bounds transfer size, and compares
  // small visual samples so identical releases don't crowd the picker.
  async function squareArt(blob){
    if(!blob||blob.size>20*1024*1024||!/^image\/(jpeg|png|webp|heic|heif|avif)$/i.test(blob.type))throw Error();
    const src=URL.createObjectURL(blob),photo=new Image();
    try{
      photo.src=src;await photo.decode();
      const size=Math.min(photo.naturalWidth,photo.naturalHeight);
      if(size<64)throw Error();
      const c=document.createElement('canvas'), side=Math.min(480,size);
      c.width=c.height=side;
      let ctx=c.getContext('2d');
      ctx.drawImage(photo,(photo.naturalWidth-size)/2,(photo.naturalHeight-size)/2,size,size,0,0,side,side);
      const jpeg=await new Promise(resolve=>c.toBlob(resolve,'image/jpeg',.88));
      if(!jpeg||jpeg.size>262144)throw Error();
      const tiny=document.createElement('canvas');tiny.width=tiny.height=12;
      ctx=tiny.getContext('2d');ctx.drawImage(c,0,0,12,12);
      const sample=ctx.getImageData(0,0,12,12).data;
      return {jpeg,src:c.toDataURL('image/jpeg',.8),sample};
    }finally{URL.revokeObjectURL(src)}
  }
  function sameCover(a,b){
    let diff=0;
    for(let i=0;i<a.sample.length;i++)diff+=Math.abs(a.sample[i]-b.sample[i]);
    return diff/a.sample.length<4;
  }
  const releaseID=/^[a-f0-9]{8}-(?:[a-f0-9]{4}-){3}[a-f0-9]{12}$/i;
  const knownRelease=path=>typeof path==='string'&&/^(release|release-group)$/.test(path.split('/')[0])&&
    path.split('/').length===2&&releaseID.test(path.split('/')[1]);
  async function lookupReleases(a,task,cancelled){
    const quote=s=>'"'+s.slice(0,180).replace(/["\\]/g,' ')+'"';
    const query=encodeURIComponent('release:'+quote(a.title)+' AND artist:'+quote(a.artist));
    const url='https://musicbrainz.org/ws/2/release?query='+query+'&fmt=json&limit=8';
    let slots=0;
    // Share a rate limit across the whole tab. Never cache a busy response.
    for(let attempt=0;attempt<3;attempt++){
      const slot=Math.max(Date.now()+slots,lookupAt);lookupAt=slot+1100;
      if(slot>Date.now())await new Promise(resolve=>setTimeout(resolve,slot-Date.now()));
      if(cancelled())return [];
      let data;
      try{data=await lookup(url,task)}
      catch(e){
        if(!e.retry||e.retry>5||attempt===2||cancelled())throw e;
        slots=Math.max(e.retry,2**(attempt+1))*1000;
        continue;
      }
      if(!data)return [];
      const releases=JSON.parse(await data.text()).releases||[];
      const hits=releases.filter(r=>matchesRelease(r,a)).slice(0,6);
      const ids=new Set(hits.map(r=>'release/'+r.id));
      const group=hits[0]?.['release-group']?.id;
      if(releaseID.test(group))ids.add('release-group/'+group);
      return [...ids];
    }
    return [];
  }
  async function findPictures(task){
    const a=albums[task.g];
    task.started=true;task.searching=true;task.options=[];task.error='';task.offline=false;
    task.cancel=new AbortController();drawPicker(task);
    const cancelled=()=>task.cancel.signal.aborted||document.hidden;
    const add=async blob=>{
      if(!blob||cancelled())return;
      const art=await squareArt(blob);
      if(cancelled()||task.options.some(other=>sameCover(other,art)))return;
      task.options.push(art);drawPicker(task);
    };
    const artBase='https://coverartarchive.org/';
    const fetchReleases=async ids=>{
      for(const id of ids){
        if(cancelled()||task.options.length>=4)break;
        const base=artBase+id+'/';
        try{
          // An edition can have several front photos. Build the URLs
          // ourselves, never follow an arbitrary URL in the JSON.
          let fronts=[];
          if(id.startsWith('release/')){
            try{
              const data=await lookup(base,task);
              if(data){
                const images=JSON.parse(await data.text()).images||[];
                fronts=images.filter(x=>x.approved!==false&&(x.front||x.types?.includes('Front'))&&
                  /^\d{1,18}$/.test(String(x.id))).slice(0,4).map(x=>x.id+'-500.jpg');
              }
            }catch{/* A single front thumbnail may still be available. */}
          }
          const before=task.options.length;
          for(const key of fronts){
            if(cancelled()||task.options.length>=4)break;
            try{await add(await lookup(base+key,task))}catch{task.offline=true}
          }
          if(!cancelled()&&(!fronts.length||(!before&&!task.options.length)))await add(await lookup(base+'front-500',task));
        }catch{task.offline=true}
      }
    };
    try{
      if(a.suggestion&&validArt(a.art)){
        try{await add(await lookup(a.art+'?suggestion=1',task))}catch{/* Try the catalog. */}
        if(task.options.length||cancelled())return;
      }
      if(!lookupEnabled()){task.started=false;return}
      if(!a.artist?.trim()||!a.title?.trim()||a.title==='Untitled album'||(a.title==='Singles'&&!a.embed))return;
      const saved=read('releases',[]),hints=Array.isArray(saved)?saved:[];
      const hint=hints.find(v=>v?.art===a.art);
      if(Array.isArray(hint?.ids)&&Date.now()-hint.when<7*86400000){
        await fetchReleases(hint.ids.filter(knownRelease).slice(0,7));
        if(task.options.length||cancelled())return;
      }
      const ids=await lookupReleases(a,task,cancelled);
      if(ids.length&&!cancelled()){
        // Remember a successful match, even if the image host is down.
        save('releases',[{art:a.art,ids,when:Date.now()},...hints.filter(v=>v?.art!==a.art)].slice(0,32));
        await fetchReleases(ids);
      }
    }catch{task.offline=true}
    finally{
      if(!task.cancel.signal.aborted){
        task.searching=false;
        if(task.options.length===1)task.picked=task.options[0];
        if(!task.options.length&&task.offline){
          offered.delete(a.art);save('offered',[...offered].slice(-384));
        }
        drawPicker(task);
      }
    }
  }
  $('pickPhoto').onclick=()=>$('photo').click();
  $('photo').onchange=async e=>{
    const file=e.target.files[0],task=chooser;
    e.target.value='';if(!file||!task)return;
    try{
      const art=await squareArt(file);
      if(chooser!==task)return;
      task.cancel?.abort();task.searching=false;task.picked=art;
      task.options=[art,...(task.options||[]).filter(item=>!item.local)];art.local=true;task.error='';
    }catch{task.error='Choose a JPEG or PNG photo under 20 MB.'}
    drawPicker(task);
  };
  $('saveCover').onclick=async()=>{
    const task=chooser;
    if(!task?.picked||task.saving)return;
    const g=task.g,a=albums[g],jpeg=task.picked.jpeg;
    task.cancel?.abort();task.searching=false;task.saving=true;drawPicker(task);
    try{
      const data=await jpeg.arrayBuffer();
      if(a.embed){
        const stop=new AbortController(), timeout=setTimeout(()=>stop.abort(),45000+a.list.length*45000);
        let r,saved;
        try{
          r=await fetch(a.art,{method:'POST',signal:stop.signal,body:data,
            headers:{'Content-Type':'image/jpeg','X-SongFrog':'1','X-SongFrog-Action':'embed-flac'}});
          saved=await r.json().catch(()=>null);
        }finally{clearTimeout(timeout)}
        if(!r.ok||saved?.saved!==a.list.length){
          task.error=saved?.saved?'Saved to '+saved.saved+' of '+a.list.length+' files. Retry with this cover.':
            r.status===409?'The album changed. Reopen SongFrog on HiBy.':'Couldn’t save to HiBy. Check free space and try again.';
          return;
        }
      }
      absent.delete(g);retain(g,data);persist(g,data);repaintArt(g);
      show('findCover',false);picker.close();
      notice(a.embed?'Cover saved to HiBy.':db?'Cover saved on this device.':'Cover saved for this session.');
    }catch{task.error='Couldn’t confirm the save. Check Bluetooth and try again.'}
    finally{task.saving=false;drawPicker(task)}
  };
  function jacket(g,cls='jacket',immediate=false){
    const el=make('span',cls);cover(el,g,immediate);aria(el,'hidden',true);return el;
  }
  function length(s){return s<60?format(s):Math.round(s/60)+' min'}
  function facts(a){
    return [a.year,a.genre,a.seconds?length(a.seconds):'',a.format].filter(Boolean).join(' · ');
  }
  const total=albums.length, wrap=i=>(i%total+total)%total, tiles=new Map();
  const albumAt=i=>bySleeve[wrap(i)].g;
  txt('albumCount',total);
  show('albumPosition',total>1);
  let raf=0, target=position, finger=null, suppress=0;
  function draw(p){
    position=p;
    const center=Math.round(p), g=albumAt(center), a=albums[g];
    if(g!==selected){
      selected=g;
      txt('albumTitle',a.title);showAlbumByline(a);
      txt('facts',facts(a));txt('ordinal',wrap(center)+1);
      $('mix').disabled=a.list.length<2;
      document.body.style.setProperty('--light',shades[g%3]);
      scheduleArt();
    }
    const radius=total<2?0:total<=4?1:Math.min(3,Math.floor((total-1)/2));
    const used=new Set();
    for(let i=center-radius;i<=center+radius;i++){
      if(total===2 && (i<0 || i>=2))continue;
      const k=albumAt(i), x=i-p, r=Math.abs(x), d=Math.min(1,r);
      used.add(k);
      let el=tiles.get(k);
      if(!el){
        el=make('button','tile');
        el.append(jacket(k,'jacket',true),jacket(k,'reflection',true));
        el.onclick=()=>{
          if(performance.now()<suppress || view!=='home')return;
          if(k===selected)openAlbum(k);else slide(+el.dataset.pos);
        };
        tiles.set(k,el);flow.append(el);
      }
      el.dataset.pos=i;
      el.style.zIndex=String(1000-Math.round(r*100));
      // Project the outer and inner edge separately. A single trapezoid
      // keeps the ink, hit target and reflection aligned in mobile WebKit.
      const theta=d*1.12, near=Math.sin(theta)*.2, height=1+.04*d;
      const move=Math.sign(x)*(d*.714+Math.max(r-1,0)*.181);
      const width=Math.cos(theta)*(1-.12*d)/(1-near*near);
      el.style.transform='translate3d('+move*100+'%,0,0) scale('+width+','+height+')';
      const inset=100*near/(1+near);
      const left=x>0?inset:0,right=x<0?inset:0;
      el.style.setProperty('--left',left+'%');
      el.style.setProperty('--right',right+'%');
      el.style.opacity=String(1-.035*d-.08*Math.max(r-1,0));
      if(k===g)aria(el,'current',true);else el.removeAttribute('aria-current');
      aria(el,'label',(k===g?'Open ':'Show ')+albums[k].title);
      el.tabIndex=k===g?0:-1;
    }
    for(const [k,e] of tiles)if(!used.has(k)){empty(e);e.remove();tiles.delete(k)}
  }
  function jump(p){
    cancelAnimationFrame(raf);raf=0; target=wrap(Math.round(p));draw(target);
  }
  function slide(p){
    if(total<=2)p=clip(p,0,total-1);
    if(motion.matches || Math.abs(p-position)>7)return jump(p);
    cancelAnimationFrame(raf);
    const start=position, t0=performance.now();
    target=Math.round(p);
    function step(ms){
      const t=clip((ms-t0)/420,0,1);
      if(t===1){jump(target);return}
      draw(start+(target-start)*(1-Math.exp(-6*t)*Math.cos(5*t)));
      raf=requestAnimationFrame(step);
    }
    raf=requestAnimationFrame(step);
  }
  flow.onpointerdown=e=>{
    if(view!=='home'||total<2||finger||!e.isPrimary||e.button!==0)return;
    cancelAnimationFrame(raf);
    finger={id:e.pointerId,x:e.clientX,y:e.clientY,s:e.timeStamp,px:e.clientX,v:0,p:position,axis:''};
  };
  flow.onpointermove=e=>{
    if(finger?.id!==e.pointerId)return;
    const f=finger, dx=e.clientX-f.x, dy=e.clientY-f.y;
    if(!f.axis && Math.hypot(dx,dy)>6){
      f.axis=Math.abs(dx)>Math.abs(dy)?'x':'y';
      if(f.axis==='x')flow.setPointerCapture(e.pointerId);
    }
    if(f.axis!=='x')return;
    const scale=Math.max(120,flow.clientWidth*.43);
    const dt=e.timeStamp-f.s;
    if(dt>0)f.v=f.v*.4+(f.px-e.clientX)*.6/(scale*dt);
    f.px=e.clientX;f.s=e.timeStamp;
    const p=f.p-dx/scale;
    draw(total===2?clip(p,0,1):p);
  };
  function release(e){
    if(finger?.id!==e.pointerId)return;
    const f=finger;finger=null;
    if(f.axis)suppress=performance.now()+280;
    const momentum=e.type==='pointerup' && e.timeStamp-f.s<80?clip(f.v*155,-4,4):0;
    slide(Math.round(position+momentum));
  }
  window.addEventListener('pointerup',release);
  window.addEventListener('pointercancel',release);
  flow.onkeydown=e=>{
    if(view!=='home')return;
    if(['ArrowLeft','ArrowRight','Home','End'].includes(e.key)){
      e.preventDefault();slide(({ArrowLeft:target-1,ArrowRight:target+1,Home:0,End:total-1})[e.key]);
    }else if(e.key==='Enter'&&e.target===flow)openAlbum(selected);
  };
  function meta(title,by){
    const box=make('span','meta');
    box.append(make('span','name',title),make('span','artist',by));
    return box;
  }
  function heart(b,t){
    const on=liked.has(t.id);
    b.classList.toggle('liked',on); aria(b,'pressed',on);
    aria(b,'label',(on?'Unlike ':'Like ')+t.title);
    b.onclick=()=>toggleLike(t);
  }
  function updateLikes(){
    for(const b of document.querySelectorAll('.heart'))heart(b,index.get(b.dataset.song));
    if(now){heart($('star'),now);heart($('quickLike'),now)}
    if(view==='likes'||(view==='catalog'&&albumFilter===1))results();
    if(view==='home')discovery();
    if(view==='artist'&&songFilter===1)artistSongs();
  }
  async function likeRequest(path,options){
    const r=await fetch('likes'+path,options);
    if(!r.ok)throw Error();
    const ids=await r.json();
    if(!Array.isArray(ids))throw Error();
    liked=new Set(ids);remote=true;
  }
  async function syncLikes(){
    if(syncing)return;
    syncing=true;
    const stop=new AbortController(),timeout=setTimeout(()=>stop.abort(),7000);
    try{await likeRequest('',{cache:'no-store',signal:stop.signal})}
    catch{if(!disconnected)checkLibrary()}
    finally{clearTimeout(timeout);syncing=false;updateLikes()}
  }
  async function toggleLike(t){
    if(readOnly){notice('Card is read-only. Likes can’t be saved.');return}
    if(usb&&!remote&&!syncing){notice('Can’t read likes on HiBy. Try again.');syncLikes();return}
    if(syncing){notice('Saving liked songs…');return}
    const before=liked, value=!liked.has(t.id);
    liked=new Set(value?[t.id,...liked]:[...liked].filter(id=>id!==t.id));
    syncing=true;updateLikes();
    try{
      if(remote)await likeRequest('?id='+encodeURIComponent(t.id)+'&value='+(value?1:0),
        {method:'POST',headers:{'X-SongFrog':'1'}});
      else if(!save('liked',[...liked]))notice('Likes are available in this tab only.');
      else if(viaPlayer)notice('Saved in this browser only.');
    }catch{liked=before;notice('Couldn’t save. Check your connection.');updateLikes();checkLibrary()}
    finally{syncing=false}
  }
  function trackRow(t,number,onSelect,subtitle){
    const row=make('div','item'), song=make('button','song'), star=make('button','heart');
    song.dataset.song=t.id;
    if(number){
      const num=make('span','num',number);num.dataset.num=number;
      song.append(num);
    }else song.append(jacket(t.g));
    song.append(meta(t.title,subtitle||t.artist||albums[t.g].artist||albums[t.g].title));
    if(t.duration)song.append(make('span','duration',format(t.duration)));
    song.onclick=onSelect;
    star.dataset.song=t.id;star.append(icon('heart'));heart(star,t);
    row.append(song,star);
    return row;
  }
  function highlight(){
    for(const button of document.querySelectorAll('.song')){
      const playing=button.dataset.song===now?.id, num=button.querySelector('.num');
      if(button.hasAttribute('aria-current')===playing)continue;
      if(playing)aria(button,'current',true);else button.removeAttribute('aria-current');
      if(num){
        if(playing)num.replaceChildren(make('i'),make('i'),make('i'));
        else num.textContent=num.dataset.num;
      }
    }
  }
  function albumCard(a,small=false,inProfile=false){
    const btn=make('button',small?'match':'album');
    const by=inProfile?[a.year,countOf(a.list.length,'song')]:[a.artist,small?a.year:''];
    btn.append(jacket(a.g),meta(a.title,by.filter(Boolean).join(' · ')));
    btn.onclick=()=>openAlbum(a.g);
    return btn;
  }
  const byDay=()=>Math.floor(Date.now()/86400000);
  const rotate=(items,seed)=>{
    const pos=seed%items.length;
    return items.slice(pos).concat(items.slice(0,pos));
  };
  const period='Last 3 months';
  const countOf=(n,word)=>n+' '+word+(n===1?'':'s');
  const librarySize=p=>[p.records.length?countOf(p.records.length,'album'):'',countOf(p.songs.length,'song')].filter(Boolean).join(' · ');
  function listeningTime(ms){
    const minutes=Math.floor(ms/60000), hours=Math.floor(minutes/60);
    if(!minutes)return Math.max(1,Math.floor(ms/1000))+' sec';
    return [hours?hours+' hr':'',minutes%60?minutes%60+' min':''].filter(Boolean).join(' ');
  }
  function artistStats(p){
    const heard=p.songs.filter(t=>listening.amount(t)>0);
    heard.sort((a,b)=>listening.amount(b)-listening.amount(a));
    return {p,heard,ms:heard.reduce((sum,t)=>sum+listening.amount(t),0)};
  }
  function portrait(p){
    const el=make('span','vinyl');
    // A record, not a presumed photograph. One existing cached thumbnail.
    const g=p.records[0]?.g??p.songs[0].g;
    el.append(jacket(g));return el;
  }
  function artistCard(p,caption,compact=false){
    const b=make('button',(compact?'match':'album')+' musician');
    b.append(portrait(p),meta(p.name,caption));
    b.dataset.artist=p.id;
    b.onclick=()=>openArtist(p);
    return b;
  }
  function section(title,subtitle){
    const sec=make('section','collection');
    sec.append(make('h2','',title));
    if(subtitle)sec.append(make('p','caption',subtitle));
    feed.append(sec);return sec;
  }
  function shelfOf(sec,id,buttons){
    const rail=make('div','rack');
    rail.dataset.name=id;rail.append(...buttons);sec.append(rail);
    return rail;
  }
  function topArtists(){
    const leaders=roster.map(artistStats).filter(row=>row.ms>=1000)
      .sort((a,b)=>b.ms-a.ms||compare(a.p.name,b.p.name)).slice(0,8);
    if(leaders.length){
      const sec=section('Your top artists','By listening time · '+period);
      const cards=leaders.map(({p,ms})=>artistCard(p,listeningTime(ms),leaders.length===1));
      if(cards.length===1)sec.append(cards[0]);else shelfOf(sec,'artists',cards);
    }else{
      // Old resume points are useful shortcuts, never play-time estimates.
      const recent=[...new Set(historyList.filter(h=>h.at>0).map(h=>credits.get(index.get(h.id))?.[0]).filter(Boolean))].slice(0,8);
      if(recent.length===1)section('Recent artists').append(artistCard(recent[0],librarySize(recent[0]),true));
      else if(recent.length)shelfOf(section('Recent artists'),'artists',recent.map(p=>artistCard(p,countOf(p.songs.length,'song'))));
    }
  }
  function refreshProfile(){
    const scroll=feed.querySelector('.rack')?.scrollLeft||0;
    empty(feed);
    const p=profile,{heard,ms}=artistStats(p);
    function tracksIn(sec,set){
      set.forEach((t,i)=>sec.append(artistRow(t,()=>start(set,i,false))));
    }
    if(ms>=1000){
      const sec=section('Your top songs',period+' · '+listeningTime(ms)+' · '+heard.length+' of '+countOf(p.songs.length,'song')+' played');
      tracksIn(sec,heard.slice(0,3));
    }
    if(p.records.length){
      const sec=section('Albums');
      if(p.records.length===1)sec.append(albumCard(p.records[0],true));
      else shelfOf(sec,'records',p.records.map(a=>albumCard(a,false,true))).scrollLeft=scroll;
    }
    if(ms<1000&&p.records.length>1){
      const picks=p.records.slice(0,5).map(a=>rotate(a.list,byDay())[0]).filter(Boolean);
      if(picks.length>1)tracksIn(section('Today’s mix','One song per album'),picks);
    }
    const appearances=[...new Set(p.songs.map(t=>albums[t.g]))].filter(a=>!p.records.includes(a));
    if(appearances.length){
      const sec=section('Appears on');
      if(appearances.length===1)sec.append(albumCard(appearances[0],true));
      else shelfOf(sec,'records',appearances.map(a=>albumCard(a))).scrollLeft=scroll;
    }
    highlight();scheduleArt();
  }
  function artistRow(t,action){
    const info=albums[t.g].title;
    return trackRow(t,0,action,info===t.title?t.artist:info);
  }
  function artistSongs(){
    selectSongs(songFilter);
    const items=profile.songs.filter(t=>songFilter===0||(songFilter===1?liked.has(t.id):!listening.amount(t)));
    txt('label','Songs');txt('count',items.length);
    empty(list);
    for(let i=0;i<Math.min(cap,items.length);i++){
      const t=items[i];
      list.append(artistRow(t,()=>start(items,i,false)));
    }
    show('more',items.length>cap);
    $('more').onclick=()=>{cap+=48;artistSongs()};
    show('noresults',!items.length);
    txt('noresults',songFilter===1?'Tap the heart beside a song to find it here.':'You’ve played every song here in the last 3 months.');
    show('songPeriod',songFilter===2&&items.length>0);
    highlight();scheduleArt();
  }

  function discovery(){
    const scrolls=new Map([...feed.querySelectorAll('.rack')].map(e=>[e.dataset.name,e.scrollLeft]));
    empty(feed);
    const used=new Set();
    function rack(name,items,subtitle){
      const fresh=items.filter(a=>!used.has(a.g)).slice(0,8);
      if(!fresh.length)return;
      const sec=section(name,subtitle);
      if(fresh.length===1){
        used.add(fresh[0].g);sec.append(albumCard(fresh[0],true));return;
      }
      for(const a of fresh)used.add(a.g);
      shelfOf(sec,name,fresh.map(a=>albumCard(a)));
    }
    const recent=historyList.filter(h=>index.has(h.id));
    const first=recent.find(h=>h.at>=4 && h.id!==now?.id && (!h.end||h.at<h.end-5));
    if(first){
      const t=index.get(first.id);
      const sectionEl=section('Continue listening','Resume at '+format(first.at)+' · '+albums[t.g].title);
      sectionEl.append(trackRow(t,0,()=>startAlbum(t,first.at)));
      used.add(t.g);
    }
    topArtists();
    const arrived=albums.filter(a=>a.added>0 && a.added*1000<=Date.now() && a.added*1000>Date.now()-604800000)
      .sort((a,b)=>b.added-a.added);
    rack('Added this week',arrived);
    const likes=[...liked].map(id=>index.get(id)).filter(Boolean);
    const seed=likes[0]||index.get(recent[0]?.id), base=seed&&albums[seed.g];
    const daily=rotate(albums,byDay());
    if(base){
      const similar=daily.filter(a=>a!==base && ((a.genre && a.genre===base.genre) ||
        (a.artist && a.artist===base.artist)));
      rack('More like '+base.title,similar,likes.length?'From your likes':'From your listening history');
    }
    const short=daily.filter(a=>a.seconds>=60 && a.seconds<=1200);
    if(short.length)rack('Under 20 minutes',short,'A whole record in one break');
    rack('From your shelves',daily.filter(a=>a.g!==selected),total>3?'A daily selection from your library':'');
    const tracksForToday=rotate(tracks.filter(t=>t.duration && t.duration<=1200),byDay());
    if(tracksForToday.length>3){
      const picks=[];let duration=0;
      for(const t of tracksForToday){
        if(!picks.some(p=>p.g===t.g) && duration+t.duration<=1200){picks.push(t);duration+=t.duration}
        if(picks.length>=8)break;
      }
      if(picks.length>1){
        const sec=section('Today’s mix',length(duration)+' · One song per album');
        picks.forEach((t,i)=>sec.append(trackRow(t,0,()=>start(picks,i,false))));
      }
    }
    if(likes.length){
      const sec=section('Liked songs');
      likes.slice(0,3).forEach((t,i)=>sec.append(trackRow(t,0,()=>start(likes,i,false))));
    }
    if(!feed.children.length){
      const sec=section('All songs');
      tracks.slice(0,6).forEach(t=>sec.append(trackRow(t,0,()=>startAlbum(t))));
    }
    for(const rail of feed.querySelectorAll('.rack'))rail.scrollLeft=scrolls.get(rail.dataset.name)||0;
    const footer=make('p','summary',[total+(total===1?' album':' albums'),tracks.length+(tracks.length===1?' song':' songs')].join(' · '));
    feed.append(footer);
    if(viaPlayer && !usb && /iPhone|iPad|iPod/.test(navigator.userAgent) && !navigator.standalone && !matchMedia('(display-mode: standalone)').matches){
      const help=make('p','summary','In Safari, tap Share → Add to Home Screen to open SongFrog from its icon.');
      feed.append(help);
    }
    if(!viaPlayer && /^https?:$/.test(location.protocol)){
      const link=make('a','link','Install on HiBy');link.href='../install/';feed.append(link);
    }
    highlight();
  }
  let cap=48;
  let likeSource=0,albumFilter=0;
  const orderMenu=$('albumOrder'), savedOrder=read('albumOrder','artist');
  const orderName=v=>typeof v==='string'&&Object.hasOwn(orders,v)?v:'artist';
  orderMenu.value=orderName(savedOrder);
  function segments(id,change){
    const buttons=[...$(id).children];
    buttons.forEach((b,i)=>b.onclick=()=>{
      if(b.getAttribute('aria-pressed')==='true')return;
      change(i);
      if(id==='songFilters'){cap=8;artistSongs()}else resetList();
    });
    return selected=>buttons.forEach((b,i)=>aria(b,'pressed',i===selected));
  }
  const selectSongs=segments('songFilters',i=>songFilter=i);
  const selectSource=segments('likeFilters',i=>likeSource=i);
  const selectAlbums=segments('albumFilters',i=>albumFilter=i);
  function resetList(){cap=view==='catalog'?120:48;results();scrollTo(0,0)}
  orderMenu.onchange=()=>{save('albumOrder',orderMenu.value);resetList()};
  function catalogResults(){
    selectAlbums(albumFilter);
    const records=bySleeve.filter(a=>albumFilter===0||(albumFilter===1?
      a.list.some(t=>liked.has(t.id)):!heard.has(heardKey(a))));
    if(orderMenu.value!=='artist')records.sort(orders[orderMenu.value]);
    txt('orderLabel',orderMenu.selectedOptions[0].textContent);
    txt('resultCount',records.length+(records.length===1?' album':' albums'));
    empty(list);empty($('matches'));show('matches',!!records.length);
    for(const a of records.slice(0,cap)){
      const row=albumCard(a,true);row.dataset.group=a.g;
      if(now?.g===a.g)aria(row,'current',true);
      $('matches').append(row);
    }
    show('more',records.length>cap);
    $('more').onclick=()=>{cap+=120;results()};
    show('noresults',!records.length);
    txt('noresults',albumFilter===1?
      (syncing&&!remote?'Loading liked songs…':'Like a song to see its album here.'):'You’ve played every album in this library.');
  }
  function results(){
    show('likeFilters',view==='likes'&&viaPlayer);
    selectSource(likeSource);
    const catalog=view==='catalog', artist=view==='artist';
    show('songTools',artist);
    show('albumTools',catalog);
    aria(shelf,'label',catalog?'Album list':'Song list');
    if(artist){
      show('heading',true);search.hidden=true;document.querySelector('.tools').hidden=false;
      empty($('matches'));show('matches',false);
      artistSongs();return;
    }
    if(catalog){
      show('heading',false);search.hidden=true;document.querySelector('.tools').hidden=true;
      catalogResults();return;
    }
    const query=normalize(search.value.trim()).split(/\s+/);
    const matches=str=>{const s=normalize(str);return query.every(q=>s.includes(q))};
    const a=albums[selected], album=view==='album', seeking=view==='search';
    const items=album?a.list:view==='likes'?[...liked].map(id=>index.get(id)).filter(t=>t&&(!likeSource||(t.from&likeSource))):
      view==='queue'?queue:tracks.filter(t=>matches([t.artist,t.title,albums[t.g].artist,albums[t.g].title].join(' ')));
    const searching=seeking&&search.value.trim();
    const artists=searching?roster.filter(p=>matches(p.name))
      .sort((a,b)=>Number(normalize(b.name)===query.join(' '))-Number(normalize(a.name)===query.join(' '))||
        b.songs.length-a.songs.length||compare(a.name,b.name)).slice(0,3):[];
    const records=searching?albums.filter(a=>matches(a.artist+' '+a.title)).slice(0,5):[];
    empty($('matches'));show('matches',artists.length+records.length);
    for(const p of artists)$('matches').append(artistCard(p,'Artist · '+librarySize(p),true));
    for(const record of records)$('matches').append(albumCard(record,true));
    txt('label','Songs');txt('count',items.length);
    show('heading',album);search.hidden=!seeking;document.querySelector('.tools').hidden=!(album||seeking);
    const multiple=album && new Set(items.map(t=>t.d||1)).size>1;
    empty(list);
    for(let i=0;i<Math.min(cap,items.length);i++){
      const t=items[i];
      const number=album?(multiple?(t.d||1)+'.':'')+(t.n||i+1):0;
      list.append(trackRow(t,number,()=>{
        if(view==='queue')select(i);
        else if(album||seeking)startAlbum(t);
        else start(items,i,false);
      }));
    }
    highlight();
    show('more',items.length>cap);show('noresults',!items.length&&!artists.length&&!records.length);
    txt('noresults',view==='likes'?['Tap the heart beside a song to find it here.','Songs you marked as favorites in HiByOS appear here.','Rate a song 4 or 5 stars in CompásOS, then reopen SongFrog.'][likeSource]:'No matches. Try another song, album or artist.');
    $('more').onclick=()=>{cap+=48;results()};
  }
  search.oninput=()=>{cap=48;results()};
  const names={artist:'Artist',home:'SongFrog',catalog:'All albums',album:'Album',search:'Search',likes:'Liked songs',player:'Now playing',queue:'Play queue'};
  const stack=[];
  const remember=()=>({view,profile:profile?.id,songFilter,likeSource,albumFilter,sort:orderMenu.value,g:selected,y:scrollY,q:search.value,cap,rails:[...feed.querySelectorAll('.rack')].map(n=>[n.dataset.name,n.scrollLeft])});
  let depth=0;
  if('scrollRestoration' in history)history.scrollRestoration='manual';
  const routeId=Date.now();
  try{history.replaceState({routeId,depth},'')}catch{}
  function render(page,back=false){
    const was=view, hero=flow.querySelector('[aria-current] .jacket');
    const from=(was==='home'||was==='album') && selected===page.g ? hero?.getBoundingClientRect() : null;
    view=page.view;cap=page.cap||(view==='catalog'?120:view==='artist'?8:48);likeSource=page.likeSource||0;
    const artist=view==='artist';
    profile=artist?performers.get(page.profile):null;songFilter=page.songFilter||0;
    albumFilter=page.albumFilter||0;
    if(view==='catalog'&&page.sort)orderMenu.value=orderName(page.sort);
    if(view==='queue')cap=Math.max(cap,Math.ceil((cursor+1)/48)*48);
    const home=view==='home', album=view==='album', full=view==='player';
    const browsing=!home&&!album&&!full&&!artist;
    // Keep retry hints clear of the transport, including on short screens.
    const host=full?stage:document.body;
    if(feedback.parentNode!==host)host.append(feedback);
    document.body.className=[home?'front':album?'detail':artist?'artistView':full?'full':'browse',
      now&&!full?'docked':'',!audio.paused?'running':''].join(' ');
    document.querySelector('h1').hidden=!home;
    show('source',home&&!disconnected);show('retryLink',home&&disconnected);show('viewName',!home);txt('viewName',names[view]);show('return',!home);
    aria($('saved'),'expanded',view==='likes');aria(find,'expanded',view==='search');
    show('home',home||album||artist);show('deck',full);show('shelf',browsing||album||artist);show('feed',home||artist);
    for(const id of ['focusAlbum','flow','catalogBar'])show(id,!artist);
    show('profile',artist);
    aria($('home'),'label',artist?'Artist':'Albums');
    aria(feed,'label',artist?'Artist collections':'From your library');
    txt('playLabel',artist?(profile.songs.length===1?'Play song':'Play all '+profile.songs.length+' songs'):'Play album');
    aria($('mix'),'label',artist?'Shuffle songs':'Shuffle album');
    show('mini',now&&!full); show('facts',album);
    flow.inert=album;flow.tabIndex=home?0:-1;
    finger=null;
    jump(positionOf[page.g??selected]);
    $('mix').disabled=(artist?profile.songs:albums[selected].list).length<2;
    empty($('portrait'));
    if(artist){
      $('portrait').append(portrait(profile));
      txt('performer',profile.name);txt('artistFacts',librarySize(profile));
      refreshProfile();
    }else if(home)discovery();
    else empty(feed);
    if(page.rails){
      const saved=new Map(page.rails);
      for(const n of feed.querySelectorAll('.rack'))n.scrollLeft=saved.get(n.dataset.name)||0;
    }
    if(browsing||album||artist){
      search.value=page.q||'';results();
      if(view==='search'&&!back)search.focus({preventScroll:true});
    }else{empty(list);empty($('matches'))}
    if(!motion.matches){
      const node=full?deck:home||artist?$('home'):shelf;
      node.animate?.([{opacity:.4,transform:'translateY('+(back?-7:10)+'px)'},{opacity:1,transform:'none'}],
        {duration:230,easing:'cubic-bezier(.18,.78,.24,1)'});
    }
    scene.refresh();scheduleArt();offerCover();
    scrollTo(0,page.y||0);
    if(!motion.matches && from && ((home && was==='album') || (album && was==='home')) && from.top>-30){
      const jacket=flow.querySelector('[aria-current] .jacket'), to=jacket.getBoundingClientRect();
      jacket.animate?.([{transform:'translateY('+(from.top+from.height/2-to.top-to.height/2)+'px) scale('+(from.width/to.width)+')'},
        {transform:'none'}],{duration:315,easing:'cubic-bezier(.2,.72,.13,1)'});
    }
    if(view==='queue'&&!back)list.querySelector('[aria-current]')?.scrollIntoView({block:'center'});
  }
  function go(viewName,g,artistId){
    if(view===viewName)return;
    stack[depth]=remember();
    stack.length=++depth+1;
    const next={view:viewName,g:g??selected,profile:artistId};
    stack[depth]=next;
    try{history.pushState({routeId,depth},'')}catch{}
    render(next);
  }
  function openAlbum(g){go('album',g)}
  function back(){if(depth>0)history.back()}
  window.addEventListener('popstate',e=>{
    if(e.state?.routeId!==routeId||!stack[e.state.depth])return;
    stack[depth]=remember();
    depth=e.state.depth;render(stack[depth],true);
  });
  $('return').onclick=back;
  $('allAlbums').onclick=()=>go('catalog');
  $('saved').onclick=()=>view==='likes'?back():go('likes');
  find.onclick=()=>view==='search'?search.focus():go('search');
  $('expand').onclick=()=>go('player');
  $('queue').onclick=()=>go('queue');
  function mode(){
    sleeve.hidden=showCover;show('artwork',showCover);
    aria($('flip'),'pressed',showCover);
    $('flip').querySelector('span').textContent=showCover?'Show pond':'Album cover';
    scene.refresh();
  }
  $('flip').onclick=()=>{showCover=!showCover; save('cover',showCover);mode()};
  const formats=$('transport'), aptx=window.SongFrogAptx;
  const available=t=>!!(viaPlayer&&aptx?.supported&&t.aptx);
  let preferAptx=read('transport',aptx?.supported?'aptx':'aac')==='aptx',usingAptx=false,transport=null;
  formats.onchange=()=>{
    if(!now||!available(now))return;
    preferAptx=formats.value==='aptx';
    save('transport',formats.value);
    select(cursor,playTime,true,!userPaused&&!dormant&&!completed,dormant);
  };
  let direct=false, programEnd=0, userPaused=false, completed=false, tailTimer=0;
  const pageId=Array.from(crypto.getRandomValues(new Uint8Array(8)),x=>x.toString(16).padStart(2,'0')).join('');
  let serial=0, retrying=false, firstAudio=true, checkAt=Infinity, underrun=null;
  const playId=()=>pageId+'.'+serial;
  const currentSource=()=>!audio.currentSrc||audio.currentSrc===audio.src;
  const running=()=>!failed&&!completed&&!audio.paused&&!audio.ended;
  const duration=()=>stream?now?.duration:(Number.isFinite(audio.duration)?audio.duration:now?.duration)||0;
  function rememberProgress(force=false){
    if(!now||failed||(!force && Math.abs(playTime-savedTime)<5))return;
    savedTime=playTime;
    historyList=[{id:now.id,at:playTime,end:duration()},...historyList.filter(r=>r.id!==now.id)].slice(0,24);
    save('recent',historyList);
  }
  function controls(){
    const on=running()||canResume();
    document.body.classList.toggle('running',on);
    for(const button of [play,$('quickPlay')]){
      aria(button,'label',on?'Pause':'Play');
      button.querySelector('use').setAttribute('href',on?'#bars':'#triangle');
      button.disabled=!now;
    }
    $('prev').disabled=!now;
    $('next').disabled=$('quickNext').disabled=cursor>=queue.length-1;
    if(session)try{session.playbackState=on?'playing':'paused'}catch{}
    if(!on)scene.playing(false);
  }
  function mediaInfo(t){
    if(!session||!window.MediaMetadata)return;
    const album=albums[t.g],url=cache.get(t.g)||(!album.art||absent.has(t.g)?fallback[t.g%fallback.length]:'');
    try{
      session.metadata=new MediaMetadata({title:t.title,artist:t.artist||album.artist,album:album.title,
        artwork:url?[{src:url}]:[]});
    }catch{}
  }
  function currentSong(t,i,start){
    const album=albums[t.g];
    cursor=i;now=t;offset=start;playTime=savedTime=0;
    txt('shortTitle',t.title);txt('title',t.title);
    txt('shortArtist',t.artist||album.artist||album.title);
    byline(t,album);
    const aacInfo = 'AAC · '+(t.hz/1000)+' kHz'+(t.kbps?' · '+t.kbps+' kbps':'');
    formats.hidden=!(stream&&available(t)&&audio.canPlayType('application/vnd.apple.mpegurl'));
    formats.value=usingAptx?'aptx':'aac';
    formats.options[1].textContent='AAC · '+t.kbps+' kbps';
    txt('codec',usingAptx?'aptX · 48 kHz · 384 kbps':stream?aacInfo:t.url.startsWith('data:')?(t.url.startsWith('data:audio/mp4')?'M4A':'MP3'):t.url.split('.').pop().toUpperCase());
    scene.track(t.g);
    for(const id of ['smallArt','artwork'])cover($(id),t.g);
    for(const id of ['quickLike','star'])heart($(id),t);
    mediaInfo(t);offerCover();
    highlight(); controls(); scheduleArt();
    if(view!=='player'){show('mini',true); document.body.classList.add('docked')}
    if(view==='catalog'){
      for(const b of $('matches').children){
        if(+b.dataset.group===t.g)aria(b,'current',true);else b.removeAttribute('aria-current');
      }
    }
  }
  function tick(){
    if(!now||!audio.readyState||failed||!currentSource())return;
    listening.sample();
    const at=audio.currentTime;
    if(usingAptx&&retrying&&at>30)retrying=false;
    if(usingAptx&&running()&&!audio.seeking&&at>=checkAt){
      checkAt=at+120;
      aptx.report(audio,'playing');
    }
    // A short wait may clear between media events. Resume the pond as
    // soon as the clock really advances, even without another playing.
    if(underrun!==null&&running()&&!audio.seeking&&audio.readyState>=3&&at>underrun+.04){
      recoveredAudio();listening.begin();ready();scene.playing(true);
    }
    if(stream && chapters.length>1){
      let current=chapters[0];
      for(const part of chapters){if(at+.00001>=part.start)current=part;else break}
      if(current.i!==cursor){
        listening.flush();playTime=duration();rememberProgress(true);
        currentSong(queue[current.i],current.i,current.start);
      }
    }
    const end=duration();
    playTime=clip(at-offset,0,end);
    if(!scrubbing){
      seek.max=end||1;seek.value=playTime;seek.disabled=!end;
      txt('elapsed',format(playTime)); txt('length',format(end||NaN));
      aria(seek,'valuetext',format(playTime)+' of '+format(end||NaN));
      const percent=end?playTime/end:0;
      for(const id of ['played','progress'])$(id).style.transform='scaleX('+percent+')';
      scene.progress(percent);
      let loaded=0;
      for(let i=0;i<audio.buffered.length;i++)if(audio.buffered.start(i)<=at+.2 && audio.buffered.end(i)>at)
        loaded=clip((audio.buffered.end(i)-offset)/(end||1),0,1);
      $('download').style.transform='scaleX('+loaded+')';
      if(session?.setPositionState && end)try{session.setPositionState({duration:end,position:playTime,playbackRate:1})}catch{}
    }
    rememberProgress();
    checkTail();
  }
  // Some progressive streams reach EOF without an ended event. Only
  // inspect a short tail of the entire program, never a chapter boundary.
  function checkTail(){
    if(!direct||tailTimer||!running()||audio.seeking||scrubbing||programEnd-audio.currentTime>1)return;
    const ticket=request, at=audio.currentTime;
    tailTimer=setTimeout(()=>{
      tailTimer=0;
      if(ticket!==request||!running()||audio.seeking||scrubbing)return;
      if(audio.currentTime>=programEnd-.09 && audio.currentTime===at)finish();
      else if(audio.currentTime>at)checkTail();
    },Math.max(220,(programEnd-at)*1000+100));
  }
  // Notify the display only when the phone has started playing. Opening
  // the page or preloading a playlist should never hide the pairing code.
  // One volatile ID per window. A paused second tab cannot mark a
  // background player idle. No periodic requests during playback.
  const windowID=Math.random().toString(36).slice(2);
  let announced=false, desired=false, sending=false, attempts=0, lastBrowse=-Infinity;
  function signalPlayer(state,signal){
    return fetch('listening',{method:'POST',headers:{'X-SongFrog':'1',
      'X-SongFrog-Window':windowID,'X-SongFrog-State':state},signal,keepalive:true});
  }
  async function notifyPlayer(on=running()){
    if(!viaPlayer||usb)return;
    if(desired!==on){desired=on;attempts=0}
    if(announced===desired||sending||attempts>=3)return;
    sending=true;attempts++;
    const stop=new AbortController(),timer=setTimeout(()=>stop.abort(),3500);
    try{
      const r=await signalPlayer(on?'':'paused',stop.signal);
      if(r.ok)announced=on;
    }catch{}finally{
      clearTimeout(timer);sending=false;
      // A lost response may still have reached HiBy. Send the current
      // state after a change even if the earlier request timed out.
      if(desired!==on){announced=on;notifyPlayer(desired)}
      else if(announced!==desired&&attempts<3)setTimeout(()=>notifyPlayer(desired),1000);
    }
  }
  function browsing(){
    if(!viaPlayer||usb||running()||document.hidden||performance.now()-lastBrowse<60000)return;
    lastBrowse=performance.now();
    signalPlayer('browse').catch(()=>{});
  }
  document.addEventListener('pointerdown',browsing,{passive:true});
  document.addEventListener('keydown',browsing);
  function loading(){
    clearTimeout(waiting);
    scene.playing(false);
    waiting=setTimeout(()=>{if(running())txt('status',viaPlayer?'Buffering from HiBy…':'Loading…')},600);
    if(watchdog||!running())return;
    const ticket=request, before=audio.currentTime;
    const ahead=()=>audio.buffered.length?audio.buffered.end(audio.buffered.length-1):0;
    let since=performance.now(), initial=ahead(), sent=0;
    const watch=watchdog={timer:0,probe:null};
    const active=()=>watchdog===watch&&ticket===request&&running();
    const later=()=>{watch.timer=setTimeout(check,stream?4500:12500)};
    async function check(){
      if(!active())return;
      if(audio.currentTime>before+.05){ready();return}
      if(document.hidden){since=performance.now();later();return}
      // WebKit can report no buffered ranges even while it is fetching
      // several segments. Check writes for just this selection, and only
      // while waiting. An empty progress event cannot keep a dead link alive.
      if(stream && ahead()<=initial+.1){
        const c=watch.probe=new AbortController(), deadline=setTimeout(()=>c.abort(),2700);
        try{
          const r=await fetch('stream/progress?play='+playId(),{cache:'no-store',signal:c.signal});
          const n=r.ok?Number(await r.text()):0;
          if(n>sent){sent=n;since=performance.now()}
        }catch{}finally{clearTimeout(deadline);watch.probe=null}
      }
      if(!active())return;
      if(audio.currentTime>before+.05){ready();return}
      if(document.hidden||ahead()>initial+.1){initial=ahead();since=performance.now()}
      if(performance.now()-since<12490){later();return}
      recover('stalled');
    }
    later();
  }
  function ready(){
    clearTimeout(waiting);
    if(watchdog){clearTimeout(watchdog.timer);watchdog.probe?.abort();watchdog=null}
    if(!failed)txt('status','');
  }
  // WebKit may not expose any buffered ranges during HLS startup. For a
  // direct seek, fall back once to the ordinary playlist on unsupported
  // audio or a real stall. The next selection invalidates the old request.
  function recover(reason='media'){
    if(!now||failed||completed||dormant)return;
    if(usingAptx){
      // Transport retries retain the buffer. Rebuild a broken renderer
      // once at the actual playback clock, never switch the user's codec.
      aptx.report(audio,reason);
      if(retrying || ['network','timeout','short','http','header','decoder'].includes(reason)){
        aptx.report(audio,'stopped');failure(reason);return;
      }
      if(currentSource()&&audio.readyState&&!audio.ended)tick();
      aptx.report(audio,'retry');
      select(cursor,playTime,true,!userPaused,false,false,true);
      return;
    }
    if(userPaused)return;
    if(direct){
      select(cursor,playTime,true,true,false,true);
      return;
    }
    failure(reason);
  }
  function failure(reason){
    if(!now||failed)return;
    rememberProgress(true);
    failed=true;transport?.close();ready();audio.pause();scene.playing(false);controls();
    show('toast',false);
    txt('status','Can’t play this song. Tap Play to retry.');
    if(viaPlayer&&window.library.revision){
      if(!userPaused&&!dormant&&!completed){
        // The phone may have recovered while the last buffered audio was
        // playing, or while iOS suspended the page. Retry a broken stream
        // once even if the revision endpoint is already reachable.
        const transportFailure=!retrying&&['network','timeout','short','stalled'].includes(reason);
        cancelResume();
        resumeRequest={ticket:request,until:Date.now()+60000,transportFailure};
        resumeTimer=setTimeout(()=>{
          cancelResume();controls();
          if(failed)txt('status',disconnected?'Waiting for HiBy…':'Tap Play to continue.');
        },60000);
        controls();
        txt('status','Checking for HiBy…');
      }
      if(document.hidden)return;
      checkLibrary(true);
    }
  }
  function run(){
    const ticket=request;
    userPaused=false;failed=false;ready();
    // Keep the system audio session tied to the same media element.
    // Hidden pages stop drawing and fetching art, never the audio itself.
    try{if(navigator.audioSession)navigator.audioSession.type='playback'}catch{}
    const pending=audio.play();loading();
    pending.catch(e=>{
      if(ticket!==request || e.name==='AbortError')return;
      if(e.name==='NotAllowedError'){ready();notice('Tap Play to continue.');controls()}
      else recover('play');
    });
  }
  function inBuffer(time,reserve=6){
    if(time<0||!audio.readyState||failed)return false;
    const ranges=audio.buffered;
    for(let j=0;j<ranges.length;j++){
      // A jump to the last few frames of a downloaded segment would
      // play briefly, then stall. Use the direct seek route in that case.
      const end=ranges.end(j);
      if(time>=ranges.start(j)&&time<end&&
          (end-time>=reserve || (Number.isFinite(audio.duration)&&end>=audio.duration-.08)))return true;
    }
    return false;
  }
  // A multi-album queue can use the same continuous stream when all
  // following joined tracks are actually present in that order.
  function albumRun(i){
    const first=queue[i], list=albums[first.g].list;
    if(!first.join)return false;
    for(let n=list.indexOf(first);list[n]?.join;n++)if(queue[++i]!==list[n+1])return false;
    return true;
  }
  function select(i,at=0,force=false,autoplay=true,restore=false,playlistOnly=false,retry=false){
    if(!queue[i])return;
    listening.pause();rememberProgress(true);
    const t=queue[i], match=t.url.match(/^media\/(\d+)\.flac$/);
    const chapter=!force&&chapters.find(c=>c.i===i && c.t===t);
    if(chapter && inBuffer(chapter.start+at)){
      audio.currentTime=chapter.start+at;
      currentSong(t,i,chapter.start); tick();run();return;
    }
    const seekStart=!!stream && t===now;
    cancelResume();
    ++request;++serial;retrying=retry;firstAudio=true;checkAt=60;underrun=null;
    transport?.close();transport=null;
    usingAptx=!!(match && t.aac && available(t) && preferAptx && !playlistOnly);
    failed=false; scrubbing=false;chapters=[];stream='';dormant=restore;
    clearTimeout(tailTimer);tailTimer=0;
    direct=false;programEnd=0;userPaused=!autoplay;completed=false;
    levels.clear();nextPoll=0;lastFrame=-1;accent=0;
    let trim=0;
    if(viaPlayer && match && t.aac && (usingAptx||(!preferAptx && audio.canPlayType('application/vnd.apple.mpegurl')))){
      // A seek outside the buffer starts a new timeline. The phone can
      // request segment zero immediately, even on a slow Bluetooth link.
      const frame=clip(Math.floor(at*t.hz/1024),0,Math.max(0,Math.ceil(t.duration*t.hz/1024)-1));
      // AAC starts at a frame boundary. The phone can trim aptX to
      // the requested sample, including when another seek is pending.
      const base=frame*1024/t.hz;
      if(usingAptx)trim=Math.max(0,Math.round((at-base)*48000));
      else at=base;
      const continuous=ordered||albumRun(i);
      stream='stream/'+match[1]+'/'+(continuous?'':'one/')+(frame?'at/'+frame+'/':'');
      let start=-at;
      for(let n=i;n<queue.length&&n<i+128;n++){
        const part=queue[n];
        chapters.push({start,i:n,t:part});
        start+=part.duration;
        if(!part.join||!continuous)break;
      }
      programEnd=start;
      // Preserve the short, finite HLS tail. The same media element,
      // source-clock chapter offsets and listening counters serve both.
      direct=!usingAptx&&!playlistOnly&&(seekStart||frame>0)&&start>=6&&!!audio.canPlayType('audio/aac');
    }
    audio.pause();ready();
    resumeAt=stream?0:at;
    currentSong(t,i,stream?-at:0);
    playTime=savedTime=at;
    txt('elapsed',format(at));txt('length',format(t.duration||NaN));
    seek.disabled=!stream||!t.duration;seek.max=t.duration||1;seek.value=at;
    aria(seek,'valuetext',format(at)+' of '+format(t.duration||NaN));
    const percent=t.duration?at/t.duration:0;
    for(const id of ['progress','played'])$(id).style.transform='scaleX('+percent+')';
    scene.progress(percent);
    $('download').style.transform='scaleX(0)';
    if(restore)return;
    audio.preload=autoplay?'auto':'metadata';
    // A return to zero has no /at/ frame, but it is still a seek.
    const path=direct?'play.aac':'index.m3u8';
    const options='?play='+playId()+(seekStart&&at===0?'&seek=1':'');
    if(usingAptx){
      const ticket=request;
      let first=true;
      const path=()=>{
        if(!first)++serial;
        first=false;
        return stream+'play.aptx?play='+playId();
      };
      try{transport=aptx.open(audio,path,trim,reason=>{if(request===ticket)recover(reason)})}
      catch{recover('open');return}
    }else{
      audio.disableRemotePlayback=false;
      audio.removeAttribute('disableremoteplayback');
      audio.src=stream?stream+path+options:t.url+(match&&!usb?'?listen=1':'');
    }
    if(autoplay)run();else{audio.load();controls();rememberProgress(true)}
  }
  function start(items,i,album,at=0){
    if(viaPlayer)save('queue',album?null:items.map(t=>t.id));
    queue=items;ordered=album;select(i,at,true);
  }
  function startAlbum(t,at=0){
    const items=albums[t.g].list;
    start(items,items.indexOf(t),true,at);
  }
  function pausePlayback(){
    userPaused=true;cancelResume();ready();audio.pause();controls();
    if(failed&&disconnected)txt('status','Waiting for HiBy…');
  }
  function toggle(){
    if(!now)return;
    if(canResume())return pausePlayback();
    if(dormant||failed||completed||audio.ended||audio.error)
      return select(cursor,completed||(audio.ended&&!failed)?0:playTime,true);
    if(running())pausePlayback();else run();
  }
  function next(){if(cursor+1<queue.length)select(cursor+1)}
  function prev(){
    if(playTime>3||!cursor)seekTime(0);
    else select(cursor-1);
  }
  function seekTime(value){
    scrubbing=false;
    if(!now || !Number.isFinite(value))return;
    const target=clip(value,0,Math.max(0,duration()-.05));
    if(failed){select(cursor,target,true,canResume());return}
    if(dormant||completed){select(cursor,target,true,false);return}
    if(stream&&!inBuffer(offset+target)){
      select(cursor,target,true,!userPaused&&!failed);return;
    }
    if(!audio.readyState){resumeAt=value;return}
    listening.sample(true);
    audio.currentTime=offset+target;
    tick();
  }
  seek.oninput=()=>{
    scrubbing=true;
    txt('elapsed',format(+seek.value));$('progress').style.transform='scaleX('+(seek.value/seek.max)+')';
  };
  seek.onchange=()=>seekTime(+seek.value);
  seek.onpointercancel=()=>{scrubbing=false;tick()};
  seek.onblur=()=>{if(scrubbing)seekTime(+seek.value)};
  $('albumPlay').onclick=()=>profile?start(profile.songs,0,false):startAlbum(albums[selected].list[0]);
  $('mix').onclick=()=>{
    const items=[...(profile?profile.songs:albums[selected].list)];
    for(let i=items.length-1;i>0;--i){
      const j=Math.floor(Math.random()*(i+1));
      [items[i],items[j]]=[items[j],items[i]];
    }
    start(items,0,false);
  };
  play.onclick=$('quickPlay').onclick=toggle;
  $('prev').onclick=prev;$('next').onclick=$('quickNext').onclick=next;
  audio.onloadedmetadata=()=>{
    if(!currentSource())return;
    if(resumeAt>0){const n=resumeAt;resumeAt=0;seekTime(n)}
    tick();controls();
  };
  function recoveredAudio(){
    if(underrun!==null)aptx.report(audio,'resumed');
    underrun=null;
  }
  audio.onplaying=()=>{
    if(!currentSource()||!running())return;
    if(userPaused){audio.pause();return}
    if(disconnected)checkLibrary();
    if(usingAptx&&firstAudio){firstAudio=false;aptx.report(audio,'playing')}
    recoveredAudio();
    listening.begin();markHeard();ready();scene.playing(true);controls();tick();offerCover();notifyPlayer();
  };
  audio.onplay=controls;
  audio.onpause=()=>{if(audio.paused){notifyPlayer(false);underrun=null;listening.pause();ready();controls();scheduleArt();rememberProgress(true)}};
  audio.ontimeupdate=tick;
  audio.onprogress=()=>{
    if(!currentSource())return;
    tick();
    if(artDeferred && inBuffer(audio.currentTime,3))scheduleArt();
  };
  audio.onseeked=()=>{listening.begin();tick();if(running()&&audio.readyState>=3){ready();scene.playing(true)}};
  audio.onwaiting=()=>{
    if(!currentSource())return;
    listening.sample(true);
    if(!running())return;
    if(usingAptx&&!firstAudio&&!audio.seeking&&underrun===null){
      underrun=audio.currentTime;
      aptx.report(audio,'waiting');
    }
    loading();
  };
  audio.onerror=()=>{if(audio.error&&currentSource())recover()};
  audio.onstalled=()=>{if(direct&&currentSource()&&running()&&audio.readyState<3)loading()};
  audio.onended=()=>{
    if(!currentSource()||!audio.ended||failed||completed||userPaused)return;
    if((usingAptx||direct)&&audio.currentTime<programEnd-.12){recover('early');return}
    finish();
  };
  function finish(){
    completed=true;
    listening.pause();ready();audio.pause();tick();controls();
    if(cursor<queue.length-1)next();
    else {notifyPlayer(false);rememberProgress(true);notice('End of queue')}
  }
  if(session){
    const actions={play:()=>{if(!running()&&!canResume())toggle()},pause:pausePlayback,
      previoustrack:prev,nexttrack:next,seekto:e=>seekTime(e.seekTime),
      seekbackward:e=>seekTime(playTime-(e.seekOffset||10)),seekforward:e=>seekTime(playTime+(e.seekOffset||10))};
    for(const [name,action] of Object.entries(actions))try{session.setActionHandler(name,action)}catch{}
  }
  document.addEventListener('keydown',e=>{
    if(e.target instanceof HTMLInputElement||e.target instanceof HTMLSelectElement||e.altKey||e.ctrlKey||e.metaKey)return;
    if($('coverPicker').open)return;
    if($('linkHelp')?.open)return;
    if(e.key==='Escape'&&view!=='home')back();
    if(e.code==='Space'&&e.target===document.body&&now){e.preventDefault();toggle()}
  });
  // Only a response from this private library proves a working link.
  // The phone can have mobile internet throughout a Bluetooth outage.
  const link=window.SongFrogLink;
  function showLink(offline){
    if(!offline)link?.close();
    if(offline){cancelBattery();if(!usb)showBattery(null)}
    const reconnect=disconnected&&!offline;
    disconnected=offline;
    if(reconnect)readBattery();
    $('source').classList.toggle('live',!offline);
    show('source',view==='home'&&!offline);
    show('retryLink',view==='home'&&offline);
  }
  function stopProbe(){
    clearTimeout(nextProbe);nextProbe=0;
    probe?.abort();probe=null;
  }
  async function checkLibrary(force=false,guide=false){
    if(!viaPlayer||!window.library.revision||document.hidden||probe)return;
    if(!force&&!disconnected&&Date.now()-refreshedAt<1500)return;
    clearTimeout(nextProbe);nextProbe=0;
    refreshedAt=Date.now();
    const stop=probe=new AbortController(), timer=setTimeout(()=>stop.abort(),4000);
    let revision;
    try{
      const r=await fetch('revision',{cache:'no-store',signal:stop.signal,redirect:'error'});
      if(!r.ok)throw Error();
      revision=await r.text();
      if(!/^[0-9a-f]{24}$/.test(revision))throw Error();
    }catch{
      if(probe!==stop||document.hidden)return;
      if(!disconnected&&!failed&&view!=='home')notice('Waiting for HiBy…');
      showLink(true);
      if(guide&&view==='home'&&!running()&&!$('coverPicker').open)link?.show();
      if(failed){show('toast',false);txt('status',canResume()?'Waiting for HiBy… Tap Pause to stop.':'Waiting for HiBy…')}
      controls();
      nextProbe=setTimeout(()=>checkLibrary(true),link?.retryDelay(delay)??delay);
      delay=Math.min(10000,delay*2);
      return;
    }finally{
      clearTimeout(timer);
      if(probe===stop)probe=null;
    }
    if(document.hidden||stop.signal.aborted)return;
    const returned=disconnected, resume=canResume()&&(returned||resumeRequest.transportFailure);
    showLink(false);delay=1000;cancelResume();
    if(revision!==window.library.revision){
      if(running()){notice('Update ready. Pause to refresh.');refreshOnPause=true}
      else{rememberProgress(true);location.reload()}
      return;
    }
    if(!returned&&!resume&&failed)txt('status','Can’t play this song. Tap Play to retry.');
    if(returned||resume){
      announced=false;attempts=0;
      if(resume)select(cursor,playTime,true,true,false,false,true);
      else if(failed)txt('status','HiBy connected. Tap Play to continue.');
      if(running())notifyPlayer();
      retryAt.clear();scheduleArt();listening.flush();listening.load();syncLikes();
      if(!resume)notice('HiBy connected.');else show('toast',false);
    }
    controls();
  }
  const recheck=()=>{stopProbe();return checkLibrary(true)};
  link?.setRetry(recheck);
  $('retryLink').onclick=()=>{
    if(link)link.show();else notice('Checking for HiBy…');
    recheck();
  };
  window.addEventListener('online',()=>checkLibrary(true));
  window.addEventListener('offline',()=>checkLibrary(true));
  window.addEventListener('focus',()=>{if(disconnected)checkLibrary(true)});
  let refreshOnPause=false;
  audio.addEventListener('pause',()=>{
    if(refreshOnPause&&audio.paused&&!document.hidden){rememberProgress(true);location.reload()}
  });
  document.addEventListener('visibilitychange',()=>{
    if(usingAptx&&running()){
      if(document.hidden)checkAt=audio.currentTime+55;
      aptx.report(audio,document.hidden?'hidden':'visible');
    }
    if(document.hidden){cancelBattery();stopProbe();listening.sample();listening.flush();rememberProgress(true)}
    else{readBattery();tick();listening.load();scheduleArt();offerCover();if(view==='home')discovery();checkLibrary(true,true)}
  });
  window.addEventListener('pageshow',e=>{if(e.persisted){readBattery();checkLibrary(false,true)}});
  window.addEventListener('pagehide',event=>{cancelBattery();if(!event.persisted||!running())notifyPlayer(false);stopProbe();listening.sample();listening.flush();rememberProgress(true)});
  function launch(){
    mode();render({view:'home',g:albumAt(position)});
    revealLibrary();
    if(viaPlayer){
      // Recover the transport and queue after iOS discards the web view.
      // Wait for a tap before fetching audio or taking over the headphones.
      const t=resume&&index.get(resume.id);
      if(t&&Number.isFinite(resume.at)&&resume.at>0&&(!resume.end||resume.at<resume.end-.1)){
        const last=read('queue',null), saved=Array.isArray(last)?last.map(id=>index.get(id)).filter(Boolean):[];
        ordered=!saved.includes(t);
        queue=ordered?albums[t.g].list:saved;
        select(queue.indexOf(t),resume.at,true,false,true);
      }
      listening.load();syncLikes();readBattery();
    }
  }

  // The computer keeps one local URL for discovery. A new card gets a fresh
  // media namespace, so a request from the old tab cannot target it.
  function connectUSB(){
    const button=make('button','live',source);
    button.id='source';
    button.title=usb==='adb'?'Disconnect HiBy (ADB)':'Disconnect HiBy (USB Storage)';
    aria(button,'label',button.title);
    $('source').replaceWith(button);
    document.title='SongFrog USB';
    let usbTab;
    function keepTab(){try{usbTab?.close();usbTab=new EventSource('../tab')}catch{}}
    keepTab();
    window.addEventListener('pagehide',()=>usbTab?.close());
    window.addEventListener('pageshow',e=>{if(e.persisted)keepTab()});
    const dialog=$('linkHelp'),close=$('linkClose'),confirm=$('linkCheck');
    const message=make('p','usbMessage');
    $('linkSteps').replaceWith(message);message.id='linkSteps';
    dialog.querySelector('details').hidden=true;
    dialog.classList.add('usb');
    confirm.replaceChildren();
    close.hidden=false;
    close.onclick=()=>dialog.close();
    dialog.onclose=()=>{leave.hidden=true};
    try{Pond.render($('linkPond'),0,0,false,0,0)}catch{$('linkPond').hidden=true}
    const leave=make('button','link','Disconnect without saving');
    leave.hidden=true;confirm.after(leave);
    let ending=false,polling=false,misses=0,canReopen=false;
    const wait=ms=>new Promise(done=>setTimeout(done,ms));
    function prompt(title,hint,label){
      txt('linkTitle',title);message.textContent=hint;confirm.textContent=label;
      if(!dialog.open)dialog.showModal();
      $('linkTitle').focus();
    }
    function closed(){
      pausePlayback();leave.hidden=true;
      usbTab?.close();
      prompt('Can’t reach SongFrog USB','Reopen SongFrog USB on this computer.',canReopen?'Open SongFrog USB':'Close');
      button.onclick=closed;
      confirm.onclick=()=>{if(canReopen)location.href='songfrog-usb://open';else dialog.close()};
    }
    button.onclick=()=>prompt('Disconnect HiBy?',usb==='adb'?
      'Playback will stop on this computer. Leave the cable connected until SongFrog finishes.':
      'Playback will stop on this computer. Eject the drive after SongFrog disconnects.','Disconnect');
    dialog.oncancel=e=>{if(ending)e.preventDefault()};
    confirm.onclick=()=>finish(false);
    leave.onclick=()=>finish(true);
    async function finish(discard){
      if(ending)return;
      leave.hidden=true;
      ending=true;confirm.disabled=close.disabled=true;
      pausePlayback();rememberProgress(true);listening.pause();
      confirm.textContent='Disconnecting…';
      try{
        const deadline=Date.now()+5500;
        while(!discard&&(syncing||!listening.idle())&&Date.now()<deadline)await wait(90);
        if(!discard&&(syncing||!listening.idle())){
          message.textContent='Some changes haven’t been saved. Check your card and try again.';
          leave.hidden=false;
          listening.flush();return;
        }
        const r=await fetch('disconnect',{method:'POST',headers:{'X-SongFrog':'1'}});
        if(!r.ok)throw Error();
        location.replace('../');
      }catch{message.textContent='Check the cable and try again.'}
      finally{confirm.disabled=close.disabled=ending=false;confirm.textContent=leave.hidden?'Disconnect':'Try again'}
    }
    const path=location.pathname.split('/').filter(Boolean).pop()+'/';
    async function poll(){
      if(polling||ending||document.hidden)return;
      polling=true;
      const ctl=new AbortController(),timeout=setTimeout(()=>ctl.abort(),3500);
      try{
        const r=await fetch('../usb.json',{cache:'no-store',redirect:'error',signal:ctl.signal});
        if(!r.ok)throw Error();
        const state=await r.json();
        canReopen=state.platform==='darwin';
        misses=0;
        if(state.path!==path&&!ending){
          pausePlayback();rememberProgress(true);location.replace('../#unplugged');
        }
      }catch{if(++misses===2&&!ending)closed()}
      finally{clearTimeout(timeout);polling=false}
    }
    setInterval(poll,2200);
    document.addEventListener('visibilitychange',poll);
    window.addEventListener('pageshow',poll);
    if(readOnly)notice('Card is read-only. Likes and listening time won’t be saved.');
  }
  if(usb)connectUSB();
  if(viaPlayer)Promise.race([warmArt(),new Promise(done=>setTimeout(done,280))]).then(launch,launch);
  else launch();
})();
