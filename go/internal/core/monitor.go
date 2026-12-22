package core

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// 社区公共节点数据来自 info.qtet.cn 的 Uptime Kuma 监控站 status-page API。
const monitorBase = "https://info.qtet.cn/uptime/api/status-page/"

// MonitorItem 是公共节点监控项。
type MonitorItem struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Address *string  `json:"address"`
	Kind    string   `json:"kind"`
	Online  bool     `json:"online"`
	Ping    *int64   `json:"ping"`
	Uptime  *float64 `json:"uptime"`
	Masked  bool     `json:"masked"`
}

// MonitorGroup 是公共节点分组。
type MonitorGroup struct {
	Name     string        `json:"name"`
	Monitors []MonitorItem `json:"monitors"`
}

func isWebGroup(name string) bool {
	lower := strings.ToLower(name)
	for _, needle := range []string{"web", "网站", "控制台", "官网"} {
		if strings.Contains(lower, needle) {
			return true
		}
	}
	return false
}

// extractAddress 从监控项名称里提取 tcp://host:port 之类的节点地址。
func extractAddress(name string) (string, string, bool) {
	idx := strings.Index(name, "://")
	if idx < 0 {
		return "", "", false
	}
	start := idx
	for start > 0 {
		c := name[start-1]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') {
			start--
		} else {
			break
		}
	}
	if start == idx {
		return "", "", false
	}
	scheme := name[start:idx]
	rest := name[idx+3:]
	end := len(rest)
	for i, r := range rest {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '（' || r == '(' || r == '）' || r == ')' || r == '，' || r == ',' || r == '；' || r == ';' {
			end = i
			break
		}
	}
	host := strings.TrimSpace(rest[:end])
	if host == "" {
		return "", "", false
	}
	return scheme + "://" + host, strings.ToLower(scheme), true
}

// FetchMonitorNodes 拉取社区公共节点列表。
func FetchMonitorNodes() ([]MonitorGroup, error) {
	client := &http.Client{Timeout: 25 * time.Second}
	status, err := fetchJSON(client, monitorBase+"easytier")
	if err != nil {
		return nil, fmt.Errorf("获取节点列表失败：%w", err)
	}
	beat, err := fetchJSON(client, monitorBase+"heartbeat/easytier")
	if err != nil {
		beat = nil
	}

	var heartbeats map[string]any
	var uptimes map[string]any
	if beat != nil {
		if m, ok := beat["heartbeatList"].(map[string]any); ok {
			heartbeats = m
		}
		if m, ok := beat["uptimeList"].(map[string]any); ok {
			uptimes = m
		}
	}

	groups := make([]MonitorGroup, 0)
	list, _ := status["publicGroupList"].([]any)
	for _, g := range list {
		group, _ := g.(map[string]any)
		if group == nil {
			continue
		}
		gname, _ := group["name"].(string)
		if gname == "" {
			gname = "节点"
		}
		if isWebGroup(gname) {
			continue
		}
		items, _ := group["monitorList"].([]any)
		monitors := make([]MonitorItem, 0)
		for _, raw := range items {
			item, _ := raw.(map[string]any)
			if item == nil {
				continue
			}
			id := jsonInt64(item["id"])
			name, _ := item["name"].(string)
			address, scheme, ok := extractAddress(name)
			if !ok {
				continue
			}
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(name)), "[web]") {
				continue
			}
			var online bool
			var ping *int64
			if arr, ok := heartbeats[fmt.Sprintf("%d", id)].([]any); ok && len(arr) > 0 {
				if hb, ok := arr[len(arr)-1].(map[string]any); ok {
					if status, ok := hb["status"]; ok && jsonInt64(status) == 1 {
						online = true
					}
					if raw, ok := hb["ping"]; ok && raw != nil {
						if _, isNum := raw.(float64); isNum {
							v := jsonInt64(raw)
							ping = &v
						}
					}
				}
			}
			var uptime *float64
			if raw, ok := uptimes[fmt.Sprintf("%d_24", id)]; ok {
				if v, isNum := raw.(float64); isNum {
					uptime = &v
				}
			}
			addr := address
			monitors = append(monitors, MonitorItem{
				ID:      id,
				Name:    name,
				Address: &addr,
				Kind:    scheme,
				Online:  online,
				Ping:    ping,
				Uptime:  uptime,
				Masked:  strings.Contains(address, "*"),
			})
		}
		if len(monitors) == 0 {
			continue
		}
		// 在线的排前，延迟低的在前。
		for i := 1; i < len(monitors); i++ {
			for j := i; j > 0 && monitorBefore(monitors[j], monitors[j-1]); j-- {
				monitors[j], monitors[j-1] = monitors[j-1], monitors[j]
			}
		}
		groups = append(groups, MonitorGroup{Name: gname, Monitors: monitors})
	}
	return groups, nil
}

func monitorBefore(a, b MonitorItem) bool {
	if a.Online != b.Online {
		return a.Online
	}
	const maxInt64 = int64(^uint64(0) >> 1)
	pa, pb := maxInt64, maxInt64
	if a.Ping != nil {
		pa = *a.Ping
	}
	if b.Ping != nil {
		pb = *b.Ping
	}
	return pa < pb
}

func fetchJSON(client *http.Client, url string) (map[string]any, error) {
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func jsonInt64(v any) int64 {
	switch value := v.(type) {
	case float64:
		return int64(value)
	case int64:
		return value
	case int:
		return int64(value)
	case json.Number:
		n, _ := value.Int64()
		return n
	}
	return 0
}
