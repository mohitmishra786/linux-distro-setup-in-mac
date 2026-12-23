/* Prints a different line on musl and on glibc. musl defines no macro of its
 * own, so the absence of __GLIBC__ stands for it. */
#include <stdio.h>

int main(void) {
#ifdef __GLIBC__
    puts("glibc");
#else
    puts("not glibc");
#endif
}
