# hppet Windows x64 远程组件

Linux x64 Dev 控制端和被控端的构建、安装、桌面支持及源码交付见 [Linux 远程组件](linux/README.md)。

Android 查看端的构建、进程边界和源码交付见 [安卓接收组件](android/README.md)。

## 构建和测试

使用 Windows x64、PowerShell 7、go/go.mod 指定的 Go、支持 C++20 和 C11 原子的 Visual Studio 2022 17.8+ 或 2026 桌面 C++ 工具和 Windows SDK。将 CMake 3.24+、MinGW-w64 的 x64 gcc 放入 PATH。安装包需要 NSIS 3。Windows N 版需要安装媒体功能包。

在仓库根目录执行以下命令。默认脚本会编译 C 库、DLL 和普通用户进程，运行传输、分片丢失重传与 Go 测试，然后将 3 个文件复制到 go/resources/windows-amd64。主程序仍可在关闭 cgo 时构建。

```powershell
pwsh -NoProfile -File remote/build.ps1 -TestWorker
Set-Location go
go tool mygo build -platform windows/amd64
pwsh -NoProfile -File build/windows/test-installer.ps1
```

- 构建所需的 Mbed TLS 3.6.4 首次运行时从上游下载并校验 SHA-256，可预存到 target/remote/cache/mbedtls-3.6.4.tar.bz2。产物位于 go/dist/windows-amd64。便携使用时须一起复制 hppdesk.exe、hppet-remote.exe、hppet-media.dll 和 hppet-remote-source.zip。
- 安装带 libx264 的 FFmpeg 后，脚本还会生成 640×360 测试图，验证视频经过 TailRTC 发送和接收后可以解码，测试硬件可用时的共享纹理及软件回退。无需采集实际桌面或注入键鼠。-TestWorker 额外验证普通用户进程启动、命名管道与退出顺序。
- 运行脚本前设置 `$env:HPPET_TEST_CODECS = "1"`，可额外测试 4K H.264、H.265 与 AV1 的编码、SDP 协商、SRTP 传输、解码和像素校验。需要下文所列 FFmpeg 编解码器。
- 双机验收时分别测试同一 EasyTier 网络和关闭组网的同一局域网。在两台设备上互换角色，检查密码错误、连续失败限流、仅观看、允许控制、焦点丢失释放按键、切换分辨率和帧率、断网、重连、锁屏、主动断开、重启后恢复以及关闭后保持停用。

### Windows Credential Provider 开发版测试

开发版启动时不会自动提权，也不会自行修改 `System32`。可以在 GitHub Actions 的 Windows job 下载 `hppet-windows-dev-package` artifact；其中包含 `hppdesk.exe`、`hppet-unlock.dll` 和 `install-unlock-dev.ps1`。解压后在 PowerShell 7 中执行：

```powershell
pwsh -NoProfile -File .\install-unlock-dev.ps1
```

脚本只在明确执行时弹出一次 UAC，调用与正式版相同的 `--install-windows-unlock` 维护入口，然后核对 `System32` 文件和 64 位 CLSID 注册项。测试结束后执行：

```powershell
pwsh -NoProfile -File .\install-unlock-dev.ps1 -Remove
```

这仍然使用真实的 Credential Provider、LogonUI 和 Winlogon 流程，不使用模拟键盘；它只是把开发版的自动安装改为开发者主动触发。若组件正在被 LogonUI 占用，卸载可能会安排在重启时完成。

## 组件边界

