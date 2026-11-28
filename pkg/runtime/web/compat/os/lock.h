// Darwin os_unfair_lock on top of a C11 spin lock (web build).
#pragma once
#include <stdatomic.h>
#include <sched.h>
typedef struct { atomic_int v; } os_unfair_lock;
typedef os_unfair_lock *os_unfair_lock_t;
#define OS_UNFAIR_LOCK_INIT {0}
static inline void os_unfair_lock_lock(os_unfair_lock *l) {
  int z = 0;
  while (!atomic_compare_exchange_weak_explicit(&l->v, &z, 1, memory_order_acquire, memory_order_relaxed)) {
    z = 0;
    sched_yield();
  }
}
static inline int os_unfair_lock_trylock(os_unfair_lock *l) {
  int z = 0;
  return atomic_compare_exchange_strong_explicit(&l->v, &z, 1, memory_order_acquire, memory_order_relaxed);
}
static inline void os_unfair_lock_unlock(os_unfair_lock *l) { atomic_store_explicit(&l->v, 0, memory_order_release); }
static inline void os_unfair_lock_assert_owner(const os_unfair_lock *l) { (void)l; }
