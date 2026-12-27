import { useProfileClients } from 'api/profileClients';
import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import {
  Table,
  TableBody,
  TableHead,
  TableRow,
  TableCell,
  TableContainer,
  Tooltip,
  Alert,
  Button,
  Chip,
  CircularProgress,
  Dialog,
  DialogActions,
  DialogContent,
  DialogTitle,
  MenuItem,
  Stack,
  TextField,
  Typography
} from '@mui/material';
import { summarize } from './profileSummary';
import { nodesOnly, engines } from 'api/profileFormats';
import Check from '@mui/icons-material/CheckCircleOutline';
import Add from '@mui/icons-material/Add';
import { getShares } from 'api/shares';
import { readClientProfile } from 'api/request';
import { getProfileClients } from './clientProfiles';

function ProfilePreview({ target, onClose, onEdit }) {
  const { t } = useTranslation();
  const [shares, setShares] = useState(null);
  const [selected, setSelected] = useState('');
  const [result, setResult] = useState(null);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const [controller] = useState(() => new AbortController());
  useEffect(() => {
    let active = true;
    getShares(target.id)
      .then(({ data }) => {
        if (!active) return;
        const available = (data.items || data).filter((s) => s.enabled && s.token);
        setShares(available);
        setSelected(available[0]?.id ?? '');
      })
      .catch(() => {
        if (active) setFailed(true);
      });
    return () => {
      active = false;
    };
  }, [target.id]);

  async function preview() {
    setBusy(true);
    setFailed(false);
    setResult(null);
    try {
      const share = shares.find((s) => s.id === selected);
      const { text, split, filename } = await readClientProfile(share.token, target.client, controller.signal);
      setResult({ ...summarize(text, target.engine, target.file === nodesOnly), split, filename });
    } catch (error) {
      if (error.name !== 'AbortError') setFailed(true);
    } finally {
      setBusy(false);
    }
  }

  const close = () => {
    controller.abort();
    onClose();
  };
  return (
    <Dialog open fullWidth maxWidth="sm" onClose={close}>
      <DialogTitle>
        {target.name} · {target.label}
      </DialogTitle>
      <DialogContent>
        <Stack spacing={2} sx={{ pt: 1 }}>
          <Typography variant="body2" color="text.secondary">
            <Chip color="success" size="small" variant="outlined" label={t('delivery.bound')} sx={{ mr: 1 }} />
            {engines[target.engine]} · {target.file === nodesOnly ? t('profileClients.nodes') : target.file}
          </Typography>
          {!shares && !failed && <CircularProgress size={22} />}
          {shares?.length === 0 && <Alert severity="warning">{t('delivery.noShare')}</Alert>}
          {Boolean(shares?.length) && (
            <>
              <TextField
                select
                label={t('delivery.share')}
                size="small"
                value={selected}
                disabled={busy}
                onChange={(e) => {
                  setSelected(e.target.value);
                  setResult(null);
                  setFailed(false);
                }}
              >
                {shares.map((s) => (
                  <MenuItem key={s.id} value={s.id}>
                    {s.name || '#' + s.id}
                  </MenuItem>
                ))}
              </TextField>
              <Typography variant="body2" color="text.secondary">
                {t('delivery.notice')}
              </Typography>
            </>
          )}
          {failed && <Alert severity="error">{t('delivery.error')}</Alert>}
          {result && (
            <>
              <Typography sx={{ overflowWrap: 'anywhere' }}>
                {t('delivery.filename')} · {result.filename}
              </Typography>
              {result.groups ? (
                <>
                  {['yaml', 'stash'].includes(target.engine) && (
                    <Alert severity="info">{t(result.split ? 'delivery.split' : 'delivery.native')}</Alert>
                  )}
                  <Typography>
                    {t('delivery.counts', { nodes: result.nodes, groups: result.groups.length, rules: result.rules })}
                  </Typography>
                  <Typography>{t('delivery.sources', { providers: result.providers, sets: result.sets })}</Typography>
                  {result.warnings
                    ?.filter((k) => k !== 'relay' || target.client === 'flclash')
                    .map((k) => (
                      <Alert key={k} severity="warning">
                        {t('delivery.' + k)}
                      </Alert>
                    ))}
                  {[
                    ['groups', result.groups],
                    ['sets', result.rulesets]
                  ].map(([key, items]) =>
                    items?.length ? (
                      <details key={key}>
                        <summary style={{ cursor: 'pointer' }}>
                          {t('delivery.' + key)} ({items.length})
                        </summary>
                        <Stack direction="row" flexWrap="wrap" gap={1} sx={{ mt: 1 }}>
                          {items.map((name, i) => (
                            <Chip key={i} size="small" label={name} />
                          ))}
                        </Stack>
                      </details>
                    ) : null
                  )}
                </>
              ) : (
                <Typography>{t('delivery.nodes', { count: result.nodes })}</Typography>
              )}
            </>
          )}
        </Stack>
      </DialogContent>
      <DialogActions>
        <Button
          onClick={() => {
            close();
            onEdit(target.sub);
          }}
        >
          {t('delivery.edit')}
        </Button>
        <Button onClick={close}>{t('common.close')}</Button>
        <Button
          disabled={busy || !selected || shares?.some((s) => s.id === selected && s.max_devices > 0)}
          variant="contained"
          onClick={preview}
        >
          {busy ? <CircularProgress size={18} /> : t('delivery.read')}
        </Button>
      </DialogActions>
    </Dialog>
  );
}

