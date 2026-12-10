// test3: log on sendto() to anything matching MY_SOCKET in dest OR on any
// watched fd. Also log recvfrom() by fd. No libc calls other than syscall().
#define _GNU_SOURCE
#include <string.h>
#include <sys/socket.h>
#include <sys/un.h>
#include <syscall.h>
#include <unistd.h>
#include <fcntl.h>
#include <stdint.h>

static char watched[4096] = {0};
static int logfd = -1;

__attribute__((constructor))
static void init(void) {
    logfd = syscall(SYS_open, "/tmp/ipcs_trace.log", O_WRONLY|O_CREAT|O_TRUNC|O_APPEND, 0644);
    if (logfd >= 0) syscall(SYS_write, logfd, "test3 loaded\n", 13);
}

static void log_line(const char *prefix, int fd, const void *buf, long n) {
    if (logfd < 0) return;
    char line[2048];
    static const char hex[] = "0123456789abcdef";
    int li = 0;
    while (*prefix && li < 50) line[li++] = *prefix++;
    char num[16]; int ti = 0; int v = fd;
    if (v == 0) num[ti++] = '0';
    else { while (v) { num[ti++] = '0' + (v % 10); v /= 10; } }
    line[li++] = ' '; line[li++] = 'f'; line[li++] = 'd'; line[li++] = '=';
    while (ti) line[li++] = num[--ti];
    line[li++] = ' '; line[li++] = 'n'; line[li++] = '=';
    v = (int)n; ti = 0;
    if (v == 0) num[ti++] = '0'; else { while (v) { num[ti++] = '0' + (v%10); v/=10; } }
    while (ti) line[li++] = num[--ti];
    line[li++] = ' ';
    // 1024 covers every currently-RE-captured endpoint (biggest is
    // WifiStationScan at n=928). Line buffer is 2048 and the li>1800
    // mid-line flush below keeps us from overrunning it.
    long cap = n > 1024 ? 1024 : n;
    const unsigned char *b = (const unsigned char*)buf;
    // write hex directly to fd in chunks to avoid line-buffer size limits
    for (long i = 0; i < cap; i++) {
        char hb[2] = {hex[b[i] >> 4], hex[b[i] & 0xf]};
        line[li++] = hb[0]; line[li++] = hb[1];
        if (li > 1800) {
            syscall(SYS_write, logfd, line, li);
            li = 0;
        }
    }
    line[li++] = '\n';
    syscall(SYS_write, logfd, line, li);
}

int connect(int fd, const struct sockaddr *addr, socklen_t len) {
    if (addr && addr->sa_family == AF_UNIX && fd >= 0 && fd < 4096) {
        const struct sockaddr_un *un = (const struct sockaddr_un*)addr;
        if (un->sun_path[0] && strstr(un->sun_path, "MY_SOCKET")) {
            watched[fd] = 1;
            log_line("connect", fd, un->sun_path, strlen(un->sun_path));
        }
    }
    return syscall(SYS_connect, fd, addr, len);
}

ssize_t sendto(int fd, const void *buf, size_t n, int flags,
               const struct sockaddr *to, socklen_t tolen) {
    int hit = 0;
    if (fd >= 0 && fd < 4096 && watched[fd]) hit = 1;
    if (!hit && to && to->sa_family == AF_UNIX) {
        const struct sockaddr_un *un = (const struct sockaddr_un*)to;
        if (un->sun_path[0] && strstr(un->sun_path, "MY_SOCKET")) hit = 1;
    }
    ssize_t r = syscall(SYS_sendto, fd, buf, n, flags, to, tolen);
    if (hit && r > 0) log_line("sendto", fd, buf, r);
    return r;
}

ssize_t recvfrom(int fd, void *buf, size_t n, int flags,
                 struct sockaddr *from, socklen_t *fromlen) {
    ssize_t r = syscall(SYS_recvfrom, fd, buf, n, flags, from, fromlen);
    if (fd >= 0 && fd < 4096 && watched[fd] && r > 0)
        log_line("recvfrom", fd, buf, r);
    return r;
}

ssize_t send(int fd, const void *buf, size_t n, int flags) {
    ssize_t r = syscall(SYS_sendto, fd, buf, n, flags, NULL, 0);
    if (fd >= 0 && fd < 4096 && watched[fd] && r > 0)
        log_line("send", fd, buf, r);
    return r;
}

ssize_t recv(int fd, void *buf, size_t n, int flags) {
    ssize_t r = syscall(SYS_recvfrom, fd, buf, n, flags, NULL, NULL);
    if (fd >= 0 && fd < 4096 && watched[fd] && r > 0)
        log_line("recv", fd, buf, r);
    return r;
}

ssize_t write(int fd, const void *buf, size_t n) {
    if (fd < 0 || fd >= 4096 || !watched[fd])
        return syscall(SYS_write, fd, buf, n);
    ssize_t r = syscall(SYS_write, fd, buf, n);
    if (r > 0) log_line("write", fd, buf, r);
    return r;
}

ssize_t read(int fd, void *buf, size_t n) {
    if (fd < 0 || fd >= 4096 || !watched[fd])
        return syscall(SYS_read, fd, buf, n);
    ssize_t r = syscall(SYS_read, fd, buf, n);
    if (r > 0) log_line("read", fd, buf, r);
    return r;
}
