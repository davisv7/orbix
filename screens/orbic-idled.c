/* orbic-idled: watch /dev/input/event* and start orbic-screens after N
 * seconds of inactivity. orbic-screens exits on button press, after
 * which we resume qt_daemon and go back to watching. */
#define _POSIX_C_SOURCE 200809L
#include <stdio.h>
#include <stdarg.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <fcntl.h>
#include <poll.h>
#include <signal.h>
#include <sys/types.h>
#include <sys/wait.h>
#include <sys/stat.h>
#include <time.h>
#include <errno.h>
#include <dirent.h>
#include <linux/input.h>

static volatile int running = 1;
static void stop(int s){ (void)s; running = 0; }

static void system_log(const char *fmt, ...){
    FILE *f = fopen("/data/hacks/var/idled.log", "a");
    if (!f) return;
    char ts[32]; time_t t = time(NULL);
    strftime(ts, sizeof ts, "%FT%TZ", gmtime(&t));
    va_list ap; va_start(ap, fmt);
    fprintf(f, "%s ", ts);
    vfprintf(f, fmt, ap);
    fputc('\n', f);
    va_end(ap);
    fclose(f);
}

static int open_input_events(int fds[], int cap){
    /* open event0..event3 if present */
    int n = 0;
    for (int i=0; i<cap; i++) {
        char p[32]; snprintf(p, sizeof p, "/dev/input/event%d", i);
        int fd = open(p, O_RDONLY | O_NONBLOCK);
        if (fd >= 0) fds[n++] = fd;
    }
    return n;
}

/* Returns 1 if an input event occurred (consumes queue). */
static int drain_inputs(int *fds, int nfds){
    int seen = 0;
    struct input_event ev;
    for (int i=0; i<nfds; i++) {
        while (read(fds[i], &ev, sizeof ev) == (ssize_t)sizeof ev) {
            if (ev.type != EV_SYN) seen = 1;
        }
    }
    return seen;
}

static pid_t spawn(char *const argv[]){
    pid_t pid = fork();
    if (pid == 0) {
        execv(argv[0], argv);
        _exit(127);
    }
    return pid;
}

static void run_screensaver(int idle_s){
    system_log("idle %d sec; starting screensaver", idle_s);
    /* pause qt */
    pid_t qp = spawn((char *const[]){ "/bin/busybox", "killall", "-STOP", "qt_daemon", NULL });
    if (qp > 0) waitpid(qp, NULL, 0);
    pid_t qp2 = spawn((char *const[]){ "/bin/busybox", "killall", "-STOP", "qt_process", NULL });
    if (qp2 > 0) waitpid(qp2, NULL, 0);
    /* run screensaver; it exits on power-button press */
    pid_t sp = spawn((char *const[]){ "/data/hacks/bin/orbic-screens",
        "--cycle=10", "--screens=spiral,pixelart,qrwifi", NULL });
    if (sp > 0) waitpid(sp, NULL, 0);
    /* resume qt */
    pid_t qr = spawn((char *const[]){ "/bin/busybox", "killall", "-CONT", "qt_daemon", NULL });
    if (qr > 0) waitpid(qr, NULL, 0);
    pid_t qr2 = spawn((char *const[]){ "/bin/busybox", "killall", "-CONT", "qt_process", NULL });
    if (qr2 > 0) waitpid(qr2, NULL, 0);
    system_log("screensaver exited; qt resumed");
}

int main(int argc, char **argv){
    int idle_s = 60;
    for (int i=1; i<argc; i++)
        if (!strncmp(argv[i], "--idle=", 7)) idle_s = atoi(argv[i]+7);

    signal(SIGINT, stop); signal(SIGTERM, stop);
    /* let zombie children reap themselves since we waitpid synchronously */

    int fds[8]; int nfds = open_input_events(fds, 8);
    if (nfds == 0) { system_log("no input devices"); return 1; }
    system_log("started, %d input fds, idle=%ds", nfds, idle_s);

    struct timespec last; clock_gettime(CLOCK_MONOTONIC, &last);
    struct pollfd pfds[8];
    for (int i=0; i<nfds; i++) { pfds[i].fd = fds[i]; pfds[i].events = POLLIN; }

    while (running) {
        int r = poll(pfds, nfds, 1000);
        if (r > 0) {
            if (drain_inputs(fds, nfds))
                clock_gettime(CLOCK_MONOTONIC, &last);
        } else if (r == 0) {
            struct timespec now; clock_gettime(CLOCK_MONOTONIC, &now);
            if (now.tv_sec - last.tv_sec >= idle_s) {
                /* screensaver blocks until user presses button */
                run_screensaver(idle_s);
                /* reset the clock so we don't immediately re-arm */
                clock_gettime(CLOCK_MONOTONIC, &last);
            }
        }
    }
    for (int i=0; i<nfds; i++) close(fds[i]);
    return 0;
}
