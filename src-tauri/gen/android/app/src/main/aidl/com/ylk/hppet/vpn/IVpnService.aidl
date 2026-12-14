package com.ylk.hppet.vpn;

interface IVpnService {
    String start(String argsJson, boolean followAppExit);
    void stop();
    String status();
    String networkInfo();
    void setFollowAppExit(boolean followAppExit);
}