#include <stdio.h>
#include <execinfo.h>

/* musl has no execinfo.h, so this does not compile on Alpine. */
int main(void) {
    void *frames[16];
    printf("%d\n", backtrace(frames, 16) > 0);
}
