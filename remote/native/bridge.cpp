// hppet remote component. All API calls made by a single locked Go thread.
#include "decoder.h"
#include "rtc/RtcMedia.h"
#include "rtc/Input.h"
#include "media/DesktopSync.h"
#include "media/Desktop.h"
#include "media/TimerResolution.h"
#include <tailrtc.h>
#include <deque>
#include <atomic>

static int desktop(){
    auto d=tv::checkThreadInputDesktop();
    return d.attachedToInput && !d.isSecure;
}

struct Frame {std::vector<uint8_t> data; uint32_t ts; int key;};
struct Session {
    std::string local,peer;
    tailrtc_t *rtc{};
    tailrtc_video_codec_t codec{};
    std::unique_ptr<tv::Desktop> raw;
    tv::ComPtr<ID3D11Texture2D> staging;
    bool captured{};
    bool viewer{},control{},software{},com{},mf{},needsKey{true};
    int errors{};
    std::atomic_bool stopped{},active{};
    std::atomic_int bitrate{};
    std::mutex lock;
    std::deque<Frame> frames;
    std::unique_ptr<Decoder> decoder;
    std::vector<std::unique_ptr<Decoder>> retired;
    std::shared_ptr<tv::StreamStats> stats=std::make_shared<tv::StreamStats>();
    std::unique_ptr<tv::VideoPipeline> video;
    std::unique_ptr<tv::ScopedTimerResolution> timer;
    tv::H264Profile h264Profile{tv::H264Profile::Baseline};
    std::string h264LevelId{"42e03c"};
    tv::Input input{RECT{},[](void*,UINT count,const INPUT* events){
        if(desktop()) SendInput(count,const_cast<INPUT*>(events),sizeof(INPUT));
    }};
    ~Session(){
        stopped=true;
        active=false;
        input.close();
        video.reset();
        timer.reset();
        staging.Reset();
        raw.reset();
        tailrtc_destroy(rtc);
        decoder.reset();
        retired.clear();
        if(mf) MFShutdown();
        if(com) CoUninitialize();
    }
    void push(const uint8_t *data,size_t len,uint32_t ts,int key){
        std::lock_guard guard(lock);
        if (frames.size()>=5 || key) {
            frames.clear();
            needsKey=true;
            if(!key) tailrtc_request_idr(rtc);
        }
        if(needsKey && !key) return;
        needsKey=false;
        frames.push_back({{data,data+len},ts,key});
    }
    int read(hp_picture &pic,uint8_t *dst,int cap,bool gpu){
        Frame frame;
        {
            std::lock_guard guard(lock);
            if(frames.empty()) return 0;
            frame=std::move(frames.front());
            frames.pop_front();
        }
        if(!gpu && !software){
            if(decoder) retired.push_back(std::move(decoder));
            software=true;
        }
        for(;;){
            HRESULT hr=S_OK;
            if(!decoder){
                if(!frame.key){ tailrtc_request_idr(rtc); return 0; }
                decoder=std::make_unique<Decoder>();
                hr=decoder->open(!software);
            }
            if(SUCCEEDED(hr)) hr=decoder->decode(frame.data.data(),frame.data.size(),frame.ts,pic,dst,cap);
            if(SUCCEEDED(hr)){
                errors=0;
                return pic.width>0?1:0;
            }
            pic={};
            if(software){
                decoder.reset();
                tailrtc_request_idr(rtc);
                return ++errors>3 ? -1 : 0;
            }
            // Keep the previously presented handles valid until the viewer is closed.
            retired.push_back(std::move(decoder));
            software=true;
        }
    }
};

