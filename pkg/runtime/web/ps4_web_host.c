// SPDX-License-Identifier: GPL-2.0-or-later
//
// Web (Emscripten) host layer: what the macOS build gets from its Objective-C, Metal,
// AudioToolbox and VideoToolbox files. Each function below reports that the web backend does not
// provide the feature yet and fails the way its contract allows (a dialog that is not shown, a
// decoder that is not created, a GPU submission that errors), so a game sees an honest failure
// instead of a fake success. The whole file builds only off Apple.
#ifndef __APPLE__

#include "recomp_runtime.h"

#include <fcntl.h>
#include <stdatomic.h>
#include <sys/stat.h>
#include <time.h>

#include "ps4_camera.h"
#include "ps4_error_dialog.h"
#include "ps4_fiber.h"
#include "ps4_game_custom_data_dialog.h"
#include "ps4_gnm_metal.h"
#include "ps4_h264_vt.h"
#include "ps4_http.h"
#include "ps4_invitation_dialog.h"
#include "ps4_metal_screen.h"
#include "ps4_msg_dialog.h"
#include "ps4_music_player_audio.h"
#include "ps4_net.h"
#include "ps4_netctl.h"
#include "ps4_np_commerce.h"
#include "ps4_np_profile_dialog.h"
#include "ps4_vblank_clock.h"

// Logs once per feature that the web backend lacks it.
#define WEB_MISSING(what)                                                                      \
  do {                                                                                         \
    static atomic_bool reported;                                                               \
    if (!atomic_exchange(&reported, true)) fprintf(stderr, "[web] not available yet: %s\n", what); \
  } while (0)

// ---- guest setjmp/longjmp (the ARM64 build has them in its trampoline) ----
void recomp_guest_setjmp(void) { WEB_MISSING("guest setjmp"); abort(); }
void recomp_guest_do_longjmp(GuestContext *ctx, const GuestJmpRecord *rec, int val) {
  (void)ctx; (void)rec; (void)val;
  WEB_MISSING("guest longjmp");
  abort();
}

// ---- vblank clock (ps4_vblank_clock.c uses Mach thread policies) ----
static uint64_t now_ns(void) {
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  return (uint64_t)ts.tv_sec * 1000000000ull + (uint64_t)ts.tv_nsec;
}
uint64_t ps4_vblank_now_ns(void) { return now_ns(); }
uint64_t ps4_vblank_epoch_ns(void) {
  static atomic_uint_fast64_t epoch;
  uint64_t e = atomic_load(&epoch);
  if (!e) {
    uint64_t want = now_ns(), zero = 0;
    atomic_compare_exchange_strong(&epoch, &zero, want);
    e = atomic_load(&epoch);
  }
  return e;
}
void ps4_vblank_wait_until_ns(uint64_t t_ns) {
  uint64_t n = now_ns();
  if (t_ns <= n) return;
  uint64_t d = t_ns - n;
  struct timespec ts = {(time_t)(d / 1000000000ull), (long)(d % 1000000000ull)};
  nanosleep(&ts, NULL);
}
bool ps4_vblank_thread_realtime(void) { return false; }

// ---- fibers (ps4_fiber.c switches stacks with host assembly) ----
bool ps4_fiber_endpoint_host_thread(const GuestContext *ctx, pthread_t *out) { (void)ctx; (void)out; return false; }
bool ps4_fiber_threads_mode(void) { return false; }

// ---- settings ----
int ps4_host_setting_pro_mode(void) { return 0; }
int ps4_host_choose_language(void) { return -1; }

