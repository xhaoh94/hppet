// SPDX-License-Identifier: AGPL-3.0-only
#pragma once
#include <stdint.h>

typedef struct hp_host hp_host;
enum { HP_OK, HP_DISPLAY, HP_CAPTURE, HP_INPUT, HP_CODEC, HP_SESSION, HP_TRANSPORT, HP_STALL };
int hp_preflight(int control);
int hp_desktop_active(void);
hp_host *hp_open(const char *local, const char *peer, int control,int codec);
int hp_capture(hp_host *h,uint8_t *data,int cap,int *width,int *height);
int hp_publish(hp_host *h,const uint8_t *data,int len,int key,uint32_t ts);
int hp_answer(hp_host *h, const char *offer, char *out, int len);
int hp_state(hp_host *h);
typedef struct { uint32_t id; int width, height; char name[64]; } hp_output;
int hp_outputs(hp_output *out,int count);
int hp_start(hp_host *h, int width, int height, int fps, int bps, uint32_t screen);
int hp_step(hp_host *h);
void hp_close(hp_host *h);

typedef struct hp_clip hp_clip;
int hp_clip_supported(void);
int hp_clip_read(int fd);
hp_clip *hp_clip_publish(const char *data, int files);
int hp_clip_dispatch(hp_clip *c);
void hp_clip_close(hp_clip *c);
