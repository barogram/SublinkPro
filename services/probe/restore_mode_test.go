package probe

import (
	"strings"
	"testing"

	"sublink/internal/probewire"
	"sublink/internal/restoremode"
)

func TestExchangeIsBlockedInRestoreMode(t *testing.T) {
	t.Setenv(restoremode.EnvName, "1")
	if _, err := Exchange(1, probewire.Message{}); err == nil || !strings.Contains(err.Error(), "恢复模式") {
		t.Fatalf("Exchange error = %v", err)
	}
}
