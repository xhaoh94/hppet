package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st := LoadStore(dir)
	if !st.Settings.VPNFollowAppExit {
		t.Fatal("new install should default vpnFollowAppExit to true")
	}
	if st.Settings.AutoStart || st.Settings.AutoConnect {
		t.Fatal("new install should not enable autoStart or autoConnect by default")
	}
	if st.Settings.PeerColumns == nil {
		t.Fatal("new install should initialize peerColumns")
	}
	st.Settings.AutoConnect = true
	st.Settings.LastProfileID = stringPtr("abc")
	if err := st.SaveSettings(); err != nil {
		t.Fatal(err)
	}

	again := LoadStore(dir)
	if !again.Settings.AutoConnect {
		t.Fatalf("autoConnect not persisted")
	}
	if again.Settings.LastProfileID == nil || *again.Settings.LastProfileID != "abc" {
		t.Fatalf("lastProfileId not persisted: %v", again.Settings.LastProfileID)
	}
}

func TestLegacySettingsWithoutFollowKey(t *testing.T) {
	dir := t.TempDir()
	legacy := []byte(`{"corePath":"","peerRefreshMs":3000,"enginesDir":"C:/old"}`)
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), legacy, 0o644); err != nil {
		t.Fatal(err)
	}
	st := LoadStore(dir)
	if st.Settings.VPNFollowAppExit {
		t.Fatal("legacy settings without vpnFollowAppExit should stay false")
	}
}

func TestProfilesRoundTrip(t *testing.T) {
	dir := t.TempDir()
	st := LoadStore(dir)
	p := DefaultProfile()
	p.ID, p.Name, p.NetworkName = "p1", "测试", "net"
	p.Peers = []string{"tcp://1.2.3.4:11010"}
	st.Profiles = append(st.Profiles, p)
	if err := st.SaveProfiles(); err != nil {
		t.Fatal(err)
	}

	again := LoadStore(dir)
	if len(again.Profiles) != 1 {
		t.Fatalf("profiles = %d", len(again.Profiles))
	}
	got := again.Profiles[0]
	if got.Name != "测试" || got.NetworkName != "net" || !got.UseDHCP || !got.PrivateMode {
		t.Fatalf("profile mismatch: %+v", got)
	}
	if len(got.Peers) != 1 || got.Peers[0] != "tcp://1.2.3.4:11010" {
		t.Fatalf("peers = %v", got.Peers)
	}
	if again.FindProfile("p1") == nil {
		t.Fatal("FindProfile failed")
	}
}

func stringPtr(s string) *string { return &s }
