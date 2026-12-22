package app

import (
	"fmt"
	"strings"
	"time"
)

// 与 0.2 的 format.rs 一致的展示格式化。

func nowMs() uint64 {
	return uint64(time.Now().UnixMilli())
}

func formatDuration(startedAt *uint64, now uint64) string {
	if startedAt == nil || *startedAt == 0 {
		return "—"
	}
	seconds := uint64(0)
	if now > *startedAt {
		seconds = (now - *startedAt) / 1000
	}
	h := seconds / 3600
	m := (seconds % 3600) / 60
	s := seconds % 60
	if h > 0 {
		return fmt.Sprintf("%d 小时 %d 分", h, m)
	}
	if m > 0 {
		return fmt.Sprintf("%d 分 %d 秒", m, s)
	}
	return fmt.Sprintf("%d 秒", s)
}

func formatDurationHMS(startedAt *uint64, now uint64) string {
	if startedAt == nil || *startedAt == 0 {
		return "--:--:--"
	}
	seconds := uint64(0)
	if now > *startedAt {
		seconds = (now - *startedAt) / 1000
	}
	return fmt.Sprintf("%02d:%02d:%02d", seconds/3600, (seconds%3600)/60, seconds%60)
}

// formatDate 把 ISO 8601 日期格式化成 YYYY-MM-DD，失败时原样返回。
func formatDate(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if t, err := time.Parse(time.RFC3339, value); err == nil {
		return t.Format("2006-01-02")
	}
	return value
}

// formatTimeHMS 把毫秒时间戳格式化成当地 HH:mm:ss。
func formatTimeHMS(ms uint64) string {
	if ms == 0 {
		return ""
	}
	return time.UnixMilli(int64(ms)).Format("15:04:05")
}

func shortPath(path string, keep int) string {
	if path == "" {
		return "未选择"
	}
	runes := []rune(path)
	if len(runes) <= keep {
		return path
	}
	return "…" + string(runes[len(runes)-keep:])
}
