package hppet.modules.androidbridge

import android.content.Context
import android.content.pm.ActivityInfo
import android.media.Image
import android.media.MediaCodec
import android.media.MediaCodecInfo
import android.media.MediaCodecList
import android.media.MediaFormat
import android.net.ConnectivityManager
import android.net.NetworkCapabilities
import android.os.Build
import android.view.WindowManager
import androidx.activity.ComponentActivity
import androidx.activity.result.ActivityResultLauncher
import androidx.activity.result.contract.ActivityResultContracts
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import dev.mygo.Native
import dev.mygo.NativeBuffer
import org.json.JSONArray
import org.json.JSONObject
import java.io.File
import java.net.Inet4Address
import java.nio.ByteBuffer

fun makeRemote(): Remote = PhoneRemote()

private class PhoneRemote : Remote {
    override fun receiverPath(): String =
        File(Native.context.applicationInfo.nativeLibraryDir, "libhppetremote.so").absolutePath

    // Android limits access to route netlink. Use the system's per-network
    // link addresses and never mistake the EasyTier VPN for a physical LAN.
    @Suppress("DEPRECATION")
    override fun localNetworks(): String {
        val cm = Native.context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
        val result = JSONArray()
        for (network in cm.allNetworks) {
            val caps = cm.getNetworkCapabilities(network) ?: continue
            if (caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN) ||
                !(caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) ||
                    caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET))) continue
            val props = cm.getLinkProperties(network) ?: continue
            val name = props.interfaceName ?: continue
            for (addr in props.linkAddresses) {
                if (addr.address !is Inet4Address || !addr.address.isSiteLocalAddress) continue
                result.put(JSONObject().put("Name", name).put("Index", network.networkHandle ushr 32)
                    .put("Prefix", "${addr.address.hostAddress}/${addr.prefixLength}"))
            }
        }
        return result.toString()
    }

    override fun keepScreen(on: Boolean) {
        Native.onMain {
            val win = Native.activity?.window ?: return@onMain
            val bars = WindowCompat.getInsetsController(win, win.decorView)
            if (on) {
                win.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
                bars.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
                bars.hide(WindowInsetsCompat.Type.systemBars())
            } else {
                win.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
                bars.show(WindowInsetsCompat.Type.systemBars())
            }
        }
    }

    override fun setOrientation(mode: String) {
        Native.onMain {
            val activity = Native.activity ?: return@onMain
            activity.requestedOrientation = when (mode.lowercase()) {
                "portrait" -> ActivityInfo.SCREEN_ORIENTATION_PORTRAIT
                "landscape" -> ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE
                else -> ActivityInfo.SCREEN_ORIENTATION_FULL_SENSOR
            }
        }
    }

    override fun exportSource() {
        Native.onMain {
            val a = Native.activity as ComponentActivity
            val name = "hppet-remote-android-source.zip"
            lateinit var picker: ActivityResultLauncher<String>
            picker = a.activityResultRegistry.register("remote-source", ActivityResultContracts.CreateDocument("application/zip")) { uri ->
                picker.unregister()
                if (uri != null) kotlin.concurrent.thread {
                    val success = runCatching {
                        a.assets.open(name).use { src ->
                            checkNotNull(a.contentResolver.openOutputStream(uri)).use { src.copyTo(it) }
                        }
                    }.isSuccess
                    Native.onMain {
                        android.widget.Toast.makeText(a, if (success) "已保存远程组件源码" else "无法保存源码", android.widget.Toast.LENGTH_SHORT).show()
                    }
                }
            }
            picker.launch(name)
        }
    }

    override fun openVideo(width: Long, height: Long, codec: Long): VideoDecoder {
        val mime = when (codec) {
            0L -> MediaFormat.MIMETYPE_VIDEO_AVC
            1L -> MediaFormat.MIMETYPE_VIDEO_HEVC
            2L -> "video/av01"
            else -> error("不支持的视频编码")
        }
        return RemoteVideoDecoder(width.toInt(), height.toInt(), mime)
    }
}

// The video surface is a MyGO Bitmap. MediaCodec supplies YUV_420_888 planes
// with device-specific strides. The output buffer is borrowed for one call.
private class RemoteVideoDecoder(private val width: Int, private val height: Int, private val mime: String) : VideoDecoder {
    private var codec: MediaCodec? = null
    // 在会话发出 offer 前完成 codec 配置，使 Go 侧能够在不支持时自动降级。
    init { start() }
    private val info = MediaCodec.BufferInfo()
    private var waiting = true
    private var lastTime = 0L
    private val u = ByteArray(4096)
    private val v = ByteArray(4096)
    private val row = ByteArray(4096)

