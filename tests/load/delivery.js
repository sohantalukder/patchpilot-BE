// Delivery API load (P12 slice 4, docs/ops/load.md): update checks and event
// batches at fixed arrival rates, each from a random client address behind a
// trusted proxy and a random installation, so no rate limit applies.
import http from 'k6/http';
import { check } from 'k6';

const targets = JSON.parse(open('/load/targets.json'));
const base = __ENV.DELIVERY_URL;
const rates = (__ENV.RATES || '100,200,400').split(',').map(Number);
const stageSeconds = 30;

const scenarios = {};
const thresholds = {};
let start = 0;
for (const kind of ['updateCheck', 'eventBatch']) {
  for (const rate of rates) {
    const stage = `${kind}_${rate}`;
    scenarios[stage] = {
      executor: 'constant-arrival-rate', exec: kind, rate, timeUnit: '1s', duration: `${stageSeconds}s`,
      preAllocatedVUs: rate, maxVUs: rate * 4, startTime: `${start}s`, tags: { stage },
    };
    thresholds[`http_req_duration{stage:${stage}}`] = ['p(95)<1000'];
    thresholds[`http_req_failed{stage:${stage}}`] = ['rate<0.01'];
    start += stageSeconds + 5;
  }
}
export const options = { scenarios, thresholds, summaryTrendStats: ['med', 'p(95)', 'p(99)', 'max'] };

const hex = (n) => Array.from({ length: n }, () => Math.floor(Math.random() * 16).toString(16)).join('');
const uuid = () => `${hex(8)}-${hex(4)}-4${hex(3)}-a${hex(3)}-${hex(12)}`;
const octet = () => Math.floor(Math.random() * 254) + 1;
const headers = () => ({ 'Content-Type': 'application/json', 'X-Forwarded-For': `10.${octet()}.${octet()}.${octet()}` });
const target = () => targets[Math.floor(Math.random() * targets.length)];

export function updateCheck() {
  const t = target();
  const res = http.post(`${base}/v1/check`, JSON.stringify({
    protocol: 1, organizationId: t.org, appId: t.app, platform: t.platform, runtimeId: t.runtime, channel: t.channel,
    installationId: `k6-${hex(16)}`, generation: 0, rootVersion: 0,
  }), { headers: headers() });
  if (!check(res, { 'check answered': (r) => r.status === 200 }) && !logged) {
    logged = true;
    console.warn(`first check failure: ${res.status} ${String(res.body).slice(0, 200)}`);
  }
}

export function eventBatch() {
  const t = target();
  const now = Math.floor(Date.now() / 1000);
  const res = http.post(`${base}/v1/events`, JSON.stringify({
    protocol: 1, organizationId: t.org, appId: t.app, platform: t.platform, runtimeId: t.runtime, channel: t.channel,
    installationId: `k6-${hex(16)}`, osVersion: '15', sdkVersion: '0.2.0',
    events: Array.from({ length: 5 }, (_, i) => ({ id: uuid(), type: 'session_start', time: now - i })),
  }), { headers: headers() });
  if (!check(res, { 'events accepted': (r) => r.status === 202 || r.status === 200 }) && !logged) {
    logged = true;
    console.warn(`first events failure: ${res.status} ${String(res.body).slice(0, 200)}`);
  }
}
let logged = false;

export function handleSummary(data) {
  return { '/out/delivery.json': JSON.stringify(data) };
}
