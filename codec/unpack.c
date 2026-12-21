// SPDX-License-Identifier: GPL-3.0-or-later
// One fixed decoder per WebAssembly instance, never shared between seeks.
#include <stddef.h>
static void *malloc(size_t size);
static void free(void *p) { (void)p; }
void *memset(void *s,int c,size_t n){
    unsigned char *p=s;
    for(size_t i=0;i<n;i++)p[i]=c;
    return s;
}
#define SONGFROG_WIDE
#include "open/openaptx.c"
#include "interpolate.h"
static struct aptx_context decoder;
static void *malloc(size_t size) {return size==sizeof(decoder)?&decoder:NULL;}
// Each group covers 16 frames. Keep the original samples wide until the
// oversampled reconstruction has inspected both channels, including packet edges.
// 32 future taps + 16-frame group + 96-frame ramp = 3 ms lookahead.
enum { group=16, half=32, ramp=96, look=half+group+ramp, ring=512 };
static unsigned char block[16384], pcm[(sizeof(block)+look)*6];
static int32_t samples[ring][2];
static float reduction[ring], peak;
static unsigned cursor, waiting, priming;
#ifndef SONGFROG_FULL_SCAN
// Bound every interpolated sample before paying for both filter banks.
// Summing by parts on each side of the midpoint gives a weighted sum
// of the two central samples, plus prefix sums times adjacent differences.
// Both central weights must be nonnegative and add to one (within float
// precision). Include both ends since all phases are also used in reverse.
static float slopes[ring], bound[half];
static int bounded;
static int bounds(void) {
    for(int k=0;k<8;k++)for(int n=16;n<=half;n*=2) {
        const float *f=n==half?kernel[k]:shorter[k];
        double a=0,b=0,norm=0;
        for(int j=n-1;j>=0;j--) {
            a+=f[n-1-j]; b+=f[n+j];
            norm+=__builtin_fabs(f[n-1-j])+__builtin_fabs(f[n+j]);
            if(j>0) {
                if(__builtin_fabs(a)>bound[j])bound[j]=(float)__builtin_fabs(a);
                if(__builtin_fabs(b)>bound[j])bound[j]=(float)__builtin_fabs(b);
            }
        }
        if(a<0||b<0||a+b>1.000001||norm>3)return 0;
    }
    return 1;
}
static int near_peak(unsigned mid) {
    unsigned next=(mid+1)&(ring-1);
    float high=0;
    for(int c=0;c<2;c++) {
        float l=__builtin_fabsf((float)samples[mid][c]);
        float r=__builtin_fabsf((float)samples[next][c]);
        if(l>high)high=l;
        if(r>high)high=r;
    }
    for(int j=1;j<half;j++)
        high+=bound[j]*(slopes[(next-j)&(ring-1)]+slopes[(next+j)&(ring-1)]);
    // Margin for float rounding, including the original 64-tap dot
    // products. A skipped sample cannot trigger the .992 guard below.
    return high>=.98f*8388608;
}
#endif
#define API(n) __attribute__((export_name(#n)))
API(input) unsigned char *input(void){return block;}
API(output) unsigned char *output(void){return pcm;}
API(capacity) int capacity(void){return sizeof(pcm);}
API(reset) void reset(void){
    aptx_reset(&decoder);
    memset(samples,0,sizeof(samples));
#ifndef SONGFROG_FULL_SCAN
    bounded=bounds();
    memset(slopes,0,sizeof(slopes));
#endif
    memset(reduction,0,sizeof(reduction));
    priming=LATENCY_SAMPLES;waiting=look;
    cursor=0;peak=0;
}

static void measure(unsigned mid) {
    for(int c=0;c<2;c++) {
        float maximum=__builtin_fabsf((float)samples[mid][c]);
        // First sample at 8x. Only near the ceiling, add the odd phases
        // for 16x precision. Check two filter lengths independently.
        for(int k=0;k<8;k++) {
            if(k==4 && maximum<.96f*8388608)break;
            float a=0,b=0;
            for(int i=0;i<64;i++) {
                float v=samples[(mid-31+i)&(ring-1)][c];
                a+=kernel[k][i]*v;
                if(k!=3)b+=kernel[k][63-i]*v;
            }
            if(__builtin_fabsf(a)>maximum)maximum=__builtin_fabsf(a);
            if(__builtin_fabsf(b)>maximum)maximum=__builtin_fabsf(b);
            a=b=0;
            for(int i=0;i<32;i++) {
                float v=samples[(mid-15+i)&(ring-1)][c];
                a+=shorter[k][i]*v;
                if(k!=3)b+=shorter[k][31-i]*v;
            }
            if(__builtin_fabsf(a)>maximum)maximum=__builtin_fabsf(a);
            if(__builtin_fabsf(b)>maximum)maximum=__builtin_fabsf(b);
        }
        if(maximum>peak)peak=maximum;
    }
}
static void inspect(unsigned mid) {
#ifndef SONGFROG_FULL_SCAN
    if(!bounded||near_peak(mid))
#endif
        measure(mid);
    if((mid&(group-1))!=group-1)return;
    // Leave ordinary music bit-for-bit unchanged. For a near-over only,
    // keep the stereo image and cover the entire interpolation footprint.
    // Overlapping corrections use the larger reduction, never their sum.
    if(peak>=.992f*8388608) {
        float amount=1.f-(.983f*8388608)/peak;
        for(int j=-ramp;j<group+ramp;j++) {
            int distance=j<0?-j:j<group?0:j-group+1;
            float x=distance<=half?1.f:(float)(ramp-distance)/(ramp-half);
            float effect=amount*x*x*(3.f-2.f*x);
            float *r=&reduction[(mid+1-group+j)&(ring-1)];
            if(effect>*r)*r=effect;
        }
    }
    peak=0;
}

static int push(int32_t l,int32_t r,int size) {
    unsigned t=cursor;
#ifndef SONGFROG_FULL_SCAN
    unsigned prev=(t-1)&(ring-1);
    float dl=__builtin_fabsf((float)l-samples[prev][0]);
    float dr=__builtin_fabsf((float)r-samples[prev][1]);
    slopes[t]=dl>dr?dl:dr;
#endif
    samples[t][0]=l;samples[t][1]=r;
    inspect((t-half)&(ring-1));
    unsigned slot=(t-look)&(ring-1);
    cursor=(t+1)&(ring-1);
    float gain=1.f-reduction[slot];
    reduction[slot]=0;
    if(waiting){--waiting;return size;}
    for(int c=0;c<2;c++) {
        int32_t s=(int32_t)__builtin_nearbyintf(samples[slot][c]*gain);
        // Saturation is a final backstop. A wide value must never wrap.
        uint32_t v=(uint32_t)clip_intp2(s,23);
        pcm[size++]=v;pcm[size++]=v>>8;pcm[size++]=v>>16;
    }
    return size;
}
API(decode) int decode(int bytes,int valid,int last){
    if(bytes<4||bytes>(int)sizeof(block)||bytes%4||valid<0||valid>bytes)return -1;
    int size=0;
    for(int i=0;i<bytes;i+=4) {
        int32_t frame[2][4];
        if(aptx_decode_samples(&decoder,block+i,frame))return -1;
        for(int j=0;j<4 && i+j<valid;j++) {
            if(priming){--priming;continue;}
            size=push(frame[0][j],frame[1][j],size);
        }
    }
    if(last)for(int j=0;j<look;j++)size=push(0,0,size);
    return size;
}
