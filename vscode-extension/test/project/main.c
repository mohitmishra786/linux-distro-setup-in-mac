#include <stdio.h>

int main(void) {
#ifdef __GLIBC__
    puts("glibc");
#else
    puts("not glibc");
#endif
    puts("done");
}
