__asm__(".symver __libc_start_main_v24, __libc_start_main@GLIBC_2.4");
extern int __libc_start_main_v24(int (*main)(int, char **, char **),
                                 int argc, char **argv,
                                 int (*init)(int, char **, char **),
                                 void (*fini)(void),
                                 void (*rtld_fini)(void),
                                 void *stack_end);
int __wrap___libc_start_main(int (*main)(int, char **, char **),
                             int argc, char **argv,
                             int (*init)(int, char **, char **),
                             void (*fini)(void),
                             void (*rtld_fini)(void),
                             void *stack_end) {
    return __libc_start_main_v24(main, argc, argv, init, fini, rtld_fini, stack_end);
}
