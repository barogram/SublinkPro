package scheduler

import (
	"strings"
	"testing"

	"sublink/internal/restoremode"
	"sublink/models"
)

func TestRestoreModeBlocksSpeedTestsAndNodeCheckJobs(t *testing.T) {
	t.Setenv(restoremode.EnvName, "1")

	err := RunSpeedTestWithConfig([]models.Node{{ID: 1, Name: "node"}}, models.TaskTriggerManual, "restore", &SpeedTestConfig{})
	if err == nil || !strings.Contains(err.Error(), "恢复模式") {
		t.Fatalf("RunSpeedTestWithConfig error = %v", err)
	}

	if err := StartNodeCheckJob(1, models.TaskTriggerManual, 0); err == nil || !strings.Contains(err.Error(), "恢复模式") {
		t.Fatalf("StartNodeCheckJob error = %v", err)
	}
}
