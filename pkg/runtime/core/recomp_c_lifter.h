// SPDX-License-Identifier: GPL-2.0-or-later
//
// Support code for the C backend of the lifter (pkg/clifter): recompiled guest functions are C
// functions `void fn_0x<addr>(GuestContext *ctx)` that keep every guest register in ctx. The
// generated code includes this header only.

#ifndef RECOMP_C_LIFTER_H
#define RECOMP_C_LIFTER_H

#include "recomp_runtime.h"

typedef uint8_t u8;
typedef uint16_t u16;
typedef uint32_t u32;
typedef uint64_t u64;
typedef int8_t s8;
typedef int16_t s16;
typedef int32_t s32;
typedef int64_t s64;
typedef __uint128_t u128;
typedef __int128_t s128;

// Guest memory access: guest address a lives at ctx->mem_base + a. x86 allows any alignment, so
// the accesses go through 1-byte aligned types.
typedef u16 __attribute__((aligned(1), may_alias)) u16_un;
typedef u32 __attribute__((aligned(1), may_alias)) u32_un;
typedef u64 __attribute__((aligned(1), may_alias)) u64_un;
#define GPTR(a) (ctx->mem_base + (u64)(a))
// LDn/STn: volatile, so a guest spin loop re-reads memory every iteration as the x86 code does
// (shortcut: no TSO ordering on weakly ordered hosts; wasm on x86 hosts is TSO already).
// SLDn/SSTn: RSP-relative accesses, which no other thread watches, without volatile.
#define LD8(a) (*(volatile u8 *)GPTR(a))
#define LD16(a) (*(volatile u16_un *)GPTR(a))
#define LD32(a) (*(volatile u32_un *)GPTR(a))
#define LD64(a) (*(volatile u64_un *)GPTR(a))
#define ST8(a, v) (*(volatile u8 *)GPTR(a) = (u8)(v))
#define ST16(a, v) (*(volatile u16_un *)GPTR(a) = (u16)(v))
#define ST32(a, v) (*(volatile u32_un *)GPTR(a) = (u32)(v))
#define ST64(a, v) (*(volatile u64_un *)GPTR(a) = (u64)(v))
#define SLD8(a) (*(u8 *)GPTR(a))
#define SLD16(a) (*(u16_un *)GPTR(a))
#define SLD32(a) (*(u32_un *)GPTR(a))
#define SLD64(a) (*(u64_un *)GPTR(a))
#define SST8(a, v) (*(u8 *)GPTR(a) = (u8)(v))
#define SST16(a, v) (*(u16_un *)GPTR(a) = (u16)(v))
#define SST32(a, v) (*(u32_un *)GPTR(a) = (u32)(v))
#define SST64(a, v) (*(u64_un *)GPTR(a) = (u64)(v))

static inline void LD128(GuestContext *ctx, u64 a, xmm_reg_t *d) { __builtin_memcpy(d, GPTR(a), 16); }
static inline void ST128(GuestContext *ctx, u64 a, const xmm_reg_t *s) { __builtin_memcpy(GPTR(a), s, 16); }

static inline u8 cl_parity(u64 r) { return (u8)!__builtin_parity((unsigned)(r & 0xff)); }

