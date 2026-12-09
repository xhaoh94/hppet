package com.ylk.hppet.updater

import android.app.Activity
import android.app.DownloadManager
import android.content.Context
import android.content.Intent
import android.content.SharedPreferences
import android.database.Cursor
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.Settings
import androidx.activity.result.ActivityResult
import androidx.core.content.FileProvider
import app.tauri.annotation.ActivityCallback
import app.tauri.annotation.Command
import app.tauri.annotation.InvokeArg
import app.tauri.annotation.TauriPlugin
import app.tauri.plugin.Invoke
import app.tauri.plugin.JSObject
import app.tauri.plugin.Plugin
import java.io.BufferedInputStream
import java.io.BufferedOutputStream
import java.io.File
import java.io.FileInputStream
import java.io.FileOutputStream
import java.io.InputStream
import java.net.URL
import java.nio.charset.StandardCharsets
import java.security.MessageDigest
import java.util.Locale
import java.util.concurrent.ExecutorService
import java.util.concurrent.Executors

@InvokeArg
class StartDownloadArgs {
    lateinit var url: String
    lateinit var sha256: String
}

@InvokeArg
class StatusArgs {
    lateinit var sha256: String
}

@TauriPlugin
class HppetUpdaterPlugin(private val activity: Activity) : Plugin(activity) {
    companion object {
        private const val TAG = "hppet-updater"
        private const val MAX_APK_BYTES = 220L * 1024L * 1024L
        private const val NO_DOWNLOAD = -1L
        private const val UPDATE_FILE_NAME = "hppet-update.apk"
        private const val PREFERENCES_NAME = "hppet-android-updater"
        private const val KEY_DOWNLOAD_ID = "downloadId"
        private const val KEY_DOWNLOAD_SHA = "downloadSha"
        private const val KEY_COMPLETED_SHA = "completedSha"
        private val ALLOWED_HOSTS: Set<String> = setOf(
            "github.com",
            "objects.githubusercontent.com",
            "release-assets.githubusercontent.com",
        )
        private val EXECUTOR: ExecutorService = Executors.newSingleThreadExecutor()
    }

    @Command
    fun startDownload(invoke: Invoke) {
        val args = invoke.parseArgs(StartDownloadArgs::class.java)
        val downloadUrl = args.url.trim()
        val expectedSha = normalizeSha256(args.sha256)
        if (!isAllowedUrl(downloadUrl) || expectedSha == null) {
            invoke.reject("更新地址或校验信息无效")
            return
        }

        EXECUTOR.execute {
            try {
                val current = readUpdateStatus(expectedSha)
                if (current.optString("status") == "downloading" ||
                    current.optString("status") == "downloaded"
                ) {
                    invoke.resolve(current)
                    return@execute
                }
                invoke.resolve(enqueueDownload(downloadUrl, expectedSha))
            } catch (error: Exception) {
                invoke.reject("安装包下载失败：${error.message ?: "未知错误"}")
            }
        }
    }

    @Command
    fun getUpdateStatus(invoke: Invoke) {
        val args = invoke.parseArgs(StatusArgs::class.java)
        val expectedSha = normalizeSha256(args.sha256)
        if (expectedSha == null) {
            invoke.reject("校验信息无效")
            return
        }
        EXECUTOR.execute {
            try {
                invoke.resolve(readUpdateStatus(expectedSha))
            } catch (error: Exception) {
                invoke.reject("无法读取下载状态：${error.message ?: "未知错误"}")
            }
        }
    }

