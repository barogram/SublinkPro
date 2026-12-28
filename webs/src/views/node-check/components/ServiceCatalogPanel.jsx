import { useCallback, useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Box,
  Button,
  Checkbox,
  Chip,
  CircularProgress,
  FormControl,
  FormControlLabel,
  InputLabel,
  MenuItem,
  OutlinedInput,
  Paper,
  Select,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  TextField,
  Typography
} from '@mui/material';
import {
  getServiceCatalog,
  getServiceCatalogVersion,
  getServiceCatalogVersions,
  previewServiceCatalog,
  publishServiceCatalog,
  saveServiceCatalogPolicy
} from 'api/serviceCatalog';

const ENTRY_LIMIT = 100;

function SummaryCards({ summary, t }) {
  if (!summary) return null;
  const counts = [
    ['totalLines', summary.totalLines],
    ['qualified', summary.qualified],
    ['lowSpeed', summary.lowSpeed],
    ['notMeasured', summary.notMeasured],
    ['staleSpeed', summary.staleSpeed],
    ['staleConnectivity', summary.staleConnectivity],
    ['unreachable', summary.unreachable],
    ['isolated', summary.isolated],
    ['genericEntries', summary.genericEntries],
    ['serviceEntries', summary.serviceEntries],
    ['totalEntries', summary.totalEntries]
  ];
  return (
    <Box
      sx={{
        display: 'grid',
        gridTemplateColumns: 'repeat(auto-fit, minmax(118px, 1fr))',
        gap: 1
      }}
    >
      {counts.map(([key, value]) => (
        <Paper variant="outlined" key={key} sx={{ p: 1.25 }}>
          <Typography variant="caption" color="text.secondary" sx={{ display: 'block' }}>
            {t(`detectionCenter.catalog.counts.${key}`)}
          </Typography>
          <Typography variant="h6" component="p" sx={{ lineHeight: 1.3 }}>
            {value ?? 0}
          </Typography>
        </Paper>
      ))}
    </Box>
  );
}

