export const nodesOnly = '@nodes';
export const engines = { yaml: 'YAML', stash: 'Stash · YAML', surge: 'Surge · CONF', shadowrocket: 'Shadowrocket', quanx: 'Quantumult X' };
export const supportsNodes = (engine) => ['shadowrocket', 'quanx'].includes(engine);
export function matchesProfile({ file, text = '', category }, engine) {
  if (supportsNodes(category)) return category === engine && /\.conf$/i.test(file);
  if (['yaml', 'stash'].includes(engine)) return /\.ya?ml$/i.test(file);
  if (!/\.conf$/i.test(file)) return false;
  const qx = /^\s*\[(server|filter)_(local|remote)\]\s*$/im.test(text);
  if (engine === 'quanx') return qx;
  if (engine === 'shadowrocket') return !qx && /^\s*\[rule\]\s*$/im.test(text) && !text.includes('#!MANAGED-CONFIG');
  return !qx;
}