- hppdesk.exe 负责设备列表、网络选择、固定密码注册、共享提示与断开控制。主进程通过预先连接的两条本地命名管道交给普通用户权限的 hppet-remote.exe。没有持续运行的系统服务。主进程退出时关闭管道，组件随之退出。
- 仅监听选定 IPv4 的 TCP 17444。组网模式只接收当前节点列表中的地址，局域网模式只接收所选接口同一子网内的私有 IPv4。局域网无需发现服务或扫描。被控端显式开启后保存一个范围和键鼠权限。启动时在同一配置 ID、网络名且启用加密和 TUN 的组网，或相同网卡索引、名称、本机地址和前缀的局域网中恢复。更换 Wi-Fi 后要留意不同网络可能复用相同地址。在不可信网络应关闭访问。
- 协议 hppet-remote/2 使用双向 TLS 1.3 临时证书。密码认证使用 [OPAQUE RFC 9807](https://www.rfc-editor.org/rfc/rfc9807) 默认套件和 Argon2id，将当前 TLS exporter 作为认证上下文。验证通过后才交换 SDP。与旧版临时数字授权协议不互通。查看端不持久化远程访问密码。被控端在本机生成注册记录和服务端密钥，用当前 Windows 用户的 DPAPI 加密后写入 settings.json。复制配置到另一账户后需重新设置密码。
- 本机访问默认关闭，在「远程 → 本机」设置至少 6 个字符的访问密码（可使用字母、数字或符号）后，打开「组网远程」或「局域网访问」。每个来源 IP 每分钟最多 5 次失败或进行中的认证，所有来源合计最多 20 次，成功后清除该来源的计数。只支持已登录且解锁的普通用户桌面。关闭访问会撤销自动恢复，关闭共享提示会结束本次会话。无需安装服务，不改变系统登录和 hppet 自启选项。
- TailRTC 使用单一受限地址的 ICE 主机候选、DTLS-SRTP 和 SCTP DataChannel。查看端通过 cgo 调用 hppet-media.dll 的版本化 C 接口。H.264 经 Media Foundation 解码，用 MyGO 原生窗口呈现 D3D11 BGRA 共享纹理或 NV12 位图。工具栏的兼容解码选项可用于显卡不兼容的情况。
- 被控端只在通过授权且媒体通道就绪后启动主屏采集。每个副屏各有一路媒体和按屏幕定位的输入，沿用主连接的认证与权限。仅观看时不注册输入回调，也不能创建虚拟屏幕。输入受普通用户权限和 Windows 桌面隔离限制。

## 屏幕与窗口

连接后，点主窗口顶部的显示器图标打开「屏幕与窗口」。选「新窗口打开」可单独查看已有副屏，再次选同一屏会切到已打开的窗口。增减实体显示器后可点「刷新」。每台设备最多列出 8 块屏幕，所有窗口共用该设备的画质和剪贴板权限。

选「新增虚拟屏幕」会在被控电脑上增加一块独立的扩展屏，并在控制端单独打开。关闭副窗时，只有本次会话创建的屏幕会被移除。主窗口断开后，所有副窗一起关闭，临时扩展屏自动移除。每次会话同时最多有一块临时扩展屏。Windows 被控端需已安装 Amyuni USB Mobile Monitor 驱动。如果已有该驱动的活动输出，应用只允许打开已有屏幕，避免误删其他用途的虚拟屏。

顶部操作菜单和性能面板默认收起并停靠在窗口右上角，可点击展开或折叠，也可拖动到窗口内任意位置；展开方向会随停靠位置自动调整。

### 本机回环测试

在已解锁的测试桌面中，将 `HPPET_MEDIA_DLL` 设为本次构建的 hppet-media.dll 绝对路径，在 go 目录运行 `go test -count=1 -v -run '^TestScreenSession$' ./cmd/hppet-remote`。用 `HPPET_TEST_SCREEN_SESSION` 选择测试模式。

- `primary` 仅测试主屏。
- `1` 测试创建独立扩展屏、关闭副窗和主连接断开时的屏幕回收。
- `existing` 测试已存在的副屏在断开后仍保留。如果当前只有一块屏幕，测试会先准备一块额外的临时屏，并在测试结束时移除。

以上测试仅在本机回环传输桌面画面，使用临时随机密码，不保存画面，不发送键鼠操作。仅测试增减屏幕时可设置 `HPPET_TEST_EXTENSION=1` 运行 `TestTemporaryDisplay`。多屏测试会暂时改变系统的显示布局。

## 会话选项

- 首次连接和未单独调整的设备使用远程页的「默认画质」。设备卡片显示连接将使用的画质，点击直接连接。连接后在工具栏中调整画质，分辨率、帧率和码率立即生效，拖动码率滑块时松手提交，编码在下次连接时生效。组网设备按配置、设备名和 IP 保存，局域网设备按 IP 保存。
- 分辨率上限可选 720p、1080p（默认）、2K（2560×1440）、4K（3840×2160）。查看器在右上角展示实际分辨率、显示帧率、媒体 RTT、码率、丢包和编解码信息。组网连接类型随 EasyTier 节点路由更新。
- 默认使用 H.264。H.265 和 AV1 通过管道调用 `PATH` 中的 FFmpeg 软件编解码，安装包未附带 FFmpeg。被控端需要 `libx265` 或 `libaom-av1` 编码器，Windows 查看端需要 `hevc` 或 `libdav1d` 解码器。可用 `ffmpeg -encoders` 和 `ffmpeg -decoders` 检查。选用 H.265 或 AV1 前请确认双方支持相应的编解码器。安卓控制端连接时会探测本机解码器；若本机不支持所选编码或电脑缺少对应编码器，会自动改用可用的编码并按设备保存结果。
- 仅允许键鼠控制且被控端明确开启剪贴板传输时，控制端可主动发送或获取文字、文件。通过认证后的 TLS 信令分块传输，每块最多 16 KiB，只在本机管道传递文件路径。接收端为每批文件生成独立缓存目录。安卓只接受文字。
- Windows 隐私屏在本机创建黑色、不激活的置顶窗口，要求系统支持 WDA_EXCLUDEFROMCAPTURE。无法设置采集排除或注册 Ctrl+Alt+Shift+F11 紧急断开快捷键时会停止共享。断开后可按被控端设置请求 LockWorkStation。
- Windows 与 Linux 控制端可为支持的系统保存解锁密码。仅在系统确认解锁后，使用当前用户的 DPAPI 或 Linux 本机密钥加密并绑定设备记录、已验证的 OPAQUE 注册和系统账户。Linux 被控端只把密码交给 PAM；Windows 被控端把一次性凭据写入 `CryptProtectMemory` 保护的会话映射，由受管理员安装的 `hppet-unlock.dll` Credential Provider 在 LogonUI/Winlogon 中完成验证，不模拟键盘，也不由普通远程进程调用 `LogonUser`。

## 源码和许可证

远程进程 go/cmd/hppet-remote 和原生组件 remote 按 [GNU AGPL v3.0](upstream/LICENSE) 提供。通信接口 go/internal/remote 使用仓库根目录的 MIT 许可。各第三方依赖保留其自己的许可。详见 [第三方声明](../THIRD_PARTY_NOTICES.md)。

upstream 取自 [LewisOrton/tailremote](https://github.com/LewisOrton/tailremote/tree/f35f2523b973c085f096e1505306072e11428e99) 的 TailRTC 和 Windows 主机媒体、输入子集。hppet 于 2026-12-23 增加接收 API、H.264 和 H.265 解包、AV1 分包与重组、丢包与拥塞反馈、ICE 控制端和本地与对端地址限制。同日扩展 TailRTC 的 H.264、HEVC、AV1 视频级别与 CaptureFit 采集限制，支持最高 4K 的协商和采集。Windows 采集改为使用当前交互桌面，禁用 TailRemote 托盘桥接和切换桌面。原始声明保存在 [upstream/THIRD_PARTY_LICENSES.md](upstream/THIRD_PARTY_LICENSES.md)。

安装目录中的 hppet-remote-source.zip 包含本组件对应的源码、接口、构建脚本、Mbed TLS 源码归档及 Go 依赖。独立解压后可在解压根目录执行第一条命令重建远程组件。完整 hppet 主程序及安装器的构建还需要 [hppet 仓库](https://github.com/xhaoh94/hppet)。

### 组合许可核查（2026-12-23）

核查依据为 [MIT 原文](../LICENSE)、[AGPL-3.0 第 1、5、6、13 条](upstream/LICENSE) 和 [GNU 关于独立程序通信的说明](https://www.gnu.org/licenses/gpl-faq.html#MereAggregation)。

| 交付对象 | 许可和代码边界 |
| --- | --- |
| hppdesk.exe | 主程序及其进程通信接口沿用 MIT。它可独立运行，不链接 TailRTC，不加载 hppet-media.dll。 |
| hppet-remote.exe、hppet-media.dll | 按 AGPL-3.0 一起交付。进程内通过 cgo 调用媒体 DLL。MIT 代码保留版权和许可，随组件履行 AGPL 的源码和修改声明要求。 |
| 安装器 | 一次安装三个程序文件与对应源码。主进程和组件通过本地管道交换 JSON 命令及状态，不传递底层对象、内存指针或视频帧。 |

AGPL 第 5 条对独立作品的汇集作了区分。仅拆分进程无法单独证明作品彼此独立。这里仍有专用协议、启动与退出联动、共同实现远程桌面等关联。若发行方将整体视为一个组合作品，应复核整套发行物的 AGPL 义务、主程序对应源码和所含第三方二进制的再分发条款。此处是工程核查，未作正式法律认定。

- 源码包附带上游许可、修改说明、构建和安装脚本、接口以及主程序侧远程页面的 MIT 源码，其他主程序文件来自对应版本的 hppet 仓库。
- 正式发布构建使用与 go/mygo.json 一致的 -ReleaseVersion 参数。CI 将 hppet-remote-source-版本号.zip 与安装器一起作为 GitHub Release 资产提供，主应用「远程」页会话栏的「组件源码」打开被控端声明版本的下载地址。请保持版本与源码一一对应，保留下载地址和随包副本。
- 本地构建未发布，查看端打开本地源码包。若另行部署修改版，请先配置免费、可用且与实际部署版本对应的网络源码入口，保留许可和修改声明。
