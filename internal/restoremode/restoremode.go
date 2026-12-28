// Package restoremode reports whether the process must stay in restore
// isolation: no background tasks, external probes, notifications, or proxies.
package restoremode

import (
	"os"
	"strings"
)

// EnvName is the environment variable that enables restore mode.
const EnvName = "SUBLINK_RESTORE_MODE"

// Enabled reports whether SUBLINK_RESTORE_MODE is set to 1, true, yes, or on.
func Enabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(EnvName))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