// Flag helpers, one set per operand width. a, b: operands; r: result (already truncated).
#define CL_DEF_FLAGS(N, T, ST)                                                                     \
  static inline void fl_szp##N(GuestContext *ctx, T r) {                                           \
    ctx->zf = r == 0;                                                                              \
    ctx->sf = (u8)(r >> (N - 1));                                                                  \
    ctx->pf = cl_parity(r);                                                                        \
  }                                                                                                \
  static inline void fl_logic##N(GuestContext *ctx, T r) {                                         \
    fl_szp##N(ctx, r);                                                                             \
    ctx->cf = 0;                                                                                   \
    ctx->of = 0;                                                                                   \
    ctx->af = 0;                                                                                   \
  }                                                                                                \
  static inline void fl_add##N(GuestContext *ctx, T a, T b, T r, u8 cin) {                        \
    fl_szp##N(ctx, r);                                                                             \
    ctx->cf = cin ? (r <= a) : (r < a);                                                            \
    ctx->of = (u8)((((a ^ r) & (b ^ r)) >> (N - 1)) & 1);                                          \
    ctx->af = (u8)(((a ^ b ^ r) >> 4) & 1);                                                        \
  }                                                                                                \
  static inline void fl_sub##N(GuestContext *ctx, T a, T b, T r, u8 cin) {                        \
    fl_szp##N(ctx, r);                                                                             \
    ctx->cf = cin ? (a <= b) : (a < b);                                                            \
    ctx->of = (u8)((((a ^ b) & (a ^ r)) >> (N - 1)) & 1);                                          \
    ctx->af = (u8)(((a ^ b ^ r) >> 4) & 1);                                                        \
  }                                                                                                \
  static inline void fl_inc##N(GuestContext *ctx, T a, T r) {                                      \
    fl_szp##N(ctx, r);                                                                             \
    ctx->of = (u8)((((a ^ r) & (1 ^ r)) >> (N - 1)) & 1);                                          \
    ctx->af = (u8)(((a ^ 1 ^ r) >> 4) & 1);                                                        \
  }                                                                                                \
  static inline void fl_dec##N(GuestContext *ctx, T a, T r) {                                      \
    fl_szp##N(ctx, r);                                                                             \
    ctx->of = (u8)((((a ^ 1) & (a ^ r)) >> (N - 1)) & 1);                                          \
    ctx->af = (u8)(((a ^ 1 ^ r) >> 4) & 1);                                                        \
  }                                                                                                \
  /* Shifts: c is the masked count (non-zero; the caller skips count 0). */                       \
  static inline T op_shl##N(GuestContext *ctx, T a, unsigned c) {                                  \
    T r = c >= N ? 0 : (T)(a << c);                                                                \
    fl_szp##N(ctx, r);                                                                             \
    ctx->cf = c > N ? 0 : (u8)(((u64)a >> (N - c)) & 1);                                           \
    ctx->of = (u8)(((r >> (N - 1)) ^ ctx->cf) & 1);                                                \
    ctx->af = 0;                                                                                   \
    return r;                                                                                      \
  }                                                                                                \
  static inline T op_shr##N(GuestContext *ctx, T a, unsigned c) {                                  \
    T r = c >= N ? 0 : (T)(a >> c);                                                                \
    fl_szp##N(ctx, r);                                                                             \
    ctx->cf = c > N ? 0 : (u8)(((u64)a >> (c - 1)) & 1);                                           \
    ctx->of = (u8)((a >> (N - 1)) & 1);                                                            \
    ctx->af = 0;                                                                                   \
    return r;                                                                                      \
  }                                                                                                \
  static inline T op_sar##N(GuestContext *ctx, T a, unsigned c) {                                  \
    unsigned cc = c >= N ? N - 1 : c;                                                              \
    T r = (T)((ST)a >> cc);                                                                        \
    fl_szp##N(ctx, r);                                                                             \
    ctx->cf = (u8)(((u64)(s64)(ST)a >> (c >= N ? N - 1 : c - 1)) & 1);                             \
    ctx->of = 0;                                                                                   \
    ctx->af = 0;                                                                                   \
    return r;                                                                                      \
  }                                                                                                \
  static inline T op_rol##N(GuestContext *ctx, T a, unsigned c) {                                  \
    unsigned k = c % N;                                                                            \
    T r = k ? (T)((a << k) | (a >> (N - k))) : a;                                                  \
    ctx->cf = (u8)(r & 1);                                                                         \
    ctx->of = (u8)(((r >> (N - 1)) ^ r) & 1);                                                      \
    return r;                                                                                      \
  }                                                                                                \
  static inline T op_ror##N(GuestContext *ctx, T a, unsigned c) {                                  \
    unsigned k = c % N;                                                                            \
    T r = k ? (T)((a >> k) | (a << (N - k))) : a;                                                  \
    ctx->cf = (u8)((r >> (N - 1)) & 1);                                                            \
    ctx->of = (u8)(((r >> (N - 1)) ^ (r >> (N - 2))) & 1);                                         \
    return r;                                                                                      \
  }
CL_DEF_FLAGS(8, u8, s8)
CL_DEF_FLAGS(16, u16, s16)
CL_DEF_FLAGS(32, u32, s32)
CL_DEF_FLAGS(64, u64, s64)

// x86 condition codes (the low nibble of Jcc/SETcc/CMOVcc).
#define CC_O (ctx->of)
#define CC_NO (!ctx->of)
#define CC_B (ctx->cf)
#define CC_AE (!ctx->cf)
#define CC_E (ctx->zf)
#define CC_NE (!ctx->zf)
#define CC_BE (ctx->cf | ctx->zf)
#define CC_A (!(ctx->cf | ctx->zf))
#define CC_S (ctx->sf)
#define CC_NS (!ctx->sf)
#define CC_P (ctx->pf)
#define CC_NP (!ctx->pf)
#define CC_L (ctx->sf != ctx->of)
#define CC_GE (ctx->sf == ctx->of)
#define CC_LE (ctx->zf | (ctx->sf != ctx->of))
#define CC_G (!ctx->zf & (ctx->sf == ctx->of))

