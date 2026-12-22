package com.ylk.hppet.vpn;

import android.os.ParcelFileDescriptor;
import com.ylk.hppet.vpn.IVpnEventCallback;

interface IVpnService {
    String start(String argsJson, boolean followAppExit);
    void stop();
    String status();
    String networkInfo();
    void setFollowAppExit(boolean followAppExit);
    String installKernel(in ParcelFileDescriptor fd, String version);
    void shutdown();
    void setAutoRecover(boolean enabled);
    void setEventCallback(IVpnEventCallback cb);
}
