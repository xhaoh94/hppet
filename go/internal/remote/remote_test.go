package remote

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func TestConnectError(t *testing.T) {
	for _, tc := range []struct {
		cause error
		want  string
	}{
		{syscall.ECONNREFUSED, "拒绝连接"},
		{syscall.Errno(10061), "设置 → 远程访问"},
		{syscall.EADDRNOTAVAIL, "本机网络地址"},
		{syscall.ENETUNREACH, "无法到达"},
		{context.DeadlineExceeded, "超时"},
	} {
		err := connectError("192.168.1.2:17444", fmt.Errorf("dial: %w", tc.cause))
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatal(err)
		}
	}
}

func TestPasswordInput(t *testing.T) {
	for _, good := range []string{"012345", "aBcDeF", "A2#b4!", "中文密码六位", "hello world", strings.Repeat("一", 129)} {
		if err := ValidatePassword(good); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"", "12345", "abcDE", "五个中文字", "       ", "12345\xff"} {
		if ValidatePassword(bad) == nil {
			t.Fatal("接受了无效的访问密码")
		}
		if err := Login(nil, Reader{}, []byte(bad)); err == nil {
			t.Fatal("登录前未校验访问密码")
		}
	}
}

func TestHostSourceURL(t *testing.T) {
	if got := HostSourceURL("0.3.1"); got != "https://github.com/xhaoh94/hppet/releases/download/app-v0.3.1/hppet-remote-source-0.3.1.zip" {
		t.Fatal(got)
	}
	for _, version := range []string{"", "v0.3.1", "1.2.3/../file", "https://example.org", "1.2.3\n"} {
		if HostSourceURL(version) != "" {
			t.Fatalf("accepted invalid version %q", version)
		}
	}
}

func TestLAN(t *testing.T) {
	broad := LAN{"Ethernet", 1, netip.MustParsePrefix("10.0.0.1/8")}
	narrow := LAN{"Wi-Fi", 2, netip.MustParsePrefix("10.1.1.2/24")}
	for _, ip := range []string{"10.1.1.2", "10.1.1.0", "10.1.1.255", "10.1.2.1", "8.8.8.8", "::1", "::ffff:10.1.1.4", "10.1.1.3/24", "10.1.1.3:17444", "localhost", ""} {
		if narrow.Allows(ip) {
			t.Errorf("unexpected peer %q", ip)
		}
	}
	if !narrow.Allows("10.1.1.254") {
		t.Fatal("valid peer rejected")
	}
	if got, ok := MatchLAN([]LAN{broad, narrow}, "10.1.1.3"); !ok || got != narrow {
		t.Fatal(got)
	}
	if _, ok := MatchLAN([]LAN{broad, narrow}, "10.1.1.255"); ok {
		t.Fatal("broadcast via broader route")
	}
	if _, ok := MatchLAN([]LAN{broad, narrow}, narrow.IP()); ok {
		t.Fatal("selected another local adapter")
	}
}

func TestFrameRates(t *testing.T) {
	if Presets[1].FPS != 30 || FrameRates != [...]int{24, 30, 60, 120} {
		t.Fatal("帧率档位或默认值有误", FrameRates, Presets[1])
	}
	for _, codec := range Codecs {
		q := Presets[1]
		q.Codec = codec
		for fps := 0; fps <= 144; fps++ {
			q.FPS = fps
			want := fps == 24 || fps == 30 || fps == 60 || fps == 120
			if q.Valid() != want {
				t.Fatalf("%s %d FPS 校验结果有误", codec, fps)
			}
		}
	}
}

func TestCodecFallbacks(t *testing.T) {
	if got := CodecFallbacks(AV1); !slices.Equal(got, []Codec{AV1, H264, H265}) {
		t.Fatal(got)
	}
	if got := CodecFallbacks(Codec(99)); !slices.Equal(got, []Codec{H264, H265, AV1}) {
		t.Fatal(got)
	}
}

func TestSignallingLimits(t *testing.T) {
	for _, s := range []string{"{}", "invalid", "{\"type\":\"offer\",\"sdp\":\"\\u0000\"}", "{\"type\":\"offer\",\"sdp\":\"" + strings.Repeat("a", 16385) + "\"}", strings.Repeat(" ", 32768) + "{}"} {
		if _, err := NewReader(strings.NewReader(s + "\n")).Next(); err == nil {
			t.Fatal("accepted invalid frame")
		}
	}
	for _, q := range Presets {
		if !q.Valid() {
			t.Fatal(q)
		}
	}
	if (Quality{1920, 1080, 60, 51, H264}).Valid() || (Quality{1920, 1080, 144, 50, H265}).Valid() || (Quality{1920, 1080, 30, 8, 3}).Valid() {
		t.Fatal("accepted unsafe encoder settings")
	}
}
