import assert from 'node:assert/strict';
import { test } from 'node:test';
import { summarize } from './profileSummary.js';
import { getProfileClients } from './clientProfiles.js';
import { matchesProfile } from '../../../api/profileFormats.js';

test('Shadowrocket supports proxy YAML, plain URI and encoded subscriptions without previewing credentials', () => {
  const uri = 'ss://private@192.0.2.3:443';
  for (const text of ['proxies:\n  - {name: Office, password: private}', uri, btoa(uri)]) {
    assert.deepEqual(summarize(text, 'shadowrocket', true), { nodes: 1 });
  }
  assert.deepEqual(summarize('shadowsocks=192.0.2.3:443,tag=Office', 'quanx', true), { nodes: 1 });
  assert.throws(() => summarize('<html>', 'quanx', true));
});
test('native previews separate local and remote resources', () => {
  const output = summarize(
    '[general]\n[policy]\nstatic=Work, direct\n[server_remote]\nhttps://example.org\n[filter_local]\nfinal,direct',
    'quanx'
  );
  assert.deepEqual(output, { nodes: 0, groups: ['Work'], rules: 1, providers: 1, sets: 0 });
  assert.equal(summarize('[General]\n[Rule]\nFINAL,DIRECT', 'shadowrocket').rules, 1);
  assert.equal(matchesProfile({ file: 'mac.conf', category: 'quanx' }, 'surge'), false);
});
test('YAML summary highlights missing providers and relay groups without exposing URLs', () => {
  const output = summarize(
    'proxies: []\nproxy-groups: [{type: relay, name: Work, use: [gone]}]\nrule-providers: {Media: {url: secret}}',
    'yaml'
  );
  assert.deepEqual(output.warnings, ['provider', 'relay']);
  assert.deepEqual(output.rulesets, ['Media']);
  assert.ok(!JSON.stringify(output).includes('secret'));
});
test('bindings do not inherit defaults or share an authorization just because engines match', () => {
  const list = [
    { client: 'clash', enabled: true },
    { client: 'flclash', enabled: false },
    { client: 'quanx', enabled: true },
    { client: 'clash-verge', default_template: 'desktop.yaml', enabled: true }
  ];
  const items = getProfileClients(
    { client_templates: { clash: './template/desktop.yaml', flclash: './template/desktop.yaml', quanx: '@nodes' } },
    list
  );
  assert.deepEqual(
    items.map((i) => i.file),
    ['desktop.yaml', '@nodes']
  );
});
