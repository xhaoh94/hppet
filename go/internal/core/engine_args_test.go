package core

import (
	"slices"
	"strings"
	"testing"
)

func TestQQLiveSTUNIsUDPOnly(t *testing.T) {
	const qq = "stun.qqlive.qq.com:8000"
	const other = "other.example.com:3478"
	for _, tc := range []struct {
		name             string
		appendDefaults   bool
		user, tcp        []string
		wantUDP, wantTCP []string
	}{
		{"defaults", false, nil, nil, nil, nil},
		{"append", true, []string{other}, nil, append(slices.Clone(DefaultSTUNServers), other), nil},
		{"duplicate", false, []string{" " + qq, other, qq}, nil, []string{qq, other}, []string{other}},
		{"only", false, []string{qq}, nil, []string{qq}, []string{}},
		{"custom tcp", false, []string{qq}, []string{other}, []string{qq}, []string{other}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := DefaultProfile()
			p.NetworkName = "test"
			p.STUNAppend, p.STUNServers, p.TCPSTUNServers = tc.appendDefaults, tc.user, tc.tcp
			if tc.appendDefaults {
				tc.wantTCP = slices.DeleteFunc(slices.Clone(tc.wantUDP), func(s string) bool { return s == qq })
			}
			args := BuildArgs(&p)
			android, err := PrepareAndroid(&p)
			if err != nil {
				t.Fatal(err)
			}
			check := func(flag, key string, want []string) {
				t.Helper()
				idx := slices.Index(args, flag)
				if want == nil {
					if idx >= 0 || strings.Contains(android.Config, "\n"+key+" = ") {
						t.Fatalf("unexpected override of %s", flag)
					}
					return
				}
				if idx < 0 {
					t.Fatalf("missing %s", flag)
				}
				end := idx + 1
				for end < len(args) && !strings.HasPrefix(args[end], "-") {
					end++
				}
				if !slices.Equal(args[idx+1:end], want) || !strings.Contains(android.Config, "\n"+key+" = "+tomlStringArray(want)+"\n") {
					t.Fatalf("%s: args=%v, config=%s", flag, args, android.Config)
				}
			}
			check("--stun-servers", "stun_servers", tc.wantUDP)
			check("--tcp-stun-servers", "tcp_stun_servers", tc.wantTCP)
			if tc.appendDefaults && (countFlag(args, qq) != 1 || strings.Count(android.Config, qq) != 1) {
				t.Fatal("missing or duplicated QQLive UDP endpoint")
			}
		})
	}
}

func TestSTUNAppendRespectsExplicitTCPFlag(t *testing.T) {
	p := DefaultProfile()
	p.STUNAppend = true
	p.ExtraArgs = "--tcp-stun-servers tcp.example.com:3478"
	args := BuildArgs(&p)
	if countFlag(args, "--tcp-stun-servers") != 1 || !hasPair(args, "--tcp-stun-servers", "tcp.example.com:3478") {
		t.Fatalf("unexpected TCP STUN flags: %v", args)
	}
}

func TestBuildArgsPassesSTUNServers(t *testing.T) {
	p := DefaultProfile()
	p.NetworkName = "net"
	p.STUNServers = []string{" stun.example.com:3478 ", "", "stun2.example.com:3478"}
	p.STUNServersV6 = []string{"[2001:db8::1]:3478"}
	p.TCPSTUNServers = []string{"tcp.example.com:3478"}

	args := BuildArgs(&p)
	pos := -1
	for i, arg := range args {
		if arg == "--stun-servers" {
			pos = i
			break
		}
	}
	if pos < 0 {
		t.Fatal("missing --stun-servers")
	}
	if args[pos+1] != "stun.example.com:3478" || args[pos+2] != "stun2.example.com:3478" {
		t.Fatalf("stun list = %v", args[pos+1:pos+3])
	}
	if countFlag(args, "--stun-servers") != 1 {
		t.Fatal("--stun-servers should appear once")
	}
	if !hasPair(args, "--stun-servers-v6", "[2001:db8::1]:3478") {
		t.Fatal("missing v6 stun")
	}
	if !hasPair(args, "--tcp-stun-servers", "tcp.example.com:3478") {
		t.Fatal("missing tcp stun")
	}
}

