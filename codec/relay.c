// Decode one bounded interval from the already-open file descriptor.
// Output is AAC-LC in ADTS frames. All media stays in memory.
#define DR_FLAC_IMPLEMENTATION
#define DR_FLAC_NO_OGG
#define DR_FLAC_NO_SIMD
#define DR_FLAC_NO_WCHAR
#include "dr_flac.h"
#include "aacenc_lib.h"
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <unistd.h>
#include <sys/stat.h>
#include <sys/prctl.h>
#include <signal.h>

#include "fir.h"
static int32_t pcm[(4096+8*halfWidth)*2];
static int16_t output[1024*2];
static unsigned char adts[8192];

// A fixed 0.5 dB margin for AAC reconstruction peaks on loud masters.
// No peak tracking, compression, EQ, or per-song volume changes.
static int16_t quantize(int64_t sum) {
    // Input is in 24-bit PCM units with 20 fractional bits. The Q15
    // gain is fixed across tracks. Round once when converting to 16 bits.
    int v=(int)((sum*30935+(1LL<<42))>>43);
    return v>32767 ? 32767 : v< -32768 ? -32768 : v;
}

static inline void downsample(int factor, int channels) {
    const int center=halfWidth*factor;
    const int32_t *filter=factor==2 ? fir2 : fir4;
    for (int i=0; i<1024; ++i) {
        for (int c=0; c<channels; ++c) {
            const int32_t *p=pcm+(i*factor+center)*channels+c;
            // dr_flac left-aligns samples in 32 bits. Keep 24 until
            // after filtering, then round just once for the AAC input.
            int64_t sum=(int64_t)(p[0]>>8)*filter[0];
            for (int j=1; j<center; j+=factor) {
                for (int k=j; k<j+factor-1; ++k) {
                    int step=k*channels;
                    int32_t pair=(p[-step]>>8)+(p[step]>>8);
                    sum+=(int64_t)pair*filter[k];
                }
            }
            output[i*channels+c]=quantize(sum);
        }
    }
    memcpy(pcm,pcm+1024*factor*channels,2*center*channels*sizeof(*pcm));
}