export default function ProfileDelivery({ subscriptions, onEdit }) {
  const { t } = useTranslation();
  const [target, setTarget] = useState(null);
  const { data: clientList, error } = useProfileClients();
  if (error) return <Alert severity="error">{t('profileClients.loadError')}</Alert>;
  if (!clientList) return <CircularProgress />;

  const clients = clientList.filter((c) => c.enabled);
  if (!clients.length) return <Alert severity="info">{t('profileClients.none')}</Alert>;
  const sticky = {
    position: 'sticky',
    left: 0,
    zIndex: 1,
    bgcolor: 'background.paper',
    minWidth: 116,
    maxWidth: 180,
    overflowWrap: 'anywhere'
  };
  return (
    <Stack spacing={1.5} sx={{ minWidth: 0 }}>
      <Typography color="text.secondary" variant="body2">
        {t('delivery.help')}
      </Typography>
      <TableContainer sx={{ border: 1, borderColor: 'divider', borderRadius: 2 }}>
        <Table size="small" aria-label={t('delivery.title')}>
          <TableHead>
            <TableRow>
              <TableCell sx={sticky}>{t('delivery.subscription')}</TableCell>
              {clients.map((c) => (
                <TableCell align="center" key={c.client} sx={{ minWidth: 72, px: 1, fontSize: 13, overflowWrap: 'break-word' }}>
                  {c.name}
                </TableCell>
              ))}
            </TableRow>
          </TableHead>
          <TableBody>
            {subscriptions.map((sub) => {
              const bound = getProfileClients(sub.Config, clients);
              const entries = new Map(bound?.map((c) => [c.client, c]));
              return (
                <TableRow hover key={sub.ID}>
                  <TableCell component="th" scope="row" sx={sticky}>
                    <Button sx={{ px: 0, textTransform: 'none', justifyContent: 'start', textAlign: 'left' }} onClick={() => onEdit(sub)}>
                      {sub.Name}
                    </Button>
                    {!bound && (
                      <Typography variant="caption" display="block">
                        {t('delivery.auto')}
                      </Typography>
                    )}
                  </TableCell>
                  {clients.map((item) => {
                    const { client, engine, name: label } = item;
                    const file = entries.get(client)?.file;
                    const hint = file ? (file === nodesOnly ? t('profileClients.nodes') : file) : t('delivery.bind');
                    return (
                      <TableCell key={client} align="center" sx={{ px: 0.5 }}>
                        <Tooltip title={hint}>
                          <Button
                            size="small"
                            sx={{ minWidth: 36 }}
                            color={file ? 'primary' : 'inherit'}
                            aria-label={sub.Name + ' · ' + label + ' · ' + hint}
                            onClick={() =>
                              file ? setTarget({ sub, id: sub.ID, name: sub.Name, client, engine, label, file }) : onEdit(sub, item)
                            }
                          >
                            {file ? <Check fontSize="small" /> : <Add fontSize="small" color="disabled" />}
                          </Button>
                        </Tooltip>
                      </TableCell>
                    );
                  })}
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      </TableContainer>
      {target && <ProfilePreview target={target} onClose={() => setTarget(null)} onEdit={onEdit} />}
    </Stack>
  );
}
