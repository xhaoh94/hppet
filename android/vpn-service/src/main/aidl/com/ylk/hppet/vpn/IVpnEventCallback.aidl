package com.ylk.hppet.vpn;

// VPN 服务组件推送给主包的事件通道。eventJson 结构：
// {"type":"peer_added|...","running":true,"ipv4":"...","instanceName":"...","error":""}
oneway interface IVpnEventCallback {
    void onEvent(String eventJson);
}
