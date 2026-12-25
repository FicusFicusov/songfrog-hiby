// This document may outlive both a radio session and a software update.
// Only the app UI is cached. A library check is never a Bluetooth pairing request.
window.SongFrogLink=(()=>{
  'use strict';
  const build='SONGFROG_UI_REVISION', key='songfrog.device.playerName';
  const el=id=>document.getElementById(id);
  const help=el('linkHelp'), button=el('linkCheck'), label=button.querySelector('span');
  const details=help.querySelector('details');
  // Keep the Control Center shortcut where it exists. Other devices may
  // expose Bluetooth networking in their own list of paired devices.
  if(!/iPhone|iPad|iPod/.test(navigator.userAgent)){
    const step=el('linkSteps').lastElementChild;
    const device=step.querySelector('[data-device]');
    step.replaceChildren('Open Bluetooth settings on this device and select ',device,'.');
    details.querySelector('summary').textContent='Connected but still waiting?';
    details.querySelector('p').textContent='If your device offers a Bluetooth network connection, join your player’s network. Pairing alone won’t open your library.';
  }
  const fallback=el('startup').querySelector('a');
  let launch, retry, current, timer, explain, name='', drawn=false, loading=false;
  let fastUntil=0;
  try{name=localStorage.getItem(key)||''}catch{}

  function rememberName(value){
    if(!value)return;
    try{
      name=decodeURIComponent(value).trim();
      if(name)localStorage.setItem(key,name);
    }catch{}
  }
  function show(){
    if(help.open||document.hidden)return;
    help.querySelectorAll('[data-device]').forEach(t=>t.textContent=name||'your player');
    el('linkClose').hidden=!!launch;
    details.open=false;
    if(!drawn){
      try{Pond.render(el('linkPond'),0,0,false,0,0);drawn=true}
      catch{el('linkPond').hidden=true}
    }
    // Control Center can cover the page without a visibility or network event.
    // Check frequently while someone is choosing the player, then back off.
    fastUntil=Date.now()+45000;
    help.showModal();
    el('linkTitle').focus({preventScroll:true});
    help.scrollTop=0;
  }
  function close(){if(help.open)help.close()}
  el('linkClose').onclick=close;
  details.addEventListener('toggle',()=>{
    if(details.open&&help.open)details.querySelector('p').scrollIntoView({block:'nearest'});
  });
  help.addEventListener('cancel',e=>{if(launch)e.preventDefault()});
  button.onclick=async()=>{
    if(button.getAttribute('aria-busy')==='true')return;
    button.setAttribute('aria-busy','true');
    label.textContent='Checking…';
    try{
      await Promise.all([retry(),new Promise(done=>setTimeout(done,500))]);
    }finally{
      label.textContent='Check now';
      button.removeAttribute('aria-busy');
    }
  };

  function stop(){
    clearTimeout(timer);clearTimeout(explain);
    current?.abort();current=null;loading=false;
  }
  function resume(){
    if(!launch||document.hidden||current)return;
    stop();return check();
  }
  function visibility(){if(document.hidden)stop();else resume()}
  function detach(){
    stop();
    document.removeEventListener('visibilitychange',visibility);
    window.removeEventListener('pageshow',resume);
    window.removeEventListener('pagehide',stop);
    window.removeEventListener('online',resume);
    window.removeEventListener('focus',resume);
  }
  function get(path,signal,cache='no-store'){
    return fetch(path,{cache,signal,redirect:'error',credentials:'omit',referrerPolicy:'no-referrer'});
  }
  async function check(){
    if(!launch||document.hidden||current)return;
    clearTimeout(timer);
    const request=current=new AbortController(), signal=request.signal;
    // A slow catalog transfer must not look like a disconnected phone.
    let timeout=setTimeout(()=>request.abort(),4500);
    explain=setTimeout(show,1700);
    let data;
    try{
      const response=await get('library.json',signal);
      if(current!==request)return;
      if(response.status===404){
        // An older HiBy may have been restored since this UI was cached.
        const old=await get('revision',signal);
        if(old.ok&&/^[0-9a-f]{24}$/.test(await old.text())&&current===request){
          location.replace('index.html');return;
        }
      }
      if(!response.ok||response.headers.get('Content-Type')!=='application/json')throw Error();
      const version=response.headers.get('X-SongFrog-UI');
      if(!/^[0-9a-f]{16}$/.test(version))throw Error();
      clearTimeout(explain);clearTimeout(timeout);
      loading=true;
      timeout=setTimeout(()=>request.abort(),25000);
      rememberName(response.headers.get('X-SongFrog-Player'));
      if(version!==build){
        // Re-prime this exact bookmark, without an endless reload on an old cache.
        await response.body?.cancel();
        const fresh=await get('./',signal,'reload');
        if(!fresh.ok||!fresh.headers.get('Content-Type')?.startsWith('text/html'))throw Error();
        await fresh.arrayBuffer();
        if(current===request)location.replace('index.html');
        return;
      }
      data=await response.json();
      if(data?.viaPlayer!==true||!Array.isArray(data.albums)||!Array.isArray(data.tracks)||
         !/^[0-9a-f]{24}$/.test(data.revision))throw Error();
    }catch{
      if(current!==request||document.hidden)return;
      show();timer=setTimeout(check,retryDelay(8000));
      return;
    }finally{
      clearTimeout(timeout);
      if(current===request){
        clearTimeout(explain);current=null;loading=false;
      }
    }
    if(signal.aborted||document.hidden||!launch)return;
    const run=launch;
    detach();close();launch=null;
    window.library=data;
    fallback.hidden=false;
    run();
  }
  function start(run){
    fallback.hidden=true;
    launch=run;
    retry=()=>{
      if(loading)return;
      stop();return resume();
    };
    document.addEventListener('visibilitychange',visibility);
    window.addEventListener('pageshow',resume);
    window.addEventListener('pagehide',stop);
    window.addEventListener('online',resume);
    window.addEventListener('focus',resume);
    check();
  }
  function retryDelay(normal){
    return help.open&&Date.now()<fastUntil?Math.min(1500,normal):normal;
  }
  return {start,show,close,retryDelay,setRetry(fn){retry=fn}};
})();
