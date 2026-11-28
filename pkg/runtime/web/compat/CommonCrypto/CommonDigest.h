// The CommonCrypto SHA-1 subset the runtime uses (NID computation), for the web build.
#pragma once
#include <stdint.h>
#include <string.h>
#define CC_SHA1_DIGEST_LENGTH 20
typedef struct {
  uint32_t h[5];
  uint64_t len;
  uint8_t buf[64];
  uint32_t n;
} CC_SHA1_CTX;
static inline uint32_t cc_rol(uint32_t v, int k) { return (v << k) | (v >> (32 - k)); }
static inline void cc_sha1_block(CC_SHA1_CTX *c, const uint8_t *p) {
  uint32_t w[80], a = c->h[0], b = c->h[1], d = c->h[2], e = c->h[3], f = c->h[4];
  for (int i = 0; i < 16; i++) w[i] = (uint32_t)p[4 * i] << 24 | (uint32_t)p[4 * i + 1] << 16 | (uint32_t)p[4 * i + 2] << 8 | p[4 * i + 3];
  for (int i = 16; i < 80; i++) w[i] = cc_rol(w[i - 3] ^ w[i - 8] ^ w[i - 14] ^ w[i - 16], 1);
  for (int i = 0; i < 80; i++) {
    uint32_t k, fn;
    if (i < 20) { fn = (b & d) | (~b & e); k = 0x5A827999; }
    else if (i < 40) { fn = b ^ d ^ e; k = 0x6ED9EBA1; }
    else if (i < 60) { fn = (b & d) | (b & e) | (d & e); k = 0x8F1BBCDC; }
    else { fn = b ^ d ^ e; k = 0xCA62C1D6; }
    uint32_t t = cc_rol(a, 5) + fn + f + k + w[i];
    f = e; e = d; d = cc_rol(b, 30); b = a; a = t;
  }
  c->h[0] += a; c->h[1] += b; c->h[2] += d; c->h[3] += e; c->h[4] += f;
}
static inline int CC_SHA1_Init(CC_SHA1_CTX *c) {
  static const uint32_t iv[5] = {0x67452301, 0xEFCDAB89, 0x98BADCFE, 0x10325476, 0xC3D2E1F0};
  memcpy(c->h, iv, sizeof iv);
  c->len = 0;
  c->n = 0;
  return 1;
}
static inline int CC_SHA1_Update(CC_SHA1_CTX *c, const void *data, uint32_t len) {
  const uint8_t *p = (const uint8_t *)data;
  c->len += len;
  while (len--) {
    c->buf[c->n++] = *p++;
    if (c->n == 64) { cc_sha1_block(c, c->buf); c->n = 0; }
  }
  return 1;
}
static inline int CC_SHA1_Final(unsigned char *md, CC_SHA1_CTX *c) {
  uint64_t bits = c->len * 8;
  uint8_t pad = 0x80, z = 0;
  CC_SHA1_Update(c, &pad, 1);
  while (c->n != 56) CC_SHA1_Update(c, &z, 1);
  for (int i = 7; i >= 0; i--) { uint8_t b = (uint8_t)(bits >> (8 * i)); CC_SHA1_Update(c, &b, 1); }
  for (int i = 0; i < 5; i++) { md[4 * i] = c->h[i] >> 24; md[4 * i + 1] = c->h[i] >> 16; md[4 * i + 2] = c->h[i] >> 8; md[4 * i + 3] = c->h[i]; }
  return 1;
}
static inline unsigned char *CC_SHA1(const void *d, uint32_t n, unsigned char *md) {
  CC_SHA1_CTX c; CC_SHA1_Init(&c); CC_SHA1_Update(&c, d, n); CC_SHA1_Final(md, &c); return md;
}
