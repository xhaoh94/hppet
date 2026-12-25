# hppdesk Linux Dev 远程桌面

Linux x86_64 Dev 支持主动控制和被控。要求在有 systemd-logind 的已解锁本地图形会话中以普通用户运行。

控制端从「远程」选择最近访问、组网内设备或输入局域网 IP，认证后使用 TailRTC 接收画面和发送已授权的键鼠事件。查看端需要系统 FFmpeg 提供 h264、hevc 或 libdav1d 解码器，对应 H.264、H.265 或 AV1。主动连接无需本机屏幕采集或虚拟键鼠权限。可选的系统解锁凭据在确认解锁后用本机密钥加密，绑定远端注册、设备和账户。

被控端需要 Wayland。合成器须支持 `zwlr_screencopy_manager_v1`、共享内存输出和常见 32 位 RGB 格式。允许他人操作还需 `zwlr_virtual_pointer_manager_v1` 与 `zwp_virtual_keyboard_manager_v1`。运行时需要 libwayland-client、libsystemd 和 x264 或 OpenH264。被控端不支持仅提供桌面门户的环境、X11 和登录界面。锁屏检测依赖合成器向 logind 正确报告 LockedHint。

## 在虚拟机中使用

在已解压的目录中执行 `bash install-dev.sh --start`。普通用户安装在 `~/.local/opt/hppet-dev`，应用列表中的入口为 hppdesk Dev。单独安装时省略 `--start`。启动器将配置与数据隔离到 `~/.config/hppet-dev` 和 `~/.local/share/hppet-dev`。不修改开机启动、系统权限或现有正式版。

在「远程 → 本机」输入一次专用密码并保存，密码至少 6 个字符，可使用字母、数字或符号。按需开启「允许键鼠控制」。在「局域网访问」选择虚拟机的 IPv4 并打开开关，Windows hppdesk 在「远程 → IP 连接」输入该地址。也可以加入已加密且启用 TUN 的 EasyTier 网络，打开「组网远程」开关，在 Windows 的「远程 → 组网」中连接。首次连接使用控制端的默认画质，连接后可在会话工具栏中调整，修改会按设备保存。若连接失败，请检查虚拟机「远程 → 本机」显示的地址、访问设置中的状态，以及 TCP 17444 和会话 UDP 是否能互通。

远程默认关闭。主程序使用系统随机密钥和 AES-GCM 加密 OPAQUE 注册记录，密钥保存在 XDG_CONFIG_HOME 下仅当前账户可读的 hppet/remote/registration.key。保护范围限于单独复制设置文件的情况。密钥和设置同时泄露时应立即修改访问密码。无人值守只在启动 hppdesk Dev 且已授权的网络可用时恢复。

主进程通过匿名管道启动同目录的普通用户进程 hppet-remote。完成认证与媒体协商后，主窗口采集第一个可用的 Wayland 输出。默认使用 TailRemote 软件编码器和 H.264，通过 cgo 调用 TailRTC 发送视频。选择 H.265 或 AV1 时，将 I420 画面通过管道交给系统 FFmpeg 软件编码。请确保启动 hppdesk 的用户环境能从 `PATH` 找到 `ffmpeg`，且包含 `libx265` 或 `libaom-av1` 编码器。低配置虚拟机建议从 720p、24 FPS 开始测试。接受控制时会创建虚拟键盘和鼠标，使用 US 物理键布局。仅观看时不创建输入设备。退出共享时释放按键、断开 Wayland 连接并销毁 TailRTC 会话。

共享时点「正在共享屏幕」悬浮按钮可回到远程页，点右侧方块可立即断开。支持 wlr-layer-shell 的 Wayland 桌面需安装 gtk4-layer-shell 才能将按钮固定在屏幕角落。其他环境由窗口管理器决定位置。

## 多屏与 VMware 扩展屏

