// Decode the same stream across arbitrary boundaries, including an odd tail.
import { readFileSync } from 'node:fs';
import { execFileSync } from 'node:child_process';
import assert from 'node:assert/strict';
const data=execFileSync('./build/codec/peak-test');
const mod=new WebAssembly.Module(readFileSync('build/codec/aptx.wasm'));
const decoder=new WebAssembly.Instance(mod).exports;
const reference=new WebAssembly.Instance(new WebAssembly.Module(readFileSync('build/codec/reference.wasm'))).exports;
function decode(count,step,d=decoder) {
  const block=new Uint8Array(d.memory.buffer,d.input(),16384);
  const pcm=new Uint8Array(d.memory.buffer,d.output(),d.capacity());
  d.reset();
  const parts=[];
  let remaining=count+90;
  for(let i=0;remaining>0;i+=step) {
    const source=data.subarray(i,i+step);
    assert(source.length>0);
    block.set(source);
    const valid=Math.min(source.length,remaining);
    remaining-=valid;
    const n=d.decode(source.length,valid,remaining===0);
    assert(n>=0 && n<=pcm.length && n%6===0);
    parts.push(Buffer.from(pcm.subarray(0,n)));
  }
  const result=Buffer.concat(parts);
  assert.equal(result.length,count*6);
  return result;
}
for(const count of [1,2,3,4,90,144,145,16383,16384,47999,48000]) {
  const out=decode(count,16384);
  assert.deepEqual(decode(count,4096,reference),out);
  assert.deepEqual(decode(count,4),out);
  assert.deepEqual(decode(count,172),out);
}
const out=decode(48000,16384);
let peak=0;
for(let i=0;i<out.length;i+=3)peak=Math.max(peak,Math.abs(out.readIntLE(i,3)));
assert(peak>6500000 && peak<8388607);
const d=decoder;
const block=new Uint8Array(d.memory.buffer,d.input(),16384);
d.reset();
assert.equal(d.decode(3,3,0),-1);
assert.equal(d.decode(16388,16388,0),-1);
block.set(data.subarray(0,4));
block[0]^=32; // Invert the sync bit in the big-endian codeword.
assert.equal(d.decode(4,4,0),-1);
assert.deepEqual(decode(48000,4),out);
console.log('aptX peak, stereo length, sync, reset and boundary checks passed');
