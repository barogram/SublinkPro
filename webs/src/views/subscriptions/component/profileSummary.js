import { load, JSON_SCHEMA } from 'js-yaml';

export function summarize(text, engine, nodes) {
  if (nodes) {
    let content = text.trim();
    if (engine === 'shadowrocket' && /^proxies\s*:/.test(content)) {
      const data = load(content, { schema: JSON_SCHEMA });
      if (!Array.isArray(data.proxies) || !data.proxies.length) throw new Error('Invalid proxy list');
      return { nodes: data.proxies.length };
    }
    if (engine === 'shadowrocket' && !content.includes('://')) {
      content = atob(content.replace(/-/g, '+').replace(/_/g, '/'));
    }
    const lines = content.split(/\r?\n/).filter((line) => line.trim() && !/^\s*[#;]/.test(line));
    if (!lines.length || !lines.every((line) => (engine === 'quanx' ? /^\s*[\w-]+\s*=/.test(line) : /^\s*[\w+-]+:\/\//.test(line))))
      throw new Error('Invalid nodes');
    return { nodes: lines.length };
  }
  if (['surge', 'shadowrocket', 'quanx'].includes(engine)) {
    const sections = new Map();
    let rows = [];
    for (const raw of text.split(/\r?\n/)) {
      const line = raw.trim();
      if (/^\[.+\]$/.test(line)) {
        rows = [];
        sections.set(line.slice(1, -1).toLowerCase(), rows);
      } else if (line && !/^[#;]/.test(line)) rows.push(line);
    }
    if (!sections.has('general')) throw new Error('Invalid profile');
    const qx = engine === 'quanx';
    const get = (key) => sections.get(key) || [];
    return {
      nodes: get(qx ? 'server_local' : 'proxy').length,
      groups: get(qx ? 'policy' : 'proxy group')
        .map((line) => (qx ? line.split('=').slice(1).join('=').split(',')[0].trim() : line.split('=')[0].trim()))
        .filter(Boolean),
      rules: get(qx ? 'filter_local' : 'rule').length,
      providers: get('server_remote').length,
      sets: get('filter_remote').length
    };
  }
  const data = load(text, { schema: JSON_SCHEMA });
  if (!data || typeof data !== 'object' || (!Array.isArray(data.proxies) && !data['proxy-providers'])) throw new Error('Invalid YAML');
  const groups = data['proxy-groups'] || [];
  const providers = Object.keys(data['proxy-providers'] || {});
  const rulesets = Object.keys(data['rule-providers'] || {});
  const missing = groups.flatMap((g) => (Array.isArray(g.use) ? g.use : [])).filter((k) => !providers.includes(k));
  const warnings = [];
  if (missing.length) warnings.push('provider');
  if (engine === 'yaml' && groups.some((g) => g.type === 'relay')) warnings.push('relay');
  return {
    nodes: data.proxies?.length || 0,
    groups: groups.map((g) => g.name).filter((name) => typeof name === 'string'),
    rules: data.rules?.length || 0,
    providers: providers.length,
    sets: rulesets.length,
    rulesets,
    warnings
  };
}