    @Command
    fun requestInstallPermission(invoke: Invoke) {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O || canInstallPackages()) {
            invoke.resolve(permissionResult(false))
            return
        }
        val intent = Intent(
            Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
            Uri.parse("package:${activity.packageName}")
        )
        startActivityForResult(invoke, intent, "installPermissionResult")
    }

    @ActivityCallback
    fun installPermissionResult(invoke: Invoke, result: ActivityResult) {
        invoke.resolve(permissionResult(true))
    }

    @Command
    fun installDownloaded(invoke: Invoke) {
        val args = invoke.parseArgs(StatusArgs::class.java)
        val expectedSha = normalizeSha256(args.sha256)
        if (expectedSha == null) {
            invoke.reject("校验信息无效")
            return
        }
        val target = getUpdateFile()
        if (!target.isFile) {
            invoke.reject("安装包已失效，请重新下载")
            return
        }
        EXECUTOR.execute {
            try {
                verifySha256(target, expectedSha)
                activity.runOnUiThread {
                    if (!canInstallPackages()) {
                        val result = JSObject()
                        result.put("status", "permission-required")
                        invoke.resolve(result)
                        return@runOnUiThread
                    }
                    try {
                        val uri = FileProvider.getUriForFile(
                            activity,
                            "${activity.packageName}.fileprovider",
                            target
                        )
                        val intent = Intent(Intent.ACTION_VIEW)
                        intent.setDataAndType(uri, "application/vnd.android.package-archive")
                        intent.addFlags(
                            Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK
                        )
                        activity.startActivity(intent)
                        val result = JSObject()
                        result.put("status", "install-started")
                        invoke.resolve(result)
                    } catch (error: Exception) {
                        invoke.reject("无法打开系统安装器：${error.message ?: "未知错误"}")
                    }
                }
            } catch (error: ChecksumException) {
                deleteQuietly(target)
                preferences().edit().remove(KEY_COMPLETED_SHA).apply()
                invoke.reject("安装包校验失败，请重新下载")
            } catch (error: Exception) {
                invoke.reject("无法打开系统安装器：${error.message ?: "未知错误"}")
            }
        }
    }

    private fun enqueueDownload(source: String, expectedSha: String): JSObject {
        clearActiveDownload(true)
        deleteQuietly(getUpdateFile())
        preferences().edit().remove(KEY_COMPLETED_SHA).apply()

        val request = DownloadManager.Request(Uri.parse(source))
        request.setTitle("hppet 更新")
        request.setDescription("正在下载安装包")
        request.setMimeType("application/vnd.android.package-archive")
        request.setAllowedOverMetered(true)
        request.setAllowedOverRoaming(true)
        // 由系统 DownloadManager 在后台继续下载，完成时留在通知栏。
        request.setNotificationVisibility(
            DownloadManager.Request.VISIBILITY_VISIBLE_NOTIFY_COMPLETED
        )
        request.setDestinationInExternalFilesDir(
            activity,
            Environment.DIRECTORY_DOWNLOADS,
            UPDATE_FILE_NAME
        )

        val downloadId = downloadManager().enqueue(request)
        preferences().edit()
            .putLong(KEY_DOWNLOAD_ID, downloadId)
            .putString(KEY_DOWNLOAD_SHA, expectedSha)
            .apply()
        return statusResult("downloading", 0, 0, -1, null)
    }

    private fun readUpdateStatus(expectedSha: String): JSObject {
        val completed = getUpdateFile()
        val completedSha = preferences().getString(KEY_COMPLETED_SHA, "")
        if (completed.isFile && expectedSha == completedSha) {
            return statusResult("downloaded", 100, completed.length(), completed.length(), null)
        }
        if (completed.exists()) {
            deleteQuietly(completed)
            preferences().edit().remove(KEY_COMPLETED_SHA).apply()
        }

        val state = preferences()
        val downloadId = state.getLong(KEY_DOWNLOAD_ID, NO_DOWNLOAD)
        val downloadSha = state.getString(KEY_DOWNLOAD_SHA, "")
        if (downloadId == NO_DOWNLOAD || expectedSha != downloadSha) {
            if (downloadId != NO_DOWNLOAD) clearActiveDownload(true)
            return statusResult("idle", -1, 0, -1, null)
        }

        val query = DownloadManager.Query().setFilterById(downloadId)
        downloadManager().query(query)?.use { cursor ->
            if (!cursor.moveToFirst()) {
                clearActiveDownload(true)
                return statusResult("idle", -1, 0, -1, null)
            }
            val status = cursor.getInt(
                cursor.getColumnIndexOrThrow(DownloadManager.COLUMN_STATUS)
            )
            val downloaded = cursor.getLong(
                cursor.getColumnIndexOrThrow(DownloadManager.COLUMN_BYTES_DOWNLOADED_SO_FAR)
            )
            val total = cursor.getLong(
                cursor.getColumnIndexOrThrow(DownloadManager.COLUMN_TOTAL_SIZE_BYTES)
            )
            val progress = if (total > 0) {
                Math.min(100, (downloaded * 100 / total).toInt())
            } else {
                -1
            }

            if (total > MAX_APK_BYTES || downloaded > MAX_APK_BYTES) {
                clearActiveDownload(true)
                return statusResult("failed", progress, downloaded, total, "DOWNLOAD_TOO_LARGE")
            }
            if (status == DownloadManager.STATUS_PENDING ||
                status == DownloadManager.STATUS_RUNNING ||
                status == DownloadManager.STATUS_PAUSED
            ) {
                return statusResult("downloading", progress, downloaded, total, null)
            }
            if (status == DownloadManager.STATUS_SUCCESSFUL) {
                return finishCompletedDownload(downloadId, expectedSha, downloaded, total)
            }

            clearActiveDownload(true)
            return statusResult("failed", progress, downloaded, total, "DOWNLOAD_FAILED")
        }

        clearActiveDownload(true)
        return statusResult("failed", -1, 0, -1, "DOWNLOAD_FAILED")
    }

    private fun finishCompletedDownload(
        downloadId: Long,
        expectedSha: String,
        downloaded: Long,
        total: Long,
    ): JSObject {
        val temporary = getDownloadManagerFile()
        if (!temporary.isFile) {
            clearActiveDownload(true)
            return statusResult("failed", -1, downloaded, total, "INSTALL_FILE_MISSING")
        }
        if (temporary.length() > MAX_APK_BYTES) {
            clearActiveDownload(true)
            return statusResult("failed", 100, temporary.length(), total, "DOWNLOAD_TOO_LARGE")
        }
        try {
            verifySha256(temporary, expectedSha)
        } catch (error: ChecksumException) {
            clearActiveDownload(true)
            return statusResult("failed", 100, temporary.length(), total, "CHECKSUM_MISMATCH")
        }

        val target = getUpdateFile()
        if (!target.parentFile.exists() && !target.parentFile.mkdirs()) {
            throw IllegalStateException("无法创建更新缓存目录")
        }
        copyFile(temporary, target)
        preferences().edit().putString(KEY_COMPLETED_SHA, expectedSha).apply()
        downloadManager().remove(downloadId)
        clearActiveState()
        deleteQuietly(temporary)
        return statusResult("downloaded", 100, target.length(), target.length(), null)
    }

    private fun permissionResult(opened: Boolean): JSObject {
        val result = JSObject()
        result.put("opened", opened)
        result.put("granted", canInstallPackages())
        return result
    }

    private fun statusResult(
        status: String,
        progress: Int,
        downloaded: Long,
        total: Long,
        errorCode: String?,
    ): JSObject {
        val result = JSObject()
        result.put("status", status)
        result.put("progress", progress)
        result.put("downloadedBytes", downloaded)
        result.put("totalBytes", total)
        if (errorCode != null) result.put("errorCode", errorCode)
        return result
    }

    private fun downloadManager(): DownloadManager =
        activity.getSystemService(Context.DOWNLOAD_SERVICE) as DownloadManager

    private fun preferences(): SharedPreferences =
        activity.getSharedPreferences(PREFERENCES_NAME, Context.MODE_PRIVATE)

    private fun clearActiveDownload(deleteFile: Boolean) {
        val downloadId = preferences().getLong(KEY_DOWNLOAD_ID, NO_DOWNLOAD)
        if (downloadId != NO_DOWNLOAD) downloadManager().remove(downloadId)
        clearActiveState()
        if (deleteFile) deleteQuietly(getDownloadManagerFile())
    }

    private fun clearActiveState() {
        preferences().edit().remove(KEY_DOWNLOAD_ID).remove(KEY_DOWNLOAD_SHA).apply()
    }

    private fun verifySha256(file: File, expected: String) {
        val digest = MessageDigest.getInstance("SHA-256")
        BufferedInputStream(FileInputStream(file)).use { input ->
            val buffer = ByteArray(64 * 1024)
            var count = input.read(buffer)
            while (count != -1) {
                digest.update(buffer, 0, count)
                count = input.read(buffer)
            }
        }
        val actual = digest.digest().joinToString("") {
            String.format(Locale.ROOT, "%02x", it)
        }
        if (!MessageDigest.isEqual(
                actual.toByteArray(StandardCharsets.US_ASCII),
                expected.toByteArray(StandardCharsets.US_ASCII)
            )
        ) {
            throw ChecksumException()
        }
    }

    private fun canInstallPackages(): Boolean =
        Build.VERSION.SDK_INT < Build.VERSION_CODES.O ||
            activity.packageManager.canRequestPackageInstalls()

    private fun getUpdateFile(): File =
        File(File(activity.cacheDir, "updates"), UPDATE_FILE_NAME)

    private fun getDownloadManagerFile(): File {
        val downloads = activity.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS)
            ?: throw IllegalStateException("外部下载目录不可用")
        return File(downloads, UPDATE_FILE_NAME)
    }

    private fun normalizeSha256(value: String?): String? {
        val normalized = value?.trim()?.lowercase(Locale.ROOT) ?: ""
        return if (normalized.matches(Regex("^[a-f0-9]{64}$"))) normalized else null
    }

    private fun isAllowedUrl(value: String): Boolean {
        return try {
            val url = URL(value)
            "https".equals(url.protocol, ignoreCase = true) &&
                ALLOWED_HOSTS.contains(url.host.lowercase(Locale.ROOT))
        } catch (ignored: Exception) {
            false
        }
    }

    private fun copyFile(source: File, target: File) {
        BufferedInputStream(FileInputStream(source)).use { input ->
            BufferedOutputStream(FileOutputStream(target)).use { output ->
                val buffer = ByteArray(64 * 1024)
                var count = input.read(buffer)
                while (count != -1) {
                    output.write(buffer, 0, count)
                    count = input.read(buffer)
                }
            }
        }
    }

    private fun deleteQuietly(file: File?) {
        if (file != null && file.exists()) file.delete()
    }

    private class ChecksumException : Exception()
}