/* Never ends, so only the time limit stops it. */
#include <unistd.h>

int main(void) {
    for (;;)
        pause();
}