    private fun format(color: Int?): MediaFormat {
        val result = MediaFormat.createVideoFormat(mime, width, height)
        // Do not request a vendor-specific low-latency mode here. Some emulator
        // codecs reject the otherwise valid format when that key is present.
        if (color != null) result.setInteger(MediaFormat.KEY_COLOR_FORMAT, color)
        result.setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, (width * height).coerceIn(2 * 1024 * 1024, 8 * 1024 * 1024))
        return result
    }

    private fun software(info: MediaCodecInfo): Boolean {
        val name = info.name.lowercase()
        return name.startsWith("c2.android.") || name.startsWith("omx.google.") || name.contains("software")
    }

    private fun decoderInfos(): List<MediaCodecInfo> {
        val infos = MediaCodecList(MediaCodecList.ALL_CODECS).codecInfos.filter { info ->
            !info.isEncoder && info.supportedTypes.any { it.equals(mime, ignoreCase = true) }
        }
        return infos.sortedWith(compareByDescending<MediaCodecInfo> { software(it) }.thenBy { it.name })
    }

    private fun colorCandidates(info: MediaCodecInfo): List<Int?> {
        val colors = runCatching { info.getCapabilitiesForType(mime).colorFormats.toList() }.getOrDefault(emptyList())
        val preferred = listOf(
            MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Flexible,
            MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420Planar,
            MediaCodecInfo.CodecCapabilities.COLOR_FormatYUV420SemiPlanar,
        )
        return buildList {
            // Let the codec choose first. This is the most compatible path for
            // C2 and older OMX codecs, and getOutputImage handles its YUV mode.
            add(null)
            for (color in preferred) if (colors.contains(color)) add(color)
        }.distinct()
    }

    private fun start(): MediaCodec {
        var failure: Throwable? = null
        for (info in decoderInfos()) {
            for (color in colorCandidates(info)) {
                val c = try {
                    MediaCodec.createByCodecName(info.name)
                } catch (e: Throwable) {
                    failure = e
                    continue
                }
                try {
                    c.configure(format(color), null, null, 0)
                    c.start()
                    codec = c
                    return c
                } catch (e: Throwable) {
                    failure = e
                    runCatching { c.release() }
                }
            }
        }
        throw failure ?: IllegalStateException("设备没有可用的 $mime 解码器")
    }

    override fun decode(packet: ByteArray, key: Boolean, target: NativeBuffer): Long {
        if (waiting && !key) return 0
        val c = codec ?: start()
        if (packet.isNotEmpty()) {
            val id = c.dequeueInputBuffer(8000)
            if (id < 0) {
                c.flush()
                waiting = true
                return -1
            }
            val buffer = checkNotNull(c.getInputBuffer(id))
            buffer.clear()
            check(packet.size <= buffer.remaining()) { "视频帧超出设备解码上限" }
            buffer.put(packet)
            lastTime = maxOf(lastTime + 1, System.nanoTime() / 1000)
            c.queueInputBuffer(id, 0, packet.size, lastTime, if (key) MediaCodec.BUFFER_FLAG_KEY_FRAME else 0)
            waiting = false
        }
        repeat(4) {
            val id = c.dequeueOutputBuffer(info, 0)
            if (id == MediaCodec.INFO_TRY_AGAIN_LATER) return 0
            if (id >= 0) {
                try {
                    if (info.size > 0) {
                        checkNotNull(c.getOutputImage(id)) { "设备未提供解码图像" }.use {
                            return copy(it, target.bytes)
                        }
                    }
                } finally {
                    c.releaseOutputBuffer(id, false)
                }
            }
        }
        return 0
    }

    private fun copy(image: Image, dst: ByteBuffer): Long {
        val crop = image.cropRect
        val w = crop.width()
        val h = crop.height()
        check(w in 2..3840 && h in 2..2160 && w % 2 == 0 && h % 2 == 0)
        check(w * h * 3 / 2 <= dst.capacity()) { "实际画面超过解码缓冲区" }
        val (y, cb, cr) = image.planes
        check(y.pixelStride == 1 && cb.pixelStride in 1..2 && cr.pixelStride in 1..2)
        dst.clear()
        val src = y.buffer
        val base = src.position() + crop.top * y.rowStride + crop.left
        if (w == y.rowStride) {
            src.limit(base + w * h).position(base)
            dst.put(src)
        } else {
            for (j in 0 until h) {
                val off = base + j * y.rowStride
                src.limit(off + w).position(off)
                dst.put(src)
            }
        }
        val ub = cb.buffer
        val vb = cr.buffer
        val us = cb.pixelStride
        val vs = cr.pixelStride
        val u0 = ub.position() + crop.top / 2 * cb.rowStride + crop.left / 2 * us
        val v0 = vb.position() + crop.top / 2 * cr.rowStride + crop.left / 2 * vs
        for (j in 0 until h / 2) {
            ub.position(u0 + j * cb.rowStride)
            vb.position(v0 + j * cr.rowStride)
            ub.get(u, 0, (w / 2 - 1) * us + 1)
            vb.get(v, 0, (w / 2 - 1) * vs + 1)
            for (i in 0 until w / 2) {
                row[2 * i] = u[us * i]
                row[2 * i + 1] = v[vs * i]
            }
            dst.put(row, 0, w)
        }
        return (w.toLong() shl 16) or h.toLong()
    }

    override fun close() {
        codec?.release()
        codec = null
    }
}
