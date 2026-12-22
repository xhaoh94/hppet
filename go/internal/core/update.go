package core

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"hppet/internal/platform"
)

// 桌面端自更新清单：按 0.2 的顺序依次尝试三个端点。
var desktopUpdateEndpoints = []string{
	"https://github.com/xhaoh94/hppet/releases/latest/download/latest.json",
	"https://raw.githubusercontent.com/xhaoh94/hppet/main/updates/latest.json",
	"https://cdn.jsdelivr.net/gh/xhaoh94/hppet@main/updates/latest.json",
}

// 更新公钥。
const updaterPubKey = "dW50cnVzdGVkIGNvbW1lbnQ6IG1pbmlzaWduIHB1YmxpYyBrZXk6IDQzREI3QzNDQURDNEExMTgKUldRWW9jU3RQSHpiUTNJOVpqRjBmNERldUs2S1cydlJqUFB4aGZRK0ZZRkZoOTZYbmpac25aekMK"

// AppUpdate 是一次可用的桌面更新。
type AppUpdate struct {
	Version     string `json:"version"`
	URL         string `json:"url"`
	SHA256      string `json:"sha256"`
	Size        uint64 `json:"size"`
	Notes       string `json:"notes"`
	PublishedAt string `json:"publishedAt"`
	AssetName   string `json:"assetName"`
	Signature   string `json:"signature"`
}

func desktopPlatformKey() (string, error) {
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "windows/amd64":
		return "windows-x86_64", nil
	case "linux/amd64":
		return "linux-x86_64", nil
	default:
		return "", fmt.Errorf("当前平台（%s-%s）暂不支持自动更新", runtime.GOOS, runtime.GOARCH)
	}
}

func validVersionText(version string) bool {
	core := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if cut := strings.IndexAny(core, "-+"); cut >= 0 {
		core = core[:cut]
	}
	parts := strings.Split(core, ".")
	if len(parts) < 2 {
		return false
	}
	for i, part := range parts {
		if part == "" {
			return false
		}
		if i > 2 {
			return false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	return true
}

func parseDesktopManifest(text, currentVersion, platformKey string) (*AppUpdate, error) {
	var payload struct {
		Version   string `json:"version"`
		Notes     string `json:"notes"`
		PubDate   string `json:"pub_date"`
		Platforms map[string]struct {
			URL       string `json:"url"`
			Signature string `json:"signature"`
		} `json:"platforms"`
	}
	if err := json.Unmarshal([]byte(text), &payload); err != nil {
		return nil, fmt.Errorf("解析更新清单失败：%w", err)
	}
	version := strings.TrimSpace(payload.Version)
	if !validVersionText(version) {
		return nil, fmt.Errorf("更新清单版本号无效")
	}
	if mygo.CompareUpdateVersions(version, currentVersion) <= 0 {
		return nil, nil
	}
	entry, ok := payload.Platforms[platformKey]
	if !ok {
		return nil, fmt.Errorf("更新清单缺少当前平台的安装包")
	}
	url := strings.TrimSpace(entry.URL)
	signature := strings.TrimSpace(entry.Signature)
	if !strings.HasPrefix(url, "https://") || signature == "" {
		return nil, fmt.Errorf("更新清单缺少有效的下载地址或签名")
	}
	assetName := filepath.Base(url)
	if idx := strings.Index(assetName, "?"); idx >= 0 {
		assetName = assetName[:idx]
	}
	return &AppUpdate{
		Version:     strings.TrimPrefix(version, "v"),
		URL:         url,
		Notes:       payload.Notes,
		PublishedAt: payload.PubDate,
		AssetName:   assetName,
		Signature:   signature,
	}, nil
}

// CheckUpdate 拉取更新清单并返回新版本；无更新返回 nil。
func CheckUpdate(currentVersion string) (*AppUpdate, error) {
	platformKey, err := desktopPlatformKey()
	if err != nil {
		return nil, err
	}
	client := &http.Client{Timeout: 25 * time.Second}
	lastError := ""
	for _, endpoint := range desktopUpdateEndpoints {
		req, _ := http.NewRequest("GET", endpoint, nil)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", "hppet/0.1")
		resp, err := client.Do(req)
		if err != nil {
			lastError = fmt.Sprintf("检查更新失败：%v", err)
			continue
		}
		if resp.StatusCode != http.StatusOK {
			lastError = fmt.Sprintf("检查更新失败：HTTP %d（可能触发接口限流，稍后再试）", resp.StatusCode)
			resp.Body.Close()
			continue
		}
		body, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			lastError = fmt.Sprintf("读取更新清单失败：%v", readErr)
			continue
		}
		info, err := parseDesktopManifest(string(body), currentVersion, platformKey)
		if err != nil {
			lastError = err.Error()
			continue
		}
		return info, nil
	}
	if lastError == "" {
		lastError = "暂时无法获取更新信息，请稍后重试"
	}
	return nil, fmt.Errorf("%s", lastError)
}

// DesktopPackageName 是更新安装包文件名。
func DesktopPackageName(version string) string {
	if runtime.GOOS == "windows" {
		return fmt.Sprintf("hppet-%s-setup.exe", version)
	}
	return fmt.Sprintf("hppet-%s.AppImage", version)
}

// DesktopUpdateDir 是更新包保存目录。
func DesktopUpdateDir(dataDir string) string {
	return filepath.Join(dataDir, "updates")
}

// decodeMinisign 解析公钥和签名体。
func updaterPublicKey() (keyID, pub []byte, err error) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(updaterPubKey))
	if err != nil {
		return nil, nil, fmt.Errorf("更新公钥解码失败：%w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(decoded)), "\n")
	if len(lines) < 2 {
		return nil, nil, fmt.Errorf("更新公钥格式无效")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(lines[1]))
	if err != nil || len(raw) != 42 {
		return nil, nil, fmt.Errorf("更新公钥无效")
	}
	return raw[2:10], raw[10:42], nil
}

// VerifyMinisign 校验更新包签名（minisign，兼容 ED 预哈希与 Ed 旧式签名）。
func VerifyMinisign(path, signature string) error {
	keyID, pub, err := updaterPublicKey()
	if err != nil {
		return err
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(signature))
	if err != nil {
		return fmt.Errorf("更新签名解码失败：%w", err)
	}
	lines := strings.Split(strings.TrimSpace(string(decoded)), "\n")
	if len(lines) < 2 {
		return fmt.Errorf("更新签名格式无效")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(lines[1]))
	if err != nil || len(raw) != 74 {
		return fmt.Errorf("更新签名无效")
	}
	alg := string(raw[0:2])
	if string(raw[2:10]) != string(keyID) {
		return fmt.Errorf("更新签名密钥不匹配")
	}
	sig := raw[10:74]
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("读取更新包失败：%w", err)
	}
	var message []byte
	switch alg {
	case "ED":
		digest := blake2bSum512(data)
		message = digest[:]
	case "Ed":
		message = data
	default:
		return fmt.Errorf("更新签名算法不受支持：%s", alg)
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), message, sig) {
		return fmt.Errorf("更新包签名校验失败")
	}
	return nil
}

