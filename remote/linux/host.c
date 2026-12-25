// SPDX-License-Identifier: AGPL-3.0-only
#define _GNU_SOURCE
#include "host.h"
#include "tr_encoder.h"
#include "tr_input_keymap.h"
#include "tr_dom_codes.h"
#include "virtual-keyboard-unstable-v1.h"
#include "wlr-screencopy-unstable-v1.h"
#include "wlr-virtual-pointer-unstable-v1.h"
#include <tailrtc.h>
#include <errno.h>
#include <math.h>
#include <poll.h>
#include <pthread.h>
#include <stdatomic.h>
#include <stdlib.h>
#include <stdio.h>
#include <sys/mman.h>
#include <time.h>
#include <unistd.h>

// Software encoder from TailRemote. No GPU device or privileged input device.
void *tr_sw_create(const tr_encoder_cfg_t *, tr_packet_cb, void *);
void tr_sw_destroy(void *);
int tr_sw_encode(void *, const tr_frame_t *, bool);
int tr_sw_set_bitrate(void *, uint32_t);
int tr_sw_frame_to_i420(const tr_frame_t *,uint32_t,uint32_t,uint8_t *,uint32_t,uint8_t *,uint8_t *,uint32_t);
bool tr_sw_probe(bool *, bool *, char *, size_t);

typedef struct zwlr_screencopy_frame_v1 shot;
typedef struct { uint8_t len, data[64]; } event;
enum { QUEUE = 256 };

struct hp_host {
    tailrtc_t *rtc;
    char local[16], peer[16];
    atomic_bool failed, idr, accepting;
    atomic_uint bitrate;
    pthread_mutex_t mutex;
    event queue[QUEUE];
    unsigned count;

    struct wl_display *display;
    struct wl_registry *registry;
    struct wl_output *output;
    struct wl_shm *shm;
    struct wl_seat *seat;
    struct zwlr_screencopy_manager_v1 *capture;
    struct zwlr_virtual_pointer_manager_v1 *pm;
    struct zwp_virtual_keyboard_manager_v1 *km;
    struct zwlr_virtual_pointer_v1 *pointer;
    struct zwp_virtual_keyboard_v1 *keyboard;
    bool keys[256], buttons[3], control;
    uint32_t output_id,wanted;
    shot *pending;
    struct wl_buffer *buffer;
    tr_frame_t frame;
    void *encoder;
    uint32_t max_w, max_h, fps, bps;
    int64_t due, last_frame, last_idr;
    int error;
    tailrtc_video_codec_t codec;
    bool raw_ready;
};

static int64_t now_us(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (int64_t)t.tv_sec * 1000000 + t.tv_nsec / 1000;
}

// Use the registry ID, not the order of discovery. Each screen has its own
// Wayland connection, screencopy queue and output-bound virtual pointer.
struct display_list {
    hp_output *items;
    struct wl_output *objects[32];
    int count,cap;
};

static void output_mode(void *ud, struct wl_output *o,uint32_t flags,int32_t w,int32_t h,int32_t hz) {
    (void)o;(void)hz;
    if (flags & WL_OUTPUT_MODE_CURRENT) {
        hp_output *out=ud;
        out->width=w;
        out->height=h;
    }
}
static void output_name(void *ud, struct wl_output *o,const char *name) {
    (void)o;
    hp_output *out=ud;
    snprintf(out->name,sizeof(out->name),"%s",name);
}
static void output_scale(void *u,struct wl_output *o,int32_t s){(void)u;(void)o;(void)s;}
static void output_done(void *u,struct wl_output *o){(void)u;(void)o;}
static void output_description(void *u,struct wl_output *o,const char *d){(void)u;(void)o;(void)d;}
static void output_geometry(void *u,struct wl_output *o,int32_t x,int32_t y,int32_t w,int32_t h,int32_t s,const char *make,const char *model,int32_t transform){
    (void)u;(void)o;(void)x;(void)y;(void)w;(void)h;(void)s;(void)make;(void)model;(void)transform;
}
static void enumerate(void *ud,struct wl_registry *registry,uint32_t id,const char *iface,uint32_t v) {
    static const struct wl_output_listener listener={
        .geometry=output_geometry,.mode=output_mode,.scale=output_scale,.done=output_done,
        .name=output_name,.description=output_description
    };
    struct display_list *l=ud;
    if(strcmp(iface,"wl_output") || l->count>=l->cap)return;
    struct wl_output *o=wl_registry_bind(registry,id,&wl_output_interface,v<4?v:4);
    if(!o)return;
    l->items[l->count]=(hp_output){.id=id};
    wl_output_add_listener(o,&listener,&l->items[l->count]);
    l->objects[l->count++]=o;
}

