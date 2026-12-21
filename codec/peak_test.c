// SPDX-License-Identifier: GPL-3.0-or-later
// Generate a deterministic stereo fixture in memory for tools/peak-test.mjs.
#include <assert.h>
#include <stdio.h>
#include <string.h>
#include "encode.h"
#include <openaptx.h>

enum { frames=48000, tail=92 };
static int32_t wave[frames+tail][2];
static unsigned char raw[frames*6], reference[frames+tail], checked[frames+tail+64];

int main(void) {
    uint32_t seed=123;
    for(int j=0;j<frames;j++)for(int c=0;c<2;c++) {
        seed=seed*1664525u+1013904223u;
        int sample=(int)(seed>>16)-32768;
        if(j<12000)sample/=8;
        else if(j<24000)sample=sample*7/10;
        else if(j>=24000)sample=((j+c)&2)?30900:-30900;
        wave[j][c]=sample*256;
        for(int k=0;k<3;k++)raw[j*6+3*c+k]=(uint32_t)wave[j][c]>>(8*k);
    }
    struct aptx_context *ctx=aptx_init(0);
    size_t used,drained;
    assert(aptx_encode(ctx,raw,sizeof(raw),reference,sizeof(reference),&used)==sizeof(raw));
    assert(aptx_encode_finish(ctx,reference+used,tail,&drained));
    assert(used==frames && drained==tail);
    aptx_finish(ctx);
    start_encoder();
    size_t count=encode_stereo(wave,4096,checked,0);
    count+=encode_stereo(wave+4096,frames+tail-4096,checked+count,1);
    assert(count==sizeof(reference));
    assert(!memcmp(reference,checked,11900)); // Quiet input remains standard aptX.
    assert(memcmp(reference,checked,count));  // Exercise the alternate rounding.
    assert(fwrite(checked,1,count,stdout)==count);
    return 0;
}
