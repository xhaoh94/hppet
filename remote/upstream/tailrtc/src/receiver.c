/* hppet extension to TailRTC. One video SSRC, H.264, HEVC or AV1.
 * Only the transport thread touches the reorder window and encoded picture. */
#include "tailrtc_internal.h"
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#define WINDOW 512u
#define MAX_AU (8u*1024u*1024u)
#define rd16 tailrtc_rd_be16
#define rd32 tailrtc_rd_be32
#define wr16 tailrtc_wr_be16
#define wr32 tailrtc_wr_be32

typedef struct {
    uint16_t size;
    uint8_t marker;
    uint32_t ts;
    uint8_t payload[1500];
} part;

struct tr_receiver {
    part slots[WINDOW];
    uint32_t next, highest, ssrc, ts, last_sr;
    uint64_t last_rr, sr_time, gap, nack, pli, last_lost, last_count;
    int opened, fragment, idr, wait_idr, bad;
    uint8_t au[MAX_AU];
    size_t used, obu_offset;
    tailrtc_video_codec_t codec;
    uint64_t arrivals[256], last_twcc;
    uint16_t twcc_base, twcc_count;
    uint8_t report;
};

int tailrtc_create_offer(tailrtc_t *s, char *out, size_t cap)
{
    if (!s || s->rx || s->has_offer || !s->config.on_video || !s->bind_ip[0] || !out) return -1;
    const char *format;
    switch (s->config.video_codec) {
        case TAILRTC_CODEC_H264: format="H264/90000\r\na=fmtp:96 level-asymmetry-allowed=1;packetization-mode=1;profile-level-id=42e03c";break;
        case TAILRTC_CODEC_H265: format="H265/90000\r\na=fmtp:96 profile-id=1;level-id=156;tier-flag=0";break;
        case TAILRTC_CODEC_AV1: format="AV1/90000\r\na=fmtp:96 profile=0;level-idx=14;tier=0";break;
        default: return -1;
    }
    int n = snprintf(out,cap,
        "v=0\r\no=- %u 1 IN IP4 %s\r\ns=hppet\r\nt=0 0\r\na=group:BUNDLE 0 1\r\n"
        "a=ice-ufrag:%s\r\na=ice-pwd:%s\r\na=fingerprint:sha-256 %s\r\na=setup:actpass\r\n"
        "m=video %u UDP/TLS/RTP/SAVPF 96 97\r\nc=IN IP4 %s\r\na=mid:0\r\n"
        "a=recvonly\r\na=rtcp-mux\r\na=rtpmap:96 %s\r\n"
        "a=rtpmap:97 rtx/90000\r\na=fmtp:97 apt=96\r\n"
        "a=rtcp-fb:96 nack\r\na=rtcp-fb:96 nack pli\r\na=rtcp-fb:96 transport-cc\r\n"
        "a=extmap:3 http://www.ietf.org/id/draft-holmer-rmcat-transport-wide-cc-extensions-01\r\n"
        "a=candidate:1 1 UDP 2130706431 %s %u typ host\r\na=end-of-candidates\r\n"
        "m=application %u UDP/DTLS/SCTP webrtc-datachannel\r\nc=IN IP4 %s\r\n"
        "a=mid:1\r\na=sctp-port:5000\r\na=max-message-size:65536\r\n",
        s->video_ssrc,s->bind_ip,s->local_ufrag,s->local_pwd,tailrtc_dtls_fingerprint(s->dtls),
        (unsigned)s->local_port,s->bind_ip,format,s->bind_ip,(unsigned)s->local_port,
        (unsigned)s->local_port,s->bind_ip);
    if (n<=0 || (size_t)n>=cap) return -2;
    s->rx = calloc(1,sizeof(*s->rx));
    if (!s->rx) return -3;
    s->rx->codec=s->config.video_codec;
    s->rx->wait_idr=1;
    return 0;
}

int tailrtc_apply_answer(tailrtc_t *s, const char *sdp)
{
    if (!s || !s->rx) return -1;
    const char *ip=s->bind_ip;
    char unused[256];
    /* Same BUNDLE parser and transport startup as the host. Skip answer generation. */
    return tailrtc_handle_offer(s,sdp,&ip,1,unused,sizeof(unused));
}

void tailrtc_request_idr(tailrtc_t *s)
{
    if (s && s->rx) atomic_store(&s->want_idr,1);
}

