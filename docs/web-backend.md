# Web backend (C / Emscripten wasm64)

`ps4-recomp build -web <game> -o <dir>` lifts the guest to C instead of ARM64 assembly
(`pkg/clifter`) and `scripts/build-web.sh <dir>` builds it with Emscripten into
`<dir>/web/ps4.html` (wasm64, pthreads; serve it with COOP/COEP headers).
`NATIVE=1 scripts/build-web.sh <dir>` builds the same C with the host clang for gdb.
`scripts/test-web-hello.sh` is the end-to-end check on `hello_world.elf`.

- Calling convention: the runtime's own C dispatcher (`recomp_dispatch` without
  `RECOMP_ARM64_ASM`). Each guest function is `void fn_0x<addr>(GuestContext *ctx)`; every guest
  register lives in `ctx`; CALL pushes the return address and calls the C function, RET pops it
  and returns, a JMP out of the function is a tail call.
- Memory: guest address `a` is `ctx->mem_base + a`. On Emscripten the guest window defaults to
  1 GB (`PS4_RECOMP_MEM` overrides it), allocated aligned to its own size so host pointers stay
  above guest addresses, as the HLE modules assume.
- Ordering: non-stack accesses are volatile, not acquire/release (no TSO on weakly ordered hosts);
  LOCK forms use `__atomic` builtins.
- Darwin APIs: `pkg/runtime/web/ps4_web_compat.h` (force-included) and `pkg/runtime/web/compat/`
  (stand-ins for `os/lock.h`, `mach/mach_time.h`, `pthread/qos.h`, CommonCrypto SHA-1).
  `pkg/runtime/web/ps4_web_host.c` replaces the Objective-C/Metal/AudioToolbox/VideoToolbox host
  layer; every feature it lacks (GPU, audio decode, video decode, dialogs, network) fails visibly
  and logs `[web] not available yet: ...` once.
- Not yet: GPU (GCN to WebGPU), audio output, fibers, guest setjmp/longjmp, AVX, network.
