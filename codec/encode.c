// SPDX-License-Identifier: GPL-3.0-or-later
// Check the waveform the receiver will reconstruct. On an overload only,
// try the other rounding of one band. No new packet format or side data.
#include "encode.h"
#include <string.h>
#define SONGFROG_WIDE
#include "open/openaptx.c"

enum { N=64, FS=8388608 };
typedef struct {
    struct aptx_context codec;
    struct aptx_QMF_analysis synth[2];
} State;
typedef struct {
    int n;
    int32_t input[N][2], reference[N][2];
} Block;
typedef struct {
    uint8_t data[N];
    int32_t result[N][2];
    int peak;
} Output;

static State state, checkpoint;
static Block held;
static Output pending;
static int32_t delay[LATENCY_SAMPLES][2];
// One trial replays at most 128 frames. Refill one per 1024 input
// frames, bounding sustained extra work to 12.5% even on test noise.
enum { cost=1024, capacity=96*cost };
static int cursor, budget;

// Normal sync still chooses the least expensive parity adjustment among
// the remaining bands. Prediction must be updated with the codes we send.
static void alternate(struct aptx_context *ctx, int32_t in[2][4],
                      uint8_t *data, int channel, int band) {
    for(int c=0;c<2;c++)aptx_encode_channel(&ctx->channels[c],in[c],0);
    struct aptx_quantize *q=&ctx->channels[channel].quantize[band];
    q->quantized_sample=q->quantized_sample_parity_change;
    q->error=INT32_MAX;
    aptx_insert_sync(ctx->channels,&ctx->sync_idx);
    for(int c=0;c<2;c++) {
        aptx_invert_quantize_and_prediction(&ctx->channels[c],0);
        uint16_t word=aptx_pack_codeword(&ctx->channels[c]);
        data[c*2]=word>>8; data[c*2+1]=(uint8_t)word;
    }
}
static void render(State *s,const Block *b,Output *out,int at,int ch,int band) {
    out->peak=0;
    for(int i=0;i<b->n;i+=4) {
        int32_t in[2][4];
        for(int j=0;j<4;j++)
            for(int c=0;c<2;c++)in[c][j]=b->input[i+j][c];
        if(i==at)alternate(&s->codec,in,out->data+i,ch,band);
        else aptx_encode_samples(&s->codec,in,out->data+i);
        for(int c=0;c<2;c++) {
            int32_t q[4],pcm[4];
            for(int k=0;k<4;k++)
                q[k]=s->codec.channels[c].prediction[k].previous_reconstructed_sample;
            aptx_qmf_tree_synthesis(&s->synth[c],q,pcm);
            for(int j=0;j<4;j++) {
                int a=abs(pcm[j]);
                out->result[i+j][c]=pcm[j];
                if(a>out->peak)out->peak=a;
            }
        }
    }
}
static uint64_t error_energy(const Block *b,const Output *o) {
    uint64_t sum=0;
    for(int i=0;i<b->n;i++)for(int c=0;c<2;c++) {
        int64_t d=o->result[i][c]-b->reference[i][c];
        sum+=d*d;
    }
    return sum;
}
static void improve(const Block *b,Output *o,State *mid) {
    // Synthesis contributes half of the 90-frame round-trip delay.
    // Work from the earliest crossing. Search four bands, then preceding
    // predictor updates. Sync parity couples the two stereo channels.
    int first=0;
    while(first<b->n && abs(o->result[first][0])<FS && abs(o->result[first][1])<FS)first++;
    if(first==b->n)return;
    const int ch=abs(o->result[first][1])>=FS;
    const int center=(N+first-LATENCY_SAMPLES/2)&~3;
    uint64_t best=error_energy(&held,&pending)+error_energy(b,o);
    uint64_t base=best;
    for(int trial=0;trial<64 && budget>=cost;trial++,budget-=cost) {
        int at=center-(trial/4%8)*4;
        int channel=ch^(trial/32);
        if(trial==16 && best<base)break;
        if(at<0)continue;
        State m=checkpoint;
        Output a,t;
        render(&m,&held,&a,at,channel,trial%4);
        if(a.peak>=FS)continue;
        State end=m;
        render(&end,b,&t,at-N,channel,trial%4);
        if(t.peak>=FS)continue;
        uint64_t error=error_energy(&held,&a)+error_energy(b,&t);
        // Never buy a lower peak with more distortion in the trial window.
        if(error<best) {
            best=error;pending=a;*o=t;*mid=m;state=end;
        }
    }
}
void start_encoder(void) {
    memset(&state,0,sizeof(state));
    aptx_reset(&state.codec);
    held.n=cursor=0;budget=capacity;
    memset(delay,0,sizeof(delay));
}
size_t encode_stereo(int32_t (*input)[2],int frames,uint8_t *out,int last) {
    uint8_t *start=out;
    while(frames) {
        Block b;
        Output o;
        b.n=frames<N?frames:N;
        for(int i=0;i<b.n;i++) {
            for(int c=0;c<2;c++) {
                b.reference[i][c]=delay[cursor][c];
                b.input[i][c]=delay[cursor][c]=input[i][c];
            }
            if(++cursor==LATENCY_SAMPLES)cursor=0;
        }
        State mid=state;
        render(&state,&b,&o,-1,0,0);
        // Bound extra work even on continuous full-scale test signals.
        if(budget<capacity)budget+=b.n;
        if(held.n) {
            if(o.peak>=FS && budget>=cost)improve(&b,&o,&mid);
            memcpy(out,pending.data,held.n);out+=held.n;
        }
        checkpoint=mid; held=b; pending=o;
        input+=b.n;frames-=b.n;
    }
    if(last) {
        memcpy(out,pending.data,held.n);out+=held.n;
        held.n=0;
    }
    return (size_t)(out-start);
}
