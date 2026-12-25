#include "decoder.h"
#include <codecapi.h>
#include <wmcodecdsp.h>
#include <algorithm>

#define CHECK(expr) do { HRESULT hr_=(expr); if(FAILED(hr_)) return hr_; } while(0)
HRESULT Decoder::setupGPU(){
    CHECK(D3D11CreateDevice(nullptr,D3D_DRIVER_TYPE_HARDWARE,nullptr,
        D3D11_CREATE_DEVICE_VIDEO_SUPPORT|D3D11_CREATE_DEVICE_BGRA_SUPPORT,
        nullptr,0,D3D11_SDK_VERSION,&device,nullptr,&context));
    ComPtr<ID3D10Multithread> threads;
    CHECK(device.As(&threads));
    threads->SetMultithreadProtected(TRUE);
    CHECK(device.As(&video));
    CHECK(context.As(&videoContext));
    UINT token;
    CHECK(MFCreateDXGIDeviceManager(&token,&manager));
    CHECK(manager->ResetDevice(device.Get(),token));
    return mft->ProcessMessage(MFT_MESSAGE_SET_D3D_MANAGER,reinterpret_cast<ULONG_PTR>(manager.Get()));
}

HRESULT Decoder::open(bool gpu){
    CHECK(CoCreateInstance(CLSID_CMSH264DecoderMFT,nullptr,CLSCTX_INPROC_SERVER,IID_PPV_ARGS(&mft)));
    if(gpu) { CHECK(setupGPU()); hardware=true; }
    ComPtr<IMFAttributes> attrs;
    if(SUCCEEDED(mft->GetAttributes(&attrs))) attrs->SetUINT32(MF_LOW_LATENCY,TRUE);
    ComPtr<ICodecAPI> codec;
    if(SUCCEEDED(mft.As(&codec))){
        VARIANT v{}; v.vt=VT_BOOL; v.boolVal=VARIANT_TRUE;
        codec->SetValue(&CODECAPI_AVLowLatencyMode,&v);
    }
    ComPtr<IMFMediaType> t;
    CHECK(MFCreateMediaType(&t));
    CHECK(t->SetGUID(MF_MT_MAJOR_TYPE,MFMediaType_Video));
    CHECK(t->SetGUID(MF_MT_SUBTYPE,MFVideoFormat_H264));
    CHECK(t->SetUINT32(MF_MT_INTERLACE_MODE,MFVideoInterlace_Progressive));
    CHECK(mft->SetInputType(0,t.Get(),0));
    CHECK(chooseType());
    CHECK(mft->ProcessMessage(MFT_MESSAGE_NOTIFY_BEGIN_STREAMING,0));
    return mft->ProcessMessage(MFT_MESSAGE_NOTIFY_START_OF_STREAM,0);
}

HRESULT Decoder::chooseType(){
    for(DWORD i=0;;++i){
        ComPtr<IMFMediaType> t;
        CHECK(mft->GetOutputAvailableType(0,i,&t));
        GUID id;
        if(FAILED(t->GetGUID(MF_MT_SUBTYPE,&id)) || id!=MFVideoFormat_NV12) continue;
        CHECK(mft->SetOutputType(0,t.Get(),0));
        UINT w=0,h=0;
        MFGetAttributeSize(t.Get(),MF_MT_FRAME_SIZE,&w,&h);
        if(w>4096 || h>4096 || (w&1) || (h&1) || (uint64_t)w*h>4096*2304) return MF_E_INVALIDMEDIATYPE;
        if(processor && (width!=w || height!=h)) return MF_E_TRANSFORM_STREAM_CHANGE;
        width=visibleW=w; height=visibleH=h;
        MFVideoArea area{};
        if((SUCCEEDED(t->GetBlob(MF_MT_MINIMUM_DISPLAY_APERTURE,(UINT8*)&area,sizeof area,nullptr)) ||
            SUCCEEDED(t->GetBlob(MF_MT_GEOMETRIC_APERTURE,(UINT8*)&area,sizeof area,nullptr))) &&
            !area.OffsetX.value && !area.OffsetY.value && area.Area.cx>0 && area.Area.cy>0 &&
            (UINT)area.Area.cx<=w && (UINT)area.Area.cy<=h){
            visibleW=area.Area.cx; visibleH=area.Area.cy;
        }
        stride=MFGetAttributeUINT32(t.Get(),MF_MT_DEFAULT_STRIDE,w);
        return S_OK;
    }
}

