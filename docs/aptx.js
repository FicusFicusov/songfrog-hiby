// One decoder and one native media timeline per selection. Only aptX bytes
// travel over the radio. Apple Lossless and FLAC frames store the decoded PCM verbatim.
window.SongFrogAptx=(()=>{
  'use strict';
  const rate=48000, block=4096;
  const sources=[window.ManagedMediaSource,window.MediaSource];
  const appleType='audio/mp4; codecs="alac"', flacType='audio/mp4; codecs="fLaC"';
  // WebKit can report FLAC support yet advance the clock in silence.
  // Use the Apple Lossless path for the system renderer. Keep FLAC for
  // browsers that can play it but do not support Apple Lossless.
  const apple=sources.find(s=>s?.isTypeSupported?.(appleType));
  const mime=apple?appleType:flacType;
  const Source=apple||(!window.ManagedMediaSource&&
    sources.find(s=>s?.isTypeSupported?.(flacType)));
  const supported=!!(Source && window.WebAssembly && window.ReadableStream);
  let compiled;
  const zeros=n=>new Uint8Array(n);
  const b=(...values)=>Uint8Array.of(...values);
  const u16=x=>b(x>>>8,x), u32=x=>b(x>>>24,x>>>16,x>>>8,x);
  const str=s=>Uint8Array.from(s,c=>c.charCodeAt(0));
  function join(...parts){
    const all=zeros(parts.reduce((n,p)=>n+p.length,0));
    let i=0;
    for(const p of parts){all.set(p,i);i+=p.length}
    return all;
  }
  const box=(name,...parts)=>join(u32(8+parts.reduce((n,p)=>n+p.length,0)),str(name),...parts);
  const full=(name,flags,...parts)=>box(name,u32(flags),...parts);
  function init(){
    const matrix=join(u32(65536),zeros(12),u32(65536),zeros(12),u32(0x40000000));
    const mvhd=full('mvhd',0,zeros(8),u32(rate),u32(0),u32(65536),u16(256),zeros(10),matrix,zeros(24),u32(2));
    const tkhd=full('tkhd',7,zeros(8),u32(1),zeros(20),u16(256),zeros(2),matrix,zeros(8));
    const mdhd=full('mdhd',0,zeros(8),u32(rate),u32(0),u16(0x55c4),zeros(2));
    const hdlr=full('hdlr',0,u32(0),str('soun'),zeros(13));
    const dinf=box('dinf',full('dref',0,u32(1),full('url ',1)));
    const info=apple?
      full('alac',0,u32(block),b(0,24,40,10,14,2),u16(0),u32(6*block+8),u32(rate*48),u32(rate)):
      full('dfLa',0,b(128,0,0,34),u16(block),u16(block),zeros(6),u32(rate*4096+512+23*16),zeros(20));
    const entry=box(apple?'alac':'fLaC',zeros(6),u16(1),zeros(8),u16(2),u16(24),zeros(4),u32(rate*65536),info);
    const stbl=box('stbl',full('stsd',0,u32(1),entry),full('stts',0,u32(0)),full('stsc',0,u32(0)),
                   full('stsz',0,zeros(8)),full('stco',0,u32(0)));
    const mdia=box('mdia',mdhd,hdlr,box('minf',full('smhd',0,u32(0)),dinf,stbl));
    const moov=box('moov',mvhd,box('trak',tkhd,mdia),box('mvex',full('trex',0,u32(1),u32(1),zeros(12))));
    return join(box('ftyp',str('iso6'),u32(0),str('iso6isommp41')),moov);
  }
  function fragment(seq,start,packets){
    const table=join(...packets.map(p=>join(u32(p.frames),u32(p.data.length))));
    const moof=off=>box('moof',full('mfhd',0,u32(seq)),
      box('traf',full('tfhd',0x020000,u32(1)),full('tfdt',0x1000000,u32(Math.floor(start/4294967296)),u32(start)),
        full('trun',0x301,u32(packets.length),u32(off),table)));
    return join(moof(moof(0).length+8),box('mdat',...packets.map(p=>p.data)));
  }
  // Stereo ALAC escape frame. The 23-bit header and 3-bit end tag
  // straddle byte boundaries. Store all 24 bits of each signed sample.
  function applePacket(pcm){
    const frames=pcm.length/6, partial=frames!==block;
    const data=zeros(pcm.length+(partial?8:4));
    data[0]=0x20;
    data[2]=partial?0x12:2;
    if(partial)data.set(u32(frames<<1),3);
    let i=partial?6:2;
    for(let j=0;j<pcm.length;j+=3){
      data[i++]|=pcm[j+2]>>>7;
      data[i++]=(pcm[j+2]<<1)|(pcm[j+1]>>>7);
      data[i++]=(pcm[j+1]<<1)|(pcm[j]>>>7);
      data[i]=pcm[j]<<1;
    }
    data[i++]|=1;
    data[i]=0xc0;
    return {frames,data};
  }
  const table=Uint16Array.from({length:256},(_,i)=>{
    let x=i<<8;
    for(let j=0;j<8;j++)x=(x<<1)^((x&32768)?0x8005:0);
    return x;
  });
  function packet(pcm,number){
    if(apple)return applePacket(pcm);
    const frames=pcm.length/6;
    const data=zeros(pcm.length+18);
    data.set([255,248,112,28]);
    let i=4;
    if(number<128)data[i++]=number;
    else{
      let n=1;
      while(number>=1<<(5*n+6))n++;
      data[i++]=(256-(128>>n))|(number>>>(6*n));
      while(n)data[i++]=128|((number>>>(6*--n))&63);
    }
    data[i++]=(frames-1)>>>8;data[i++]=frames-1;
    let crc=0;
    for(let j=0;j<i;j++){
      crc^=data[j];
      for(let k=0;k<8;k++)crc=(crc<<1)^((crc&128)?7:0);
    }
    data[i++]=crc;
    for(let ch=0;ch<2;ch++){
      data[i++]=2;
      for(let j=ch*3;j<pcm.length;j+=6){
        data[i++]=pcm[j+2];data[i++]=pcm[j+1];data[i++]=pcm[j];
      }
    }
    crc=0;
    for(let j=0;j<i;j++)crc=((crc<<8)&65535)^table[(crc>>>8)^data[j]];
    data[i++]=crc>>>8;data[i++]=crc;
    return {frames,data:data.subarray(0,i)};
  }
  // Report only enumerated events and small counters to this same player.
  // The fetch is independent of the stream that may just have been closed.
  function report(audio,event){
    try{
      const t=audio.currentTime||0, ranges=audio.buffered;
      let end=t;
      for(let i=0;i<ranges.length;i++){
        if(ranges.start(i)<=t+.001&&ranges.end(i)>t){end=ranges.end(i);break}
      }
      const body=[event,Math.floor(t),Math.max(0,Math.round((end-t)*10)),+document.hidden].join(' ');
      const c=new AbortController(), timer=setTimeout(()=>c.abort(),3000);
      fetch('aptx-event',{method:'POST',headers:{'X-SongFrog':'1'},body,signal:c.signal})
        .catch(()=>{}).finally(()=>clearTimeout(timer));
    }catch{}
  }
  function open(audio,path,trim,failed){
    const source=new Source(), url=URL.createObjectURL(source);
    let timer,closed=false,done=false,waiting=null,connection,stage='open';
    const levels=new Map();
    const note=name=>report(audio,name);
    function close(){
      if(closed)return;
      closed=true;clearTimeout(timer);
      connection?.abort();waiting?.();
      URL.revokeObjectURL(url);
    }
    function error(){
      if(!closed && audio.src===url){close();failed(stage)}
    }
    const watch=name=>{
      stage=name;clearTimeout(timer);
      timer=setTimeout(error,16000);
    };
    const wait=(target,event,timeout=0)=>new Promise(resolve=>{
      let id;
      function finish(){
        clearTimeout(id);target.removeEventListener(event,finish);
        waiting=null;resolve();
      }
      waiting=finish;
      target.addEventListener(event,finish);
      if(timeout)id=setTimeout(finish,timeout);
    });
    async function pump(){
      stage='decoder';
      compiled??=WebAssembly.compile(Uint8Array.from(atob('WASM_PAYLOAD'),c=>c.charCodeAt(0)));
      const module=await compiled.catch(e=>{compiled=null;throw e});
      if(closed)return;
      const decoder=new WebAssembly.Instance(module).exports;
      const input=new Uint8Array(decoder.memory.buffer,decoder.input(),block);
      const output=new Uint8Array(decoder.memory.buffer,decoder.output(),decoder.capacity());
      let count=0,skip=0,remaining=0,reader,seq=1,position=0,received=0,pending=0,number=0,packets=[],filled=0,trimmed=0;
      let retries=0,checkpoint=0,limit=11,pressured=false,slow=false;
      const begin=performance.now();
      const pcm=zeros(block*6);
      stage='open';
      const sb=source.addSourceBuffer(mime);
      sb.addEventListener('error',error);
      const remove=async cut=>{
        if(cut<=trimmed)return;
        watch('remove');sb.remove(0,cut);await wait(sb,'updateend');
        clearTimeout(timer);
        trimmed=cut;
        for(const key of levels.keys())if(key*1024<cut*rate)levels.delete(key);
      };
      const append=async data=>{
        // Leave the current frame and a short rewind window intact. Keep
        // the unappended packet until WebKit actually accepts it.
        if(Math.floor(audio.currentTime)-2>=trimmed+2)await remove(Math.floor(audio.currentTime)-2);
        let attempts=0;
        while(!closed){
          watch('append');
          try{sb.appendBuffer(data)}
          catch(e){
            clearTimeout(timer);
            if(e.name!=='QuotaExceededError'||!position)throw e;
            if(!pressured){note('quota');pressured=true}
            const ahead=position/rate-audio.currentTime;
            limit=Math.max(1,Math.min(limit,Math.floor(ahead*.7)));
            if(++attempts>4)throw e;
            const cut=audio.currentTime-.5;
            if(cut>trimmed+.15)await remove(cut);
            else if(ahead>.6){
              const at=audio.currentTime;
              while(!closed && audio.currentTime<at+.35 && !audio.ended)
                await wait(audio,'timeupdate',750);
            }else if(attempts>1)throw e;
            continue;
          }
          await wait(sb,'updateend');clearTimeout(timer);return;
        }
      };
      await append(init());
      // A dropped HTTP response only replaces the compressed input. Keep
      // the audio element, partial PCM block, buffered music and clock.
      async function connect(){
        connection=new AbortController();
        const restart=count>0, resume=restart?received+trim:0;
        const address=typeof path==='function'?path():path;
        const reply=await fetch(address+(resume?'&resume='+resume:''),{cache:'no-store',signal:connection.signal});
        if(closed)return;
        if(!reply.ok)throw Error('http');
        const frames=Number(reply.headers.get('X-SongFrog-Frames'));
        const warm=Number(reply.headers.get('X-SongFrog-Skip'));
        if(!Number.isSafeInteger(frames)||frames<=0||!Number.isInteger(warm)||warm<0||warm>=3360||
          !reply.headers.has('X-SongFrog-Skip')||
          Number(reply.headers.get('Content-Length'))!==Math.ceil((frames+warm)/4)*4+92||
          (restart?frames!==count-received:!Number.isInteger(trim)||trim<0||trim>=frames))throw Error('header');
        if(!restart){
          count=frames-trim;source.duration=count/rate;
        }
        skip=warm+(restart?0:trim);
        // Raw aptX advances one frame per byte, including 90 priming
        // frames. Flush the peak detector with silence, never codec padding.
        remaining=frames+warm+90;
        decoder.reset();pending=0;
        reader=reply.body.getReader();
      }
      clearTimeout(timer);
      stream: while(!closed&&(!count||received<count)){
        // An interrupted stream must not wake the encoder while paused.
        // Recheck after Play in case the user immediately paused again.
        if(!reader && retries && audio.paused && !audio.ended){
          await wait(audio,'play');
          continue;
        }
        let value;
        try{
          stage='network';
          // Only a pending read has a radio deadline. Allow a stalled link
          // to be replaced while there is still audio left in the buffer.
          timer=setTimeout(()=>{stage='timeout';connection?.abort()},reader?4400:7000);
          if(!reader)await connect();
          if(closed)return;
          const part=await reader.read();
          if(closed)return;
          if(part.done)throw Error('short');
          value=part.value;
          clearTimeout(timer);
        }catch(e){
          clearTimeout(timer);
          if(closed)return;
          if(['http','short','header'].includes(e.message))stage=e.message;
          connection?.abort();reader=null;
          if(++retries>2){
            while(!closed && position/rate>audio.currentTime+.35 && !audio.ended)
              await wait(audio,'timeupdate',750);
            throw e;
          }
          note(stage);
          if(retries===2){
            while(!closed && position/rate>audio.currentTime+3 && !audio.ended)
              await wait(audio,'timeupdate',750);
          }
          if(!closed)await wait(audio,'emptied',retries===1?120:570);
          continue;
        }
        stage='sync';
        let off=0, slice=performance.now();
        while(off<value.length && received<count){
          // A delayed fetch may resolve with seconds of music at once.
          // Keep touch input and the pond responsive even during catch-up.
          if(!document.hidden && performance.now()-slice>=7){
            await wait(audio,'emptied',1);
            if(closed)return;
            slice=performance.now();
          }
          const take=Math.min(input.length-pending,value.length-off);
          input.set(value.subarray(off,off+take),pending);pending+=take;off+=take;
          const n=pending&~3;
          if(!n)continue;
          const valid=Math.min(n,remaining);
          remaining-=valid;
          const before=performance.now();
          const bytes=decoder.decode(n,valid,remaining===0);
          if(!slow&&performance.now()-before>50){slow=true;note('slow')}
          if(bytes<0)throw Error();
          input.copyWithin(0,n,pending);pending-=n;
          const omit=Math.min(skip,bytes/6);skip-=omit;
          let pos=omit*6;
          while(pos<bytes&&received<count){
            const size=Math.min(bytes-pos,pcm.length-filled,6*(count-received));
            pcm.set(output.subarray(pos,pos+size),filled);
            filled+=size;pos+=size;received+=size/6;
            if(filled<pcm.length && received<count)continue;
            // Derive animation locally, without a second radio request.
            for(let i=0;i<filled;i+=6144){
              let avg=0,level=0;
              for(let j=i+2;j<Math.min(filled,i+6144);j+=6){
                avg+=(((pcm[j]<<24)>>24)-avg)*.032;level+=Math.abs(avg);
              }
              levels.set(number*4+i/6144,Math.min(255,level/48));
            }
            packets.push(packet(pcm.subarray(0,filled),number++));filled=0;
            // Group four packets during steady playback to save work.
            // Below a second of reserve, don't hold up to 256 ms of
            // ready audio while waiting for the rest of the group.
            let target=4;
            // Start after 1.024 s of audio on a fast link, or 3.755 s
            // when delivery is close to the 48 kB/s playback rate.
            if(!position)target=received>(performance.now()-begin)*62?12:44;
            else if(position/rate-audio.currentTime<1)target=1;
            if(packets.length<target && received<count)continue;
            await append(fragment(seq++,position,packets));
            if(closed)return;
            position=received;packets=[];
            if(retries&&position-checkpoint>=rate*8){note('recovered');retries=0}
            if(!retries)checkpoint=position;
            while(!closed && position<count){
              const ahead=position/rate-audio.currentTime;
              if(audio.paused && ahead>=3){
                // Stop the radio and encoder on a long pause. Reuse the
                // same sample-exact resume path as an interrupted fetch.
                await wait(audio,'play',2500);
                if(closed)return;
                if(audio.paused){
                  connection.abort();reader=null;
                  await wait(audio,'play');
                  continue stream;
                }
              }
              if(ahead<=limit)break;
              await wait(audio,'timeupdate',750);
            }
            if(closed)return;
          }
        }
      }
      if(closed)return;
      if(!count||position!==count)throw Error();
      clearTimeout(timer);connection.abort();
      stage='append';source.endOfStream();done=true;
    }
    source.addEventListener('sourceopen',()=>pump().catch(error),{once:true});
    source.addEventListener('sourceclose',()=>{if(!done){stage='closed';error()}},{once:true});
    audio.disableRemotePlayback=true;
    audio.setAttribute('disableremoteplayback','');
    audio.src=url;
    watch('open');
    return {close,levels};
  }
  return {supported,open,report};
})();
