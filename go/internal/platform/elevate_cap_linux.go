//go:build linux && !android

package platform

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// installRoot 与 0.2 版一致：root 管理的内核目录。
const installRoot = "/usr/local/lib/hppet/engines"

// CoreHasNetAdmin 报告内核文件是否带有可执行的 CAP_NET_ADMIN 能力。
func CoreHasNetAdmin(path string) bool {
	path = strings.TrimSpace(path)
	if path == "" {
		return false
	}
	if info, err := os.Stat(path); err != nil || info.IsDir() {
		return false
	}
	out, err := exec.Command("getcap", path).Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.ToLower(line)
		_, rest, ok := strings.Cut(line, "cap_net_admin=")
		if !ok {
			continue
		}
		flags := strings.Fields(rest)
		if len(flags) > 0 && strings.Contains(flags[0], "e") {
			return true
		}
	}
	return false
}

// installedCorePath 返回内核经 pkexec 安装到 root 管理目录后的路径。
func installedCorePath(sourceCore string) string {
	sourceDir := filepath.Dir(sourceCore)
	platformDir := filepath.Base(sourceDir)
	versionDir := filepath.Base(filepath.Dir(sourceDir))
	return filepath.Join(installRoot, sanitizeVersion(versionDir), sanitizeVersion(platformDir), "easytier-core")
}

// CorePrepared 报告内核是否已具备免授权的 TUN 权限（内核文件自身或已安装副本带 CAP_NET_ADMIN）。
func CorePrepared(sourceCore string) bool {
	source := strings.TrimSpace(sourceCore)
	if source == "" {
		return false
	}
	if CoreHasNetAdmin(source) {
		return true
	}
	return CoreHasNetAdmin(installedCorePath(source))
}

// InstallCoreWithCap 把内核目录复制到 root 管理的目录并设置 CAP_NET_ADMIN。
// 首次调用会弹出一次 pkexec 授权；之后内核可在普通用户下直接运行。
func InstallCoreWithCap(sourceCore string) (string, error) {
	source := strings.TrimSpace(sourceCore)
	if source == "" {
		return "", fmt.Errorf("内核文件不存在：%s", sourceCore)
	}
	if info, err := os.Stat(source); err != nil || info.IsDir() {
		return "", fmt.Errorf("内核文件不存在：%s", sourceCore)
	}
	if CoreHasNetAdmin(source) {
		return source, nil
	}

	sourceDir := filepath.Dir(source)
	destCore := installedCorePath(source)
	destDir := filepath.Dir(destCore)
	// 之前已安装并授权过时直接复用，不再重复弹授权。
	if CoreHasNetAdmin(destCore) {
		return destCore, nil
	}

	// 参数通过位置参数传入，避免路径被 shell 解释。
	script := `set -eu
src="$1"
dest="$2"
if [ "$src" != "$dest" ]; then
  rm -rf -- "$dest"
  mkdir -p -- "$dest"
  cp -a -- "$src"/. "$dest"/
fi
chown -R root:root "$dest"
chmod 0755 "$dest"
chmod 0755 "$dest/easytier-core"
if [ -f "$dest/easytier-cli" ]; then chmod 0755 "$dest/easytier-cli"; fi
if ! command -v setcap >/dev/null 2>&1; then
  echo 'setcap 不可用，请先安装 libcap' >&2
  exit 20
fi
setcap cap_net_admin+ep "$dest/easytier-core"
`
	out, err := exec.Command("pkexec", "sh", "-c", script, "hppet-install", sourceDir, destDir).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return "", fmt.Errorf("安装内核权限失败，授权可能被取消")
		}
		return "", fmt.Errorf("安装内核权限失败：%s", msg)
	}
	if !CoreHasNetAdmin(destCore) {
		return "", fmt.Errorf("安装完成，但没有检测到 CAP_NET_ADMIN；请确认已安装 libcap")
	}
	return destCore, nil
}

func sanitizeVersion(name string) string {
	var b strings.Builder
	for _, ch := range name {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-' || ch == '_' {
			b.WriteRune(ch)
		}
	}
	v := b.String()
	if v == "" || v == "." || v == ".." {
		return "custom"
	}
	return v
}
