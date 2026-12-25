// Synthetic sender through the real DLL. No desktop capture or OS input.
#include <tailrtc.h>
#include "remote.h"
#include <chrono>
#include <cstdio>
#include <fstream>
#include <thread>
#include <vector>
extern "C" __declspec(dllimport) const hp_api *hppet_remote_v3();
#define CHECK(x) do { if (!(x)) { fprintf(stderr, "line %d: %s\n", __LINE__, #x); return 1; } } while (0)

int main(int argc, char **argv) {
    CHECK(argc == 2);
    std::ifstream f(argv[1],std::ios::binary);
    std::vector<uint8_t> bytes((std::istreambuf_iterator<char>(f)),{}), dst(1920*1080*3/2);
    CHECK(!bytes.empty());
    auto api=hppet_remote_v3();
    tailrtc_config_t c{};
    c.bind_ipv4=c.peer_ipv4="127.0.0.1";
    auto viewer=api->create(c.bind_ipv4,c.peer_ipv4,1,0,0);
    auto host=tailrtc_create(&c);
    CHECK(host && viewer);
    char offer[4096]{},answer[4096]{};
    CHECK(api->signal(viewer,nullptr,offer,sizeof(offer))==0);
    CHECK(tailrtc_handle_offer(host,offer,&c.bind_ipv4,1,answer,sizeof(answer))==0);
    CHECK(api->signal(viewer,answer,nullptr,0)==0);
    hp_stats stats{};
    for(int i=0;i<500;++i) {
        api->stats(viewer,&stats);
        if(stats.channel) break;
        std::this_thread::sleep_for(std::chrono::milliseconds(10));
    }
    CHECK(stats.channel);
    tailrtc_video_frame_t frame{};
    frame.data=bytes.data(); frame.len=bytes.size(); frame.is_keyframe=1;
    for(int gpu=1;gpu>=0;--gpu) {
        hp_picture pic{};
        for(int i=0;i<20 && !pic.width;++i) {
            frame.rtp_timestamp_90khz+=3000;
            CHECK(tailrtc_send_video_frame_ex(host,&frame)>1);
            std::this_thread::sleep_for(std::chrono::milliseconds(40));
            CHECK(api->poll(viewer,&pic,dst.data(),(int)dst.size(),gpu)>=0);
        }
        CHECK(pic.width==640 && pic.height==360);
        if(!gpu) CHECK(!pic.texture && dst[0]!=0);
        printf("Received %dx%d, %s\n",pic.width,pic.height,pic.texture?"DXGI":"NV12");
    }
    api->close(viewer);
    tailrtc_destroy(host);
}