export default function ServiceCatalogPanel({ notify }) {
  const { t } = useTranslation();
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [policy, setPolicy] = useState(null);
  const [active, setActive] = useState(null);
  const [versions, setVersions] = useState([]);
  const [selectedVersion, setSelectedVersion] = useState('');
  const [detail, setDetail] = useState(null);
  const [preview, setPreview] = useState(null);
  const [entryFilter, setEntryFilter] = useState('all');

  const loadVersion = useCallback(async (version) => {
    if (!version) {
      setDetail(null);
      return;
    }
    const response = await getServiceCatalogVersion(version);
    setDetail(response.data);
  }, []);

  const load = useCallback(async () => {
    setError('');
    setLoading(true);
    try {
      const [catalogResponse, versionsResponse] = await Promise.all([getServiceCatalog(), getServiceCatalogVersions()]);
      const data = catalogResponse.data || {};
      setPolicy(data.policy || {});
      setActive(data.active || null);
      const items = versionsResponse.data?.items || [];
      setVersions(items);
      const nextVersion = data.active?.version || items[0]?.version || '';
      setSelectedVersion(nextVersion ? String(nextVersion) : '');
      await loadVersion(nextVersion);
    } catch (err) {
      setError(err.message || t('detectionCenter.catalog.loadFailed'));
    } finally {
      setLoading(false);
    }
  }, [loadVersion, t]);

  useEffect(() => {
    load();
  }, [load]);

  const serviceLabels = useMemo(() => {
    const map = new Map();
    (detail?.policy?.services || policy?.services || []).forEach((item) => map.set(item.key, item.label || item.key));
    return map;
  }, [detail, policy]);

  const entries = useMemo(() => detail?.entries || [], [detail]);
  const visibleEntries = useMemo(() => {
    let list = entries;
    if (entryFilter === 'generic') list = list.filter((entry) => !entry.service);
    else if (entryFilter !== 'all') list = list.filter((entry) => entry.service === entryFilter);
    return list.slice(0, ENTRY_LIMIT);
  }, [entries, entryFilter]);

  const updateService = (key, enabled) => {
    setPolicy((prev) => ({
      ...prev,
      services: (prev?.services || []).map((item) => (item.key === key ? { ...item, enabled } : item))
    }));
  };

  const run = async (operation, message) => {
    setBusy(true);
    try {
      const result = await operation();
      if (message) notify?.(message);
      return result;
    } catch (err) {
      notify?.(err.message || t('detectionCenter.operationFailed'), 'error');
      return null;
    } finally {
      setBusy(false);
    }
  };

  const handleSave = () =>
    run(async () => {
      const response = await saveServiceCatalogPolicy(policy);
      setPolicy(response.data);
      return response;
    }, t('common.saveSuccess'));

  const handlePreview = () =>
    run(async () => {
      const response = await previewServiceCatalog(policy);
      setPreview(response.data);
      return response;
    }, t('detectionCenter.catalog.previewDone'));

  const handlePublish = () => {
    if (!window.confirm(t('detectionCenter.catalog.confirmPublish'))) return;
    run(async () => {
      const response = await publishServiceCatalog(policy);
      setPreview(null);
      await load();
      return response;
    }, t('detectionCenter.catalog.published'));
  };

  const handleVersionChange = async (version) => {
    setSelectedVersion(version);
    setBusy(true);
    try {
      await loadVersion(version);
    } catch (err) {
      notify?.(err.message || t('detectionCenter.catalog.loadFailed'), 'error');
    } finally {
      setBusy(false);
    }
  };

  if (loading && !policy) {
    return (
      <Box sx={{ textAlign: 'center', py: 4 }}>
        <CircularProgress size={28} />
      </Box>
    );
  }

  const currentSummary = detail?.summary || active?.summary || null;

  return (
    <Stack spacing={2}>
      {error && <Alert severity="error">{error}</Alert>}
      {!policy?.services?.length && !loading && <Alert severity="warning">{t('detectionCenter.catalog.empty')}</Alert>}
      <Paper variant="outlined" sx={{ p: 1.5 }}>
        <Stack spacing={1.5}>
          <Typography variant="subtitle2">{t('detectionCenter.catalog.policy')}</Typography>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1.5}>
            <TextField
              type="number"
              size="small"
              label={t('detectionCenter.catalog.minSpeed')}
              value={policy?.minSpeedKiBps ?? 0}
              onChange={(event) => setPolicy((prev) => ({ ...prev, minSpeedKiBps: Number(event.target.value) || 0 }))}
              inputProps={{ min: 0, step: 1 }}
              helperText={t('detectionCenter.catalog.minSpeedHint')}
            />
            <TextField
              type="number"
              size="small"
              label={t('detectionCenter.catalog.speedAge')}
              value={policy?.maxSpeedAgeHours ?? 48}
              onChange={(event) => setPolicy((prev) => ({ ...prev, maxSpeedAgeHours: Number(event.target.value) || 0 }))}
              inputProps={{ min: 1 }}
            />
            <TextField
              type="number"
              size="small"
              label={t('detectionCenter.catalog.connectivityAge')}
              value={policy?.maxConnectivityAgeHours ?? 48}
              onChange={(event) => setPolicy((prev) => ({ ...prev, maxConnectivityAgeHours: Number(event.target.value) || 0 }))}
              inputProps={{ min: 1 }}
            />
            <TextField
              type="number"
              size="small"
              label={t('detectionCenter.catalog.unlockAge')}
              value={policy?.maxUnlockAgeHours ?? 48}
              onChange={(event) => setPolicy((prev) => ({ ...prev, maxUnlockAgeHours: Number(event.target.value) || 0 }))}
              inputProps={{ min: 1 }}
            />
          </Stack>
          <Box>
            <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mb: 0.5 }}>
              {t('detectionCenter.catalog.services')}
            </Typography>
            <Stack direction="row" flexWrap="wrap" gap={0.5}>
              {(policy?.services || []).map((service) => (
                <FormControlLabel
                  key={service.key}
                  control={
                    <Checkbox
                      size="small"
                      checked={!!service.enabled}
                      onChange={(event) => updateService(service.key, event.target.checked)}
                    />
                  }
                  label={service.label || service.key}
                />
              ))}
            </Stack>
          </Box>
          <Stack direction="row" spacing={1} flexWrap="wrap">
            <Button size="small" variant="outlined" disabled={busy} onClick={handleSave}>
              {t('common.save')}
            </Button>
            <Button size="small" variant="outlined" disabled={busy} onClick={handlePreview}>
              {t('detectionCenter.catalog.preview')}
            </Button>
            <Button size="small" variant="contained" disabled={busy} onClick={handlePublish}>
              {t('detectionCenter.catalog.publish')}
            </Button>
            {busy && <CircularProgress size={20} />}
          </Stack>
        </Stack>
      </Paper>

      <SummaryCards summary={preview?.summary || currentSummary} t={t} />

      {currentSummary?.services?.length > 0 && (
        <TableContainer component={Paper} variant="outlined" sx={{ overflowX: 'auto' }}>
          <Table size="small">
            <TableHead>
              <TableRow>
                <TableCell>{t('detectionCenter.catalog.service')}</TableCell>
                <TableCell align="right">{t('detectionCenter.catalog.plannedLines')}</TableCell>
                <TableCell align="right">{t('detectionCenter.catalog.actualLines')}</TableCell>
                <TableCell align="right">{t('detectionCenter.catalog.validReceipts')}</TableCell>
                <TableCell align="right">{t('detectionCenter.catalog.entryCount')}</TableCell>
                <TableCell align="right">{t('detectionCenter.catalog.missing')}</TableCell>
                <TableCell align="right">{t('detectionCenter.catalog.manualOnly')}</TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {currentSummary.services.map((service) => (
                <TableRow key={service.key}>
                  <TableCell>{service.label || service.key}</TableCell>
                  <TableCell align="right">{service.plannedLines}</TableCell>
                  <TableCell align="right">{service.actualLines}</TableCell>
                  <TableCell align="right">{service.validReceipts}</TableCell>
                  <TableCell align="right">{service.entryCount}</TableCell>
                  <TableCell align="right">{service.missing}</TableCell>
                  <TableCell align="right">{service.manualOnly}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </TableContainer>
      )}

      {preview && (
        <Alert severity="info">
          {t('detectionCenter.catalog.previewResult', {
            generic: preview.summary.genericEntries,
            service: preview.summary.serviceEntries
          })}
        </Alert>
      )}

      <Paper variant="outlined" sx={{ p: 1.5 }}>
        <Stack direction={{ xs: 'column', sm: 'row' }} spacing={1} alignItems={{ sm: 'center' }} sx={{ mb: 1 }}>
          <Typography variant="subtitle2" sx={{ flex: 1 }}>
            {t('detectionCenter.catalog.entries')}
          </Typography>
          <FormControl size="small" sx={{ minWidth: 150 }}>
            <InputLabel id="catalog-version-label">{t('detectionCenter.catalog.version')}</InputLabel>
            <Select
              labelId="catalog-version-label"
              value={selectedVersion}
              label={t('detectionCenter.catalog.version')}
              onChange={(event) => handleVersionChange(event.target.value)}
              disabled={busy}
            >
              {versions.map((item) => (
                <MenuItem key={item.version} value={String(item.version)}>
                  v{item.version}
                  {item.active ? ` · ${t('detectionCenter.catalog.active')}` : ''}
                </MenuItem>
              ))}
            </Select>
          </FormControl>
          <FormControl size="small" sx={{ minWidth: 160 }}>
            <InputLabel id="catalog-filter-label">{t('detectionCenter.catalog.serviceFilter')}</InputLabel>
            <Select
              labelId="catalog-filter-label"
              value={entryFilter}
              label={t('detectionCenter.catalog.serviceFilter')}
              onChange={(event) => setEntryFilter(event.target.value)}
              input={<OutlinedInput label={t('detectionCenter.catalog.serviceFilter')} />}
            >
              <MenuItem value="all">{t('detectionCenter.catalog.allEntries')}</MenuItem>
              <MenuItem value="generic">{t('detectionCenter.catalog.generic')}</MenuItem>
              {(detail?.policy?.services || policy?.services || [])
                .filter((item) => item.enabled)
                .map((item) => (
                  <MenuItem key={item.key} value={item.key}>
                    {item.label || item.key}
                  </MenuItem>
                ))}
            </Select>
          </FormControl>
        </Stack>
        {!entries.length ? (
          <Typography color="text.secondary" sx={{ py: 2, textAlign: 'center' }}>
            {t('detectionCenter.catalog.noEntries')}
          </Typography>
        ) : (
          <TableContainer sx={{ maxHeight: 420, overflow: 'auto' }}>
            <Table stickyHeader size="small">
              <TableHead>
                <TableRow>
                  <TableCell>{t('detectionCenter.catalog.name')}</TableCell>
                  <TableCell>{t('detectionCenter.catalog.service')}</TableCell>
                  <TableCell>{t('detectionCenter.catalog.region')}</TableCell>
                  <TableCell>{t('detectionCenter.catalog.exitType')}</TableCell>
                  <TableCell align="right">{t('detectionCenter.catalog.lineId')}</TableCell>
                  <TableCell align="right">{t('detectionCenter.catalog.index')}</TableCell>
                </TableRow>
              </TableHead>
              <TableBody>
                {visibleEntries.map((entry) => (
                  <TableRow key={`${entry.service || 'generic'}-${entry.lineId}-${entry.name}`}>
                    <TableCell sx={{ overflowWrap: 'anywhere' }}>
                      {entry.name}{' '}
                      {entry.locked && (
                        <Chip size="small" label={t('detectionCenter.catalog.locked')} variant="outlined" sx={{ ml: 0.5 }} />
                      )}
                    </TableCell>
                    <TableCell>
                      {entry.service ? serviceLabels.get(entry.service) || entry.service : t('detectionCenter.catalog.generic')}
                    </TableCell>
                    <TableCell>{entry.region || '—'}</TableCell>
                    <TableCell>{entry.exitType ? t(`detectionCenter.catalog.exitTypes.${entry.exitType}`) : '—'}</TableCell>
                    <TableCell align="right">{entry.lineId}</TableCell>
                    <TableCell align="right">{entry.index}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          </TableContainer>
        )}
        {entries.length > ENTRY_LIMIT && (
          <Typography variant="caption" color="text.secondary" sx={{ display: 'block', mt: 1 }}>
            {t('detectionCenter.catalog.showLimit', { total: entries.length, limit: ENTRY_LIMIT })}
          </Typography>
        )}
      </Paper>
    </Stack>
  );
}
