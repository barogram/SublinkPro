import { nodesOnly, supportsNodes, matchesProfile } from 'api/profileFormats';
import { useProfileClients } from 'api/profileClients';
import { useTranslation } from 'react-i18next';
import { Checkbox, FormControl, FormControlLabel, Grid, InputLabel, MenuItem, Select, Typography } from '@mui/material';

export default function ClientTemplateFields({ formData, setFormData, templates }) {
  const { t } = useTranslation();
  const { data: clients = [], error: clientError } = useProfileClients();
  return (
    <>
      <FormControlLabel
        control={
          <Checkbox
            checked={Boolean(formData.clientTemplates)}
            onChange={(e) =>
              setFormData({
                ...formData,
                clientTemplates: e.target.checked ? {} : null
              })
            }
          />
        }
        label={t('subscriptions.form.basic.clientTemplates')}
      />
      {formData.clientTemplates && (
        <>
          <Typography variant="caption" color="text.secondary">
            {t('subscriptions.form.basic.clientTemplatesHelp')}
          </Typography>
          <Grid container spacing={2}>
            {clientError && <Typography color="error">{t('profileClients.loadError')}</Typography>}
            {clients
              .filter((v) => v.enabled || formData.clientTemplates[v.client])
              .map(({ client, name, engine, enabled, default_template: recommended }) => {
                const label = enabled ? name : name + ' · ' + t('profileClients.disabled');
                return (
                  <Grid key={client} size={{ xs: 12, sm: 4 }}>
                    <FormControl fullWidth size="small">
                      <InputLabel id={'binding-' + client} shrink>
                        {label}
                      </InputLabel>
                      <Select
                        labelId={'binding-' + client}
                        label={label}
                        autoFocus={client === formData.focusClient}
                        value={formData.clientTemplates[client] ?? ''}
                        displayEmpty
                        onChange={(e) => {
                          const clientTemplates = { ...formData.clientTemplates };
                          if (e.target.value) clientTemplates[client] = e.target.value;
                          else delete clientTemplates[client];
                          setFormData({ ...formData, clientTemplates });
                        }}
                      >
                        <MenuItem value="">{t('subscriptions.form.basic.clashTemplateNone')}</MenuItem>
                        {supportsNodes(engine) && (
                          <MenuItem disabled={!enabled} value={nodesOnly}>
                            {t('profileClients.nodes')}
                          </MenuItem>
                        )}
                        {templates
                          .filter((item) => matchesProfile(item, engine))
                          .map(({ file }) => (
                            <MenuItem disabled={!enabled} key={file} value={`./template/${file}`}>
                              {file}
                              {recommended === './template/' + file ? ' · ' + t('profileClients.recommended') : ''}
                            </MenuItem>
                          ))}
                      </Select>
                    </FormControl>
                  </Grid>
                );
              })}
          </Grid>
        </>
      )}
    </>
  );
}
