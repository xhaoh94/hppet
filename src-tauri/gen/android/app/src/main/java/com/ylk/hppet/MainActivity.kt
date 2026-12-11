package com.ylk.hppet

import android.os.Build
import android.os.Bundle
import android.util.Log
import android.webkit.WebView
import android.window.OnBackInvokedCallback
import android.window.OnBackInvokedDispatcher
import androidx.activity.enableEdgeToEdge

class MainActivity : TauriActivity() {
  private var appWebView: WebView? = null

  // 自己接管返回键，不启用 Tauri 默认的 WebView 历史返回逻辑
  override val handleBackNavigation: Boolean = false

  override fun onCreate(savedInstanceState: Bundle?) {
    enableEdgeToEdge()
    super.onCreate(savedInstanceState)

    // Android 13+ 默认走 OnBackInvokedCallback，不再调用 onBackPressed
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
      onBackInvokedDispatcher.registerOnBackInvokedCallback(
        OnBackInvokedDispatcher.PRIORITY_DEFAULT,
        OnBackInvokedCallback { handleBack() },
      )
    }
  }

  override fun onWebViewCreate(webView: WebView) {
    appWebView = webView
  }

  /**
   * 返回键：先让前端处理（例如关闭配置弹窗），前端没消费时再退到后台。
   */
  @Suppress("DEPRECATION")
  override fun onBackPressed() {
    handleBack()
  }

  private fun handleBack() {
    val webView = appWebView
    if (webView == null) {
      Log.d("hppet-back", "no webview, moving task to back")
      moveTaskToBack(true)
      return
    }
    webView.evaluateJavascript(
      "(window.__hppetHandleBack && window.__hppetHandleBack()) || 'false'",
    ) { result ->
      Log.d("hppet-back", "js result=$result")
      if (result?.contains("true") != true) {
        moveTaskToBack(true)
      }
    }
  }
}