static void feedback(tailrtc_t *s, uint8_t *b, int len)
{
    tailrtc_srtp_t *p=atomic_load(&s->srtp);
    if (!p || !s->has_remote_addr) return;
    wr16(b+2,(uint16_t)(len/4-1));
    wr32(b+4,s->video_ssrc);
    wr32(b+8,s->rx->ssrc);
    if (!tailrtc_srtp_protect_rtcp(p,b,&len,len+32))
        (void)tailrtc_sendto(s->sock,b,(size_t)len,0,
            (const struct sockaddr *)&s->remote_addr,s->remote_addr_len);
}

void tr_rx_sr(tailrtc_t *s,const uint8_t *p,size_t len)
{
    if (len>=28 && p[1]==200 && rd32(p+4)==s->rx->ssrc) {
        s->rx->last_sr=rd32(p+10);
        s->rx->sr_time=tailrtc_now_ms();
    }
}

/* TWCC status vector chunks, 2-bit symbols and signed 250 us receive deltas. */
static void report_twcc(tailrtc_t *s, uint64_t now)
{
    struct tr_receiver *r=s->rx;
    if (!r->twcc_count) return;
    uint8_t b[1024]={0x8f,205};
    wr16(b+12,r->twcc_base);
    wr16(b+14,r->twcc_count);
    uint64_t ref=r->arrivals[0]/64000;
    wr32(b+16,((uint32_t)ref<<8)|r->report++);
    int64_t prev=(int64_t)ref*64000;
    int pos=20+2*((r->twcc_count+6)/7);
    for (int i=0;i<r->twcc_count;i++) {
        uint8_t *chunk=b+20+2*(i/7);
        chunk[0]|=0xc0;
        if (!r->arrivals[i]) continue;
        int64_t delta=((int64_t)r->arrivals[i]-prev)/250;
        if (delta<-32768 || delta>32767) break;
        prev+=delta*250;
        wr16(chunk,(uint16_t)(rd16(chunk)|(2u<<(12-(i%7)*2))));
        wr16(b+pos,(uint16_t)delta);
        pos+=2;
    }
    feedback(s,b,(pos+3)&~3);
    memset(r->arrivals,0,sizeof(r->arrivals));
    r->twcc_count=0;
    r->last_twcc=now;
}

static void arrival(tailrtc_t *s,uint16_t seq)
{
    struct tr_receiver *r=s->rx;
    int d=(int16_t)(seq-r->twcc_base);
    if (r->twcc_count && d<0) return;
    if (d>=256) report_twcc(s,tailrtc_now_ms());
    if (!r->twcc_count) { r->twcc_base=seq; d=0; }
    r->arrivals[d]=tailrtc_now_us();
    if (d>=r->twcc_count) r->twcc_count=(uint16_t)(d+1);
}

static int append(struct tr_receiver *r,const uint8_t *p,size_t n, int start)
{
    if (!n || n+(start?4:0)>MAX_AU-r->used) return 0;
    if (start) {
        if (r->codec==TAILRTC_CODEC_H265) {
            if (n<2) return 0;
            unsigned type=(p[0]>>1)&63;
            if(type>=16 && type<=21) r->idr=1;
        } else if ((p[0]&31)==5) r->idr=1;
        wr32(r->au+r->used,1);
        r->used+=4;
    }
    memcpy(r->au+r->used,p,n);
    r->used+=n;
    return 1;
}

static int unpack_hevc(struct tr_receiver *r,uint8_t *p,size_t n)
{
    if (n<2 || !(p[1]&7)) return 0;
    unsigned type=(p[0]>>1)&63;
    if (type==49) {
        if (n<4 || (p[2]&63)>=48) return 0;
        int start=p[2]&128,last=p[2]&64,unit=p[2]&63;
        if (start) {
            if (r->fragment || last) return 0;
            r->fragment=unit+1;
            p[2]=p[1];p[1]=(uint8_t)((p[0]&0x81)|(unit<<1));
            return append(r,p+1,n-1,1);
        }
        if (r->fragment!=unit+1) return 0;
        if (last)r->fragment=0;
        return append(r,p+3,n-3,0);
    }
    if(r->fragment)return 0;
    if (type==48) {
        p+=2;n-=2;
        if (!n) return 0;
        while(n>=4){
            unsigned len=rd16(p);p+=2;n-=2;
            if(len<2||len>n||!append(r,p,len,1))return 0;
            p+=len;n-=len;
        }
        return !n;
    }
    return type<48 && append(r,p,n,1);
}

