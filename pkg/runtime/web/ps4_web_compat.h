// SPDX-License-Identifier: GPL-2.0-or-later
//
// Force-included (-include) into every runtime file of the web (Emscripten) build: the
// Darwin-only APIs the runtime uses, on top of POSIX. The directory compat/ stands in for the
// Darwin system headers (os/lock.h, mach/mach_time.h, pthread/qos.h, CommonCrypto).
#ifndef PS4_WEB_COMPAT_H
#define PS4_WEB_COMPAT_H
#ifndef __APPLE__

#ifndef _GNU_SOURCE
#define _GNU_SOURCE
#endif
#include <pthread.h>
#include <signal.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>
#include <sys/random.h>
#if defined(__GLIBC__)
#include <execinfo.h>
#endif
#include <sys/stat.h>
#include <sys/time.h>
#include <time.h>
#include <unistd.h>

// struct stat: Darwin st_mtimespec / st_atimespec are POSIX st_mtim / st_atim.
#define st_mtimespec st_mtim
#define st_atimespec st_atim
#define st_ctimespec st_ctim

static inline void ps4w_random_buf(void *buf, size_t n) {
  uint8_t *p = (uint8_t *)buf;
  while (n) {
    size_t k = n > 256 ? 256 : n;
    if (getentropy(p, k) != 0) {
      for (size_t i = 0; i < k; i++) p[i] = (uint8_t)rand();
    }
    p += k;
    n -= k;
  }
}
static inline uint32_t ps4w_random32(void) {
  uint32_t v;
  ps4w_random_buf(&v, sizeof v);
  return v;
}
static inline uint32_t ps4w_random_uniform(uint32_t bound) {
  if (bound < 2) return 0;
  uint32_t min = -bound % bound, r;
  do r = ps4w_random32(); while (r < min);
  return r % bound;
}
#define arc4random_buf ps4w_random_buf
#define arc4random ps4w_random32
#define arc4random_uniform ps4w_random_uniform

// Darwin pthread_setname_np names the calling thread; pthread_getname_np exists on both.
// Darwin takes (name), Linux (thread, name): dispatch on the argument count.
static inline int ps4w_setname1(const char *name) {
  (void)name;
  return 0;
}
static inline int ps4w_setname2(pthread_t t, const char *name) {
  (void)t;
  (void)name;
  return 0;
}
#define PS4W_ARG3(_1, _2, NAME, ...) NAME
#define pthread_setname_np(...) PS4W_ARG3(__VA_ARGS__, ps4w_setname2, ps4w_setname1)(__VA_ARGS__)
// The runtime declares its own sigreturn shim; keep it apart from the libc one.
#define sigreturn ps4_sigreturn
static inline int ps4w_main_np(void) {
#ifdef __EMSCRIPTEN__
  extern int emscripten_is_main_runtime_thread(void);
  return emscripten_is_main_runtime_thread();
#else
  return getpid() == (pid_t)gettid();
#endif
}
#define pthread_main_np ps4w_main_np
#define pthread_getname_np(t, buf, len) (((len) > 0 ? ((buf)[0] = 0) : 0), 0)
static inline int ps4w_threadid(pthread_t t, uint64_t *id) {
  *id = (uint64_t)(uintptr_t)t;
  return 0;
}
// Every caller asks for the calling thread (NULL).
#define pthread_threadid_np(t, id) ps4w_threadid(pthread_self(), (id))
static inline int ps4w_cond_timedwait_relative(pthread_cond_t *c, pthread_mutex_t *m, const struct timespec *rel) {
  struct timespec ts;
  clock_gettime(CLOCK_REALTIME, &ts);
  ts.tv_sec += rel->tv_sec;
  ts.tv_nsec += rel->tv_nsec;
  if (ts.tv_nsec >= 1000000000L) {
    ts.tv_sec++;
    ts.tv_nsec -= 1000000000L;
  }
  return pthread_cond_timedwait(c, m, &ts);
}
#define pthread_cond_timedwait_relative_np ps4w_cond_timedwait_relative

// Darwin clocks: CLOCK_UPTIME_RAW (monotonic, not counting sleep) and clock_gettime_nsec_np.
#ifndef CLOCK_UPTIME_RAW
#define CLOCK_UPTIME_RAW CLOCK_MONOTONIC
#endif
#ifndef CLOCK_MONOTONIC_RAW_APPROX
#define CLOCK_MONOTONIC_RAW_APPROX CLOCK_MONOTONIC
#endif
static inline uint64_t ps4w_clock_nsec(clockid_t c) {
  struct timespec ts;
  clock_gettime(c, &ts);
  return (uint64_t)ts.tv_sec * 1000000000ULL + (uint64_t)ts.tv_nsec;
}
#define clock_gettime_nsec_np ps4w_clock_nsec

#ifndef SO_NOSIGPIPE
#define SO_NOSIGPIPE (-1)
#endif

#endif // !__APPLE__
#endif
