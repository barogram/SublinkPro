package ruleproviders

import (
	"context"
	"strings"
	"testing"

	"sublink/internal/restoremode"
)

func TestRefreshAllIsBlockedInRestoreMode(t *testing.T) {
	t.Setenv(restoremode.EnvName, "1")
	if _, err := RefreshAll(context.Background(), false); err == nil || !strings.Contains(err.Error(), "恢复模式") {
		t.Fatalf("RefreshAll error = %v", err)
	}
}
