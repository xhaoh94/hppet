#pragma once
#include <windows.h>
#include <mfapi.h>
#include <mfidl.h>
#include <mferror.h>
#include <wrl/client.h>
#include <d3d11.h>
#include <dxgi1_2.h>
#include "remote.h"

using Microsoft::WRL::ComPtr;
class Decoder {
    ComPtr<IMFTransform> mft;
    ComPtr<ID3D11Device> device;
    ComPtr<ID3D11DeviceContext> context;
    ComPtr<IMFDXGIDeviceManager> manager;
    ComPtr<ID3D11VideoDevice> video;
    ComPtr<ID3D11VideoContext> videoContext;
    ComPtr<ID3D11VideoProcessorEnumerator> choices;
    ComPtr<ID3D11VideoProcessor> processor;
    struct Target {
        ComPtr<ID3D11Texture2D> texture;
        ComPtr<IDXGIKeyedMutex> mutex;
        ComPtr<ID3D11VideoProcessorOutputView> output;
        HANDLE handle{};
        ~Target(){ if(handle) CloseHandle(handle); }
    } targets[3];
    UINT width{},height{},visibleW{},visibleH{},index{},stride{};
    bool hardware=false;
    HRESULT setupGPU();
    HRESULT chooseType();
    HRESULT share(IMFMediaBuffer *b, hp_picture &pic);
    HRESULT drain(hp_picture &pic, uint8_t *dst, int cap);
public:
    HRESULT open(bool gpu);
    HRESULT decode(const uint8_t *, size_t, uint32_t, hp_picture &, uint8_t *, int);
};