func TestBuildArgsAppendsBuiltinSTUNServers(t *testing.T) {
	p := DefaultProfile()
	p.NetworkName = "net"
	p.STUNAppend = true
	p.STUNServers = []string{"stun.easytier.cn:3478", "custom.example.com:3478"}

	args := BuildArgs(&p)
	pos := -1
	for i, arg := range args {
		if arg == "--stun-servers" {
			pos = i
			break
		}
	}
	if pos < 0 {
		t.Fatal("missing --stun-servers")
	}
	list := []string{}
	for i := pos + 1; i < len(args); i++ {
		if len(args[i]) >= 2 && args[i][:2] == "--" {
			break
		}
		list = append(list, args[i])
	}
	if len(list) != len(DefaultSTUNServers)+1 {
		t.Fatalf("list = %d, want %d", len(list), len(DefaultSTUNServers)+1)
	}
	if list[0] != "stun.easytier.cn:3478" || list[len(list)-1] != "custom.example.com:3478" {
		t.Fatalf("unexpected list: %v", list)
	}
}

func TestBuildArgsUsesDefaults(t *testing.T) {
	p := DefaultProfile()
	args := BuildArgs(&p)
	if !hasFlag(args, "-d") {
		t.Fatal("default profile should use DHCP")
	}
	if !hasPair(args, "--multi-thread", "true") || !hasPair(args, "--private-mode", "true") {
		t.Fatal("multi-thread/private-mode missing")
	}
	if hasFlag(args, "--disable-ipv6") {
		t.Fatal("ipv6 should be enabled by default")
	}
	if !hasPair(args, "--rpc-portal", "127.0.0.1:15888") {
		t.Fatal("rpc portal missing")
	}
}

func TestBuildArgsMapsProfileFields(t *testing.T) {
	p := DefaultProfile()
	p.NetworkName = " net "
	p.NetworkSecret = " sec "
	p.UseDHCP = false
	p.IPv4 = "10.0.0.2/24"
	p.Hostname = "host"
	p.Peers = []string{"tcp://a:1", "   "}
	p.EnableIPv6 = false
	p.Compression = true
	p.ExtraArgs = "--foo bar"

	args := BuildArgs(&p)
	if !hasPair(args, "--network-name", "net") || !hasPair(args, "--network-secret", "sec") {
		t.Fatal("network fields not trimmed")
	}
	if !hasPair(args, "-i", "10.0.0.2/24") || hasFlag(args, "-d") {
		t.Fatal("ipv4 should replace dhcp")
	}
	if !hasPair(args, "--hostname", "host") || !hasPair(args, "-p", "tcp://a:1") {
		t.Fatal("hostname/peer missing")
	}
	if countFlag(args, "-p") != 1 {
		t.Fatal("empty peer should be skipped")
	}
	if !hasPair(args, "--disable-ipv6", "true") {
		t.Fatal("disable-ipv6 should be true")
	}
	if !hasPair(args, "--compression", "zstd") {
		t.Fatal("legacy compression should map to zstd")
	}
	if !hasFlag(args, "--foo") || !hasFlag(args, "bar") {
		t.Fatal("extra args missing")
	}
}

func TestBuildArgsCompressionAlgoWins(t *testing.T) {
	p := DefaultProfile()
	p.Compression = true
	p.CompressionAlgo = "lz4"
	args := BuildArgs(&p)
	if !hasPair(args, "--compression", "lz4") {
		t.Fatal("compressionAlgo should win over legacy bool")
	}
	// 与 Rust 行为一致：algo 为 none 时回退到旧字段 compression。
	p.CompressionAlgo = "none"
	args = BuildArgs(&p)
	if !hasPair(args, "--compression", "zstd") {
		t.Fatal("algo none should fall back to the legacy compression bool")
	}
	p.Compression = false
	args = BuildArgs(&p)
	if hasFlag(args, "--compression") {
		t.Fatal("no compression expected without algo or legacy flag")
	}
}
