(() => {
  'use strict';
  const $=id=>document.getElementById(id);
  const button=$('action'), cancel=$('cancel'), message=$('message');
  const cardRoot=$('cardRoot'), initialHelp=$('help').textContent;
  const files=['stream-aptx','stream-aac','frog.png','library-mode.txt','songfrog','app.json'];
  const prior={
    'stream-aptx':['b923558e0a4ed70ef11277436fe018e8d03dd39b9d602f653eaa5c912d3eb879'],
    'stream-aac':['acdf3e0728249733f2f5712486904778adc7a32744d76af1f6bc3ea85c336e4d','99d8c321df5f090c6c2f38918ed9c1c263bc3c17a39c4827fc598f8345bb43fd'],
    'songfrog':['3e9ba98f78a39382bfe295ffb187f098e6ac15436bb4e660dd50e0201050742d','ded144b85119c18c17a6a19cb13561f9ecd827f1343696ddfb21a5639753d0d4','df32391f46d22c3f9d4daf512a1fab607d1019b60890ed68d437839c4dc7d7f1','c8bb47282192a3f25293798e1b0a1d6edb1d9a2bae3d3bda481f1255d27614ee','0c8e9359330891c4ac1e9dfd45f7fb8ba88fbef5589e5263381f5db650daee32','e3246dd540e1036ae156257729c3e1dba2190dfdcd9ed980437da60ad61c063b','62f5862d61f86c8d3b89cfb8e4660775d3c4d5df15be0c6eb029443ffa40cf80','8836bffd3bde47b1e2234100eef1044a307e2684e700a9a8217bca5d03575fa6','1e78feb24132f6119bc3bc6652cbfaad1f152018d97637bb59b398e6b38507c0','81a541f87f2e142430b4d9d594005a2fce0c3fd67cdc7719a335f5fc33675485','f5e6beb42513d4581cbda1af3eae6e6826b8eb7dac71662c9b5b41c274301c42','69f2f85d522d1c8345296b8688d77a181e625689e0012e8a7250c57b70f1f6d6','e55661d805932cb8c65c8c562682b9cc7c095e156243fcda85216b37813d2951','3a1dae65c6fe62edb0e17972dfc9f16d2192353b9c4271583e2110f730552575','23db50f7e8d23116fedb4de5150da46a50b444a4e713ea8b0b3894a52edd1ef5','65fabcf7a9196706f7a28be4ecb41dcb58dca0b2ce1fec56a22c01bc2224f020','8860e86b2149e94fd21caf3506805f7ca18916394b2c6957b673f1e25f4772ee','7666926b64b6a64414bb42fe2b92e38f144437771058834f450d2ccefd507f6e','e93f499f9e6479e8b289671fae1f96b30f32e74f552c9a51de1ae218594b076c','353efc90a9c28c9cac07e156bf0798a3d39e7b195b42468063b0c99b2ab02112','572308e470187549261492c43c68d6840eb2d28a05a08fe661a4031acb78d6a1','ef416da36c17091eafd3af25c63b9c3cde2cee543b59c8878975ff65cd74431a','2ec0b9e34a8464377b1c80dfd03989164cb9060600e4c7cb3e189467379ad9d8','d652d4d61703bba93bd0aa07b7faeae341ff1c47fba12087a8323baca8d71f51','5fe75df2ee701595e47e01be9306673438935fb4f4c54b5b6f443e1ea4d03a89','8e917a7288b94c586052b99db0c3a7f957b7fa236414f52c93139411f762786f','680c3ec0d4798f7ad4e9ffa705943761a3c5c54d143bdf7346a062178421ee7d'],
    'app.json':['5f002498f3c85dbf0a2d2d8dd566f12b62d4bd01c6064125a7af9c1189ee1cd1','7a4ee45ceed1f95cec84100cc412a04825582687d32753a6a37a8e610c2f5417','50a4f0382509e3aa1011d4804505c059cf1fe806d0c91b608fd86a28778ec96a','9e5eff2dbe5c6381250a1788f1e51356e9b4aa3e6a2ef47646fb3a5745ff7f9f','ce2ae3032594eaa7e4f6247da42df1472d559be8fe2f6050a2fe83b0ae6cabaf','04698d878f40b2402d915573bc39e27d30de11f7fc6fdd9448827c57ef7f5778','01c294e885c66e3dcfbed28ea6e8e29e0796f0aecd5678a4b6a0e5755ddcd8f0','d658e37dec3a747cef332c78a0f397cce4c0813e513035092c5f80bcc04d850b','dadd2596f034e872b8a12192b3d4322f6d03fe025d40b7da437ee06cf1ed43b9','e7244b85d5e15cb3f2b5c0001797e1301d3ee750503d1f9cf1067fcb5b6f1a05','037ca148dd7bc0b9bdf2fb4346d5d52bf82b090dcf14838c8cc1c90af298e346','4fbb2278b5140e691ad820d2dc6457ae4aa7c1d446fa561f7dc31f21809b2572','d564036dc9a1ae752cd8583e289a4fb4a0b35e1cbbcf19c17be6861cdc0cf68f','ecade9f7130f2f518841318b06de2923ccdffb85c1c2074489809132412ae328','b8961e6fd7feab1bade72b92941d42de918f099e77e4891f8305acb67615b942','76651371e1d1e96b717c35276dd20c6bb7767fa576119122c5596844af5eb8be','a4ec22e7e64c7bd07125a8ddf3c195ecb63444809efa1a028b4001df7cc97ca7','fc838c3545901a72f98ea1c7b073d9795181d1d326fca07e529af585ff9f3d08','8e8a0857d895afc931039a5f1a5b89316e8d6fecdd05faa781259572896083a4','bc0e787f9d1172ff9ab8d55327fdc5e56601d83e84c69274ee4de257e6cf9e0a','dfbf5c9fb542d90560f177b874da234a234de133b626550f5018ee3aa97d29e5','00bb20483934d57133e78a2ce7a60fdd807f3270edeea4e0c70f9dd826c4bf3e','69170bd2e59105871c65274df750d872f9df86d933d0ba4a0e9463fac03dd7fc','0c9093976c336dedab36268ff5223b0957a3f8ebce8b18da18149ed66b01b2f8']
  };
  let root,plan,release,writing=false;
  const digest=async bytes=>Array.from(new Uint8Array(await crypto.subtle.digest('SHA-256',bytes)),
    x=>x.toString(16).padStart(2,'0')).join('');
  function check(test,why){if(!test)throw new Error(why)}
  async function getJSON(name){
    const r=await fetch('release/'+name,{cache:'no-store'});
    check(r.ok,'The device build is missing. Open the complete installer or use the device package.');
    return r.json();
  }
  async function filesForInstall(){
    if(release)return release;
    const manifest=window.packageData?.manifest||await getJSON('manifest.json');
    check(manifest.board==='r3ii_2025' && manifest.version==='0.2.22','Check the device build and reload.');
    const result={};
    for(const name of files){
      const data=window.packageData?
        Uint8Array.from(atob(window.packageData.files[name]),c=>c.charCodeAt(0)):
        new Uint8Array(await (await fetch('release/'+name,{cache:'no-store'})).arrayBuffer());
      const hash=await digest(data);
      check(data.length>0 && hash===manifest.files[name],'An app file did not pass verification. Download a fresh installer.');
      result[name]={data,hash};
    }
    const app=JSON.parse(new TextDecoder().decode(result['app.json'].data));
    check(app.id==='songfrog' && app.boards.length===1 && app.boards[0]===manifest.board && app.version===manifest.version,'Wrong device package.');
    release=result;
    return result;
  }
  async function optional(dir,name){
    try{return await dir.getDirectoryHandle(name)}
    catch(e){if(e.name==='NotFoundError')return null;throw e}
  }
  // A directory handle doesn't expose its parent. Only use Compás folders
  // as hints. SongFrog can create .apps itself, even in a misplaced install.
  async function hasCardHint(card){
    for(const name of ['.apps-data','.compas','.plugins']){
      try{if(await optional(card,name))return true}
      catch(e){if(e.name!=='TypeMismatchError')throw e}
    }
    return false;
  }
  async function inspect(card){
    const pkg=await filesForInstall();
    const apps=await optional(card,'.apps'), dir=apps && await optional(apps,'songfrog');
    const seen={};let folders=false;
    if(dir)for await(const [name,handle] of dir.entries()){
      if(name==='.DS_Store'||name.startsWith('._'))continue;
      if(name==='folders.txt' && handle.kind==='file'){folders=true;continue}
      check(files.includes(name) && handle.kind==='file','This app folder contains other files. Choose another card or check it manually.');
      const f=await handle.getFile();
      check(f.size<=16*1024*1024,'An existing file is too large to verify.');
      seen[name]=await digest(await f.arrayBuffer());
      check(seen[name]===pkg[name].hash || prior[name]?.includes(seen[name]),
        'An existing app file is unfamiliar. Check it manually before updating.');
    }
    const keepSelection=folders && !seen['library-mode.txt'];
    const changes=files.filter(n=>seen[n]!==pkg[n].hash && !(keepSelection && n==='library-mode.txt'));
    return {changes,keepSelection,confirmRoot:!await hasCardHint(card),existing:!!seen['app.json'],seen:Object.fromEntries(Object.entries(seen).sort())};
  }
  function reset(){
    $('manual').hidden=false;
    root=plan=null;cancel.hidden=true;button.hidden=false;
    $('review').hidden=true;message.textContent='';
    $('step').textContent='Install SongFrog';
    $('help').textContent=initialHelp;
    cardRoot.checked=false;
    button.textContent='Choose microSD card';button.disabled=false;
  }
  function finish(){
    $('manual').hidden=true;
    $('step').textContent='All app files verified.';
    $('help').textContent='Eject the card safely. If you used a card reader, insert the card into your HiBy while it’s off. If you connected your HiBy by USB, disconnect the cable.';
    $('nextSteps').hidden=false;
    $('review').hidden=true;cancel.hidden=true;button.hidden=true;$('caution').hidden=true;
    message.textContent='';
  }
  async function review(){
    const card=await window.showDirectoryPicker({mode:'readwrite'});
    check(!['.apps','songfrog','.compas','.apps-data','.plugins'].includes(card.name.toLowerCase()),'Choose the root of the card, outside the app folder.');
    message.textContent='Checking the app files…';
    const next=await inspect(card);
    if(!next.changes.length){finish();return}
    root=card;plan=next;$('manual').hidden=true;
    $('card').textContent=root.name;
    $('scope').textContent=plan.keepSelection?'Your existing folder list':'All visible music folders';
    $('step').textContent='Review your card';
    $('help').textContent='Make sure you chose the microSD card itself. If you chose a folder on the card, click “Cancel” and choose the card again.';
    $('change').textContent=plan.existing?'This updates a verified SongFrog build. Your music and likes stay in place.':'Only SongFrog files will be written. Your music stays where it is.';
    cardRoot.checked=false;
    $('confirmLocation').hidden=!plan.confirmRoot;
    $('review').hidden=false;cancel.hidden=false;message.textContent='';
    button.textContent=plan.existing?'Update SongFrog':'Install SongFrog';
  }
  async function write(){
    const again=await inspect(root);
    check(JSON.stringify(again)===JSON.stringify(plan),'The card changed. Check it again before installing.');
    const apps=await root.getDirectoryHandle('.apps',{create:true});
    const dir=await apps.getDirectoryHandle('songfrog',{create:true});
    writing=true;
    for(const [i,name] of plan.changes.entries()){
      message.textContent='Writing file '+(i+1)+' of '+plan.changes.length+'… Keep the card connected.';
      const file=await dir.getFileHandle(name,{create:true});
      const current=await file.getFile();
      check(plan.seen[name]?await digest(await current.arrayBuffer())===plan.seen[name]:current.size===0,'The app folder changed.');
      const writer=await file.createWritable();
      try{await writer.write(release[name].data);await writer.close()}
      catch(e){try{await writer.abort()}catch{}throw e}
      check(await digest(await (await file.getFile()).arrayBuffer())===release[name].hash,'The card failed verification.');
    }
    check(!(await inspect(root)).changes.length,'Some app files are missing.');
    finish();
  }
  function syncAction(){button.disabled=!!plan?.confirmRoot && !cardRoot.checked}
  cardRoot.onchange=syncAction;
  button.onclick=async()=>{
    if(button.disabled || (plan?.confirmRoot && !cardRoot.checked))return;
    button.disabled=true;cardRoot.disabled=true;cancel.hidden=true;
    try{if(plan)await write();else await review()}
    catch(e){
      const partial=writing;
      reset();
      const why=e.name==='Error'?e.message:e.name==='AbortError'?'Cancelled.':'Check that the card is writable and try again.';
      message.textContent=why+(partial?' Installation is incomplete. Check the app folder before launching.':' No files were written.');
    }finally{writing=false;cardRoot.disabled=false;syncAction()}
  };
  cancel.onclick=reset;
  $('notices').ontoggle=async()=>{
    if(!$('notices').open||$('licenses').children.length)return;
    try{
      const data=window.packageData?.licenses||await getJSON('licenses.json');
      for(const [title,content] of Object.entries(data)){
        const d=document.createElement('details'),s=document.createElement('summary'),t=document.createElement('pre');
        s.textContent=title;t.textContent=content;d.append(s,t);$('licenses').append(d);
      }
    }catch{message.textContent='The device package includes all license notices.'}
  };
  if(location.hash==='#notices')$('notices').open=true;
  if(!window.showDirectoryPicker||!window.isSecureContext){
    $('step').textContent='Use a computer to install';
    $('help').textContent='Open this installer in Chrome or Edge on your computer. Connect your HiBy in USB storage mode or use a card reader.';
    button.hidden=true;
  }
})();
