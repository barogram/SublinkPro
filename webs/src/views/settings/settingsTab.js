export function getSettingsTab(target, isAdmin) {
  if (target === 'globalNodeProcessing') return 4;
  if (target === 'probes' && isAdmin) return 11;
  if (target === 'clients' && isAdmin) return 10;
  if (target === 'ai') return 5;
  if (target === 'backup' && isAdmin) return 8;
  if (target === 'databaseMigration' && isAdmin) return 9;
}
