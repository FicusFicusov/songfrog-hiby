// Run from the project root after make device. Never read from a music card.
import {mkdirSync,readFileSync,writeFileSync,readdirSync,cpSync} from 'node:fs';
import {createHash} from 'node:crypto';
const dir='build/site/install/release/';
cpSync('docs','build/site',{recursive:true});
mkdirSync(dir,{recursive:true});
const hash=bytes=>createHash('sha256').update(bytes).digest('hex');
const app=JSON.parse(readFileSync('build/songfrog/app.json','utf8'));
if(app.id!=='songfrog'||app.boards?.length!==1||app.boards[0]!=='r3ii_2025'||
   !readFileSync('docs/install/install.js','utf8').includes(`manifest.version==='${app.version}'`))
  throw Error('The installer and the device build must target the same version.');
const manifest={version:app.version,board:app.boards[0],files:{}};
const files={},licenses={};
for(const name of ['stream-aptx','stream-aac','songfrog','frog.png','app.json','library-mode.txt']){
  const data=name==='library-mode.txt'?Buffer.from('all-music-v1\n'):readFileSync('build/songfrog/'+name);
  manifest.files[name]=hash(data);
  files[name]=data.toString('base64');
  writeFileSync(dir+name,data);
}
function collect(folder,short=''){
  for(const file of readdirSync(folder,{withFileTypes:true})){
    const name=folder+'/'+file.name;
    if(file.isDirectory())collect(name,short+file.name+'/');
    else if(file.isFile())licenses[short+file.name]=readFileSync(name,'utf8');
  }
}
collect('licenses');
licenses['Inter Tight']=readFileSync('docs/InterTight-OFL.txt','utf8');
writeFileSync(dir+'manifest.json',JSON.stringify(manifest));
writeFileSync(dir+'licenses.json',JSON.stringify(licenses));
let page=readFileSync('docs/install/index.html','utf8');
const data=(file,mime)=>'data:'+mime+';base64,'+readFileSync('docs/'+file).toString('base64');
const theme=readFileSync('docs/style.css','utf8').replace("url('inter-tight.woff2')","url('"+data('inter-tight.woff2','font/woff2')+"')");
const style=theme+'\n'+readFileSync('docs/install/install.css','utf8');
page=page.replace(/ *<a id="return".*<\/a>/,'').replaceAll('../frog.png',data('frog.png','image/png')).replaceAll('../songfrog.png',data('songfrog.png','image/png'))
  .replace(/<link rel="stylesheet".*\n.*<link rel="stylesheet".*>/,()=>'<style>'+style+'</style>')
  .replace('<script defer src="install.js"></script>','');
const payload=JSON.stringify({manifest,files,licenses}).replaceAll('<','\\u003c');
page=page.replace('</body>',()=>'<script>window.packageData='+payload+';\n'+readFileSync('docs/install/install.js','utf8')+'</script></body>');
writeFileSync('build/Install-SongFrog.html',page);

await import('./pages.mjs');
