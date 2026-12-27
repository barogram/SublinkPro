import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Box,
  Button,
  Chip,
  CircularProgress,
  Dialog,
  DialogTitle,
  DialogContent,
  DialogActions,
  IconButton,
  MenuItem,
  Stack,
  Switch,
  TextField,
  Typography
} from '@mui/material';
import Up from '@mui/icons-material/ArrowUpward';
import Down from '@mui/icons-material/ArrowDownward';
import Add from '@mui/icons-material/Add';
import { saveProfileClients, useProfileClients } from 'api/profileClients';

import { engines, nodesOnly, supportsNodes, matchesProfile } from 'api/profileFormats';
import { getScripts } from 'api/scripts';
import { getTemplates } from 'api/templates';
import useSWR from 'swr';
const platforms = ['Windows', 'macOS', 'Linux', 'iOS', 'Android', 'OpenWrt', 'tvOS', 'FreeBSD'];

export default function ProfileClients({ showMessage }) {
  const { t } = useTranslation();
  const { data, error, mutate } = useProfileClients();
  const [draft, setDraft] = useState(null);
  const [editing, setEditing] = useState(null);
  const [busy, setBusy] = useState(false);
  const { data: templates = [], error: templateError } = useSWR(
    editing ? 'profile-template-list' : null,
    async () => (await getTemplates()).data || []
  );
  const { data: scripts = [], error: scriptError } = useSWR(
    editing && ['yaml', 'stash'].includes(editing.engine) ? 'profile-script-list' : null,
    async () => (await getScripts()).data || []
  );
  if (error) return <Alert severity="error">{t('profileClients.loadError')}</Alert>;
  if (!data) return <CircularProgress />;
  const list = draft ?? data;
  const existing = editing && editing.index < data.length;
  const update = (i, v) => setDraft(list.map((row, j) => (i === j ? v : row)));
  function move(i, to) {
    const next = [...list];
    [next[i], next[to]] = [next[to], next[i]];
    setDraft(next);
  }
  async function save() {
    setBusy(true);
    try {
      const response = await saveProfileClients(list);
      await mutate(response.data, false);
      setDraft(null);
      showMessage(t('profileClients.saved'));
    } catch (e) {
      showMessage(e.message || t('profileClients.invalid'), 'error');
    } finally {
      setBusy(false);
    }
  }
  function apply(e) {
    e.preventDefault();
    const { index, ...row } = editing;
    const entry = {
      ...row,
      agent_keywords: (row.agent_keywords || '')
        .split(/[,，]/)
        .map((k) => k.trim())
        .filter(Boolean),
      name: row.name.trim(),
      aliases: row.aliases.split(/[,，\s]+/).filter(Boolean),
      filename: row.filename.trim()
    };
    if (index === list.length) setDraft([...list, entry]);
    else update(index, entry);
    setEditing(null);
  }
  return (
    <Stack spacing={2}>
      <Typography variant="body2" color="text.secondary">
        {t('profileClients.help')}
      </Typography>
      <Stack direction="row" gap={1} flexWrap="wrap">
        <Button
          disabled={busy}
          variant="outlined"
          startIcon={<Add />}
          onClick={() => setEditing({ index: list.length, name: '', client: '', engine: 'yaml', aliases: '', filename: '', enabled: true })}
        >
          {t('profileClients.add')}
        </Button>
        <Box sx={{ flex: 1 }} />
        <Button disabled={!draft || busy} onClick={() => setDraft(null)}>
          {t('common.cancel')}
        </Button>
        <Button disabled={!draft || busy} variant="contained" onClick={save}>
          {t('profileClients.save')}
        </Button>
      </Stack>
      {list.map((row, i) => (
        <Stack
          key={i}
          direction={{ xs: 'column', sm: 'row' }}
          alignItems={{ sm: 'center' }}
          gap={1}
          sx={{ border: 1, borderColor: 'divider', borderRadius: 2, p: 1.5 }}
        >
          <Box sx={{ flex: 1, minWidth: 0, overflowWrap: 'anywhere' }}>
            <Stack direction="row" alignItems="center" gap={1} flexWrap="wrap">
              <Typography variant="h5">{row.name}</Typography>
              <Chip size="small" label={engines[row.engine]} />
            </Stack>
            <Typography color="text.secondary" variant="body2" component="div" sx={{ mt: 0.5 }}>
              {[row.client, ...(row.aliases || [])].join(' · ')}
              {row.platforms?.length ? ' · ' + row.platforms.join(' / ') : ''}
              {row.default_template &&
                ' · ' + (row.default_template === nodesOnly ? t('profileClients.nodes') : row.default_template.split('/').pop())}
              {row.filename && ' → ' + row.filename}
            </Typography>
          </Box>
          <Stack direction="row" alignItems="center" spacing={0.5}>
            <IconButton
              size="small"
              disabled={busy || !i}
              aria-label={t('profileClients.up') + ' ' + row.name}
              onClick={() => move(i, i - 1)}
            >
              <Up fontSize="small" />
            </IconButton>
            <IconButton
              size="small"
              disabled={busy || i === list.length - 1}
              aria-label={t('profileClients.down') + ' ' + row.name}
              onClick={() => move(i, i + 1)}
            >
              <Down fontSize="small" />
            </IconButton>
            <Switch
              checked={row.enabled}
              disabled={busy}
              slotProps={{ input: { 'aria-label': row.name } }}
              onChange={(e) => update(i, { ...row, enabled: e.target.checked })}
            />
            <Button
              disabled={busy}
              onClick={() =>
                setEditing({
                  ...row,
                  agent_keywords: (row.agent_keywords || []).join(', '),
                  index: i,
                  aliases: (row.aliases || []).join(', ')
                })
              }
            >
              {t('common.edit')}
            </Button>
          </Stack>
        </Stack>
      ))}
      {editing && (
        <Dialog open onClose={() => setEditing(null)} maxWidth="sm" fullWidth>
          <form onSubmit={apply}>
            <DialogTitle>{existing ? t('profileClients.edit') : t('profileClients.add')}</DialogTitle>
            <DialogContent>
              <Stack spacing={2} sx={{ pt: 1 }}>
                {['name', 'client', 'engine', 'aliases', 'filename'].map((k) => (
                  <TextField
                    key={k}
                    required={['name', 'client', 'engine'].includes(k)}
                    label={t('profileClients.' + k)}
                    value={editing[k]}
                    select={k === 'engine'}
                    disabled={existing && ['client', 'engine'].includes(k)}
                    helperText={['client', 'aliases', 'filename'].includes(k) ? t('profileClients.' + k + 'Help') : undefined}
                    onChange={(e) =>
                      setEditing({ ...editing, [k]: e.target.value, ...(k === 'engine' ? { default_template: '', script_id: 0 } : {}) })
                    }
                  >
                    {k === 'engine'
                      ? Object.entries(engines).map(([key, label]) => (
                          <MenuItem key={key} value={key}>
                            {label}
                          </MenuItem>
                        ))
                      : undefined}
                  </TextField>
                ))}
                <TextField
                  select
                  label={t('profileClients.platforms')}
                  slotProps={{ select: { multiple: true } }}
                  value={editing.platforms || []}
                  onChange={(e) => setEditing({ ...editing, platforms: e.target.value })}
                >
                  {platforms.map((v) => (
                    <MenuItem key={v} value={v}>
                      {v}
                    </MenuItem>
                  ))}
                </TextField>
                <TextField
                  label={t('profileClients.agent')}
                  helperText={t('profileClients.agentHelp')}
                  value={editing.agent_keywords || ''}
                  onChange={(e) => setEditing({ ...editing, agent_keywords: e.target.value })}
                />
                {['yaml', 'stash'].includes(editing.engine) && (
                  <>
                    {scriptError && <Alert severity="error">{t('profileClients.scriptError')}</Alert>}
                    <TextField
                      select
                      label={t('profileClients.script')}
                      helperText={t('profileClients.scriptHelp')}
                      value={editing.script_id || 0}
                      onChange={(e) => setEditing({ ...editing, script_id: e.target.value })}
                    >
                      <MenuItem value={0}>{t('subscriptions.form.basic.clashTemplateNone')}</MenuItem>
                      {scripts.map((s) => (
                        <MenuItem key={s.id} value={s.id}>
                          {s.name}
                        </MenuItem>
                      ))}
                    </TextField>
                  </>
                )}
                <TextField
                  select
                  label={t('profileClients.mode')}
                  value={editing.default_template === nodesOnly ? 'nodes' : 'full'}
                  disabled={!supportsNodes(editing.engine)}
                  onChange={(e) => setEditing({ ...editing, default_template: e.target.value === 'nodes' ? nodesOnly : '' })}
                >
                  <MenuItem value="full">{t('profileClients.full')}</MenuItem>
                  {supportsNodes(editing.engine) && <MenuItem value="nodes">{t('profileClients.nodes')}</MenuItem>}
                </TextField>
                {templateError && <Alert severity="error">{t('profileClients.templateError')}</Alert>}
                <TextField
                  select
                  disabled={editing.default_template === nodesOnly}
                  label={t('profileClients.default')}
                  helperText={t('profileClients.defaultHelp')}
                  value={editing.default_template || ''}
                  onChange={(e) => setEditing({ ...editing, default_template: e.target.value })}
                >
                  <MenuItem value="">{t('subscriptions.form.basic.clashTemplateNone')}</MenuItem>
                  {editing.default_template === nodesOnly && <MenuItem value={nodesOnly}>{t('profileClients.nodes')}</MenuItem>}
                  {templates
                    .filter((item) => matchesProfile(item, editing.engine))
                    .map(({ file }) => (
                      <MenuItem key={file} value={'./template/' + file}>
                        {file}
                      </MenuItem>
                    ))}
                </TextField>
              </Stack>
            </DialogContent>
            <DialogActions>
              <Button onClick={() => setEditing(null)}>{t('common.cancel')}</Button>
              <Button type="submit" variant="contained">
                {t('common.confirm')}
              </Button>
            </DialogActions>
          </form>
        </Dialog>
      )}
    </Stack>
  );
}
