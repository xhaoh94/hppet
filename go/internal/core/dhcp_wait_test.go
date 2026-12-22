package core

import (
	"encoding/json"
	"testing"
)

func TestAndroidDHCPWaitAndFixedAddress(t *testing.T) {
	p := DefaultProfile()
	p.ID, p.NetworkName, p.NetworkSecret = "test", "test", "test"
	p.IPv4 = "10.0.0.2/24"
	for _, dhcp := range []bool{true, false} {
		p.UseDHCP = dhcp
		payload, err := BuildAndroidStartPayload(&p, "test.so", "test", false)
		if err != nil {
			t.Fatal(err)
		}
		var args androidStartPayload
		if err := json.Unmarshal([]byte(payload), &args); err != nil {
			t.Fatal(err)
		}
		if args.WaitForIPMs != 30000 || (args.IPv4 == nil) != dhcp {
			t.Fatalf("DHCP=%t，等待上限 %d，是否省略固定地址 %t", dhcp, args.WaitForIPMs, args.IPv4 == nil)
		}
	}
}

func TestAndroidStatusUnavailabilityIsNotAStop(t *testing.T) {
	for _, raw := range []map[string]any{
		{}, {"running": "false"}, {"running": false, "unavailable": true},
	} {
		if _, err := androidStatusFromSnapshot(raw); err == nil {
			t.Fatalf("未识别无效状态 %v", raw)
		}
	}
	stopped, err := androidStatusFromSnapshot(map[string]any{"running": false})
	if err != nil || stopped.HasSession() {
		t.Fatal("未识别已停止的会话")
	}
}

func TestAndroidReadsOnlyActiveNetwork(t *testing.T) {
	raw := `{"map":{"hppet-a":{"my_node_info":{"peer_id":1}},"hppet-b":{"my_node_info":{"peer_id":2}}}}`
	peers, err := parseAndroidPeersForInstance(raw, "hppet-b")
	if err != nil || len(peers) != 1 || peers[0].ID != "2" {
		t.Fatalf("读取到了其他会话 %+v %v", peers, err)
	}
	for _, name := range []string{"", "hppet-c"} {
		peers, err := parseAndroidPeersForInstance(raw, name)
		if err != nil || len(peers) != 0 {
			t.Fatalf("错误回退到其他会话 %+v %v", peers, err)
		}
	}
}