static int unpack_av1(struct tr_receiver *r,uint8_t *p,size_t n)
{
    if(n<2 || (p[0]&0x37)!=0x10) return 0;
    unsigned flags=*p++;n--;
    if(((flags>>7)&1)!=(unsigned)r->fragment)return 0;
    if(!r->used) {
        /* Rebuild a low-overhead temporal unit, including its delimiter. */
        r->au[r->used++]=0x12;r->au[r->used++]=0;
        if(flags&8)r->idr=1;
    }
    if (!r->fragment) {
        unsigned header=(p[0]&4)?2:1;
        if((p[0]&0x83)||n<=header||MAX_AU-r->used<header+4)return 0;
        p[0]|=2;
        if(!append(r,p,header,0))return 0;
        r->obu_offset=r->used;
        r->used+=4;
        p+=header;n-=header;
    }
    if(!append(r,p,n,0))return 0;
    r->fragment=(flags&64)!=0;
    if(!r->fragment){
        size_t length=r->used-r->obu_offset-4;
        size_t pos=r->obu_offset;
        for(size_t k=length;;k>>=7){
            r->au[pos++]=(uint8_t)((k&127)|(k>=128?128:0));
            if(k<128)break;
        }
        memmove(r->au+pos,r->au+r->obu_offset+4,length);
        r->used=pos+length;
    }
    return 1;
}

static int unpack(struct tr_receiver *r,uint8_t *p,size_t n)
{
    if(r->codec==TAILRTC_CODEC_H265)return unpack_hevc(r,p,n);
    if(r->codec==TAILRTC_CODEC_AV1)return unpack_av1(r,p,n);
    unsigned type=p[0]&31;
    if (type==28) {
        if (n<3 || !(p[1]&31) || (p[1]&31)>=24) return 0;
        int first=p[1]&128, last=p[1]&64;
        if (first) {
            if (r->fragment || last) return 0;
            r->fragment=p[1]&31;
            p[1]=(uint8_t)((p[0]&0xe0)|r->fragment);
            return append(r,p+1,n-1,1);
        }
        if (r->fragment!=(p[1]&31)) return 0;
        if (last) r->fragment=0;
        return append(r,p+2,n-2,0);
    }
    if (r->fragment) return 0;
    if (type==24) {
        p++; n--;
        while (n>=3) {
            unsigned len=rd16(p); p+=2; n-=2;
            if (len>n || !append(r,p,len,1)) return 0;
            p+=len; n-=len;
        }
        return n==0;
    }
    return type>0 && type<24 && append(r,p,n,1);
}

static void reset_au(struct tr_receiver *r)
{
    r->used=0; r->fragment=0; r->idr=0; r->bad=0;
}

static void drain(tailrtc_t *s)
{
    struct tr_receiver *r=s->rx;
    while (r->next<=r->highest) {
        part *pkt=&r->slots[r->next%WINDOW];
        if (!pkt->size) break;
        if (r->ts!=pkt->ts) {
            if (r->used || r->bad) r->wait_idr=1;
            reset_au(r);
            r->ts=pkt->ts;
        }
        if (!r->bad && !unpack(r,pkt->payload,pkt->size)) r->bad=1;
        if (pkt->marker) {
            if (r->fragment || r->bad || !r->used) r->wait_idr=1;
            else if (r->idr || !r->wait_idr) {
                r->wait_idr=0;
                s->config.on_video(s->config.user_data,r->au,r->used,r->ts,r->idr);
                tailrtc_mutex_lock(&s->stats_lock);
                s->rx_frames++;
                tailrtc_mutex_unlock(&s->stats_lock);
            }
            reset_au(r);
        }
        pkt->size=0; r->next++; r->gap=0;
    }
}

static void lose(tailrtc_t *s,unsigned count)
{
    struct tr_receiver *r=s->rx;
    tailrtc_mutex_lock(&s->stats_lock);
    s->rx_lost+=count;
    tailrtc_mutex_unlock(&s->stats_lock);
    reset_au(r);
    r->next+=count; r->gap=0; r->wait_idr=1;
}

