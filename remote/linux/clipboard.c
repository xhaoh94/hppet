// SPDX-License-Identifier: AGPL-3.0-only
// One Wayland connection per explicit request. Never request primary selection.
#define _GNU_SOURCE
#include "host.h"
#include "wlr-data-control-unstable-v1.h"
#include <errno.h>
#include <fcntl.h>
#include <poll.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

typedef struct zwlr_data_control_offer_v1 offer;
typedef struct zwlr_data_control_device_v1 device;
typedef struct zwlr_data_control_source_v1 source;
struct hp_clip {
    struct wl_display *d;
    struct wl_registry *registry;
    struct wl_seat *seat;
    struct zwlr_data_control_manager_v1 *mgr;
    device *dev;
    source *src;
    offer *current, *pending;
    int mime, next_mime, finished, files;
    char *data;
};
static const char *types[] = {NULL,"text/plain","UTF8_STRING","text/plain;charset=utf-8","text/uri-list"};
static void global(void *data, struct wl_registry *r, uint32_t name, const char *iface, uint32_t ver) {
    hp_clip *c=data;
    (void)ver;
    if (!c->seat && !strcmp(iface,"wl_seat"))
        c->seat=wl_registry_bind(r,name,&wl_seat_interface,1);
    if (!c->mgr && !strcmp(iface,"zwlr_data_control_manager_v1"))
        c->mgr=wl_registry_bind(r,name,&zwlr_data_control_manager_v1_interface,1);
}
static void removed(void *data, struct wl_registry *r, uint32_t id) {
    (void)data; (void)r; (void)id;
}
static void mime(void *data,offer *o,const char *type) {
    hp_clip *c=data;
    if (o!=c->pending) return;
    for(int i=4;i>c->next_mime;i--)
        if(!strcmp(type,types[i])) { c->next_mime=i;break; }
}
static void offered(void *data,device *dev,offer *o) {
    static const struct zwlr_data_control_offer_v1_listener listen={mime};
    (void)dev;
    hp_clip *c=data;
    if(c->pending) zwlr_data_control_offer_v1_destroy(c->pending);
    c->pending=o;c->next_mime=0;
    zwlr_data_control_offer_v1_add_listener(o,&listen,c);
}
static void selection(void *data,device *dev,offer *o) {
    hp_clip *c=data;
    (void)dev;
    if(c->current)zwlr_data_control_offer_v1_destroy(c->current);
    c->current=o;
    c->mime=o==c->pending?c->next_mime:0;
    if(o==c->pending)c->pending=NULL;
}
static void finished(void *data,device *dev) {
    (void)dev; ((hp_clip*)data)->finished=1;
}
static void cancelled(void *data,source *s) {
    (void)s; ((hp_clip*)data)->finished=1;
}
static void provide(void *data,source *s,const char *type,int32_t fd) {
    (void)s;
    hp_clip *c=data;
    int accepted=c->files?!strcmp(type,types[4]):(!strcmp(type,types[1])||!strcmp(type,types[3]));
    if (accepted && fcntl(fd,F_SETFL,O_NONBLOCK)>=0) {
        const char *p=c->data;
        size_t left=strlen(p);
        while(left) {
            ssize_t n=write(fd,p,left);
            if(n>0){p+=n;left-=(size_t)n;continue;}
            if(n<0&&errno==EINTR)continue;
            struct pollfd f={fd,POLLOUT,0};
            if(n<0&&errno==EAGAIN&&poll(&f,1,400)>0)continue;
            break;
        }
    }
    close(fd);
}
void hp_clip_close(hp_clip *c) {
    if(!c)return;
    if(c->pending)zwlr_data_control_offer_v1_destroy(c->pending);
    if(c->current)zwlr_data_control_offer_v1_destroy(c->current);
    if(c->src)zwlr_data_control_source_v1_destroy(c->src);
    if(c->dev)zwlr_data_control_device_v1_destroy(c->dev);
    if(c->mgr)zwlr_data_control_manager_v1_destroy(c->mgr);
    if(c->seat)wl_seat_destroy(c->seat);
    if(c->registry)wl_registry_destroy(c->registry);
    if(c->d)wl_display_disconnect(c->d);
    free(c->data);free(c);
}
static hp_clip *connect_clip(void) {
    static const struct wl_registry_listener registry={global,removed};
    static const struct zwlr_data_control_device_v1_listener listener={
        .data_offer=offered,.selection=selection,.finished=finished};
    hp_clip *c=calloc(1,sizeof(*c));
    if(!c)return NULL;
    c->d=wl_display_connect(NULL);
    if(!c->d || !(c->registry=wl_display_get_registry(c->d)) ||
       wl_registry_add_listener(c->registry,&registry,c)<0 || wl_display_roundtrip(c->d)<0 ||
       !c->mgr || !c->seat || !(c->dev=zwlr_data_control_manager_v1_get_data_device(c->mgr,c->seat)) ||
       zwlr_data_control_device_v1_add_listener(c->dev,&listener,c)<0 ||
       wl_display_roundtrip(c->d)<0 || c->finished) {
        hp_clip_close(c);return NULL;
    }
    return c;
}
int hp_clip_supported(void) {
    hp_clip *c=connect_clip();
    if(!c)return 0;
    hp_clip_close(c);
    return 1;
}
int hp_clip_read(int fd) {
    hp_clip *c=connect_clip();
    if(!c)return 0;
    int result=0;
    if(c->current && c->mime) {
        zwlr_data_control_offer_v1_receive(c->current,types[c->mime],fd);
        if(wl_display_flush(c->d)>=0 && wl_display_roundtrip(c->d)>=0)
            result=c->mime==4?2:1;
    }
    hp_clip_close(c);
    return result;
}
hp_clip *hp_clip_publish(const char *data,int files) {
    static const struct zwlr_data_control_source_v1_listener listener={provide,cancelled};
    hp_clip *c=connect_clip();
    if(!c)return NULL;
    c->data=strdup(data);
    c->files=files;
    c->src=zwlr_data_control_manager_v1_create_data_source(c->mgr);
    if(!c->data||!c->src||zwlr_data_control_source_v1_add_listener(c->src,&listener,c)<0) {
        hp_clip_close(c);return NULL;
    }
    if(files)zwlr_data_control_source_v1_offer(c->src,types[4]);
    else {
        zwlr_data_control_source_v1_offer(c->src,types[3]);
        zwlr_data_control_source_v1_offer(c->src,types[1]);
    }
    zwlr_data_control_device_v1_set_selection(c->dev,c->src);
    if(wl_display_roundtrip(c->d)<0 || c->finished){hp_clip_close(c);return NULL;}
    return c;
}
int hp_clip_dispatch(hp_clip *c) {
    return !c->finished && wl_display_dispatch(c->d)>=0 && !c->finished;
}
