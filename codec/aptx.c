// SPDX-License-Identifier: GPL-3.0-or-later
// A standalone raw stereo aptX encoder. Only the caller's opened files are
// consumed. The clock is shared across file boundaries. No on-card cache.
#define DR_FLAC_IMPLEMENTATION
#define DR_FLAC_NO_OGG
#define DR_FLAC_NO_SIMD
#define DR_FLAC_NO_WCHAR
#include "dr_flac.h"
#include "encode.h"
#include <unistd.h>
#include <signal.h>
#include <sys/stat.h>
#include <sys/prctl.h>
#include <math.h>
#include "fir.h"

enum { batch=4096, radius=128, phases=160, step=48000, hold=64 };
static int32_t history[(batch*4+radius*2+1)*2], taps[phases][2*radius];
static int32_t input[hold+batch+96][2];
static unsigned char encoded[hold+batch+96+64];
static drflac *src;
static int hz, fd=3, files, width, divisor;
static double i0(double x) {
    double term=1, sum=1;
    for(int k=1;k<24;k++) { term*=x*x/(4*k*k); sum+=term; }
    return sum;
}
// Polyphase sinc, Kaiser beta 9, 32 zero crossings on either side.
// 96/192 kHz use the same downsampling kernel as the existing AAC input.
static void filters(void) {
    int a=hz,b=step;
    while(b) { int r=a%b; a=b; b=r; }
    divisor=a;
    if(step/a>phases)exit(8);
    width=32*((hz+step-1)/step);
    if(hz==96000 || hz==192000) {
        const int32_t *filter=hz==96000?fir2:fir4;
        for(int i=0;i<2*width;i++) taps[0][i]=filter[abs(i+1-width)];
        return;
    }
    double fc=fmin(1.,(double)step/hz);
    if(hz%step)fc*=.94;
    double den=i0(9);
    for(int p=0;p<step/a;p++) {
        double k[2*radius],sum=0;
        for(int i=-width;i<width;i++) {
            double x=i+1-(double)p*a/step;
            double w=x/width;
            double z=x*fc*3.141592653589793;
            k[i+width]=fc*(z==0?1:sin(z)/z)*i0(9*sqrt(fmax(0,1-w*w)))/den;
            sum+=k[i+width];
        }
        int adjust=1<<20;
        for(int i=0;i<width*2;i++) {
            taps[p][i]=(int32_t)lround(k[i]*(1<<20)/sum);
            adjust-=taps[p][i];
        }
        taps[p][width-1]+=adjust;
    }
}
static int openNext(void) {
    struct stat f;
    char path[48];
    if(fstat(fd,&f)!=0||!S_ISREG(f.st_mode))return 0;
#ifdef __APPLE__
    snprintf(path,sizeof(path),"/dev/fd/%d",fd);
#else
    snprintf(path,sizeof(path),"/proc/self/fd/%d",fd);
#endif
    src=drflac_open_file(path,NULL);
    return src && src->channels==2 && (!hz || src->sampleRate==(unsigned)hz);
}
static int refill(int32_t *p,int n) {
    while(n>0 && src) {
        int got=(int)drflac_read_pcm_frames_s32(src,n,p);
        n-=got; p+=got*2;
        if(!n)break;
        if(src->currentPCMFrame<src->totalPCMFrameCount)return 0;
        drflac_close(src); src=NULL;
        if(++fd<files+3 && !openNext())return 0;
    }
    if(n>0)memset(p,0,n*2*sizeof(*p));
    return 1;
}
static inline void pack(int pos,int64_t v) {
    // Match the fixed 0.5 dB headroom and rounding of SongFrog's blind test.
    int s=(int)((v*30935+(1LL<<42))>>43);
    input[pos/2][pos%2]=s*256;
}
// Sinc resampling can itself produce a value outside the source range.
// Keep it wide. Only for an actual overflow, taper both channels around
// that group before the encoder. Carry both sides across read boundaries.
static void protect_input(int first,int count,int send) {
    static uint16_t reduction[batch+96+3*hold];
    for(int i=first;i<count;i+=16) {
        int end=i+16<count?i+16:count, peak=0;
        for(int j=i;j<end;j++)for(int c=0;c<2;c++) {
            int a=abs(input[j][c]>>8);
            if(a>peak)peak=a;
        }
        if(peak<=32767)continue;
        unsigned amount=65536u-(32766u<<16)/peak;
        for(int j=i>hold?i-hold:0;j<end+hold;j++) {
            int d=j<i?i-j:j<end?0:j-end+1;
            unsigned r=amount*(hold-d)/hold;
            if(r>reduction[j])reduction[j]=r;
        }
    }
    for(int i=0;i<send;i++)if(reduction[i]) {
        for(int c=0;c<2;c++)
            input[i][c]=(int32_t)(((int64_t)input[i][c]*(65536-reduction[i])+32768)>>16);
    }
    if(send<count) {
        memmove(reduction,reduction+send,2*hold*sizeof(*reduction));
        memset(reduction+2*hold,0,send*sizeof(*reduction));
    }
}
int main(int argc,char **argv) {
    if(argc!=4)return 2;
    prctl(PR_SET_PDEATHSIG,SIGTERM);
    uint64_t jump=strtoull(argv[1],NULL,10), left=strtoull(argv[2],NULL,10);
    files=atoi(argv[3]);
    if(files<1||files>128||!left||left>(1ULL<<34)||!openNext())return 3;
    hz=src->sampleRate;
    if(hz!=32000&&hz!=44100&&hz!=48000&&hz!=88200&&hz!=96000&&hz!=176400&&hz!=192000)return 4;
    if(hz!=step)filters();else divisor=step;
    if(jump && !drflac_seek_to_pcm_frame(src,jump))return 5;
    start_encoder();
    int phase=0, saved=0;
    if(width && !refill(history+2*width,width+1))return 9;
    while(left) {
        int n=left>=batch?batch:(int)left, end=(phase+n*hz)/step;
        if(!refill(history+4*width+(width?2:0),end))return 10;
        int pos=0;
        for(int j=0;j<n;j++) {
            int32_t *v=history+2*pos;
            if(!width) {
                pack((saved+j)*2,(int64_t)(v[0]>>8)*(1<<20));
                pack((saved+j)*2+1,(int64_t)(v[1]>>8)*(1<<20));
            } else {
                const int32_t *f=taps[phase/divisor];
                int64_t l=0,r=0;
                for(int i=0;i<2*width;i++) {
                    l+=(int64_t)f[i]*(v[2*i+2]>>8);
                    r+=(int64_t)f[i]*(v[2*i+3]>>8);
                }
                pack((saved+j)*2,l);pack((saved+j)*2+1,r);
            }
            phase+=hz;pos+=phase/step;phase%=step;
        }
        if(width)memmove(history,history+end*2,(4*width+2)*sizeof(*history));
        left-=n;
        // Include the codec tail in peak analysis. Only the final chunk
        // carries alignment padding and the 23 drain codewords.
        int frames=left?n:((n+3)&~3)+92;
        memset(input+saved+n,0,(frames-n)*sizeof(*input));
        int total=saved+frames;
        int send=total-(width && left?hold:0);
        if(width)protect_input(saved,total,send);
        size_t written=encode_stereo(input,send,encoded,!left);
        saved=total-send;
        if(saved)memmove(input,input+send,saved*sizeof(*input));
        if(fwrite(encoded,1,written,stdout)!=written)return 11;
    }
    if(fflush(stdout))return 12;
    if(src)drflac_close(src);
    return 0;
}
