#include <winsock2.h>
#include <tailrtc.h>
#include <string>
#include <atomic>
#include <cstdio>
#include <cstring>
#include <thread>
#include <vector>

#define CHECK(x) do {if (!(x)) {fprintf(stderr,"line %d: %s\n",__LINE__,#x); return 1;}} while (0)
static std::atomic_bool gotFrame, gotInput;
static std::vector<uint8_t> picture(4800, 0x55);
static const uint8_t moveMouse[10]={1,0,0,128,0,128,1,0,0,0};
// Loopback-only link used to lose one FU-A fragment and require real RTX.
struct LossLink {
    SOCKET sock=INVALID_SOCKET;
    sockaddr_in address{};
    std::atomic_bool delayResponses{},delayed{};
    std::jthread worker;
    ~LossLink(){
        if(worker.joinable()){worker.request_stop();worker.join();}
        if(sock!=INVALID_SOCKET) closesocket(sock);
    }
    bool start(unsigned short sender,unsigned short receiver){
        sock=socket(AF_INET,SOCK_DGRAM,0);
        address.sin_family=AF_INET;
        address.sin_addr.s_addr=htonl(INADDR_LOOPBACK);
        int size=sizeof(address);
        DWORD timeout=50;
        if(bind(sock,(sockaddr*)&address,size)!=0 ||
           getsockname(sock,(sockaddr*)&address,&size)!=0 ||
           setsockopt(sock,SOL_SOCKET,SO_RCVTIMEO,(const char*)&timeout,sizeof(timeout))!=0) return false;
        worker=std::jthread([=, this](std::stop_token stop){
            int video=0;
            while(!stop.stop_requested()){
                sockaddr_in from{},to=address;
                int len=sizeof(from);
                char buf[2048];
                int n=recvfrom(sock,buf,sizeof(buf),0,(sockaddr*)&from,&len);
                if(n<2 || from.sin_addr.s_addr!=address.sin_addr.s_addr) continue;
                if(from.sin_port==htons(sender)){
                    if((buf[0]&0xc0)==0x80 && (buf[1]&127)==96 && ++video==2) continue;
                    // Change the ICE response time after the initial measurement.
                    if(delayResponses && buf[0]==1 && buf[1]==1){
                        std::this_thread::sleep_for(std::chrono::milliseconds(35));
                        delayed=true;
                    }
                    to.sin_port=htons(receiver);
                } else if(from.sin_port==htons(receiver)) to.sin_port=htons(sender);
                else continue;
                sendto(sock,buf,n,0,(sockaddr*)&to,sizeof(to));
            }
        });
        return true;
    }
    std::string candidate(std::string sdp) const {
        if(sock==INVALID_SOCKET) return sdp;
        const auto end=sdp.find(" typ host");
        const auto start=sdp.rfind(' ',end-1)+1;
        return sdp.replace(start,end-start,std::to_string(ntohs(address.sin_port)));
    }
};
int main(int argc,char **){
    picture[0]=picture[1]=picture[2]=0; picture[3]=1; picture[4]=0x65;
    tailrtc_config_t c{};
    c.bind_ipv4=c.peer_ipv4="127.0.0.1";
    c.on_datachannel_message=[](void*,const uint8_t *p,size_t n){
        if(n==sizeof(moveMouse) && !memcmp(p,moveMouse,n)) gotInput=true;
    };
    auto host=tailrtc_create(&c);
    c.on_datachannel_message=nullptr;
    c.on_video=[](void*,const uint8_t *p,size_t n,uint32_t ts,int key){
        if(key && ts==90000 && n==picture.size() && !memcmp(p,picture.data(),n)) gotFrame=true;
    };
    auto viewer=tailrtc_create(&c);
    CHECK(host && viewer);
    LossLink link;
    if(argc>1) CHECK(link.start(tailrtc_local_port(host),tailrtc_local_port(viewer)));
    char offer[4096]{},answer[4096]{};
    CHECK(tailrtc_create_offer(viewer,offer,sizeof(offer))==0);
    CHECK(tailrtc_handle_offer(host,link.candidate(offer).c_str(),&c.bind_ipv4,1,answer,sizeof(answer))==0);
    CHECK(tailrtc_apply_answer(viewer,link.candidate(answer).c_str())==0);
    tailrtc_stats_t a{},b{};
    for (int i=0;i<500;++i) {
        tailrtc_get_stats(host,&a); tailrtc_get_stats(viewer,&b);
        if(a.datachannel_open && b.datachannel_open) break;
        std::this_thread::sleep_for(std::chrono::milliseconds(10));
    }
    printf("host ICE/DTLS/SCTP/DC %d/%d/%d/%d viewer %d/%d/%d/%d\n",a.ice_connected,a.dtls_connected,a.sctp_connected,a.datachannel_open,b.ice_connected,b.dtls_connected,b.sctp_connected,b.datachannel_open);
    CHECK(a.datachannel_open && b.datachannel_open);
    CHECK(tailrtc_send_datachannel_binary(viewer,moveMouse,sizeof(moveMouse))>=0);
    tailrtc_video_frame_t frame{};
    frame.data=picture.data(); frame.len=picture.size(); frame.rtp_timestamp_90khz=90000; frame.is_keyframe=1;
    CHECK(tailrtc_send_video_frame_ex(host,&frame)>1);
    for(int i=0;i<200;i++){
        tailrtc_get_stats(host,&a);
        if(gotInput && gotFrame && a.rtcp_rr_received) break;
        std::this_thread::sleep_for(std::chrono::milliseconds(10));
    }
    CHECK(gotInput); CHECK(gotFrame); CHECK(a.rtcp_rr_received>0);
    if(argc>1) {
        CHECK(a.nack_count && a.retransmitted_packets_sent);
        const auto initial=b.rtt_ms;
        link.delayResponses=true;
        for(int i=0;i<450;++i){
            tailrtc_get_stats(viewer,&b);
            if(link.delayed && b.rtt_ms>=30 && b.rtt_ms!=initial) break;
            std::this_thread::sleep_for(std::chrono::milliseconds(10));
        }
        printf("Viewer RTT %.3f -> %.3f ms\n",initial,b.rtt_ms);
        CHECK(link.delayed && b.rtt_ms>=30 && b.rtt_ms!=initial);
    }
    tailrtc_destroy(viewer); tailrtc_destroy(host);
    puts("H264 FU-A, SRTP, RR and input OK");
}
