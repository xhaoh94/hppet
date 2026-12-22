package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// cliName 返回与内核同目录的 easytier-cli 文件名。
func cliName() string {
	if os.PathSeparator == '\\' {
		return "easytier-cli.exe"
	}
	return "easytier-cli"
}

// FetchPeers 调用 easytier-cli 读取已组网节点（默认 RPC 端口）。
func FetchPeers(corePath string) ([]PeerInfo, error) {
	return FetchPeersAt(corePath, "127.0.0.1:15888")
}

// FetchPeersAt 调用 easytier-cli 读取已组网节点。
func FetchPeersAt(corePath, rpc string) ([]PeerInfo, error) {
	if corePath == "" {
		return nil, nil
	}
	cli := filepath.Join(filepath.Dir(corePath), cliName())
	if _, err := os.Stat(cli); err != nil {
		return nil, fmt.Errorf("当前内核目录里没有 %s，无法读取节点列表", cliName())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cli, "-o", "json", "--rpc-portal", rpc, "peer")
	prepareCommand(cmd)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("读取节点列表超时")
	}
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			stderr := string(exit.Stderr)
			if strings.Contains(stderr, "failed to connect") || strings.Contains(stderr, "10061") {
				return nil, fmt.Errorf("内核没有运行，或 RPC 端口不可用")
			}
			line := strings.Split(strings.TrimSpace(stderr), "\n")[0]
			if line == "" {
				line = "查询节点列表失败"
			}
			return nil, fmt.Errorf("%s", line)
		}
		return nil, fmt.Errorf("调用 easytier-cli 失败：%w", err)
	}

	var raw []map[string]any
	if err := json.Unmarshal(out, &raw); err != nil {
		return nil, fmt.Errorf("解析节点数据失败：%w", err)
	}
	peers := make([]PeerInfo, 0, len(raw))
	for _, item := range raw {
		peers = append(peers, PeerInfo{
			ID:          textField(item, "id"),
			IPv4:        textField(item, "ipv4"),
			CIDR:        textField(item, "cidr"),
			Hostname:    textField(item, "hostname"),
			Cost:        textField(item, "cost"),
			LatMs:       textField(item, "lat_ms"),
			LossRate:    textField(item, "loss_rate"),
			RxBytes:     textField(item, "rx_bytes"),
			TxBytes:     textField(item, "tx_bytes"),
			TunnelProto: textField(item, "tunnel_proto"),
			NatType:     textField(item, "nat_type"),
			Version:     textField(item, "version"),
		})
	}
	return peers, nil
}

// textField 把 JSON 里的数字或字符串统一成字符串。
func textField(m map[string]any, key string) string {
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	switch value := v.(type) {
	case string:
		return value
	case float64:
		if value == float64(int64(value)) {
			return fmt.Sprintf("%d", int64(value))
		}
		return fmt.Sprintf("%v", value)
	default:
		return fmt.Sprintf("%v", value)
	}
}
