// hppet only uses in-process capture. No TailRemote service or tray IPC.
#include "WgcTrayBridge.h"

namespace tv {
struct WgcBridgeClient::State {};
WgcBridgeClient::~WgcBridgeClient() = default;
uint32_t WgcBridgeClient::probeServerPid() { return 0; }
std::unique_ptr<WgcBridgeClient> WgcBridgeClient::connect(
    ID3D11Device*, LUID, const std::wstring&, UINT, UINT, bool, bool,
    BridgeConnectStatus* status) {
    if (status) *status = BridgeConnectStatus::Unsupported;
    return nullptr;
}
BridgeResult WgcBridgeClient::read(unsigned, bool, const std::function<bool(ID3D11Texture2D*)>&) {
    return BridgeResult::Disconnected;
}
}