void tr_rx_packet(tailrtc_t *s,uint8_t *b,size_t size)
{
    struct tr_receiver *r=s->rx;
    int len=(int)size;
    tailrtc_srtp_t *p=atomic_load(&s->srtp);
    if (!p || tailrtc_srtp_unprotect_rtp(p,b,&len) || len<12 || b[0]>>6!=2) return;
    int off=12+4*(b[0]&15);
    if (b[0]&16) {
        if (off+4>len) return;
        int end=off+4+4*rd16(b+off+2);
        if (end>len) return;
        if (rd16(b+off)==0xbede && off+7<=end && b[off+4]==0x31)
            arrival(s,rd16(b+off+5));
        off=end;
    }
    if (b[0]&32) len-=b[len-1];
    uint16_t seq=rd16(b+2);
    if ((b[1]&127)==97) {
        if (off+2>=len || !r->ssrc) return;
        seq=rd16(b+off); off+=2;
    } else if ((b[1]&127)!=96 || (r->ssrc && rd32(b+8)!=r->ssrc)) return;
    if (off>=len || len-off>1500) return;
    if (!r->ssrc) {
        r->ssrc=rd32(b+8);
        if (!r->ssrc) return;
        r->next=r->highest=seq;
    }
    int d=(int16_t)(seq-(uint16_t)r->next);
    if (d<0) return;
    if ((unsigned)d>=WINDOW) {
        memset(r->slots,0,sizeof(r->slots));
        lose(s,(unsigned)d);
    }
    uint32_t index=r->next+(uint16_t)(seq-(uint16_t)r->next);
    if (index>r->highest) r->highest=index;
    part *pkt=&r->slots[index%WINDOW];
    if (pkt->size) return;
    pkt->size=(uint16_t)(len-off); pkt->ts=rd32(b+4); pkt->marker=b[1]&128;
    memcpy(pkt->payload,b+off,pkt->size);
    tailrtc_mutex_lock(&s->stats_lock);
    s->rx_packets++; s->rx_bytes+=size;
    tailrtc_mutex_unlock(&s->stats_lock);
    drain(s);
}

void tr_rx_tick(tailrtc_t *s,uint64_t now)
{
    struct tr_receiver *r=s->rx;
    if (!r->opened && s->sctp && tailrtc_sctp_is_established(s->sctp)) {
        static const uint8_t open[]={3,0,0,0,0,0,0,0,0,5,0,0,'i','n','p','u','t'};
        if (tailrtc_sctp_send_message(s->sctp,0,50,open,sizeof(open),now)>=0) r->opened=1;
    }
    if (!r->ssrc) return;
    if (now-r->last_twcc>=50) report_twcc(s,now);
    if (r->next<=r->highest) {
        if (!r->gap) r->gap=now;
        if (now-r->gap>=100) {
            unsigned n=1;
            while (r->next+n<=r->highest && !r->slots[(r->next+n)%WINDOW].size) n++;
            lose(s,n); drain(s);
        } else if (now-r->nack>=24) {
            uint8_t b[48]={0x81,205};
            wr16(b+12,(uint16_t)r->next);
            uint16_t mask=0;
            for (unsigned j=1;j<=16 && r->next+j<=r->highest;j++)
                if (!r->slots[(r->next+j)%WINDOW].size) mask|=(uint16_t)(1u<<(j-1));
            wr16(b+14,mask);
            feedback(s,b,16); r->nack=now;
        }
    }
    if (now-r->pli>=300 && (atomic_exchange(&s->want_idr,0) || r->wait_idr)) {
        uint8_t b[44]={0x81,206};
        feedback(s,b,12); r->pli=now;
    }
    if (now-r->last_rr>=500) {
        uint8_t b[64]={0x81,201};
        uint64_t total=s->rx_packets+s->rx_lost;
        wr32(b+12,(uint32_t)(s->rx_lost&0xffffff));
        if (total>r->last_count)
            b[12]=(uint8_t)(255*(s->rx_lost-r->last_lost)/(total-r->last_count));
        r->last_count=total; r->last_lost=s->rx_lost;
        wr32(b+16,r->highest);
        wr32(b+24,r->last_sr);
        if (r->sr_time) wr32(b+28,(uint32_t)((now-r->sr_time)*65536/1000));
        feedback(s,b,32); r->last_rr=now;
    }
}