Windows 和 Linux 控制端均可通过主窗口顶部的显示器图标，分别打开被控端的其他屏幕。每个窗口独立接收画面，复用主会话的授权。Wayland 被控端按输出 ID 采集，按屏幕定位鼠标需要合成器支持 `zwlr_virtual_pointer_manager_v1` 第 2 版。打开已有屏幕、从 Linux 控制其他设备均不需要安装扩展屏服务。

在使用 vmwgfx 的 VMware 虚拟机中，部分合成器（如 Niri）无法自行创建输出。可选的 `hppet-vmware@.service` 由系统管理员单独安装，普通用户安装脚本不会启用它。该服务需要 Python 3、绑定 vmwgfx 的 `/dev/dri/card0` 和初始仅连接的 `Virtual-1`。它通过仅指定用户可访问的本机 Unix 套接字管理临时输出，远程桌面进程继续以普通用户运行。

服务使用 `/usr/local/lib/hppet/vmware-display.py`，实例名中的数字为桌面用户的 UID。启用后刷新「屏幕与窗口」，允许控制的会话可选择「新增虚拟屏幕」。服务向 VMware 请求在主屏右侧增加 `Virtual-2`，由桌面合成器决定最终排列。关闭该窗口、结束共享或远程进程退出时，服务会收回临时输出。已有第二块屏幕时不改变布局。

## 剪贴板和系统锁屏

启用「允许复制文字和文件」还需合成器提供 `zwlr_data_control_manager_v1`。文字和普通文件通过 Wayland 系统剪贴板传输，文件使用 text/uri-list。无需安装 wl-clipboard。当前采集方式没有本地专用的黑色遮罩，Linux 端不提供隐私屏。

「断开后锁定本机」请求 logind 锁定本用户当前的本地显示会话，并检查 LockedHint。若桌面没有正确响应 lock-session 或 unlock-session，应用无法代替锁屏程序完成操作。

「允许用系统密码解锁本机」需要键鼠控制权限、系统 libpam.so.0 和 /etc/pam.d/remote 的认证与账户策略。Windows 和 Linux 控制端先验证 hppet 访问密码，再由被控端使用 PAM 校验当前用户的系统密码。仅支持单次密码提示。每分钟最多 5 次未成功的系统验证。通过后向 logind 请求解锁同一会话，待系统确认后才启动媒体和输入。无法用于首次登录、切换用户或操作安全桌面。请勿为此放宽系统认证策略。

## 重建

在完整仓库中执行 `bash remote/linux/build-dev.sh`，使用 go/go.mod 指定的 Go、CMake 3.22+、C11 工具链、Wayland 开发包及 wayland-scanner、Python 3.11+、curl、tar 和 bzip2。默认构建 Linux Dev 主程序与远程进程，输出到 target/remote-linux/hppet-dev-linux-amd64。使用安装目录的 hppet-remote-source.zip 重建独立远程组件时，解压后在根目录运行 `bash remote/linux/build-dev.sh --worker-only`。

在图形桌面中设置环境变量 `HPPET_TEST_WAYLAND=1` 再执行构建脚本，可额外检查当前会话、虚拟键鼠协议和编码器可用性。此检查只枚举能力，不采集画面或发送输入。

本机回环测试可使用 [屏幕与窗口测试说明](../README.md#本机回环测试) 中的环境变量。Linux 下使用 `-tags hppet_remote` 和构建脚本中的原生库搜索路径，无需指定 Windows 媒体 DLL。

远程组件以 GNU AGPL v3.0 提供。Linux 软件编码、像素转换、键盘布局、DOM 码映射和 Wayland 协议 XML 取自 TailRemote 的 f35f2523b973c085f096e1505306072e11428e99，保留各自授权。hppet 在 2026-12-23 提取键位映射并增加 Wayland 采集、输入、会话隔离与 TailRTC 对接。主程序和 IPC 接口沿用 MIT。此包仅供本地开发，向其他用户提供网络访问前应按 [许可说明](../README.md) 提供对应源码。
