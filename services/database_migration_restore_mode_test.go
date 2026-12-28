package services

import (
	"testing"

	"sublink/database"
	"sublink/internal/restoremode"
	"sublink/internal/testutil"
	"sublink/models"
)

func TestReloadRuntimeStateAfterMigrationSkipsRuntimeReloadInRestoreMode(t *testing.T) {
	oldDB, oldDialect := database.DB, database.Dialect
	db := testutil.OpenMemoryDB(t, "migration_restore_mode")
	if err := db.AutoMigrate(models.SnapshotModels()...); err != nil {
		t.Fatal(err)
	}
	database.DB, database.Dialect = db, database.DialectSQLite
	t.Cleanup(func() {
		database.DB, database.Dialect = oldDB, oldDialect
		testutil.CloseDB(t, db)
	})

	oldReloadScheduler := reloadSchedulerAfterMigration
	oldStartSocks5 := startSocks5AfterMigration
	oldReloadTelegram := reloadTelegramAfterMigration
	oldStopSocks5 := stopSocks5AfterMigration
	t.Cleanup(func() {
		reloadSchedulerAfterMigration = oldReloadScheduler
		startSocks5AfterMigration = oldStartSocks5
		reloadTelegramAfterMigration = oldReloadTelegram
		stopSocks5AfterMigration = oldStopSocks5
	})
	schedulerCalls, socks5Calls, telegramCalls, stopCalls := 0, 0, 0, 0
	reloadSchedulerAfterMigration = func() error {
		schedulerCalls++
		return nil
	}
	startSocks5AfterMigration = func() error {
		socks5Calls++
		return nil
	}
	reloadTelegramAfterMigration = func() {
		telegramCalls++
	}
	stopSocks5AfterMigration = func() {
		stopCalls++
	}

	t.Setenv(restoremode.EnvName, "1")
	if err := reloadRuntimeStateAfterMigration(); err != nil {
		t.Fatal(err)
	}
	if stopCalls != 1 || schedulerCalls != 0 || socks5Calls != 0 || telegramCalls != 0 {
		t.Fatalf("restore mode calls: stop=%d scheduler=%d socks5=%d telegram=%d", stopCalls, schedulerCalls, socks5Calls, telegramCalls)
	}

	t.Setenv(restoremode.EnvName, "")
	if err := reloadRuntimeStateAfterMigration(); err != nil {
		t.Fatal(err)
	}
	if stopCalls != 2 || schedulerCalls != 1 || socks5Calls != 1 || telegramCalls != 1 {
		t.Fatalf("normal mode calls: stop=%d scheduler=%d socks5=%d telegram=%d", stopCalls, schedulerCalls, socks5Calls, telegramCalls)
	}
}