static void *create(const char *local,const char *peer,int viewer,int control,int codec){
    if(codec<0 || codec>TAILRTC_CODEC_AV1)return nullptr;
    auto s=std::make_unique<Session>();
    HRESULT hr=CoInitializeEx(nullptr,COINIT_MULTITHREADED);
    if(FAILED(hr)) return nullptr;
    s->com=true;
    if(FAILED(MFStartup(MF_VERSION,MFSTARTUP_LITE))) return nullptr;
    s->mf=true;
    s->timer=std::make_unique<tv::ScopedTimerResolution>(1);
    s->local=local; s->peer=peer; s->viewer=viewer!=0; s->control=control!=0;
    tailrtc_config_t c{};
    c.video_codec=s->codec=static_cast<tailrtc_video_codec_t>(codec);
    c.user_data=s.get();
    c.bind_ipv4=s->local.c_str(); c.peer_ipv4=s->peer.c_str(); c.mtu=1200;
    c.on_disconnected=[](void *ud){static_cast<Session*>(ud)->stopped=true;};
    c.on_request_keyframe=[](void *ud){static_cast<Session*>(ud)->stats->forceKeyFrame=true;};
    c.on_target_bitrate=[](void *ud,uint32_t b){static_cast<Session*>(ud)->bitrate=(int)b;};
    if(viewer){
        c.on_video=[](void *ud,const uint8_t *p,size_t n,uint32_t t,int k){
            static_cast<Session*>(ud)->push(p,n,t,k);
        };
    }else if(control){
        c.on_datachannel_message=[](void *ud,const uint8_t *p,size_t n){
            auto &s=*static_cast<Session*>(ud);
            if(!n || !s.control || !s.active || s.stopped) return;
            if(!desktop()){s.stopped=true;return;}
            if(n==1 && p[0]==0) s.input.release();
            else if(n<=512 && p[0]>=1 && p[0]<=7) s.input.receiveBinary(p,n);
        };
    }
    s->rtc=tailrtc_create(&c);
    if(!s->rtc) return nullptr;
    return s.release();
}
static std::string h264LevelFromSDP(const char *sdp){
    if(!sdp) return {};
    const std::string text(sdp);
    size_t at=text.find("profile-level-id=");
    if(at==std::string::npos) return {};
    at+=17;
    size_t end=at;
    while(end<text.size() && ((text[end]>='0'&&text[end]<='9')||(text[end]>='a'&&text[end]<='f')||(text[end]>='A'&&text[end]<='F'))) ++end;
    if(end-at<4) return {};
    return text.substr(at,std::min<size_t>(6,end-at));
}
static int signalSDP(void *handle,const char *desc,char *out,int cap){
    auto &s=*static_cast<Session*>(handle);
    if(s.viewer) return desc?tailrtc_apply_answer(s.rtc,desc):tailrtc_create_offer(s.rtc,out,cap);
    if(auto id=h264LevelFromSDP(desc);!id.empty()){
        s.h264LevelId=id;
        s.h264Profile=tv::h264ProfileFromLevelId(id);
    }
    const char *ip=s.local.c_str();
    return tailrtc_handle_offer(s.rtc,desc,&ip,1,out,cap);
}
static int stream(void *handle,int width,int height,int fps,int bps,uint32_t screen){
    auto &s=*static_cast<Session*>(handle);
    if(s.viewer || s.stopped || !desktop() || width<2 || width>3840 || height<2 || height>2160 ||
       (fps!=24 && fps!=30 && fps!=60 && fps!=120) || bps<1000000 || bps>50000000) return -1;
    s.active=false;
    s.input.release();
    s.video.reset();
    auto displays=tv::displays();
    const auto id=std::string("DISPLAY")+std::to_string(screen);
    auto it=std::find_if(displays.begin(),displays.end(),[&](const auto &d){return screen ? d.id==id : d.primary;});
    if(it==displays.end()) return -2;
    s.input.setBounds(it->bounds);
    s.stats->captureFps=fps;
    s.stats->showCursor=true;
    s.stats->forceKeyFrame=true;
    s.stats->maxBitrate=bps;
    tailrtc_set_bitrate_limits(s.rtc,300000,bps);
    // Match the receiver's negotiated envelope, without upscaling the selected output.
    const auto limits=s.codec==TAILRTC_CODEC_H264 ? tv::resolveH264Limits(s.h264LevelId)
        : s.codec==TAILRTC_CODEC_H265 ? tv::resolveHevcLimits("")
        : tv::CaptureLimits{1,3840*2160,3840*2160*120,3840};
    tv::CaptureFitPolicy policy{limits,width,height};
    const bool nativeHevc=s.codec==TAILRTC_CODEC_H265 && tv::supportsHardwareHEVC();
    if(s.codec!=TAILRTC_CODEC_H264 && !nativeHevc){
        auto bounds=it->bounds;
        auto size=tv::fittedPixelSize(bounds.right-bounds.left,bounds.bottom-bounds.top,fps,policy.limits,width,height);
        s.staging.Reset();
        s.captured=false;
        s.raw=tv::Desktop::create(*it,nullptr,size.width,size.height,false);
        if(!s.raw)return -2;
        s.active=true;
        return 0;
    }
    s.video=std::make_unique<tv::VideoPipeline>(*it,s.stats,
        nativeHevc ? tv::VideoCodec::H265 : tv::VideoCodec::H264,
        nativeHevc ? tv::H264Profile::Baseline : s.h264Profile,policy,bps,
        [&s](const tv::EncodedPacket &p,uint32_t ts){
            if(s.stopped || !desktop()){ s.stopped=true; return; }
            tailrtc_video_frame_t f{};
            f.codec=s.codec; f.data=p.data; f.len=p.size; f.rtp_timestamp_90khz=ts; f.is_keyframe=p.key;
            if(tailrtc_send_video_frame_ex(s.rtc,&f)<0) s.stats->forceKeyFrame=true;
        },[&s](RECT bounds){s.input.setBounds(bounds);},[&s](){s.stopped=true;});
    s.active=true;
    return nativeHevc ? 1 : 0;
}
// Reuse the same selected-output capture, scaling, desktop isolation and input
// bounds for the software codecs. Only the locked media thread calls capture.
static int capture(void *handle,hp_picture *pic,uint8_t *dst,int cap){
    auto &s=*static_cast<Session*>(handle);
    if(!s.raw||s.stopped||!desktop())return -1;
    auto &d=*s.raw;
    const auto result=d.captureFrame(0,true);
    if(result==tv::CaptureResult::Frame)s.captured=true;
    else if(result!=tv::CaptureResult::Timeout)return -1;
    if(!s.captured)return 0;
    const int w=d.width(),h=d.height();
    if(w<2||h<2||w>3840||h>2160||w%2||h%2||cap<w*h*3/2||!desktop())return -1;
    if(auto *data=d.nv12Data()){
        memcpy(dst,data,w*h*3/2);
    }else{
        auto *surface=d.texture();
        if(!surface || !d.device())return -1;
        D3D11_TEXTURE2D_DESC desc{};
        surface->GetDesc(&desc);
        if(desc.Format!=DXGI_FORMAT_NV12||desc.Width!=UINT(w)||desc.Height!=UINT(h))return -1;
        if(!s.staging){
            desc.BindFlags=desc.MiscFlags=0;
            desc.Usage=D3D11_USAGE_STAGING;
            desc.CPUAccessFlags=D3D11_CPU_ACCESS_READ;
            if(FAILED(d.device()->CreateTexture2D(&desc,nullptr,&s.staging)))return -1;
        }
        tv::ComPtr<ID3D11DeviceContext> ctx;
        d.device()->GetImmediateContext(&ctx);
        ctx->CopyResource(s.staging.Get(),surface);
        D3D11_MAPPED_SUBRESOURCE src{};
        if(FAILED(ctx->Map(s.staging.Get(),0,D3D11_MAP_READ,0,&src)))return -1;
        for(int i=0;i<h*3/2;i++)memcpy(dst+i*w,static_cast<const uint8_t*>(src.pData)+i*src.RowPitch,w);
        ctx->Unmap(s.staging.Get(),0);
    }
    *pic={w,h,0};
    return 1;
}
static int encoded(void *handle,uint8_t *dst,int cap,int *key){
    auto &s=*static_cast<Session*>(handle);
    std::lock_guard guard(s.lock);
    if(s.frames.empty())return 0;
    auto &f=s.frames.front();
    if(f.data.size()>size_t(cap))return -1;
    int n=int(f.data.size());
    memcpy(dst,f.data.data(),n);
    *key=f.key;
    s.frames.pop_front();
    return n;
}
static int publish(void *handle,const uint8_t *data,int n,int key,uint32_t ts){
    auto &s=*static_cast<Session*>(handle);
    if(s.viewer||s.stopped||n<1||!desktop())return -1;
    tailrtc_video_frame_t f{};
    f.codec=s.codec;f.data=data;f.len=n;f.is_keyframe=key;f.rtp_timestamp_90khz=ts;
    return tailrtc_send_video_frame_ex(s.rtc,&f);
}
static int poll(void *handle,hp_picture *pic,uint8_t *dst,int cap,int gpu){
    *pic={};
    return static_cast<Session*>(handle)->read(*pic,dst,cap,gpu!=0);
}
static int sendInput(void *handle,const uint8_t *p,int n){
    auto &s=*static_cast<Session*>(handle);
    if(!s.viewer || !s.control || s.stopped || n<=0 || n>512) return -1;
    return tailrtc_send_datachannel_binary(s.rtc,p,n);
}
static void stats(void *handle,hp_stats *out){
    auto &s=*static_cast<Session*>(handle);
    tailrtc_stats_t st{};
    tailrtc_get_stats(s.rtc,&st);
    *out={st.rx_packets,st.rx_bytes,st.rx_lost,st.rx_frames,st.rtt_ms,
          st.connected,st.datachannel_open,s.stopped.load()};
    if(int b=s.bitrate.exchange(0);b>0 && s.video) s.video->setTargetBitrate(std::min(b,s.stats->maxBitrate));
}
static void destroy(void *handle){delete static_cast<Session*>(handle);}
extern "C" __declspec(dllexport) const hp_api *hppet_remote_v3(){
    static const hp_api api={3,create,signalSDP,stream,poll,sendInput,stats,destroy,desktop,capture,encoded,publish};
    return &api;
}
