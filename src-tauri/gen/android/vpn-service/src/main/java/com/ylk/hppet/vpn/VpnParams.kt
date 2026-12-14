package com.ylk.hppet.vpn

import org.json.JSONArray
import org.json.JSONObject

data class VpnParams(
    val instanceName: String,
    val ipv4s: List<String>,
    val ipv6s: List<String>,
    val routes: List<String>,
    val dnsServers: List<String>,
    val mtu: Int,
    val title: String,
    val text: String,
) {
    fun toJson(): JSONObject = JSONObject().apply {
        put("instanceName", instanceName)
        put("ipv4s", JSONArray(ipv4s))
        put("ipv6s", JSONArray(ipv6s))
        put("routes", JSONArray(routes))
        put("dnsServers", JSONArray(dnsServers))
        put("mtu", mtu)
        put("title", title)
        put("text", text)
    }

    companion object {
        fun fromJson(json: JSONObject): VpnParams = VpnParams(
            instanceName = json.optString("instanceName"),
            ipv4s = json.optJSONArray("ipv4s").toStringList(),
            ipv6s = json.optJSONArray("ipv6s").toStringList(),
            routes = json.optJSONArray("routes").toStringList(),
            dnsServers = json.optJSONArray("dnsServers").toStringList(),
            mtu = json.optInt("mtu", 1300),
            title = json.optString("title", "hppet"),
            text = json.optString("text", "组网运行中"),
        )
    }
}

private fun JSONArray?.toStringList(): List<String> {
    if (this == null) return emptyList()
    val out = ArrayList<String>(length())
    for (i in 0 until length()) {
        val value = optString(i, "")
        if (value.isNotBlank()) out.add(value)
    }
    return out
}