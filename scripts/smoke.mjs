// Development-only end-to-end fixture. Targets loopback and a disposable database.
import { writeFile, mkdir } from 'node:fs/promises';
import { resolve } from 'node:path';
import assert from 'node:assert/strict';

const origin = process.env.INFMONITOR_TEST_URL || 'http://localhost:18080';
if (!['localhost', '127.0.0.1', '[::1]'].includes(new URL(origin).hostname)) throw new Error('Smoke fixtures may only target loopback');
const password = process.env.INFMONITOR_TEST_PASSWORD;
if (!password) throw new Error('Set INFMONITOR_TEST_PASSWORD for the disposable test administrator');
let cookie = '';
async function api(path, method = 'GET', body, credential) {
  const r = await fetch(origin + '/api' + path, { method, headers: { 'Content-Type': 'application/json', ...(cookie ? { Cookie: cookie } : {}), ...(credential ? { Authorization: 'Bearer ' + credential } : {}) }, body: body === undefined ? undefined : JSON.stringify(body) });
  const result = await r.json();
  if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${JSON.stringify(result)}`);
  if (r.headers.get('set-cookie')) cookie = r.headers.get('set-cookie').split(';')[0];
  return result;
}
await api('/login', 'POST', { email: 'preview@infmonitor.test', password, code: '' });
const current = await api('/servers');
assert.equal(current.length, 0, 'Use an empty disposable database for this smoke test');
const now = Math.floor(Date.now() / 1000);
const started = performance.now();
const identities = [];
for (let i = 0; i < 20; i++) {
  const enrollment = await api('/enrollment', 'POST', { name: `[TEST] ${i % 4 === 0 ? 'windows' : 'linux'}-${String(i + 1).padStart(2, '0')}`, tags: 'synthetic-test, disposable' });
  const identity = await api('/agent/enroll', 'POST', { token: enrollment.token });
  identities.push(identity);
  const samples = [];
  for (let j = 0; j < 60; j++) {
    const at = now - (59 - j) * 3600;
    samples.push({ id: `test-${i}-${j}`, time: at, hostname: `synthetic-${i}`, os: i % 4 === 0 ? 'windows' : 'linux', platform: i % 4 === 0 ? 'Windows Server (synthetic)' : 'Ubuntu (synthetic)', arch: 'amd64', agentVersion: '0.1.0-test', uptime: 604800, cores: 2 + i % 3 * 2, cpu: Math.max(2, 25 + i + 20 * Math.sin(j / 3 + i)), perCore: [20 + i, 30 + i], memoryTotal: 4294967296, memoryUsed: 1500000000 + i * 65000000, memoryAvailable: 2794967296 - i * 65000000, swapTotal: 1073741824, swapUsed: 2000000, networkIn: 20000 + i * 2000, networkOut: 11000 + i * 1000, diskRead: 12000, diskWrite: 18000, disks: [{ mount: i % 4 === 0 ? 'C:' : '/', filesystem: i % 4 === 0 ? 'NTFS' : 'ext4', total: 85899345920, used: 22000000000 + j * 100000000, free: 63899345920 - j * 100000000 }], interfaces: [{ name: 'test-eth0', received: 10000000000, sent: 7000000000, receiveRate: 20000, sendRate: 11000, errors: 0, drops: 0 }], checks: [{ name: 'Synthetic HTTPS', kind: 'http', target: 'https://test.invalid', status: i === 3 ? 'unhealthy' : 'healthy', latencyMs: 30 + i, message: i === 3 ? 'Synthetic failure for UI testing' : 'Synthetic success' }, { name: 'Synthetic Caddy', kind: 'service', target: 'caddy', status: 'healthy', latencyMs: 3 }], errors: [] });
  }
  await api('/agent/ingest', 'POST', { samples }, identity.credential);
}
const fleet = await api('/servers'); assert.equal(fleet.length, 20); assert.ok(fleet.every(s => s.status === 'online'));
const history = await api(`/servers/${identities[0].id}/history?range=604800`); assert.ok(history.length > 10);
const forecast = await api(`/servers/${identities[0].id}/forecast`); assert.equal(forecast[0].status, 'growing');
const checks = await api(`/servers/${identities[0].id}/checks?name=Synthetic%20HTTPS&range=604800`); assert.ok(checks.length > 10);
const e = await api('/enrollment', 'POST', { name: '[LOCAL] Real collector', tags: 'local-test, real-metrics' });
const local = await api('/agent/enroll', 'POST', { token: e.token });
const directory = resolve('.local-test'); await mkdir(directory, { recursive: true });
await writeFile(resolve(directory, 'agent.json'), JSON.stringify({ serverURL: origin, credential: local.credential, serverID: local.id, intervalSeconds: 10, checks: [{ name: 'Local dashboard', kind: 'http', target: origin + '/api/health', expectedStatus: 200 }, process.platform === 'win32' ? { name: 'Windows Event Log', kind: 'service', target: 'EventLog' } : { name: 'systemd journal', kind: 'service', target: 'systemd-journald' }] }, null, 2));
await writeFile(resolve(directory, 'identities.json'), JSON.stringify(identities));
console.log(JSON.stringify({ success: true, syntheticServers: 20, syntheticSamples: 1200, historyPoints: history.length, checkHistoryPoints: checks.length, forecastStatus: forecast[0].status, seconds: +(performance.now() - started).toFixed(0) / 1000, localAgentConfig: '.local-test/agent.json' }, null, 2));
