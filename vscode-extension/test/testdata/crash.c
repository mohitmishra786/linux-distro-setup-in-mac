#include <stdio.h>
#include <stdlib.h>

int main(void) {
    fputs("about to stop\n", stderr);
    abort();
}