// DownloadUpdate 下载更新包到 <数据目录>/updates 并校验签名。
func DownloadUpdate(dataDir string, info *AppUpdate, progress func(done, total int64)) (string, error) {
	if !strings.HasPrefix(info.URL, "https://") {
		return "", fmt.Errorf("更新地址不是 HTTPS")
	}
	dir := DesktopUpdateDir(dataDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("创建更新目录失败：%w", err)
	}
	fileName := DesktopPackageName(info.Version)
	dest := filepath.Join(dir, fileName)
	tmp := dest + ".part"
	_ = os.Remove(tmp)

	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Get(info.URL)
	if err != nil {
		return "", fmt.Errorf("下载更新失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("下载更新失败：HTTP %d", resp.StatusCode)
	}
	file, err := os.Create(tmp)
	if err != nil {
		return "", fmt.Errorf("创建更新文件失败：%w", err)
	}
	total := resp.ContentLength
	var done int64
	if progress != nil {
		progress(0, total)
	}
	buf := make([]byte, 64*1024)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, err := file.Write(buf[:n]); err != nil {
				file.Close()
				_ = os.Remove(tmp)
				return "", fmt.Errorf("写入更新文件失败：%w", err)
			}
			done += int64(n)
			if progress != nil {
				progress(done, total)
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			file.Close()
			_ = os.Remove(tmp)
			return "", fmt.Errorf("下载更新失败：%w", readErr)
		}
	}
	file.Close()
	if err := VerifyMinisign(tmp, info.Signature); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	_ = os.Remove(dest)
	if err := os.Rename(tmp, dest); err != nil {
		return "", fmt.Errorf("保存更新文件失败：%w", err)
	}
	return dest, nil
}

// InstallDesktopUpdate 启动系统安装程序或替换 AppImage。
func InstallDesktopUpdate(dataDir, version string) (string, error) {
	src := filepath.Join(DesktopUpdateDir(dataDir), DesktopPackageName(version))
	if !fileExists(src) {
		return "", fmt.Errorf("更新包不存在，请重新下载")
	}
	if runtime.GOOS == "windows" {
		if err := platform.ShellOpen(src, "/P /UPDATE /R"); err != nil {
			return "", err
		}
		return src, nil
	}
	target := os.Getenv("APPIMAGE")
	if target == "" || !fileExists(target) {
		return "", fmt.Errorf("当前不是以 AppImage 方式运行，无法自动安装")
	}
	staging := target + ".new"
	backup := target + ".bak"
	_ = os.Remove(staging)
	if err := copyFile(src, staging); err != nil {
		return "", fmt.Errorf("写入新版本失败：%w", err)
	}
	_ = os.Chmod(staging, 0o755)
	_ = os.Remove(backup)
	_ = copyFile(target, backup)
	if err := os.Rename(staging, target); err != nil {
		return "", fmt.Errorf("替换 AppImage 失败：%w", err)
	}
	return target, nil
}

// RestartDesktopApp 启动新版本进程。
func RestartDesktopApp() error {
	if runtime.GOOS == "windows" {
		exe, err := os.Executable()
		if err != nil {
			return fmt.Errorf("获取程序路径失败：%w", err)
		}
		cmd := exec.Command(exe, os.Args[1:]...)
		cmd.Stdin = nil
		cmd.Stdout = nil
		cmd.Stderr = nil
		return cmd.Start()
	}
	target := os.Getenv("APPIMAGE")
	if target == "" {
		return fmt.Errorf("当前不是以 AppImage 方式运行，无法自动重启")
	}
	cmd := exec.Command(target)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	return cmd.Start()
}
