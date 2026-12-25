//go:build linux && !android

package remote

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// LockAfterSupported reports whether logind exposes an active local user
// graphics session that can be locked after a remote session ends.
func LockAfterSupported() bool {
	ctx := context.Background()
	uid := strconv.Itoa(os.Getuid())
	out, err := exec.CommandContext(ctx, "/usr/bin/loginctl", "show-user", uid, "-p", "Sessions", "--value").Output()
	ids := strings.Fields(string(out))
	if err != nil || len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		out, err := exec.CommandContext(ctx, "/usr/bin/loginctl", "show-session", id,
			"-p", "Active", "-p", "Remote", "-p", "User", "-p", "Type", "-p", "Class").Output()
		if err != nil {
			continue
		}
		values := map[string]string{}
		for line := range strings.SplitSeq(string(out), "\n") {
			key, value, _ := strings.Cut(line, "=")
			if key != "" {
				values[key] = value
			}
		}
		if values["User"] == uid && values["Active"] == "yes" && values["Remote"] == "no" &&
			values["Class"] == "user" && (values["Type"] == "wayland" || values["Type"] == "x11") {
			return true
		}
	}
	return false
}
