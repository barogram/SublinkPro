import { useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Alert,
  Button,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  Divider,
  FormControlLabel,
  MenuItem,
  Stack,
  Switch,
  TextField,
  Typography
} from '@mui/material';
import { changeProbe, useProbes } from 'api/probes';

export default function Probes({ showMessage }) {
  const { t } = useTranslation();
  const { data, error, mutate } = useProbes();
  const [draft, setDraft] = useState(null);
  const [dialog, setDialog] = useState(null);
  const [url, setURL] = useState(window.location.origin);
  const [name, setName] = useState('');
  const [busy, setBusy] = useState(false);
  if (error && !data) return <Alert severity="error">{t('probe.error')}</Alert>;
  if (!data) return <CircularProgress />;
  const policy = draft ?? data.policy;
  const selected = data.devices.find((d) => d.id === policy.agent);
  const update = (patch) => setDraft({ ...policy, ...patch });
  const close = () => {
    setDialog(null);
    setName('');
    setURL(window.location.origin);
  };
  const change = async (body) => {
    if (busy) return;
    setBusy(true);
    try {
      const response = await changeProbe(body);
      if (body.action === 'register') setDialog({ token: response.token });
      else if (body.action === 'reveal') {
        setDialog({ ...dialog, token: response.token, visible: true });
        return;
      } else {
        close();
        if (body.action === 'save' || body.action === 'remove') setDraft(null);
        showMessage(t('probe.saved'));
      }
      await mutate();
    } catch (e) {
      showMessage(e.message || t('probe.error'), 'error');
    } finally {
      setBusy(false);
    }
  };
  const invalid =
    policy.timeout < 2 ||
    policy.timeout > 30 ||
    policy.parallel < 1 ||
    policy.parallel > 12 ||
    !Number.isInteger(policy.parallel) ||
    !Number.isInteger(policy.timeout);
  return (
    <Stack spacing={2.5}>
      <Stack direction="row" justifyContent="space-between" alignItems="center">
        <Typography variant="h4">{t('probe.title')}</Typography>
        <Button variant="outlined" disabled={busy} onClick={() => setDialog({ register: true })}>
          {t('probe.add')}
        </Button>
      </Stack>
      {error && <Alert severity="warning">{t('probe.error')}</Alert>}
      {data.devices.length === 0 && <Typography color="text.secondary">{t('probe.empty')}</Typography>}
      {data.devices.map((d) => (
        <Stack key={d.id} direction="row" flexWrap="wrap" alignItems="center" gap={1.5}>
          <Typography variant="subtitle1" sx={{ overflowWrap: 'anywhere' }}>
            {d.name}
          </Typography>
          <Chip
            size="small"
            color={d.online ? 'success' : 'default'}
            label={t(d.online ? 'probe.online' : d.seen ? 'probe.offline' : 'probe.pending')}
          />
          {d.id === data.policy.agent && <Chip size="small" color="primary" variant="outlined" label={t('probe.active')} />}
          <Typography variant="body2" color="text.secondary" sx={{ flex: 1 }}>
            {d.platform} {d.seen ? new Date(d.seen * 1000).toLocaleString() : ''}
          </Typography>
          {d.online && d.connectedURL && d.connectedURL !== d.url && <Chip size="small" color="warning" label={t('probe.pendingURL')} />}
          <Button
            size="small"
            disabled={busy}
            onClick={() => {
              setURL(d.url || window.location.origin);
              setDialog({ edit: d });
            }}
          >
            {t('probe.edit')}
          </Button>
          <Button
            color="error"
            size="small"
            disabled={busy || data.busy || d.id === data.policy.agent}
            onClick={() => setDialog({ remove: d })}
          >
            {t('probe.revoke')}
          </Button>
        </Stack>
      ))}
      <Divider />
      <Typography variant="h4">{t('probe.assignment')}</Typography>
      {data.busy && <Alert severity="info">{t('probe.busy')}</Alert>}
      <TextField select fullWidth label={t('probe.executor')} value={policy.agent} onChange={(e) => update({ agent: e.target.value })}>
        <MenuItem value={0}>{t('probe.local')}</MenuItem>
        {data.devices.map((d) => (
          <MenuItem key={d.id} value={d.id} disabled={!d.online}>
            {d.name} · {t(d.online ? 'probe.online' : 'probe.offline')}
          </MenuItem>
        ))}
      </TextField>
      {policy.agent !== 0 ? (
        <>
          {!selected?.online && <Alert severity="warning">{t('probe.offlineError')}</Alert>}
          <Typography color="text.secondary">{t('probe.scope')}</Typography>
          <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
            {['timeout', 'parallel'].map((k) => (
              <TextField
                key={k}
                fullWidth
                type="number"
                label={t('probe.' + k)}
                value={policy[k]}
                slotProps={{ htmlInput: { min: k === 'timeout' ? 2 : 1, max: k === 'timeout' ? 30 : 12 } }}
                onChange={(e) => update({ [k]: Number(e.target.value) })}
              />
            ))}
          </Stack>
          <Stack>
            <FormControlLabel
              label={t('probe.download')}
              control={<Switch checked={policy.download} onChange={(e) => update({ download: e.target.checked })} />}
            />
            <Typography variant="body2" color="text.secondary">
              {t('probe.budget')}
            </Typography>
            {data.policy.lastDownload > 0 && (
              <Typography>
                {t('probe.next')} {new Date((data.policy.lastDownload + 172800) * 1000).toLocaleString()}
              </Typography>
            )}
          </Stack>
          <Stack>
            <FormControlLabel
              label={t('probe.supplement')}
              control={<Switch checked={policy.supplement} onChange={(e) => update({ supplement: e.target.checked })} />}
            />
            <Typography variant="body2" color="text.secondary">
              {t('probe.condition')}
            </Typography>
          </Stack>
        </>
      ) : (
        <Typography color="text.secondary">{t('probe.default')}</Typography>
      )}
      <Stack direction="row" spacing={1}>
        <Button
          variant="contained"
          disabled={!draft || busy || data.busy || invalid || (policy.agent !== 0 && !selected?.online)}
          onClick={() => change({ action: 'save', policy })}
        >
          {t('probe.save')}
        </Button>
        {draft && (
          <Button disabled={busy} onClick={() => setDraft(null)}>
            {t('probe.cancel')}
          </Button>
        )}
      </Stack>
      <Dialog fullWidth maxWidth="sm" open={!!dialog} onClose={busy ? undefined : close}>
        <DialogTitle>
          {dialog?.edit ? dialog.edit.name : t(dialog?.token ? 'probe.connect' : dialog?.remove ? 'probe.revoke' : 'probe.add')}
        </DialogTitle>
        <DialogContent>
          <Stack spacing={2} sx={{ pt: 1 }}>
            {dialog?.register && (
              <TextField autoFocus label={t('probe.name')} placeholder="Mac mini" value={name} onChange={(e) => setName(e.target.value)} />
            )}
            {(dialog?.edit || dialog?.register || dialog?.token) && (
              <>
                <TextField
                  label="SLPROBE_URL"
                  type="url"
                  value={url}
                  disabled={busy}
                  onChange={(e) => setURL(e.target.value)}
                  slotProps={{ input: { readOnly: !dialog.edit && !dialog.register } }}
                  helperText={t('probe.loopback')}
                />
                {dialog.edit?.connectedURL && (
                  <Typography variant="body2" sx={{ overflowWrap: 'anywhere' }}>
                    {t('probe.actual', { url: dialog.edit.connectedURL })}
                  </Typography>
                )}
                {dialog.edit && <Typography variant="body2">{t('probe.applyURL')}</Typography>}
              </>
            )}
            {dialog?.edit && !dialog.token && (
              <Button disabled={busy} onClick={() => change({ action: 'reveal', id: dialog.edit.id })}>
                {t('probe.show')}
              </Button>
            )}
            {dialog?.remove && <Typography>{t('probe.confirm', { name: dialog.remove.name })}</Typography>}
            {dialog?.token && (
              <>
                {!dialog.edit && <Typography>{t('probe.install')}</Typography>}
                <TextField
                  label="SLPROBE_TOKEN"
                  value={dialog.token}
                  type={dialog.visible ? 'text' : 'password'}
                  slotProps={{ input: { readOnly: true } }}
                  onFocus={(e) => e.target.select()}
                />
                <Stack direction="row" spacing={1}>
                  <Button onClick={() => setDialog({ ...dialog, visible: !dialog.visible })}>
                    {t(dialog.visible ? 'probe.hide' : 'probe.show')}
                  </Button>
                  <Button
                    onClick={async () => {
                      try {
                        await navigator.clipboard.writeText(dialog.token);
                        showMessage(t('probe.copied'));
                      } catch {
                        showMessage(t('probe.copyError'), 'error');
                      }
                    }}
                  >
                    {t('probe.copy')}
                  </Button>
                </Stack>
              </>
            )}
          </Stack>
        </DialogContent>
        <DialogActions>
          <Button disabled={busy} onClick={close}>
            {t(dialog?.token ? 'probe.done' : 'probe.cancel')}
          </Button>
          {dialog?.register && (
            <Button
              variant="contained"
              disabled={!name.trim() || !url.trim() || busy}
              onClick={() => change({ action: 'register', name, url: url.trim() })}
            >
              {t('probe.create')}
            </Button>
          )}
          {dialog?.edit && (
            <Button
              variant="contained"
              disabled={busy || !url.trim() || url.trim() === dialog.edit.url}
              onClick={() => change({ action: 'url', id: dialog.edit.id, url: url.trim() })}
            >
              {t('probe.saveURL')}
            </Button>
          )}
          {dialog?.remove && (
            <Button color="error" disabled={busy} onClick={() => change({ action: 'remove', id: dialog.remove.id })}>
              {t('probe.revoke')}
            </Button>
          )}
        </DialogActions>
      </Dialog>
    </Stack>
  );
}
