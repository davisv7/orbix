/* animated Archimedean spiral on /dev/fb0 (128x128 RGB565). */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <math.h>
#include <fcntl.h>
#include <unistd.h>
#include <sys/mman.h>
#include <sys/ioctl.h>
#include <signal.h>
#include <time.h>
#include <linux/fb.h>

static volatile int running = 1;
static void stop(int s){ (void)s; running = 0; }

static inline unsigned short rgb565(unsigned r, unsigned g, unsigned b){
    return ((r>>3)<<11) | ((g>>2)<<5) | (b>>3);
}

static inline void pset(unsigned short *fb, int w, int h, int x, int y, unsigned short c){
    if ((unsigned)x < (unsigned)w && (unsigned)y < (unsigned)h) fb[y*w + x] = c;
}

int main(void) {
    int fd = open("/dev/fb0", O_RDWR);
    if (fd < 0) { perror("open fb0"); return 1; }
    struct fb_var_screeninfo v; struct fb_fix_screeninfo f;
    ioctl(fd, FBIOGET_VSCREENINFO, &v); ioctl(fd, FBIOGET_FSCREENINFO, &f);
    size_t bytes = (size_t)f.line_length * v.yres;
    unsigned short *fb = mmap(NULL, bytes, PROT_READ|PROT_WRITE, MAP_SHARED, fd, 0);
    if (fb == MAP_FAILED) { perror("mmap"); return 1; }

    signal(SIGINT, stop); signal(SIGTERM, stop);

    int W = v.xres, H = v.yres;
    float cx = W/2.0f, cy = H/2.0f;
    float a = 0.0f;  // phase
    float b = 1.4f;  // spiral tightness
    struct timespec sl = { .tv_sec=0, .tv_nsec=40*1000*1000 }; // 40ms = ~25fps

    while (running) {
        // clear to black
        memset(fb, 0, bytes);
        // draw spiral: r = b*theta, theta in [0, 6pi], small step
        for (float t = 0.0f; t < 7.0f*3.14159f; t += 0.02f) {
            float r = b * t;
            if (r > W/2.0f - 2) break;
            float phi = t + a;
            int x = (int)(cx + r * cosf(phi));
            int y = (int)(cy + r * sinf(phi));
            // colored by angle for a hypnotic effect
            unsigned R = (unsigned)(128 + 127 * sinf(phi * 0.7f));
            unsigned G = (unsigned)(128 + 127 * sinf(phi * 0.7f + 2.094f));
            unsigned B = (unsigned)(128 + 127 * sinf(phi * 0.7f + 4.189f));
            unsigned short c = rgb565(R, G, B);
            // 3x3 thick line
            for (int dy=-1; dy<=1; dy++)
                for (int dx=-1; dx<=1; dx++)
                    pset(fb, W, H, x+dx, y+dy, c);
        }
        a += 0.08f;  // rotate the spiral
        nanosleep(&sl, NULL);
    }
    munmap(fb, bytes); close(fd);
    return 0;
}
