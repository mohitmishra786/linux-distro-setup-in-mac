/* Needs a header from another directory and a second source file. */
#include "../include/greeting.h"
#include <stdio.h>

int main(void) { printf("%s%s\n", GREETING, punctuation()); }