// ---- GPU (Metal) ----
int32_t ps4_gnm_metal_process_command_buffers(GuestContext *ctx, uint32_t count, const uint64_t *dcb_gpu_addrs,
                                              const uint32_t *dcb_sizes_in_bytes, const uint64_t *ccb_gpu_addrs,
                                              const uint32_t *ccb_sizes_in_bytes) {
  (void)ctx; (void)count; (void)dcb_gpu_addrs; (void)dcb_sizes_in_bytes; (void)ccb_gpu_addrs; (void)ccb_sizes_in_bytes;
  WEB_MISSING("GPU command processor (WebGPU backend)");
  return -1;
}
int32_t ps4_gnm_metal_process_compute_packets(GuestContext *ctx, const uint32_t *words, uint32_t size_dw, uint32_t pipe_id,
                                              uint32_t queue_slot, uint32_t *read_ptr, uint32_t ring_size_dw,
                                              uint32_t read_base_dw) {
  (void)ctx; (void)words; (void)size_dw; (void)pipe_id; (void)queue_slot; (void)read_ptr; (void)ring_size_dw; (void)read_base_dw;
  WEB_MISSING("GPU compute queues (WebGPU backend)");
  return -1;
}
void ps4_gnm_metal_reset_compute_queue(uint32_t queue_slot) { (void)queue_slot; }
int ps4_gnm_metal_present(GuestContext *ctx, uint64_t addr, uint32_t width, uint32_t height, uint32_t pitch,
                          uint32_t tiling_mode, uint32_t pixel_format, void (*on_reached)(void *),
                          void (*on_done)(void *), void *arg) {
  (void)ctx; (void)addr; (void)width; (void)height; (void)pitch; (void)tiling_mode; (void)pixel_format;
  WEB_MISSING("GPU present (WebGPU backend)");
  if (on_reached) on_reached(arg);
  if (on_done) on_done(arg);
  return -1;
}
int ps4_gnm_read_display_cpu(GuestContext *ctx, uint64_t addr, uint32_t width, uint32_t height, uint32_t pitch,
                             uint32_t tiling_mode, uint32_t pixel_format, uint8_t *out_bgra) {
  (void)ctx; (void)addr; (void)width; (void)height; (void)pitch; (void)tiling_mode; (void)pixel_format; (void)out_bgra;
  return -1;
}
int ps4_metal_screen_init(int width, int height, const char *title) {
  (void)width; (void)height; (void)title;
  WEB_MISSING("screen (canvas presenter)");
  return -1;
}
int ps4_metal_screen_present_frame(const void *pixels, size_t pitch, int width, int height) {
  (void)pixels; (void)pitch; (void)width; (void)height;
  return -1;
}
void ps4_metal_screen_set_gamma(float gamma) { (void)gamma; }
void ps4_metal_screen_set_guest_flip_mode(int flip_mode) { (void)flip_mode; }
void ps4_metal_screen_set_guest_flip_rate(int flip_rate) { (void)flip_rate; }
void ps4_metal_screen_set_hold_depth(int display_buffers) { (void)display_buffers; }

// ---- video decode (VideoToolbox) ----
H264VtDecoder *h264vt_create(const char *log_tag) { (void)log_tag; WEB_MISSING("H.264 decoder"); return NULL; }
H264VtDecoder *h264vt_create_codec(const char *log_tag, H264VtCodec codec) { (void)codec; return h264vt_create(log_tag); }
void h264vt_destroy(H264VtDecoder *d) { (void)d; }
int h264vt_decode(H264VtDecoder *d, const uint8_t *au, size_t size, int64_t pts, int64_t dts, uint64_t attached,
                  int *ready) {
  (void)d; (void)au; (void)size; (void)pts; (void)dts; (void)attached;
  if (ready) *ready = 0;
  return -1;
}
int h264vt_finish(H264VtDecoder *d) { (void)d; return -1; }
void h264vt_reset(H264VtDecoder *d) { (void)d; }
int h264vt_queued(H264VtDecoder *d) { (void)d; return 0; }
int h264vt_drop_errors(H264VtDecoder *d) { (void)d; return 0; }
H264VtFrame *h264vt_pop(H264VtDecoder *d) { (void)d; return NULL; }
int h264vt_pop_fitting(H264VtDecoder *d, uint64_t capacity, uint64_t extra, H264VtFrame **out, uint64_t *need) {
  (void)d; (void)capacity; (void)extra; (void)need;
  if (out) *out = NULL;
  return 0;
}
void h264vt_frame_free(H264VtFrame *f) { (void)f; }
void h264vt_copy_nv12(const H264VtFrame *f, uint8_t *dst) { (void)f; (void)dst; }
void h264_au_census(const uint8_t *au, size_t size, H264AuCensus *out) {
  (void)au; (void)size;
  if (out) memset(out, 0, sizeof *out);
}