// NV12 stays on the decoder device. Convert to the shared BGRA format expected by MyGO.
HRESULT Decoder::share(IMFMediaBuffer *b,hp_picture &pic){
    ComPtr<IMFDXGIBuffer> dx;
    CHECK(b->QueryInterface(IID_PPV_ARGS(&dx)));
    ComPtr<ID3D11Texture2D> source;
    UINT slice;
    CHECK(dx->GetResource(IID_PPV_ARGS(&source)));
    CHECK(dx->GetSubresourceIndex(&slice));
    if(!processor){
        D3D11_VIDEO_PROCESSOR_CONTENT_DESC d{};
        d.InputFrameFormat=D3D11_VIDEO_FRAME_FORMAT_PROGRESSIVE;
        d.InputWidth=width; d.InputHeight=height;
        d.OutputWidth=visibleW; d.OutputHeight=visibleH;
        d.InputFrameRate=d.OutputFrameRate={60,1};
        d.Usage=D3D11_VIDEO_USAGE_PLAYBACK_NORMAL;
        CHECK(video->CreateVideoProcessorEnumerator(&d,&choices));
        CHECK(video->CreateVideoProcessor(choices.Get(),0,&processor));
        RECT rect={0,0,(LONG)visibleW,(LONG)visibleH};
        videoContext->VideoProcessorSetStreamSourceRect(processor.Get(),0,TRUE,&rect);
        videoContext->VideoProcessorSetStreamDestRect(processor.Get(),0,TRUE,&rect);
        D3D11_VIDEO_PROCESSOR_COLOR_SPACE cs{}; cs.YCbCr_Matrix=1;
        videoContext->VideoProcessorSetStreamColorSpace(processor.Get(),0,&cs);
        for(auto &t:targets){
            D3D11_TEXTURE2D_DESC td{};
            td.Width=visibleW; td.Height=visibleH; td.MipLevels=td.ArraySize=td.SampleDesc.Count=1;
            td.Format=DXGI_FORMAT_B8G8R8A8_UNORM;
            td.BindFlags=D3D11_BIND_RENDER_TARGET|D3D11_BIND_SHADER_RESOURCE;
            td.MiscFlags=D3D11_RESOURCE_MISC_SHARED_NTHANDLE|D3D11_RESOURCE_MISC_SHARED_KEYEDMUTEX;
            CHECK(device->CreateTexture2D(&td,nullptr,&t.texture));
            CHECK(t.texture.As(&t.mutex));
            ComPtr<IDXGIResource1> res;
            CHECK(t.texture.As(&res));
            CHECK(res->CreateSharedHandle(nullptr,DXGI_SHARED_RESOURCE_READ|DXGI_SHARED_RESOURCE_WRITE,nullptr,&t.handle));
            D3D11_VIDEO_PROCESSOR_OUTPUT_VIEW_DESC od{};
            od.ViewDimension=D3D11_VPOV_DIMENSION_TEXTURE2D;
            CHECK(video->CreateVideoProcessorOutputView(t.texture.Get(),choices.Get(),&od,&t.output));
        }
    }
    auto &t=targets[index++%3];
    D3D11_VIDEO_PROCESSOR_INPUT_VIEW_DESC in{};
    in.ViewDimension=D3D11_VPIV_DIMENSION_TEXTURE2D;
    in.Texture2D.ArraySlice=slice;
    ComPtr<ID3D11VideoProcessorInputView> view;
    CHECK(video->CreateVideoProcessorInputView(source.Get(),choices.Get(),&in,&view));
    D3D11_VIDEO_PROCESSOR_STREAM stream{};
    stream.Enable=TRUE; stream.pInputSurface=view.Get();
    HRESULT lock=t.mutex->AcquireSync(0,2);
    if(lock==WAIT_TIMEOUT) return S_FALSE;
    if(lock!=S_OK) return E_FAIL;
    HRESULT hr=videoContext->VideoProcessorBlt(processor.Get(),t.output.Get(),0,1,&stream);
    context->Flush();
    t.mutex->ReleaseSync(0);
    CHECK(hr);
    pic.texture=(uintptr_t)t.handle;
    return S_OK;
}

