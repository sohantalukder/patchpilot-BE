// Monitor ingest flood (P14 A1, docs/ops/load.md): update checks at a fixed
// rate, first alone, then beside ingest floods at rising batch rates. Each
// window is tagged, so check latency with and without the flood can be
// compared. Ingest's 503 (shed) is expected under overload and counted apart.
import http from 'k6/http';
import { check } from 'k6';
import { Counter } from 'k6/metrics';

const checkTargets = JSON.parse(open('/load/targets.json'));
const apps = JSON.parse(open('/load/monitor-targets.json'));
const delivery = __ENV.DELIVERY_URL;
const ingest = __ENV.INGEST_URL;
const checkRate = Number(__ENV.CHECK_RATE || 400);
const floods = (__ENV.FLOOD_RATES || '50,200,800').split(',').map(Number);
const perBatch = Number(__ENV.RECORDS || 20);
const stageSeconds = 30;

const shed = new Counter('ingest_shed');
const accepted = new Counter('records_accepted');
const refused = new Counter('records_refused');

const scenarios = {};
const thresholds = {};
let start = 0;
for (const flood of [0, ...floods]) {
  const stage = flood ? `flood_${flood}` : 'baseline';
  scenarios[`checks_${stage}`] = {
    executor: 'constant-arrival-rate', exec: 'updateCheck', rate: checkRate, timeUnit: '1s', duration: `${stageSeconds}s`,
    preAllocatedVUs: checkRate, maxVUs: checkRate * 4, startTime: `${start}s`, tags: { stage, kind: 'check' },
  };
  thresholds[`http_req_duration{stage:${stage},kind:check}`] = ['p(95)<1000'];
  thresholds[`http_req_failed{stage:${stage},kind:check}`] = ['rate<0.01'];
  if (flood) {
    scenarios[`ingest_${stage}`] = {
      executor: 'constant-arrival-rate', exec: 'records', rate: flood, timeUnit: '1s', duration: `${stageSeconds}s`,
      preAllocatedVUs: flood, maxVUs: flood * 4, startTime: `${start}s`, tags: { stage, kind: 'ingest' },
    };
    thresholds[`http_req_duration{stage:${stage},kind:ingest}`] = ['p(95)<1000'];
    thresholds[`http_req_failed{stage:${stage},kind:ingest}`] = ['rate<0.01'];
  }
  start += stageSeconds + 5;
}
export const options = { scenarios, thresholds, summaryTrendStats: ['med', 'p(95)', 'p(99)', 'max'] };

const hex = (n) => Array.from({ length: n }, () => Math.floor(Math.random() * 16).toString(16)).join('');
// UUIDv7: 48-bit millisecond time, version 7, variant 10, random rest (monitor-v1 record IDs).
const v7 = () => {
  const t = Date.now().toString(16).padStart(12, '0');
  return `${t.slice(0, 8)}-${t.slice(8)}-7${hex(3)}-${'89ab'[Math.floor(Math.random() * 4)]}${hex(3)}-${hex(12)}`;
};
const octet = () => Math.floor(Math.random() * 254) + 1;
const headers = () => ({ 'Content-Type': 'application/json', 'X-Forwarded-For': `10.${octet()}.${octet()}.${octet()}` });
const pick = (a) => a[Math.floor(Math.random() * a.length)];
let logged = false;
const warnOnce = (what, res) => {
  if (!logged) {
    logged = true;
    console.warn(`first ${what} failure: ${res.status} ${String(res.body).slice(0, 200)}`);
  }
};

export function updateCheck() {
  const t = pick(checkTargets);
  const res = http.post(`${delivery}/v1/check`, JSON.stringify({
    protocol: 1, organizationId: t.org, appId: t.app, platform: t.platform, runtimeId: t.runtime, channel: t.channel,
    installationId: `k6-${hex(16)}`, generation: 0, rootVersion: 0,
  }), { headers: headers() });
  if (!check(res, { 'check answered': (r) => r.status === 200 })) warnOnce('check', res);
}

// One session's batch: a session record, logs with an address and a card number
// for redaction to find, and one error with a stack.
export function records() {
  const a = pick(apps);
  const now = Date.now();
  const recs = [{ id: v7(), kind: 'session', time: now - 1000, session: 0, status: 'started' }];
  for (let i = 0; i < perBatch - 2; i++) {
    recs.push({ id: v7(), kind: 'log', time: now - 900 + i, session: 0, severity: 'info',
      body: `cart ${i} for jane${i}@example.com paid with 4111 1111 1111 1111`, attributes: { screen: 'Cart', step: String(i) } });
  }
  recs.push({ id: v7(), kind: 'error', time: now - 10, session: 0, handled: true, mechanism: 'captured',
    exceptions: [{ type: 'StateError', message: 'Bad state: no element', language: 'dart',
      frames: [{ function: 'CartPage.build', file: 'package:shop/cart.dart', line: 12, inApp: true }] }] });
  const res = http.post(`${ingest}/v1/monitor/records`, JSON.stringify({
    protocol: 1, batchId: v7(), organizationId: a.org, appId: a.app, platform: a.platform, installationId: `k6-${hex(16)}`,
    sdk: { name: 'flutter', version: '0.1.0' }, sentAt: now, device: { osVersion: '15', model: 'Pixel 8' },
    sessions: [{ id: v7(), startedAt: now - 60000, foreground: true, channel: 'production', code: { appVersion: '4.2.0', appBuild: '412' } }],
    records: recs,
  }), { headers: headers(), responseCallback: http.expectedStatuses(202, 503) });
  if (res.status === 503) {
    shed.add(1);
    return;
  }
  if (!check(res, { 'records accepted': (r) => r.status === 202 })) {
    warnOnce('records', res);
    return;
  }
  const body = res.json();
  accepted.add(body.accepted);
  refused.add(body.refused);
}

export function handleSummary(data) {
  return { '/out/monitor.json': JSON.stringify(data) };
}
