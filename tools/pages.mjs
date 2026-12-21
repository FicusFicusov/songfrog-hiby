// Generate separate public routes without changing the UI embedded on the HiBy.
import {readFileSync,writeFileSync,copyFileSync,cpSync} from 'node:fs';
const site='build/site/';
const read=path=>readFileSync(path,'utf8');
const player=read('docs/index.html');
const symbols=player.match(/<defs>([\s\S]*?)<\/defs>/)[1];
cpSync('web',site,{recursive:true});
copyFileSync('assets/InterTight-700.ttf',site+'bold.ttf');
writeFileSync(site+'index.html',read('web/index.html').replace('<!-- player symbols -->',symbols));
const demo=player.replace('<title>SongFrog</title>','<title>SongFrog · Demo</title>')
  .replace('  <link rel="manifest" href="manifest.webmanifest">','')
  .replace(/(src|href)="(?!#|")/g,'$1="../')
  .replace('<header>',`<nav aria-label="Demo" class="site-navigation">
    <a href="../"><svg aria-hidden="true"><use href="#back"/></svg>Home</a>
    <a href="../install/">Install on HiBy</a>
  </nav>
  <header>`)
  .replace('</head>',`  <style>
    header:before{top:calc(0px - env(safe-area-inset-top,0px))}
    .site-navigation{position:relative;display:flex;justify-content:space-between;margin-bottom:2px;z-index:1}
    .site-navigation a{display:flex;align-items:center;min-height:44px;color:var(--accent);font:var(--title);text-decoration:none}
    .site-navigation svg{margin-left:-6px;width:21px}
  </style>
  <script defer src="albums.js"></script>
</head>`);
writeFileSync(site+'demo/albums.js',"if(new URLSearchParams(location.search).get('view')==='albums')document.getElementById('allAlbums').click();\n");
writeFileSync(site+'player.js',read('docs/player.js').replace("link.href='install/'","link.href='../install/'"));
writeFileSync(site+'demo/catalog.js',read('docs/catalog.js').replaceAll("url:'demo/","url:'"));
writeFileSync(site+'demo/index.html',demo.replace('src="../catalog.js"','src="catalog.js"'));
