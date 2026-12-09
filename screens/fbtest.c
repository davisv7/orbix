/* smallest possible test: paint RGB565 fb0 with a solid color.
 * argv[1] optionally sets color (hex rrggbb); default 0xff0000 (red). */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <fcntl.h>
#include <unistd.h>
#include <sys/mman.h>
#include <sys/ioctl.h>
#include <linux/fb.h>

static unsigned short rgb565(unsigned int rgb) {
    unsigned r = (rgb >> 16) & 0xff;
    unsigned g = (rgb >> 8)  & 0xff;
    unsigned b =  rgb        & 0xff;
    return ((r >> 3) << 11) | ((g >> 2) << 5) | (b >> 3);
}

int main(int argc, char **argv) {
    unsigned int color = (argc > 1) ? strtoul(argv[1], NULL, 16) : 0xff0000;
    int fd = open("/dev/fb0", O_RDWR);
    if (fd < 0) { perror("open fb0"); return 1; }

    struct fb_var_screeninfo vinfo;
    struct fb_fix_screeninfo finfo;
    if (ioctl(fd, FBIOGET_VSCREENINFO, &vinfo) < 0) { perror("vinfo"); return 1; }
    if (ioctl(fd, FBIOGET_FSCREENINFO, &finfo) < 0) { perror("finfo"); return 1; }
    printf("fb0: %ux%u, %u bpp, line=%u\n",
           vinfo.xres, vinfo.yres, vinfo.bits_per_pixel, finfo.line_length);

    size_t pixels = (size_t)vinfo.xres * vinfo.yres;
    size_t bytes  = (size_t)finfo.line_length * vinfo.yres;
    unsigned short *fb = mmap(NULL, bytes, PROT_READ | PROT_WRITE, MAP_SHARED, fd, 0);
    if (fb == MAP_FAILED) { perror("mmap"); return 1; }

    unsigned short px = rgb565(color);
    for (size_t i = 0; i < pixels; i++) fb[i] = px;

    munmap(fb, bytes);
    close(fd);
    return 0;
}
