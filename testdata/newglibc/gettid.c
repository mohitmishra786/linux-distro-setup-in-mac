/* pthread_gettid_np first appeared in glibc 2.42, so the program does not start
 * with an older glibc. */
#define _GNU_SOURCE
#include <pthread.h>
#include <stdio.h>

int main(void) { printf("%s\n", pthread_gettid_np(pthread_self()) > 0 ? "ok" : "bad"); }
