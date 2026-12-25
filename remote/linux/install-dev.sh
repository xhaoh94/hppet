#!/usr/bin/env bash
# SPDX-License-Identifier: AGPL-3.0-only
set -euo pipefail
umask 077
src=$(cd -- "$(dirname -- "$0")" && pwd)
dst="$HOME/.local/opt/hppet-dev"
if [[ $EUID == 0 || $(uname -sm) != "Linux x86_64" ]]; then
    echo '请用 Linux x86_64 普通桌面用户安装。' >&2
    exit 1
fi
(cd "$src" && sha256sum -c SHA256SUMS)
install -d "$dst" "$HOME/.local/share/applications"
for f in hppet-dev hppet-remote icon.png hppet-remote-source.zip; do
    mode=600
    case "$f" in hppet-dev|hppet-remote) mode=700 ;; esac
    install -m "$mode" "$src/$f" "$dst/$f.new"
    mv -fT "$dst/$f.new" "$dst/$f"
done
cat > "$dst/start" <<'LAUNCH'
#!/usr/bin/env bash
set -euo pipefail
umask 077
unset APPDATA MYGO_ENV
export XDG_DATA_HOME="$HOME/.local/share/hppet-dev"
export XDG_CONFIG_HOME="$HOME/.config/hppet-dev"
exec "$HOME/.local/opt/hppet-dev/hppet-dev" "$@"
LAUNCH
chmod 700 "$dst/start"
cat > "$HOME/.local/share/applications/com.ylk.hppet.dev.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=hppdesk Dev
Exec="$dst/start"
Icon=$dst/icon.png
Terminal=false
Categories=Network;
StartupWMClass=com.ylk.hppet.dev
DESKTOP
cat > "$HOME/.local/share/applications/hppet-remote.desktop" <<DESKTOP
[Desktop Entry]
Type=Application
Name=hppdesk 远程桌面
Exec="$dst/start"
Icon=$dst/icon.png
Terminal=false
NoDisplay=true
StartupWMClass=hppet-remote
DESKTOP
echo "已安装 hppdesk Dev 到 $dst"
if [[ ${1:-} == --start ]]; then
    if [[ -z ${WAYLAND_DISPLAY:-} ]]; then
        echo '请在虚拟机的 Wayland 桌面打开 hppdesk Dev。' >&2
        exit 1
    fi
    exec "$dst/start"
fi
