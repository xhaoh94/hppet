#include "decoder.h"
#include <cstdio>
#include <fstream>
#include <vector>
int main(int argc,char **argv){
    if(argc<2 || FAILED(CoInitializeEx(nullptr,COINIT_MULTITHREADED)) || FAILED(MFStartup(MF_VERSION))) return 1;
    std::ifstream f(argv[1],std::ios::binary);
    std::vector<uint8_t> bytes((std::istreambuf_iterator<char>(f)),{}),dst(1920*1080*3/2);
    if(bytes.empty()) return 2;
    for(int gpu=0;gpu<2;gpu++){
        Decoder dec;
        auto hr=dec.open(gpu);
        hp_picture pic{};
        int count=0;
        for(int i=0;i<12 && SUCCEEDED(hr);i++){
            pic={};
            hr=dec.decode(bytes.data(),bytes.size(),i*1500,pic,dst.data(),(int)dst.size());
            if(pic.width && pic.height && !!pic.texture==!!gpu) count++;
        }
        printf("GPU=%d %dx%d %d frames HRESULT=%lx\n",gpu,pic.width,pic.height,count,hr);
        if(!gpu && (!count || FAILED(hr) || pic.width!=640 || pic.height!=360)) return 3;
    }
    MFShutdown(); CoUninitialize();
}
