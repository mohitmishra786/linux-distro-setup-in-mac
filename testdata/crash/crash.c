/* Ends with SIGSEGV on every distribution. */
#include <signal.h>

int main(void) { return raise(SIGSEGV); }
