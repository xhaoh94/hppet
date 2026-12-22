package com.ylk.hppet

/**
 * 0.3 Go 界面通过原生模块调用 [VpnController]；保留服务组件包变更广播里
 * 对 HppetBridge 的调用，Go 界面在回到前台或刷新时重新查询服务状态。
 */
object HppetBridge {
    @JvmStatic
    fun nativeServiceChanged() {}
}
