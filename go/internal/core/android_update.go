package core

import (
	"encoding/json"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"time"
)

func androidUpdateAssetCandidates() []string {
	names := make([]string, 0, 5)
	switch runtime.GOARCH {
	case "arm64":
		names = append(names, "hppet-android-arm64-release.apk")
	case "amd64":
		names = append(names, "hppet-android-x86_64-release.apk")
	case "arm":
		names = append(names, "hppet-android-armv7-release.apk")
	case "386":
		names = append(names, "hppet-android-i686-release.apk")
	}
	names = append(names,
		"hppet-android-universal-release.apk",
		"hppet-android-universal.apk",
		"Hppet-Android.apk",
		"hppet-android-release.apk",
	)
	return names
}

func versionCompare(a, b [3]uint32) int {
	for i := range a {
		if a[i] < b[i] {
			return -1
		}
		if a[i] > b[i] {
			return 1
		}
	}
	return 0
}

func versionTriple(version string) ([3]uint32, bool) {
	major, minor, patch, ok := androidVersionParts(version)
	if !ok {
		return [3]uint32{}, false
	}
	return [3]uint32{major, minor, patch}, true
}

// CheckAndroidUpdate 查询 hppet 仓库最新的 app-v* Release，并按当前 ABI 选择 APK。
func CheckAndroidUpdate(currentVersion string) (*AppUpdate, error) {
	client := &http.Client{Timeout: 25 * time.Second}
	req, _ := http.NewRequest("GET", "https://api.github.com/repos/xhaoh94/hppet/releases?per_page=100", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "hppet/0.1")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("检查更新失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub 返回 %d（可能触发了接口限流，稍后再试）", resp.StatusCode)
	}
	var releases []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&releases); err != nil {
		return nil, fmt.Errorf("解析更新信息失败：%w", err)
	}
	currentParts, _ := versionTriple(currentVersion)
	var bestParts [3]uint32
	var bestVersion string
	var bestRelease map[string]any
	hasBest := false
	for _, release := range releases {
		if prerelease, _ := release["prerelease"].(bool); prerelease {
			continue
		}
		tag, _ := release["tag_name"].(string)
		version, ok := strings.CutPrefix(tag, "app-v")
		if !ok {
			continue
		}
		parts, ok := versionTriple(version)
		if !ok || versionCompare(parts, currentParts) <= 0 {
			continue
		}
		if !hasBest || versionCompare(parts, bestParts) > 0 {
			bestParts = parts
			bestVersion = version
			bestRelease = release
			hasBest = true
		}
	}
	if !hasBest || bestRelease == nil {
		return nil, nil
	}
	assets, _ := bestRelease["assets"].([]any)
	var asset map[string]any
	for _, candidate := range androidUpdateAssetCandidates() {
		for _, raw := range assets {
			a, _ := raw.(map[string]any)
			if a == nil {
				continue
			}
			if name, _ := a["name"].(string); name == candidate {
				asset = a
				break
			}
		}
		if asset != nil {
			break
		}
	}
	if asset == nil {
		return nil, fmt.Errorf("最新版本没有适合当前设备的 Android 安装包")
	}
	assetName, _ := asset["name"].(string)
	urlText, _ := asset["browser_download_url"].(string)
	digest, _ := asset["digest"].(string)
	digest = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(digest), "sha256:"))
	if !strings.HasPrefix(urlText, "https://") || len(digest) != 64 {
		return nil, fmt.Errorf("更新包缺少有效的下载地址或校验值")
	}
	size, _ := asset["size"].(float64)
	notes, _ := bestRelease["body"].(string)
	publishedAt, _ := bestRelease["published_at"].(string)
	return &AppUpdate{
		Version:     bestVersion,
		URL:         urlText,
		SHA256:      digest,
		Size:        uint64(size),
		Notes:       notes,
		PublishedAt: publishedAt,
		AssetName:   assetName,
	}, nil
}
