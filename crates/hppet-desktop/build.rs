fn main() {
    if std::env::var("CARGO_CFG_TARGET_OS").as_deref() != Ok("windows") {
        return;
    }
    let mut res = winresource::WindowsResource::new();
    res.set_icon("../../assets/icon.ico");
    res.set("FileDescription", "hppet");
    res.set("ProductName", "hppet");
    res.set("FileVersion", env!("CARGO_PKG_VERSION"));
    res.set("ProductVersion", env!("CARGO_PKG_VERSION"));
    res.set("OriginalFilename", "hppet-desktop.exe");
    if let Err(error) = res.compile() {
        panic!("嵌入 Windows 资源失败：{error}");
    }
}
