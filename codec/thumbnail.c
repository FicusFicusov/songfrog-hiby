// Decode large baseline photographs at 1/8 resolution, one scanline at a time.
// The helper is single-use. libjpeg exits on malformed input in this process.
#include <stdio.h>
#include <stdlib.h>
#include <unistd.h>
#include <sys/resource.h>
#include <jpeglib.h>

int thumbnail(void) {
    struct rlimit ceiling={8<<20,8<<20};
    if (setrlimit(RLIMIT_AS,&ceiling)) return 1;
    struct jpeg_decompress_struct src={0};
    struct jpeg_error_mgr err;
    src.err=jpeg_std_error(&err);
    jpeg_create_decompress(&src);
    jpeg_stdio_src(&src,stdin);
    if (jpeg_read_header(&src,TRUE)!=JPEG_HEADER_OK ||
        src.image_width>8192 || src.image_height>8192 ||
        src.image_width*src.image_height>40000000 || src.progressive_mode ||
        jpeg_has_multiple_scans(&src)) return 2;
    src.scale_num=1;
    src.scale_denom=8;
    src.out_color_space=JCS_RGB;
    src.do_fancy_upsampling=FALSE;
    src.do_block_smoothing=FALSE;
    if (!jpeg_start_decompress(&src) || src.output_width>1024 ||
        src.output_height>1024 || src.output_components!=3) return 3;
    unsigned size=src.output_width<src.output_height?src.output_width:src.output_height;
    unsigned x0=(src.output_width-size)/2,y0=(src.output_height-size)/2,j=0;
    JSAMPLE line[3*1024],rgb[240*3];
    JSAMPROW row=line;
    while (src.output_scanline<src.output_height) {
        unsigned y=src.output_scanline;
        if (!jpeg_read_scanlines(&src,&row,1))return 4;
        while(j<240 && y==y0+(2*j+1)*size/480){
            for(unsigned i=0;i<240;i++){
                unsigned x=x0+(2*i+1)*size/480;
                for(int c=0;c<3;c++) rgb[3*i+c]=line[3*x+c];
            }
            if(fwrite(rgb,1,sizeof(rgb),stdout)!=sizeof(rgb))return 5;
            j++;
        }
    }
    jpeg_finish_decompress(&src);
    jpeg_destroy_decompress(&src);
    return j==240 && fflush(stdout)==0 && !err.num_warnings ? 0 : 6;
}
