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

    override fun openVideo(width: Long, height: Long, fps: Long, codec: Long): VideoDecoder {
        val mime = when (codec) {
            0L -> MediaFormat.MIMETYPE_VIDEO_AVC
            1L -> MediaFormat.MIMETYPE_VIDEO_HEVC
            2L -> "video/av01"
            else -> error("不支持的视频编码")
        }
        return RemoteVideoDecoder(width.toInt(), height.toInt(), fps.toInt(), mime)
    }
}

// The video surface is a MyGO Bitmap. MediaCodec supplies YUV_420_888 planes
// with device-specific strides. The output buffer is borrowed for one call.
private class RemoteVideoDecoder(private val width: Int, private val height: Int, private val fps: Int, private val mime: String) : VideoDecoder {
    private data class Candidate(val info: MediaCodecInfo, val color: Int?, val hardware: Boolean) {
        val key: String get() = "${info.name}@${color ?: -1}"
    }

    private val candidates: List<Candidate> = buildList {
        val all = MediaCodecList(MediaCodecList.ALL_CODECS).codecInfos.filter { info ->
            !info.isEncoder && info.supportedTypes.any { it.equals(mime, ignoreCase = true) }
        }
        val infos = all.filter { supports(it) }.ifEmpty { all }
        // Hardware codecs must come first. The old ordering preferred c2.android
        // and omx.google software codecs, which capped 1080p decoding near 10 FPS.
        for (info in infos.sortedWith(
            compareByDescending<MediaCodecInfo> { hardware(it) }
                .thenBy { software(it) }
                .thenBy { it.name }
        )) {
            for (color in colorCandidates(info)) add(Candidate(info, color, hardware(info)))
        }
    }
    private val failed = HashSet<String>()
    private var codec: MediaCodec? = null
    private var current: Candidate? = null
    private var lastFailure: Throwable? = null
    private val info = MediaCodec.BufferInfo()
    private var waiting = true
    private var lastTime = 0L
    private val u = ByteArray(4096)
    private val v = ByteArray(4096)
    private val row = ByteArray(4096)

    // 在会话发出 offer 前完成 codec 配置，使 Go 侧能够在不支持时自动降级。
    init {
        if (openNext() == null) {
            throw lastFailure ?: IllegalStateException("设备没有可用的 $mime 解码器")
        }
    }

    private fun format(color: Int?): MediaFormat {
        val result = MediaFormat.createVideoFormat(mime, width, height)
        // Do not request a vendor-specific low-latency mode here. Some emulator
        // codecs reject the otherwise valid format when that key is present.
        if (color != null) result.setInteger(MediaFormat.KEY_COLOR_FORMAT, color)
        if (fps > 0) result.setInteger(MediaFormat.KEY_FRAME_RATE, fps)
        result.setInteger(MediaFormat.KEY_MAX_INPUT_SIZE, (width * height).coerceIn(2 * 1024 * 1024, 8 * 1024 * 1024))
        return result
    }

    private fun supports(info: MediaCodecInfo): Boolean {
        val caps = runCatching { info.getCapabilitiesForType(mime).videoCapabilities }.getOrNull() ?: return true
        if (!runCatching { caps.isSizeSupported(width, height) }.getOrDefault(true)) return false
        if (fps > 0) {
            val rates = runCatching { caps.getSupportedFrameRatesFor(width, height) }.getOrNull()
            if (rates != null && rates.upper > 0.0 && rates.upper + 0.5 < fps.toDouble()) return false
        }
        return true
    }

    private fun software(info: MediaCodecInfo): Boolean {
        val name = info.name.lowercase()
        return name.startsWith("c2.android.") || name.startsWith("omx.google.") || name.contains("software")
    }

    private fun hardware(info: MediaCodecInfo): Boolean {
        if (Build.VERSION.SDK_INT >= 29) return info.isHardwareAccelerated
        return !software(info) && !info.name.lowercase().contains("ffmpeg")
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

    private fun openNext(): MediaCodec? {
        for (candidate in candidates) {
            if (!failed.add(candidate.key)) continue
            val c = try {
                MediaCodec.createByCodecName(candidate.info.name)
            } catch (e: Throwable) {
                lastFailure = e
                continue
            }
            try {
                c.configure(format(candidate.color), null, null, 0)
                c.start()
                codec = c
                current = candidate
                waiting = true
                return c
            } catch (e: Throwable) {
                lastFailure = e
                runCatching { c.release() }
            }
        }
        return null
    }

    private fun closeCodec() {
        runCatching { codec?.release() }
        codec = null
        current = null
    }

    private fun recover(cause: Throwable, packet: ByteArray, key: Boolean, target: NativeBuffer): Long {
        // Mark the failing candidate as failed (openNext already recorded it
        // before configuration); open the next hardware/software candidate.
        lastFailure = cause
        closeCodec()
        if (openNext() == null) throw cause
        return if (packet.isNotEmpty()) decode(packet, key, target) else if (key) 0 else -1
    }

    override fun decode(packet: ByteArray, key: Boolean, target: NativeBuffer): Long {
        if (waiting && !key) return -1
        var c = codec ?: openNext()
        if (c == null) throw lastFailure ?: IllegalStateException("设备没有可用的 $mime 解码器")
        try {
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
            repeat(6) {
                val id = c.dequeueOutputBuffer(info, 0)
                if (id == MediaCodec.INFO_TRY_AGAIN_LATER) return 0
                if (id >= 0) {
                    try {
                        if (info.size > 0) {
                            val image = c.getOutputImage(id)
                            checkNotNull(image) { "设备未提供解码图像" }
                            image.use {
                                return copy(it, target.bytes)
                            }
                        }
                    } finally {
                        c.releaseOutputBuffer(id, false)
                    }
                }
            }
            return 0
        } catch (e: Throwable) {
            // A hardware decoder can be advertised but fail while decoding the
            // first frame. Close it and continue down the candidate list (ending
            // with software codecs). A keyframe can be queued on the replacement
            // immediately; otherwise return -1 so the caller requests one.
            if (current?.key != null && candidates.any { !failed.contains(it.key) }) {
                return recover(e, packet, key, target)
            }
            throw e
        }
    }

    override fun name(): String {
        val candidate = current ?: return "—"
        return if (candidate.hardware) "硬解" else "软解"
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
        val rows = h / 2
        if (us == 2 && vs == 2 && cb.rowStride == cr.rowStride) {
            // NV12/NV21 semi-planar: interleaved UV can be copied directly into
            // the destination. Fall back to a row buffer only when the Cb
            // plane's limit excludes the trailing V byte of the final row.
            val stride = cb.rowStride
            val enough = u0.toLong() + (rows - 1).toLong() * stride + w <= ub.limit()
            if (enough) {
                for (j in 0 until rows) {
                    val off = u0 + j * stride
                    ub.position(off)
                    ub.limit(off + w)
                    dst.put(ub)
                }
            } else {
                for (j in 0 until rows) {
                    val off = u0 + j * stride
                    val vf = v0 + j * stride
                    val available = ub.limit() - off
                    if (available >= w) {
                        ub.position(off)
                        ub.limit(off + w)
                        dst.put(ub)
                    } else {
                        // Cb buffer may exclude the final Cr byte; read U and V
                        // planes sample by sample for this row.
                        for (i in 0 until w / 2) {
                            row[2 * i] = ub.get(off + i * us)
                            row[2 * i + 1] = vb.get(vf + i * vs)
                        }
                        dst.put(row, 0, w)
                    }
                }
            }
            return (w.toLong() shl 16) or h.toLong()
        }
        for (j in 0 until rows) {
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
        closeCodec()
    }
}