static void forget(void *ud,struct wl_registry *registry,uint32_t id){
    (void)registry;
    struct display_list *l=ud;
    for(int i=0;i<l->count;i++) if(l->items[i].id==id)l->items[i].id=0;
}

int hp_outputs(hp_output *out,int count){
    static const struct wl_registry_listener listener={enumerate,forget};
    struct display_list l={.items=out,.cap=count>32?32:count};
    struct wl_display *d=wl_display_connect(NULL);
    if(!d)return 0;
    struct wl_registry *r=wl_display_get_registry(d);
    int ok=r && wl_registry_add_listener(r,&listener,&l)==0 &&
        wl_display_roundtrip(d)>=0 && wl_display_roundtrip(d)>=0;
    for(int i=0;i<l.count;i++)wl_output_destroy(l.objects[i]);
    if(r)wl_registry_destroy(r);
    wl_display_disconnect(d);
    return ok?l.count:0;
}

static void global(void *ud, struct wl_registry *r, uint32_t name, const char *iface, uint32_t v) {
    hp_host *h = ud;
    if (!strcmp(iface,"wl_output")) {
        if (h->wanted && h->wanted!=name) return;
        if (!h->output) h->output_id=name;
    }
    // Version 1 of screencopy always negotiates a shared memory buffer.
#define BIND(field, type, version) \
    if (!h->field && !strcmp(iface, #type)) \
        h->field = wl_registry_bind(r, name, &type##_interface, v < (version) ? v : (version))
    BIND(output, wl_output, 1);
    BIND(shm, wl_shm, 1);
    BIND(capture, zwlr_screencopy_manager_v1, 1);
    if (h->control) {
        BIND(seat, wl_seat, 1);
        BIND(pm, zwlr_virtual_pointer_manager_v1, 2);
        BIND(km, zwp_virtual_keyboard_manager_v1, 1);
    }
#undef BIND
}

static void removed(void *ud, struct wl_registry *r, uint32_t name) {
    (void)r;
    hp_host *h = ud;
    if (name == h->output_id) h->error = HP_DISPLAY;
}

static int connect_display(hp_host *h) {
    static const struct wl_registry_listener listener = {global, removed};
    h->display = wl_display_connect(NULL);
    if (!h->display) return HP_DISPLAY;
    h->registry = wl_display_get_registry(h->display);
    if (!h->registry || wl_registry_add_listener(h->registry, &listener, h) < 0 ||
        wl_display_roundtrip(h->display) < 0 || !h->output) return HP_DISPLAY;
    if (!h->shm || !h->capture) return HP_CAPTURE;
    if (h->control && (!h->pm || !h->km || !h->seat)) return HP_INPUT;
    return HP_OK;
}

static bool setup_input(hp_host *h) {
    if (zwlr_virtual_pointer_manager_v1_get_version(h->pm) >= 2)
        h->pointer = zwlr_virtual_pointer_manager_v1_create_virtual_pointer_with_output(h->pm, h->seat, h->output);
    else
        h->pointer = zwlr_virtual_pointer_manager_v1_create_virtual_pointer(h->pm, h->seat);
    h->keyboard = zwp_virtual_keyboard_manager_v1_create_virtual_keyboard(h->km, h->seat);
    if (!h->pointer || !h->keyboard) return false;
    int fd = memfd_create("hppet-keymap", MFD_CLOEXEC);
    if (fd < 0) return false;
    size_t n = sizeof(k_us_evdev_keymap);
    bool ok = write(fd, k_us_evdev_keymap, n) == (ssize_t)n && lseek(fd, 0, SEEK_SET) == 0;
    if (ok) zwp_virtual_keyboard_v1_keymap(h->keyboard, WL_KEYBOARD_KEYMAP_FORMAT_XKB_V1, fd, n);
    close(fd);
    return ok && wl_display_roundtrip(h->display) >= 0;
}

static void button(hp_host *h, uint32_t t, uint8_t b, bool down) {
    static const uint32_t codes[] = {0x110, 0x112, 0x111};
    if (b >= 3 || down == h->buttons[b]) return;
    h->buttons[b] = down;
    zwlr_virtual_pointer_v1_button(h->pointer, t, codes[b], down);
}

static void key(hp_host *h, uint32_t t, uint32_t k, bool down) {
    if (!k || k >= 256 || h->keys[k] == down) return;
    bool *p = h->keys;
    p[k] = down;
    uint32_t mask = (p[42] || p[54]) | ((p[29] || p[97]) << 2) |
                    ((p[56] || p[100]) << 3) | ((p[125] || p[126]) << 6);
    zwp_virtual_keyboard_v1_key(h->keyboard, t, k, down);
    zwp_virtual_keyboard_v1_modifiers(h->keyboard, mask, 0, 0, 0);
}

static void release_input(hp_host *h) {
    uint32_t t = now_us() / 1000;
    for (unsigned k = 1; k < 256; ++k) if (h->keys[k]) key(h, t, k, false);
    for (unsigned b = 0; b < 3; ++b) if (h->buttons[b]) button(h, t, b, false);
    if (h->pointer) zwlr_virtual_pointer_v1_frame(h->pointer);
}

static void handle_input(hp_host *h, const event *ev) {
    const uint8_t *p = ev->data;
    uint32_t t = now_us() / 1000;
    unsigned n = ev->len;
    uint8_t op = p[0];
    if (!op && n == 1) {
        release_input(h);
    } else if ((op == 5 || op == 6) && n >= 5 && p[3] == n-4) {
        char code[64] = {0};
        memcpy(code, p+4, p[3]);
        key(h, t, dom_code_to_evdev(code), op == 5);
    } else if ((op == 1 && n == 10) || ((op == 2 || op == 3) && n == 11 && p[2] < 3) ||
               (op == 4 && n == 15)) {
        const uint8_t *xy = p + (op == 1 ? 2 : 3);
        uint32_t x = xy[0] | (xy[1] << 8), y = xy[2] | (xy[3] << 8);
        zwlr_virtual_pointer_v1_motion_absolute(h->pointer, t, x, y, 65536, 65536);
        if (op == 2 || op == 3) button(h, t, p[2], op == 2);
        if (op == 4) {
            for (unsigned i = 0; i < 2; ++i) {
                float d;
                memcpy(&d, p+7+i*4, sizeof(d));
                if (isfinite(d) && d != 0 && fabsf(d) <= 4096)
                    zwlr_virtual_pointer_v1_axis(h->pointer, t, 1-i, wl_fixed_from_double(d));
            }
        }
        zwlr_virtual_pointer_v1_frame(h->pointer);
    }
}

// TailRTC callbacks run on the network thread. Only the pump touches Wayland.
static void enqueue(void *ud, const uint8_t *p, size_t len) {
    hp_host *h = ud;
    if (!h->accepting || !p || !len || len > sizeof(h->queue[0].data)) return;
    pthread_mutex_lock(&h->mutex);
    if (h->count == QUEUE) {
        h->failed = true;
    } else {
        event *ev = &h->queue[h->count++];
        ev->len = len;
        memcpy(ev->data, p, len);
    }
    pthread_mutex_unlock(&h->mutex);
}

static void packet(const tr_encoded_pkt_t *pkt, void *ud) {
    hp_host *h = ud;
    tailrtc_video_frame_t frame = {
        .data = pkt->data, .len = pkt->size, .is_keyframe = pkt->is_keyframe,
        .rtp_timestamp_90khz = (uint32_t)(pkt->pts_us * 9 / 100)
    };
    if (tailrtc_send_video_frame_ex(h->rtc, &frame) <= 0) h->idr = true;
    else h->accepting = h->control;
}

static void free_buffer(hp_host *h) {
    if (h->buffer) wl_buffer_destroy(h->buffer);
    if (h->frame.shm_data) munmap((void *)h->frame.shm_data, h->frame.shm_size);
    h->frame = (tr_frame_t){0};
    h->buffer = NULL;
    if (h->encoder) tr_sw_destroy(h->encoder);
    h->encoder = NULL;
}

static void allocate(void *ud, shot *f, uint32_t fmt, uint32_t w, uint32_t height, uint32_t stride) {
    hp_host *h = ud;
    size_t size = (size_t)height * stride;
    if (w < 2 || height < 2 || w > 16384 || height > 16384 ||
        stride < w*4 || size > 256u*1024*1024) { h->error = HP_CAPTURE; return; }
    uint32_t drm;
    switch (fmt) {
        case WL_SHM_FORMAT_XRGB8888: drm = TR_DRM_FORMAT_XRGB8888; break;
        case WL_SHM_FORMAT_ARGB8888: drm = TR_DRM_FORMAT_ARGB8888; break;
        case WL_SHM_FORMAT_XBGR8888: drm = TR_DRM_FORMAT_XBGR8888; break;
        case WL_SHM_FORMAT_ABGR8888: drm = TR_DRM_FORMAT_ABGR8888; break;
        default: h->error = HP_CAPTURE; return;
    }
    if (!h->buffer || h->frame.width != w || h->frame.height != height ||
        h->frame.stride != stride || h->frame.drm_format != drm) {
        free_buffer(h);
        int fd = memfd_create("hppet-frame", MFD_CLOEXEC);
        if (fd < 0) { h->error = HP_CAPTURE; return; }
        void *mem = MAP_FAILED;
        if (ftruncate(fd, size) == 0) mem = mmap(NULL, size, PROT_READ, MAP_SHARED, fd, 0);
        if (mem != MAP_FAILED) {
            struct wl_shm_pool *pool = wl_shm_create_pool(h->shm, fd, size);
            if (pool) {
                h->buffer = wl_shm_pool_create_buffer(pool, 0, w, height, stride, fmt);
                wl_shm_pool_destroy(pool);
            }
            h->frame = (tr_frame_t){.width = w, .height = height, .stride = stride,
                .drm_format = drm, .shm_size = size, .shm_data = mem, .dmabuf_fd = -1};
        }
        close(fd);
        if (!h->buffer) { h->error = HP_CAPTURE; return; }
    }
    h->frame.y_invert = false;
    zwlr_screencopy_frame_v1_copy(f, h->buffer);
}

static void flags(void *ud, shot *f, uint32_t bits) {
    (void)f;
    ((hp_host *)ud)->frame.y_invert = (bits & ZWLR_SCREENCOPY_FRAME_V1_FLAGS_Y_INVERT) != 0;
}

static void ready(void *ud, shot *f, uint32_t hi, uint32_t lo, uint32_t ns) {
    (void)hi; (void)lo; (void)ns;
    hp_host *h = ud;
    zwlr_screencopy_frame_v1_destroy(f);
    h->pending = NULL;
    if (!h->buffer || h->error || h->failed) return;
    if (h->codec!=TAILRTC_CODEC_H264) {
        h->last_frame=now_us();
        h->raw_ready=true;
        return;
    }
    if (!h->encoder) {
        uint32_t w = h->frame.width, height = h->frame.height;
        double scale = fmin(1, fmin((double)h->max_w/w, (double)h->max_h/height));
        tr_encoder_cfg_t cfg = {.codec = TR_CODEC_H264, .h264_profile_idc = 66,
            .width = (unsigned)(w*scale) & ~1u, .height = (unsigned)(height*scale) & ~1u,
            .fps = h->fps, .bitrate_bps = h->bps};
        h->encoder = tr_sw_create(&cfg, packet, h);
        if (!h->encoder) { h->error = HP_CODEC; return; }
        h->idr = true;
    }
    uint32_t b = atomic_exchange(&h->bitrate, 0);
    if (b) tr_sw_set_bitrate(h->encoder, b < h->bps ? b : h->bps);
    h->frame.pts_us = h->last_frame = now_us();
    bool force = atomic_exchange(&h->idr, false) || h->last_frame - h->last_idr > 3000000;
    if (force) h->last_idr = h->last_frame;
    if (tr_sw_encode(h->encoder, &h->frame, force)) h->error = HP_CODEC;
}

static void failed(void *ud, shot *f) {
    (void)f;
    ((hp_host *)ud)->error = HP_CAPTURE;
}

static void disconnect(void *ud) { ((hp_host *)ud)->failed = true; }
static void keyframe(void *ud) { ((hp_host *)ud)->idr = true; }
static void bitrate(void *ud, uint32_t b) { ((hp_host *)ud)->bitrate = b; }

int hp_preflight(int control) {
    hp_host *h = calloc(1, sizeof(*h));
    if (!h) return HP_DISPLAY;
    pthread_mutex_init(&h->mutex, NULL);
    h->control = control;
    int rc = connect_display(h);
    if (!rc && !tr_sw_probe(NULL, NULL, NULL, 0)) rc = HP_CODEC;
    hp_close(h);
    return rc;
}

int hp_capture(hp_host *h,uint8_t *dst,int cap,int *width,int *height) {
    if(!h->raw_ready)return 0;
    h->raw_ready=false;
    uint32_t sw=h->frame.width, sh=h->frame.height;
    if(!sw||!sh||!h->frame.shm_data)return -1;
    double scale=fmin(1,fmin((double)h->max_w/sw,(double)h->max_h/sh));
    unsigned w=(unsigned)(sw*scale)&~1u, rows=(unsigned)(sh*scale)&~1u;
    unsigned size=w*rows;
    if(!size||size*3/2>(unsigned)cap)return -1;
    *width=(int)w; *height=(int)rows;
    return tr_sw_frame_to_i420(&h->frame,w,rows,dst,w,dst+size,dst+size+size/4,w/2)?-1:1;
}

int hp_publish(hp_host *h,const uint8_t *data,int len,int key,uint32_t ts) {
    if(len<1 || !hp_desktop_active())return -1;
    tailrtc_video_frame_t f={.codec=h->codec,.data=data,.len=(size_t)len,.is_keyframe=key,.rtp_timestamp_90khz=ts};
    int result=tailrtc_send_video_frame_ex(h->rtc,&f);
    if(result>0)h->accepting=h->control;
    return result;
}

hp_host *hp_open(const char *local, const char *peer, int control,int codec) {
    if(codec<0||codec>TAILRTC_CODEC_AV1)return NULL;
    hp_host *h = calloc(1, sizeof(*h));
    if (!h) return NULL;
    pthread_mutex_init(&h->mutex, NULL);
    h->control = control;
    snprintf(h->local, sizeof(h->local), "%s", local);
    snprintf(h->peer, sizeof(h->peer), "%s", peer);
    h->codec=(tailrtc_video_codec_t)codec;
    tailrtc_config_t cfg = {.video_codec=h->codec,.bind_ipv4 = h->local, .peer_ipv4 = h->peer, .mtu = 1140,
        .user_data = h, .on_disconnected = disconnect, .on_request_keyframe = keyframe,
        .on_target_bitrate = bitrate, .on_datachannel_message = control ? enqueue : NULL};
    h->rtc = tailrtc_create(&cfg);
    if (!h->rtc) { hp_close(h); return NULL; }
    return h;
}

int hp_answer(hp_host *h, const char *offer, char *out, int len) {
    const char *local = h->local;
    return tailrtc_handle_offer(h->rtc, offer, &local, 1, out, len);
}

int hp_state(hp_host *h) {
    tailrtc_stats_t stats = {0};
    tailrtc_get_stats(h->rtc, &stats);
    return h->failed ? -1 : stats.connected && stats.datachannel_open;
}

int hp_start(hp_host *h, int w, int height, int fps, int bps, uint32_t screen) {
    if (h->display && screen!=h->wanted) return HP_DISPLAY;
    if (!h->display) {
        h->wanted=screen;
        int rc = connect_display(h);
        if (rc) return rc;
        if (h->control && screen && zwlr_virtual_pointer_manager_v1_get_version(h->pm)<2) return HP_INPUT;
        if (h->control && !setup_input(h)) return HP_INPUT;
    }
    if (h->encoder) tr_sw_destroy(h->encoder);
    h->encoder = NULL;
    h->raw_ready=false;
    h->max_w = w;
    h->max_h = height;
    h->fps = fps;
    h->due = 0;
    h->bps = bps;
    h->last_frame = now_us();
    tailrtc_set_bitrate_limits(h->rtc, 300000, bps);
    return HP_OK;
}

int hp_step(hp_host *h) {
    static const struct zwlr_screencopy_frame_v1_listener listener = {
        .buffer = allocate, .flags = flags, .ready = ready, .failed = failed
    };
    if (h->failed) return HP_TRANSPORT;
    if (h->accepting) {
        pthread_mutex_lock(&h->mutex);
        for (unsigned i = 0; i < h->count; i++) handle_input(h, &h->queue[i]);
        h->count = 0;
        pthread_mutex_unlock(&h->mutex);
    }
    int64_t now = now_us();
    if (now - h->last_frame > 5000000) return HP_STALL;
    if (!h->pending && !h->raw_ready && now >= h->due) {
        h->pending = zwlr_screencopy_manager_v1_capture_output(h->capture, 1, h->output);
        if (!h->pending || zwlr_screencopy_frame_v1_add_listener(h->pending, &listener, h) < 0) return HP_CAPTURE;
        // Keep the capture cadence independent of how late this event pump ran.
        int64_t step = 1000000 / h->fps;
        h->due += step;
        if (h->due <= now) h->due = now + step;
    }
    if (wl_display_flush(h->display) < 0 && errno != EAGAIN) return HP_DISPLAY;
    struct pollfd fd = {.fd = wl_display_get_fd(h->display), .events = POLLIN};
    if (poll(&fd, 1, 0) > 0 && wl_display_dispatch(h->display) < 0) return HP_DISPLAY;
    return h->error;
}

void hp_close(hp_host *h) {
    if (!h) return;
    h->accepting = false;
    tailrtc_destroy(h->rtc);
    if (h->display) {
        release_input(h);
        free_buffer(h);
        if (h->pending) zwlr_screencopy_frame_v1_destroy(h->pending);
        if (h->pointer) zwlr_virtual_pointer_v1_destroy(h->pointer);
        if (h->keyboard) zwp_virtual_keyboard_v1_destroy(h->keyboard);
        if (h->pm) zwlr_virtual_pointer_manager_v1_destroy(h->pm);
        if (h->km) zwp_virtual_keyboard_manager_v1_destroy(h->km);
        if (h->capture) zwlr_screencopy_manager_v1_destroy(h->capture);
        if (h->seat) wl_seat_destroy(h->seat);
        if (h->output) wl_output_destroy(h->output);
        if (h->shm) wl_shm_destroy(h->shm);
        if (h->registry) wl_registry_destroy(h->registry);
        wl_display_flush(h->display);
        wl_display_disconnect(h->display);
    }
    pthread_mutex_destroy(&h->mutex);
    free(h);
}
