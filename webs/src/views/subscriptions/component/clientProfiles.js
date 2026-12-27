export function getProfileClients(raw, clients = []) {
  let config;
  try {
    config = typeof raw === 'string' ? JSON.parse(raw) : raw;
  } catch {
    return null;
  }
  const templates = config?.client_templates;
  if (!templates || typeof templates !== 'object') return null;
  return clients
    .filter(({ client, enabled }) => enabled && typeof templates[client] === 'string' && templates[client])
    .map((item) => ({
      ...item,
      file: templates[item.client].split('/').pop()
    }));
}
