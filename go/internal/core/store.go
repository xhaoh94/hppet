package core

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func nowMs() uint64 {
	return uint64(time.Now().UnixMilli())
}

func genID() string {
	return fmt.Sprintf("p%d", nowMs())
}

// Store 保存配置与应用设置，目录与 Rust 版一致（数据目录根）。
type Store struct {
	Dir      string
	Profiles []Profile
	Settings Settings
}

// LoadStore 读取配置；文件不存在或损坏时返回默认值。
func LoadStore(dir string) *Store {
	_ = os.MkdirAll(dir, 0o755)
	st := &Store{Dir: dir, Profiles: []Profile{}, Settings: DefaultSettings()}

	if data, err := os.ReadFile(filepath.Join(dir, "profiles.json")); err == nil {
		_ = json.Unmarshal(data, &st.Profiles)
	}
	settingsPath := filepath.Join(dir, "settings.json")
	_, statErr := os.Stat(settingsPath)
	firstInstall := os.IsNotExist(statErr)
	hasFollow := false
	if data, err := os.ReadFile(settingsPath); err == nil {
		var raw map[string]json.RawMessage
		if json.Unmarshal(data, &raw) == nil {
			_, hasFollow = raw["vpnFollowAppExit"]
		}
		_ = json.Unmarshal(data, &st.Settings)
		// 旧版本没有 vpnFollowAppExit 字段时沿用原来的 false；
		// 只有真正首次安装（文件不存在）才使用新的默认值 true。
		if !hasFollow {
			st.Settings.VPNFollowAppExit = false
		}
	}

	// 旧版本默认 1080p@30 FPS。首次升级到默认 60 FPS 时，把仍为 30 FPS
	// 的高分辨率画质提升到 60 FPS；之后用户手动选择 30 FPS 不会被覆盖。
	if !st.Settings.RemoteFPSMigrated {
		changed := false
		if q := st.Settings.RemoteQuality; q != nil && q.FPS == 30 && q.Height >= 1080 {
			n := *q
			n.FPS = 60
			st.Settings.RemoteQuality = &n
			changed = true
		}
		for key, prefs := range st.Settings.RemoteDevices {
			if prefs.Quality.FPS == 30 && prefs.Quality.Height >= 1080 {
				prefs.Quality.FPS = 60
				st.Settings.RemoteDevices[key] = prefs
				changed = true
			}
		}
		st.Settings.RemoteFPSMigrated = true
		if changed || !firstInstall {
			_ = st.SaveSettings()
		}
	}

	// 旧默认列里没有「链路」；仅迁移仍使用旧默认组合的配置。
	oldDefault := []string{"ipv4", "hostname", "tunnelProto", "lossRate", "latMs", "version"}
	if equalStrings(st.Settings.PeerColumns, oldDefault) {
		st.Settings.PeerColumns = append(st.Settings.PeerColumns, "cost")
		_ = st.SaveSettings()
	}
	if firstInstall {
		_ = st.SaveSettings()
	}
	if st.Profiles == nil {
		st.Profiles = []Profile{}
	}
	return st
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// writeJSON 以 pretty JSON 原子写入，格式与 Rust 的 serde_json pretty 一致。
func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SaveProfiles 写入 profiles.json。
func (s *Store) SaveProfiles() error {
	return writeJSON(filepath.Join(s.Dir, "profiles.json"), &s.Profiles)
}

// SaveSettings 写入 settings.json。
func (s *Store) SaveSettings() error {
	return writeJSON(filepath.Join(s.Dir, "settings.json"), &s.Settings)
}

// FindProfile 按 id 查找配置。
func (s *Store) FindProfile(id string) *Profile {
	for i := range s.Profiles {
		if s.Profiles[i].ID == id {
			return &s.Profiles[i]
		}
	}
	return nil
}

// SaveProfile 新增或更新配置，返回最新列表。
func (s *Store) SaveProfile(p Profile) ([]Profile, error) {
	if p.ID == "" {
		p.ID = genID()
	}
	if p.CreatedAt == 0 {
		p.CreatedAt = nowMs()
	}
	updated := false
	for i := range s.Profiles {
		if s.Profiles[i].ID == p.ID {
			s.Profiles[i] = p
			updated = true
			break
		}
	}
	if !updated {
		s.Profiles = append(s.Profiles, p)
	}
	if err := s.SaveProfiles(); err != nil {
		return nil, err
	}
	return append([]Profile(nil), s.Profiles...), nil
}

// DeleteProfile 删除配置，并清掉指向它的上次选择。
func (s *Store) DeleteProfile(id string) ([]Profile, error) {
	out := make([]Profile, 0, len(s.Profiles))
	for _, p := range s.Profiles {
		if p.ID != id {
			out = append(out, p)
		}
	}
	s.Profiles = out
	if s.Settings.LastProfileID != nil && *s.Settings.LastProfileID == id {
		s.Settings.LastProfileID = nil
		_ = s.SaveSettings()
	}
	if err := s.SaveProfiles(); err != nil {
		return nil, err
	}
	return append([]Profile(nil), s.Profiles...), nil
}

// ReorderProfiles 按给定 id 顺序重排配置，未列出的保持原相对次序。
func (s *Store) ReorderProfiles(ids []string) ([]Profile, error) {
	items := s.Profiles
	ordered := make([]Profile, 0, len(items))
	used := make([]bool, len(items))
	for _, id := range ids {
		for i, p := range items {
			if !used[i] && p.ID == id {
				ordered = append(ordered, p)
				used[i] = true
				break
			}
		}
	}
	for i, p := range items {
		if !used[i] {
			ordered = append(ordered, p)
		}
	}
	s.Profiles = ordered
	if err := s.SaveProfiles(); err != nil {
		return nil, err
	}
	return append([]Profile(nil), s.Profiles...), nil
}

// ExportProfiles 把当前配置写成 JSON 文本。
func (s *Store) ExportProfiles() (string, int, error) {
	data, err := json.MarshalIndent(&s.Profiles, "", "  ")
	if err != nil {
		return "", 0, err
	}
	return string(data), len(s.Profiles), nil
}

// ImportProfiles 读取 hppet 配置 JSON（数组或 {profiles:[...]}），追加为新配置。
func (s *Store) ImportProfiles(text []byte) ([]Profile, error) {
	var list []Profile
	if err := json.Unmarshal(text, &list); err != nil {
		var wrapped struct {
			Profiles json.RawMessage `json:"profiles"`
		}
		if err2 := json.Unmarshal(text, &wrapped); err2 != nil || len(wrapped.Profiles) == 0 {
			return nil, fmt.Errorf("文件内容不是有效的配置 JSON")
		}
		if err3 := json.Unmarshal(wrapped.Profiles, &list); err3 != nil {
			return nil, fmt.Errorf("配置格式不匹配：%v", err3)
		}
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("文件里没有可导入的配置")
	}
	usedIDs := make(map[string]bool, len(s.Profiles))
	for _, p := range s.Profiles {
		usedIDs[p.ID] = true
	}
	for _, p := range list {
		id := genID()
		for suffix := 1; usedIDs[id]; suffix++ {
			id = fmt.Sprintf("%s-%d", genID(), suffix)
		}
		usedIDs[id] = true
		p.ID = id
		p.CreatedAt = nowMs()
		s.Profiles = append(s.Profiles, p)
	}
	if err := s.SaveProfiles(); err != nil {
		return nil, err
	}
	return append([]Profile(nil), s.Profiles...), nil
}
