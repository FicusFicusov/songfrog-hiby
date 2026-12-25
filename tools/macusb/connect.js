(() => {
  'use strict';
  const $=id=>document.getElementById(id);
  const action=$('linkCheck'),details=document.querySelector('details');
  try{Pond.render($('linkPond'),0,0,false,0,0)}catch{$('linkPond').hidden=true}
  const messages={
    waiting:['Connect your HiBy','Connect your HiBy with a USB data cable.\nIf ADB is off, choose USB Storage on your HiBy.'],
    cable:['No USB connection yet','Try another USB data cable or port. Close SongFrog on your HiBy if it’s open. Your library will open here automatically.'],
    mount:['Waiting for your card','Choose USB Storage on your HiBy. Allow access to the drive if prompted.'],
    scanning:['Opening your library…','Keep your HiBy connected while SongFrog reads the music on your card.','Reading card…'],
    handoff:['Switching to USB…','Keep your HiBy connected. Your library will open here automatically.','Connecting…'],
    settling:['Waiting for HiBy…','Keep your HiBy plugged in while SongFrog reconnects.'],
    busy:['Close SongFrog on HiBy','On your player, tap ×, then press Power once to confirm. Your library will open here automatically. Bluetooth can stay off.'],
    card:['Card unavailable','Check that your HiBy can see its microSD card, then reconnect the cable.'],
    permission:['Allow card access','In System Settings, open Privacy & Security → Files & Folders. Allow SongFrog USB to read removable volumes.'],
    install:['SongFrog not found','Connect the microSD card with SongFrog installed. Keep the app in the .apps folder.'],
    other:['Looking for HiBy','Connect a HiBy R3 II 2025 running CompásOS.'],
    multiple:['Two libraries found','Eject the drive you don’t want to use. Leave your SongFrog card connected.'],
    empty:['No songs found','Check the music folders selected in SongFrog. Make sure the card contains supported audio files.'],
    folders:['Check your music folders','Check the folder names in .apps/songfrog/folders.txt on your card.'],
    limit:['Library too large','Choose folders with up to 5,000 songs in total.'],
    sdk:['Can’t find ADB','Use USB Storage instead, or install Android SDK Platform-Tools and restart SongFrog USB.'],
    debug:['Waiting for USB access','Connect only one USB debugging device. Allow access on your player if asked.'],
    memory:['HiBy needs more memory','Close other apps on your player or switch to USB Storage.'],
    link:['Couldn’t connect','Check the USB cable and make sure ADB is on. You can also use USB Storage.'],
    read:['Can’t read the library','Make sure the card is available and reconnect your HiBy.'],
    lost:['HiBy disconnected','Reconnect the USB data cable. Your library will reopen here automatically.'],
    closing:['Disconnecting…','Keep your HiBy connected until SongFrog finishes.','Disconnecting…'],
    closed:['HiBy disconnected','You can unplug the USB cable now.','Connect again'],
    stopped:['Can’t reach SongFrog USB','Reopen SongFrog USB on this computer.','Open SongFrog USB']
  };
  let platform='';
  details.addEventListener('toggle',()=>{
    if(details.open)$('tips').scrollIntoView({block:'nearest'});
  });
  let timer,pending=false,last='',current='',checked=false,misses=0,tab;
  function show(state,mode){
    if(state==='waiting'&&location.hash==='#unplugged')state='lost';
    else if(state==='waiting'&&checked)state='cable';
    if(state+mode===last)return;
    last=state+mode;current=state;
    const [title,description,button]=messages[state]||messages.read;
    $('linkTitle').textContent=title;
    $('sourceHint').textContent=['waiting','lost','cable'].includes(state)?'USB · No Bluetooth needed':mode==='storage'?'USB Storage':mode==='adb'||['handoff','busy','settling'].includes(state)?'USB · ADB':'USB';
    action.hidden=state==='stopped'&&platform!=='darwin';
    const guide=state==='permission'&&platform!=='darwin'&&mode!=='adb'?
      'Check that you can open the HiBy drive and read the files on the card.':state==='permission'&&mode==='adb'?
      'Your HiBy can’t read the card. Turn off ADB on your player and choose USB Storage.':state==='closed'&&mode==='storage'?
      'Eject the HiBy drive before unplugging the cable.':description;
    $('guide').replaceChildren(...guide.split('\n').map(text=>{
      const row=document.createElement('span');row.textContent=text;return row;
    }));
    action.querySelector('span').textContent=button||'Check now';
    if(state==='stopped')action.querySelector('svg').setAttribute('hidden','');
    else action.querySelector('svg').removeAttribute('hidden');
    const busy=['scanning','closing','handoff'].includes(state);
    action.disabled=busy;action.setAttribute('aria-busy',String(busy));
    const help=['waiting','cable','lost','debug','link','mount'].includes(state);
    details.classList.toggle('hidden',!help);
    if(!help)details.open=false;
  }
  async function check(manual=false){
    if(manual && current==='stopped'&&platform==='darwin'){location.href='songfrog-usb://open';return}
    if(pending)return;
    clearTimeout(timer);pending=true;
    let next=1300;
    const ctl=new AbortController(),timeout=setTimeout(()=>ctl.abort(),4000);
    try{
      if(manual){
        action.setAttribute('aria-busy','true');
        const response=await fetch('check',{method:'POST',headers:{'X-SongFrog':'1'},signal:ctl.signal});
        if(!response.ok&&response.status!==409)throw Error();
        await new Promise(done=>setTimeout(done,450));last='';checked=true;
      }
      const r=await fetch('usb.json',{cache:'no-store',redirect:'error',signal:ctl.signal});
      if(!r.ok)throw Error();
      const s=await r.json();misses=0;
      if(platform!==s.platform){
        platform=s.platform;
        const files=platform==='darwin'?'Finder':platform==='windows'?'File Explorer':'your file manager';
        for(const label of document.querySelectorAll('[data-files]'))label.textContent=files;
      }
      if(s.state==='ready'&&/^[a-z2-7]{13}\/$/.test(s.path)){
        next=0;location.replace(s.path);return;
      }
      if(s.state!=='waiting')checked=false;
      show(s.state,s.mode);
      if(s.state==='closed')next=1900;
      if(['scanning','closing','handoff'].includes(s.state))next=450;
    }catch{
      if(++misses>=2){show('stopped');tab?.close();next=0}
      else next=550;
    }finally{
      clearTimeout(timeout);pending=false;
      if(manual&&!action.disabled)action.setAttribute('aria-busy','false');
      if(next)timer=setTimeout(check,next);
    }
  }
  action.onclick=()=>check(true);
  window.addEventListener('pagehide',()=>{clearTimeout(timer);tab?.close()});
  window.addEventListener('pageshow',()=>{
    try{tab=new EventSource('tab')}catch{}
    check();
  });
  document.addEventListener('visibilitychange',()=>{if(!document.hidden)check()});
  check();
})();
