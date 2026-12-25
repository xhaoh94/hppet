#pragma once
#include <stdint.h>
#ifdef __cplusplus
extern "C" {
#endif
typedef struct {
    uint64_t packets, bytes, lost, frames;
    double rtt;
    int connected, channel, failed;
} hp_stats;
typedef struct {
    int width, height;
    uintptr_t texture;
} hp_picture;
typedef struct {
    unsigned version;
    void *(*create)(const char *local, const char *peer, int viewer, int control, int codec);
    int (*signal)(void *, const char *remote, char *out, int capacity);
    int (*stream)(void *, int maxWidth, int maxHeight, int fps, int bps, uint32_t screen);
    int (*poll)(void *, hp_picture *, unsigned char *nv12, int cap, int gpu);
    int (*send)(void *, const unsigned char *, int);
    void (*stats)(void *, hp_stats *);
    void (*close)(void *);
    int (*desktop)(void);
    int (*capture)(void *,hp_picture *,unsigned char *,int);
    int (*encoded)(void *,unsigned char *,int,int *);
    int (*publish)(void *,const unsigned char *,int,int,uint32_t);
} hp_api;
#ifdef __cplusplus
}
#endif
