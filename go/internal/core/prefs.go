package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// 界面偏好存放在 ui.json，与 0.2 的 prefs.rs 对齐（主题、强调色、隐藏节点、上次版本）。
const uiPrefsFile = "ui.json"

// UiPrefs 是界面偏好。
type UiPrefs struct {
	Theme       string   `json:"theme"`
	Accent      *string  `json:"accent"`
	HiddenPeers []string `json:"hiddenPeers"`
	LastVersion *string  `json:"lastVersion"`
}

// DefaultUiPrefs 返回默认界面偏好。
func DefaultUiPrefs() UiPrefs {
	return UiPrefs{Theme: "system", HiddenPeers: []string{}}
}

// ParseHexColor 校验并解析 #rrggbb 颜色。
func ParseHexColor(value string) (uint32, bool) {
	hex := strings.TrimPrefix(strings.TrimSpace(value), "#")
	if len(hex) != 6 {
		return 0, false
	}
	var out uint32
	for _, r := range hex {
		var d uint32
		switch {
		case r >= '0' && r <= '9':
			d = uint32(r - '0')
		case r >= 'a' && r <= 'f':
			d = uint32(r-'a') + 10
		case r >= 'A' && r <= 'F':
			d = uint32(r-'A') + 10
		default:
			return 0, false
		}
		out = out<<4 | d
	}
	return out, true
}

// FormatHexColor 把 0xRRGGBB 格式化成 #rrggbb。
func FormatHexColor(color uint32) string {
	const digits = "0123456789abcdef"
	out := []byte("#000000")
	for i := 0; i < 6; i++ {
		out[6-i] = digits[(color>>(4*i))&0xf]
	}
	return string(out)
}

// LoadUiPrefs 读取 ui.json；不存在或损坏时返回默认值，并按 0.2 规则清洗。
func LoadUiPrefs(dir string) UiPrefs {
	prefs := DefaultUiPrefs()
	if data, err := os.ReadFile(filepath.Join(dir, uiPrefsFile)); err == nil {
		var loaded UiPrefs
		if json.Unmarshal(data, &loaded) == nil {
			prefs = loaded
		}
	}
	switch prefs.Theme {
	case "light", "dark", "system":
	default:
		prefs.Theme = "system"
	}
	if prefs.Accent != nil {
		if value, ok := ParseHexColor(*prefs.Accent); ok {
			formatted := FormatHexColor(value)
			prefs.Accent = &formatted
		} else {
			prefs.Accent = nil
		}
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(prefs.HiddenPeers))
	for _, key := range prefs.HiddenPeers {
		key = strings.TrimSpace(key)
		if key != "" && !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	prefs.HiddenPeers = out
	return prefs
}

// SaveUiPrefs 写入 ui.json。
func SaveUiPrefs(dir string, prefs UiPrefs) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if prefs.HiddenPeers == nil {
		prefs.HiddenPeers = []string{}
	}
	data, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, uiPrefsFile), data, 0o644)
}

// AccentU32 返回当前强调色（无自定义时 ok=false）。
func (p UiPrefs) AccentU32() (uint32, bool) {
	if p.Accent == nil {
		return 0, false
	}
	return ParseHexColor(*p.Accent)
}

// SetAccent 设置或清除强调色。
func (p *UiPrefs) SetAccent(color *uint32) {
	if color == nil {
		p.Accent = nil
		return
	}
	hex := FormatHexColor(*color)
	p.Accent = &hex
}

// HidePeer 把节点加入隐藏列表，已存在或为空时返回 false。
func (p *UiPrefs) HidePeer(key string) bool {
	key = strings.TrimSpace(key)
	if key == "" {
		return false
	}
	for _, item := range p.HiddenPeers {
		if item == key {
			return false
		}
	}
	p.HiddenPeers = append(p.HiddenPeers, key)
	return true
}

// UnhidePeer 从隐藏列表移除节点。
func (p *UiPrefs) UnhidePeer(key string) bool {
	before := len(p.HiddenPeers)
	out := p.HiddenPeers[:0]
	for _, item := range p.HiddenPeers {
		if item != key {
			out = append(out, item)
		}
	}
	p.HiddenPeers = out
	return len(p.HiddenPeers) != before
}
