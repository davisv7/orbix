/* orbic-screens: cycling screensaver for RC400L 128x128 RGB565 LCD.
 * Draws directly to /dev/fb0. Screens: spiral, qrwifi, pixelart.
 * Exits on power-button press (/dev/input/event2). */
#define _POSIX_C_SOURCE 200809L
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <stdbool.h>
#include <stdint.h>
#include <math.h>
#include <dirent.h>
#include <fcntl.h>
#include <unistd.h>
#include <errno.h>
#include <sys/mman.h>
#include <sys/ioctl.h>
#include <sys/stat.h>
#include <sys/time.h>
#include <poll.h>
#include <signal.h>
#include <time.h>
#include <linux/fb.h>
#include <linux/input.h>
#include "qrcodegen.h"

#define POWER_INPUT "/dev/input/event2"

struct fb { int fd; unsigned short *mem; int w, h; size_t bytes; };
static int fb_open(struct fb *f){
    f->fd = open("/dev/fb0", O_RDWR); if (f->fd < 0) return -1;
    struct fb_var_screeninfo v; struct fb_fix_screeninfo fi;
    if (ioctl(f->fd, FBIOGET_VSCREENINFO, &v) < 0) return -1;
    if (ioctl(f->fd, FBIOGET_FSCREENINFO, &fi) < 0) return -1;
    f->w = v.xres; f->h = v.yres;
    f->bytes = (size_t)fi.line_length * v.yres;
    if (ioctl(f->fd, FBIOBLANK, FB_BLANK_UNBLANK) < 0) {} /* best-effort wake */
    f->mem = mmap(NULL, f->bytes, PROT_READ|PROT_WRITE, MAP_SHARED, f->fd, 0);
    return (f->mem == MAP_FAILED) ? -1 : 0;
}
static void fb_close(struct fb *f){ munmap(f->mem, f->bytes); close(f->fd); }
static inline unsigned short rgb565(unsigned r, unsigned g, unsigned b){
    return ((r>>3)<<11) | ((g>>2)<<5) | (b>>3);
}
static inline void pset(struct fb *f, int x, int y, unsigned short c){
    if ((unsigned)x < (unsigned)f->w && (unsigned)y < (unsigned)f->h) f->mem[y*f->w + x] = c;
}
static void fb_clear(struct fb *f, unsigned short c){
    size_t n = (size_t)f->w * f->h;
    for (size_t i=0;i<n;i++) f->mem[i] = c;
}
static void fb_fill(struct fb *f, int x, int y, int w, int h, unsigned short c){
    for (int yy=y; yy<y+h; yy++)
        for (int xx=x; xx<x+w; xx++)
            pset(f, xx, yy, c);
}

static void screen_spiral(struct fb *f, float phase){
    fb_clear(f, 0);
    float cx = f->w/2.0f, cy = f->h/2.0f;
    for (float t = 0.0f; t < 7.0f*3.14159f; t += 0.02f) {
        float r = 1.4f * t;
        if (r > f->w/2.0f - 2) break;
        float phi = t + phase;
        int x = (int)(cx + r * cosf(phi));
        int y = (int)(cy + r * sinf(phi));
        unsigned R = 128 + (unsigned)(127 * sinf(phi * 0.7f));
        unsigned G = 128 + (unsigned)(127 * sinf(phi * 0.7f + 2.094f));
        unsigned B = 128 + (unsigned)(127 * sinf(phi * 0.7f + 4.189f));
        unsigned short c = rgb565(R, G, B);
        for (int dy=-1; dy<=1; dy++)
            for (int dx=-1; dx<=1; dx++)
                pset(f, x+dx, y+dy, c);
    }
}
static void screen_qr(struct fb *f, const char *text){
    uint8_t buf[qrcodegen_BUFFER_LEN_MAX];
    uint8_t tmp[qrcodegen_BUFFER_LEN_MAX];
    bool ok = qrcodegen_encodeText(text, tmp, buf,
        qrcodegen_Ecc_LOW,
        qrcodegen_VERSION_MIN, qrcodegen_VERSION_MAX,
        qrcodegen_Mask_AUTO, true);
    if (!ok) { fb_clear(f, rgb565(60,0,0)); return; }
    int qs = qrcodegen_getSize(buf);
    int scale = (f->w - 12) / (qs + 2); if (scale < 1) scale = 1;
    int pix = qs * scale;
    int ox = (f->w - pix) / 2, oy = (f->h - pix) / 2;
    fb_clear(f, 0xffff);
    for (int y=0; y<qs; y++)
        for (int x=0; x<qs; x++)
            if (qrcodegen_getModule(buf, x, y))
                fb_fill(f, ox + x*scale, oy + y*scale, scale, scale, 0x0000);
}

/* pixelart: show a single 128x128 RGB565 file (32768 bytes) full-screen */
static int screen_pixelart_file(struct fb *f, const char *path){
    int fd = open(path, O_RDONLY);
    if (fd < 0) return -1;
    ssize_t n = read(fd, f->mem, f->bytes);
    close(fd);
    return (n == (ssize_t)f->bytes) ? 0 : -1;
}

