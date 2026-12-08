fn main() {
    // release 构建时嵌入 requireAdministrator 清单，双击即请求管理员权限；
    // debug 开发模式保持普通权限，避免每次 tauri dev 都弹 UAC。
    if std::env::var("PROFILE").as_deref() == Ok("release") {
        let windows =
            tauri_build::WindowsAttributes::new().app_manifest(include_str!("app.manifest"));
        let attrs = tauri_build::Attributes::new().windows_attributes(windows);
        tauri_build::try_build(attrs).expect("failed to run build script");
    } else {
        tauri_build::build()
    }
}