HRESULT Decoder::drain(hp_picture &pic,uint8_t *dst,int cap){
    for(int attempts=0;attempts<16;attempts++){
        MFT_OUTPUT_STREAM_INFO info{};
        CHECK(mft->GetOutputStreamInfo(0,&info));
        MFT_OUTPUT_DATA_BUFFER out{};
        ComPtr<IMFSample> sample;
        if(!(info.dwFlags&MFT_OUTPUT_STREAM_PROVIDES_SAMPLES)){
            if(info.cbSize>32*1024*1024) return E_OUTOFMEMORY;
            CHECK(MFCreateSample(&sample));
            ComPtr<IMFMediaBuffer> buf;
            CHECK(MFCreateMemoryBuffer(std::max<DWORD>(info.cbSize,1),&buf));
            CHECK(sample->AddBuffer(buf.Get()));
            out.pSample=sample.Get();
        }
        DWORD flags=0;
        HRESULT hr=mft->ProcessOutput(0,1,&out,&flags);
        if(out.pEvents) out.pEvents->Release();
        if(!sample) sample.Attach(out.pSample);
        if(hr==MF_E_TRANSFORM_NEED_MORE_INPUT) return S_OK;
        if(hr==MF_E_TRANSFORM_STREAM_CHANGE){ CHECK(chooseType()); continue; }
        CHECK(hr);
        if(!sample || !width || !height) return E_FAIL;
        ComPtr<IMFMediaBuffer> buf;
        CHECK(sample->GetBufferByIndex(0,&buf));
        if(hardware){
            hr=share(buf.Get(),pic);
            CHECK(hr);
            if(hr==S_FALSE) continue;
        }else{
            if((uint64_t)width*height*3/2>(uint64_t)cap || stride<width) return E_INVALIDARG;
            ComPtr<IMF2DBuffer> two;
            if(SUCCEEDED(buf.As(&two))){
                CHECK(two->ContiguousCopyTo(dst,cap));
            }else{
                BYTE *data=nullptr; DWORD n=0;
                CHECK(buf->Lock(&data,nullptr,&n));
                if(n<(uint64_t)stride*height*3/2){buf->Unlock();return E_FAIL;}
                for(UINT row=0;row<height*3/2;row++)
                    memcpy(dst+row*width,data+row*stride,width);
                buf->Unlock();
            }
        }
        if(!hardware && (width!=visibleW || height!=visibleH)){
            for(UINT j=0;j<visibleH;j++) memmove(dst+j*visibleW,dst+j*width,visibleW);
            for(UINT j=0;j<(visibleH+1)/2;j++)
                memmove(dst+visibleW*visibleH+j*((visibleW+1)&~1u),dst+width*(height+j),(visibleW+1)&~1u);
        }
        pic.width=visibleW; pic.height=visibleH;
    }
    return E_FAIL;
}

HRESULT Decoder::decode(const uint8_t *data,size_t n,uint32_t ts,hp_picture &pic,uint8_t *dst,int cap){
    ComPtr<IMFSample> sample;
    ComPtr<IMFMediaBuffer> buf;
    CHECK(MFCreateSample(&sample));
    CHECK(MFCreateMemoryBuffer((DWORD)n,&buf));
    BYTE *raw;
    CHECK(buf->Lock(&raw,nullptr,nullptr));
    memcpy(raw,data,n);
    buf->Unlock();
    CHECK(buf->SetCurrentLength((DWORD)n));
    CHECK(sample->AddBuffer(buf.Get()));
    CHECK(sample->SetSampleTime((int64_t)ts*1000/9));
    CHECK(sample->SetSampleDuration(166667));
    HRESULT hr=mft->ProcessInput(0,sample.Get(),0);
    if(hr==MF_E_NOTACCEPTING){
        CHECK(drain(pic,dst,cap));
        hr=mft->ProcessInput(0,sample.Get(),0);
    }
    CHECK(hr);
    return drain(pic,dst,cap);
}