/* list *.rgb565 files sorted by name in a directory */
static int list_pixelart(const char *dir, char ***out, int *out_n){
    DIR *d = opendir(dir); if (!d) return -1;
    char **items = NULL; int n = 0, cap = 0;
    struct dirent *e;
    while ((e = readdir(d))) {
        const char *name = e->d_name;
        size_t L = strlen(name);
        if (L < 8) continue;
        if (strcmp(name + L - 7, ".rgb565")) continue;
        if (n == cap) { cap = cap ? cap*2 : 8; items = realloc(items, (size_t)cap * sizeof *items); }
        char buf[256]; snprintf(buf, sizeof buf, "%s/%s", dir, name);
        items[n++] = strdup(buf);
    }
    closedir(d);
    // sort by name
    for (int i=1; i<n; i++) {
        char *v = items[i]; int j = i;
        while (j > 0 && strcmp(items[j-1], v) > 0) { items[j] = items[j-1]; j--; }
        items[j] = v;
    }
    *out = items; *out_n = n;
    return 0;
}

/* input: power-button watcher */
static int input_open(void){ return open(POWER_INPUT, O_RDONLY | O_NONBLOCK); }
static bool input_pressed(int fd){
    if (fd < 0) return false;
    struct input_event ev;
    while (read(fd, &ev, sizeof ev) == (ssize_t)sizeof ev)
        if (ev.type == EV_KEY && ev.value == 1) return true;
    return false;
}

static int build_wifi_payload(const char *path, char *out, size_t cap){
    FILE *fp = fopen(path, "r"); if (!fp) return -1;
    char ssid[64] = {0}, psk[128] = {0};
    if (!fgets(ssid, sizeof ssid, fp)) { fclose(fp); return -1; }
    if (!fgets(psk,  sizeof psk,  fp)) { fclose(fp); return -1; }
    fclose(fp);
    for (int i=(int)strlen(ssid)-1;i>=0 && (ssid[i]=='\n'||ssid[i]=='\r');i--) ssid[i]=0;
    for (int i=(int)strlen(psk)-1; i>=0 && (psk[i] =='\n'||psk[i] =='\r');i--) psk[i]=0;
    int n = snprintf(out, cap, "WIFI:T:WPA;S:%s;P:%s;;", ssid, psk);
    return (n > 0 && (size_t)n < cap) ? 0 : -1;
}

int main(int argc, char **argv){
    int cycle_s = 15;
    const char *wifi_file = "/data/hacks/etc/wifi-creds.txt";
    const char *pixelart_dir = "/data/hacks/etc/pixelart";
    const char *screens = "spiral,pixelart,qrwifi";
    for (int i=1; i<argc; i++) {
        if (!strncmp(argv[i], "--cycle=", 8)) cycle_s = atoi(argv[i]+8);
        else if (!strncmp(argv[i], "--screens=", 10)) screens = argv[i]+10;
        else if (!strncmp(argv[i], "--wifi=", 7)) wifi_file = argv[i]+7;
        else if (!strncmp(argv[i], "--pixelart=", 11)) pixelart_dir = argv[i]+11;
    }

    struct fb f;
    if (fb_open(&f) < 0) { perror("fb"); return 1; }
    int ifd = input_open();

    char screens_buf[256]; strncpy(screens_buf, screens, sizeof screens_buf - 1);
    screens_buf[sizeof screens_buf - 1] = 0;
    const char *order[8]; int n_screens = 0;
    for (char *tok = strtok(screens_buf, ","); tok && n_screens < 8; tok = strtok(NULL, ","))
        order[n_screens++] = tok;
    if (n_screens == 0) { fprintf(stderr, "no screens\n"); return 1; }

    char qr_text[384];
    if (build_wifi_payload(wifi_file, qr_text, sizeof qr_text) < 0)
        snprintf(qr_text, sizeof qr_text, "WIFI:T:nopass;S:(no creds file);;");

    char **pixelart = NULL; int pixelart_n = 0; int pixelart_idx = 0;
    list_pixelart(pixelart_dir, &pixelart, &pixelart_n);

    float phase = 0.0f;
    struct timespec sl_anim = { .tv_sec = 0, .tv_nsec = 40*1000*1000 };    // 25fps
    struct timespec sl_still = { .tv_sec = 0, .tv_nsec = 200*1000*1000 };  // 5hz input poll
    int screen_idx = 0;
    struct timespec t_switch; clock_gettime(CLOCK_MONOTONIC, &t_switch);

    while (1) {
        if (input_pressed(ifd)) break;
        struct timespec now; clock_gettime(CLOCK_MONOTONIC, &now);
        if (now.tv_sec - t_switch.tv_sec >= cycle_s) {
            screen_idx = (screen_idx + 1) % n_screens;
            t_switch = now;
            // on each cycle, if landing on pixelart, advance to next image
            if (!strcmp(order[screen_idx], "pixelart") && pixelart_n > 0)
                pixelart_idx = (pixelart_idx + 1) % pixelart_n;
            // re-check wifi creds
            build_wifi_payload(wifi_file, qr_text, sizeof qr_text);
        }
        const char *name = order[screen_idx];
        if (!strcmp(name, "spiral")) {
            screen_spiral(&f, phase); phase += 0.08f;
            nanosleep(&sl_anim, NULL);
        } else if (!strcmp(name, "qrwifi")) {
            screen_qr(&f, qr_text);
            nanosleep(&sl_still, NULL);
        } else if (!strcmp(name, "pixelart")) {
            if (pixelart_n > 0) screen_pixelart_file(&f, pixelart[pixelart_idx]);
            else fb_clear(&f, rgb565(60, 60, 60));
            nanosleep(&sl_still, NULL);
        } else {
            fb_clear(&f, 0x001f);
            nanosleep(&sl_still, NULL);
        }
    }

    fb_clear(&f, 0);
    fb_close(&f);
    if (ifd >= 0) close(ifd);
    for (int i=0;i<pixelart_n;i++) free(pixelart[i]);
    free(pixelart);
    return 0;
}