// x87 stack (doubles, as in the ARM64 backend).
#define FST(i) (ctx->fpu_stack[(ctx->fpu_top + (i)) & 7])
// FCOMI/FUCOMI: ZF, PF, CF from comparing a with b; OF, SF, AF cleared.
static inline void fpu_comi(GuestContext *ctx, double a, double b) {
  ctx->of = ctx->sf = ctx->af = 0;
  if (a != a || b != b) {
    ctx->zf = ctx->pf = ctx->cf = 1;
  } else {
    ctx->pf = 0;
    ctx->zf = a == b;
    ctx->cf = a < b;
  }
}
static inline double fpu_ld_m80(GuestContext *ctx, u64 a) { return fpu_f80_to_double(GPTR(a)); }
static inline void fpu_st_m80(GuestContext *ctx, u64 a, double v) { fpu_double_to_f80(v, GPTR(a)); }
static inline float cl_f32(u32 v) { float f; __builtin_memcpy(&f, &v, 4); return f; }
static inline double cl_f64(u64 v) { double f; __builtin_memcpy(&f, &v, 8); return f; }
static inline u32 cl_u32f(float f) { u32 v; __builtin_memcpy(&v, &f, 4); return v; }
static inline u64 cl_u64f(double f) { u64 v; __builtin_memcpy(&v, &f, 8); return v; }
// FIST/FISTP: round with the control word, out of range = integer indefinite.
static inline s64 fpu_ist(GuestContext *ctx, double v, int bytes) {
  double r = fpu_round_cw(ctx->fpu_cw, v);
  double lim = bytes == 2 ? 32768.0 : bytes == 4 ? 2147483648.0 : 9223372036854775808.0;
  if (!(r >= -lim && r < lim)) return bytes == 2 ? INT16_MIN : bytes == 4 ? INT32_MIN : INT64_MIN;
  return (s64)r;
}

// Packed integer helpers.
static inline void cl_pshufd(xmm_reg_t *d, const xmm_reg_t *s, u8 imm) {
  xmm_reg_t t = *s;
  for (int i = 0; i < 4; i++) d->u32[i] = t.u32[(imm >> (2 * i)) & 3];
}
static inline void cl_pshuflw(xmm_reg_t *d, const xmm_reg_t *s, u8 imm) {
  xmm_reg_t t = *s;
  for (int i = 0; i < 4; i++) d->u16[i] = t.u16[(imm >> (2 * i)) & 3];
  d->u64[1] = t.u64[1];
}
static inline void cl_pshufhw(xmm_reg_t *d, const xmm_reg_t *s, u8 imm) {
  xmm_reg_t t = *s;
  for (int i = 0; i < 4; i++) d->u16[4 + i] = t.u16[4 + ((imm >> (2 * i)) & 3)];
  d->u64[0] = t.u64[0];
}

// RDTSC and CPUID for the C backend (pkg/runtime/web/ps4_web_host.c).
uint64_t recomp_rdtsc_web(void);
void recomp_cpuid_web(GuestContext *ctx);

// CMPPS/CMPSS predicates (imm 0-31, VEX range; the legacy forms use 0-7).
static inline int cl_cmpf(double a, double b, unsigned p) {
  int un = a != a || b != b;
  int r;
  switch (p & 7) {
  case 0: r = !un && a == b; break;   // EQ
  case 1: r = !un && a < b; break;    // LT
  case 2: r = !un && a <= b; break;   // LE
  case 3: r = un; break;              // UNORD
  case 4: r = un || a != b; break;    // NEQ
  case 5: r = un || !(a < b); break;  // NLT
  case 6: r = un || !(a <= b); break; // NLE
  default: r = !un; break;            // ORD
  }
  if (p & 8) { // EQ_UQ, NGE, NGT, FALSE, NEQ_OQ, GE, GT, TRUE: the 8-15 group
    switch (p & 7) {
    case 0: r = un || a == b; break;
    case 1: r = un || !(a >= b); break;
    case 2: r = un || !(a > b); break;
    case 3: r = 0; break;
    case 4: r = !un && a != b; break;
    case 5: r = !un && a >= b; break;
    case 6: r = !un && a > b; break;
    default: r = 1; break;
    }
  }
  return r; // 16-31 differ only in signalling, which the recompiler does not model
}
// ROUNDSS/ROUNDPS: imm bit 2 = use MXCSR.RC, else imm & 3.
static inline double cl_round(GuestContext *ctx, double v, unsigned imm) {
  unsigned m = (imm & 4) ? ((ctx->mxcsr >> 13) & 3) : (imm & 3);
  switch (m) {
  case 1: return __builtin_floor(v);
  case 2: return __builtin_ceil(v);
  case 3: return __builtin_trunc(v);
  default: return __builtin_rint(v);
  }
}
// IEEE half -> float (F16C VCVTPH2PS).
static inline float cl_half(u16 h) {
  u32 s = (u32)(h >> 15) << 31, e = (h >> 10) & 0x1f, m = h & 0x3ff, v;
  if (e == 0) {
    if (m == 0) v = s;
    else {
      e = 127 - 15 + 1;
      while (!(m & 0x400)) { m <<= 1; e--; }
      v = s | (e << 23) | ((m & 0x3ff) << 13);
    }
  } else if (e == 31) v = s | 0x7f800000 | (m << 13);
  else v = s | ((e + 127 - 15) << 23) | (m << 13);
  return cl_f32(v);
}

// Calls the recompiled function at guest address target (direct targets that are not functions
// of the image, indirect calls and jumps).
#define CL_DISPATCH(t) recomp_dispatch(ctx, (t))

#endif
