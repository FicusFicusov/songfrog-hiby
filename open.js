(() => {
  const {host,check}=document.currentScript.dataset;
  const local=new URL('./',location.href), stop=new AbortController();
  let done=false;
  function finish(url){
    if(done)return;
    done=true;
    clearTimeout(timer);stop.abort();location.replace(url);
  }
  const timer=setTimeout(()=>finish(local),1700);
  fetch('http://'+host+'/.well-known/songfrog',{
    credentials:'omit',referrerPolicy:'no-referrer',cache:'no-store',
    redirect:'error',signal:stop.signal
  }).then(async r=>{
    if(r.ok && (await r.text())===check)local.host=host;
    finish(local);
  }).catch(()=>finish(local));
})();