// ---- music player audio (AudioToolbox) ----
bool ps4_mps_decode_file(const char *host_path, Ps4MpsPcm *out) { (void)host_path; (void)out; WEB_MISSING("music decode"); return false; }
Ps4MpsStream *ps4_mps_stream_open(uint32_t channels, uint32_t hz) { (void)channels; (void)hz; return NULL; }
void ps4_mps_stream_destroy(Ps4MpsStream *s) { (void)s; }
bool ps4_mps_stream_put(Ps4MpsStream *s, const int16_t *samples, size_t count) { (void)s; (void)samples; (void)count; return false; }
size_t ps4_mps_stream_queued_bytes(Ps4MpsStream *s) { (void)s; return 0; }
void ps4_mps_stream_clear(Ps4MpsStream *s) { (void)s; }
void ps4_mps_stream_set_gain(Ps4MpsStream *s, float gain) { (void)s; (void)gain; }
void ps4_mps_stream_set_paused(Ps4MpsStream *s, bool paused) { (void)s; (void)paused; }

// ---- camera ----
int32_t ps4_camera_capture_device_count(void) { return 0; }
bool ps4_camera_capture_open(int32_t index) { (void)index; return false; }
bool ps4_camera_capture_acquire(uint8_t *dst) { (void)dst; return false; }
void ps4_camera_capture_close(void) {}

// ---- system dialogs (AppKit): not shown ----
bool ps4_msg_dialog_ui_show(const MsgDialogView *view) { (void)view; WEB_MISSING("message dialog"); return false; }
void ps4_msg_dialog_ui_dismiss(void) {}
void ps4_msg_dialog_ui_progress(uint32_t serial, const char *msg, uint32_t value) { (void)serial; (void)msg; (void)value; }
bool ps4_error_dialog_ui_show(uint32_t serial, const char *message) {
  (void)serial;
  fprintf(stderr, "[web] error dialog: %s\n", message ? message : "");
  return false;
}
void ps4_error_dialog_ui_dismiss(void) {}
bool ps4_gcdd_ui_show(const GcddView *view) { (void)view; return false; }
void ps4_gcdd_ui_dismiss(void) {}
bool ps4_invitation_dialog_ui_show(const InvitationDialogView *view) { (void)view; return false; }
void ps4_invitation_dialog_ui_dismiss(void) {}
bool ps4_np_profile_dialog_ui_show(const NpProfileDialogView *view) { (void)view; return false; }
void ps4_np_profile_dialog_ui_dismiss(void) {}
bool ps4_np_commerce_ui_show(const NpCommerceView *view) { (void)view; return false; }
void ps4_np_commerce_ui_dismiss(void) {}
void ps4_np_commerce_ui_icon(bool shown, int32_t pos, int32_t layout) { (void)shown; (void)pos; (void)layout; }

// ---- network (no sockets in the browser build) ----
bool ps4_netctl_connected(void) { return false; }
bool ps4_net_kernel_owns(int32_t fd) { (void)fd; return false; }
int64_t ps4_net_kernel_read(GuestContext *ctx, int32_t fd, void *buf, uint64_t nbytes) { (void)ctx; (void)fd; (void)buf; (void)nbytes; return -1; }
int64_t ps4_net_kernel_write(GuestContext *ctx, int32_t fd, const void *buf, uint64_t nbytes) { (void)ctx; (void)fd; (void)buf; (void)nbytes; return -1; }
int32_t ps4_net_kernel_close(GuestContext *ctx, int32_t fd) { (void)ctx; (void)fd; return -1; }
int32_t ps4_net_kernel_fcntl(GuestContext *ctx, int32_t fd, int32_t cmd, int64_t arg) { (void)ctx; (void)fd; (void)cmd; (void)arg; return -1; }
int32_t ps4_http_run_request(HttpSendPlan *plan, HttpResponse *res, uint32_t *event_bits) {
  (void)plan; (void)res; (void)event_bits;
  WEB_MISSING("HTTP");
  return -1;
}

// ---- libc pieces Emscripten lacks ----
int futimes(int fd, const struct timeval tv[2]) {
  if (!tv) return futimens(fd, NULL);
  struct timespec ts[2] = {{tv[0].tv_sec, tv[0].tv_usec * 1000}, {tv[1].tv_sec, tv[1].tv_usec * 1000}};
  return futimens(fd, ts);
}

// ---- instructions the C lifter hands to the runtime ----
uint64_t recomp_rdtsc_web(void) { return now_ns(); }

#endif // !__APPLE__