extern int thumbnail(void);
int main(int argc, char **argv) {
    if(argc==2 && !strcmp(argv[1],"thumbnail"))return thumbnail();
    if (argc!=4) return 2;
    prctl(PR_SET_PDEATHSIG,SIGTERM);
    struct stat file;
    if (fstat(3,&file)!=0 || !S_ISREG(file.st_mode)) return 3;
    unsigned long long sample = strtoull(argv[1],NULL,10);
    unsigned count = strtoul(argv[2],NULL,10);
    int files=atoi(argv[3]), fd=3;
    if (count==0 || count>5000000 || files<1 || files>128) return 4;
    drflac *src = drflac_open_file("/proc/self/fd/3",NULL);
    if (!src) return 5;
    int channels = src->channels;
    if (channels!=1 && channels!=2) return 6;
    int factor = src->sampleRate>96000 ? 4 : src->sampleRate>48000 ? 2 : 1;
    int rate = src->sampleRate/factor;
    if (rate*factor!=src->sampleRate || (rate!=44100 && rate!=48000 && rate!=32000)) return 7;
    HANDLE_AACENCODER enc=NULL;
    if (aacEncOpen(&enc,1,channels)!=AACENC_OK) return 9;
    // Match streamFormat.kbps in stream.go. Leave space for the bit reservoir at 32 kHz.
    int bitrate=channels*(rate==32000 ? 176000 : 224000);
    if (aacEncoder_SetParam(enc,AACENC_AOT,AOT_AAC_LC)!=AACENC_OK ||
        aacEncoder_SetParam(enc,AACENC_SAMPLERATE,rate)!=AACENC_OK ||
        aacEncoder_SetParam(enc,AACENC_CHANNELMODE,channels==1?MODE_1:MODE_2)!=AACENC_OK ||
        aacEncoder_SetParam(enc,AACENC_BITRATE,bitrate)!=AACENC_OK ||
        aacEncoder_SetParam(enc,AACENC_TRANSMUX,TT_MP4_ADTS)!=AACENC_OK ||
        aacEncoder_SetParam(enc,AACENC_BANDWIDTH,rate==32000 ? 16000 : 20000)!=AACENC_OK ||
        aacEncoder_SetParam(enc,AACENC_AFTERBURNER,1)!=AACENC_OK) return 10;
    if(aacEncEncode(enc,NULL,NULL,NULL,NULL)!=AACENC_OK) return 11;
    AACENC_InfoStruct info={0};
    if(aacEncInfo(enc,&info)!=AACENC_OK || info.frameLength!=1024 ||
        info.nDelay!=1600 || aacEncoder_GetParam(enc,AACENC_BITRATE)!=bitrate) {
        return 12;
    }
    int n=channels*1024, cb=n*sizeof(*output), elem=sizeof(*output), inID=IN_AUDIO_DATA;
    int cap=sizeof(adts), byte=1, outID=OUT_BITSTREAM_DATA;
    void *source=output,*dest=adts;
    AACENC_BufDesc in={1,&source,&inID,&cb,&elem};
    AACENC_BufDesc out={1,&dest,&outID,&cap,&byte};
    AACENC_InArgs args={n,0};
    // Keep a single filter and encoder alive across track boundaries.
    // Any preroll after a seek is removed by the caller before serving audio.
    // Align sample zero to the first retained frame. The core delays
    // 1600 samples and the symmetric filter adds halfWidth output samples.
    const unsigned skip=2;
    const unsigned lead=skip*1024-info.nDelay-(factor>1 ? halfWidth : 0);
    if(sample && !drflac_seek_to_pcm_frame(src,sample)) return 14;
    int hz=src->sampleRate;
    char path[48];
    unsigned emitted=0;
    const int pulse=getenv("SONGFROG_PULSE")!=NULL;
    int low=0;
    unsigned char levels[4]={0};
    for (unsigned k=0;k<count+skip;++k) {
        int32_t *p=factor==1 ? pcm : pcm+2*halfWidth*factor*channels;
        unsigned need=factor*1024;
        // Both static input buffers start zero-filled.
        unsigned got=k==0 ? lead*factor : 0;
        while(got<need && src) {
            got+=drflac_read_pcm_frames_s32(src,need-got,p+got*channels);
            if(got==need) break;
            if(src->currentPCMFrame<src->totalPCMFrameCount) return 15;
            drflac_close(src); src=NULL;
            if(++fd<3+files) {
                snprintf(path,sizeof(path),"/proc/self/fd/%d",fd);
                src=drflac_open_file(path,NULL);
                if(!src || src->channels!=channels || src->sampleRate!=hz) return 19;
            }
        }
        if(got<need) memset(p+got*channels,0,(need-got)*channels*sizeof(*p));
        if(factor==1) {
            for(int i=0;i<n;++i) output[i]=quantize((int64_t)(p[i]>>8)*(1<<20));
        } else if(factor==2) downsample(2,channels);
        else downsample(4,channels);
        // A single low-band envelope byte per 1024 samples. Pass it over
        // the pipe only. Never touch the encoded audio or fork a decoder.
        if(pulse) {
            unsigned power=0;
            for(int i=0;i<1024;i++) {
                int x=output[i*channels];
                if(channels==2) x=(x+output[i*channels+1])/2;
                low+=(x-low)>>5;
                power+=abs(low)+abs(x)/6;
            }
            power/=1024;
            unsigned val=0;
            while(power>31) { val+=20; power>>=1; }
            levels[k%4]=val+power/2;
        }
        AACENC_OutArgs ret={0};
        if(aacEncEncode(enc,&in,&out,&args,&ret)!=AACENC_OK || ret.numInSamples!=n ||
           ret.numOutBytes<7 || ret.numOutBytes>(int)sizeof(adts)) return 16;
        size_t len=(size_t)ret.numOutBytes;
        if (emitted++>=skip) {
            if(pulse && fputc(levels[(k-skip)%4],stdout)==EOF) return 17;
            if(fwrite(adts,1,len,stdout)!=len) return 17;
        }
    }
    if(src)drflac_close(src);
    aacEncClose(&enc);
    return emitted==count+skip && fflush(stdout)==0 ? 0 : 18;
}
