// Customer API load (P12 slice 4, docs/ops/load.md): CLI-style REST calls with
// an apps:read API token, from random client addresses behind a trusted proxy.
import http from 'k6/http';
import { check } from 'k6';

const base = __ENV.CUSTOMER_URL;
const token = __ENV.API_TOKEN;
const rates = (__ENV.RATES || '50,100,200').split(',').map(Number);
const stageSeconds = 30;

const scenarios = {};
const thresholds = {};
let start = 0;
for (const rate of rates) {
  const stage = `apps_${rate}`;
  scenarios[stage] = {
    executor: 'constant-arrival-rate', exec: 'apps', rate, timeUnit: '1s', duration: `${stageSeconds}s`,
    preAllocatedVUs: rate, maxVUs: rate * 4, startTime: `${start}s`, tags: { stage },
  };
  thresholds[`http_req_duration{stage:${stage}}`] = ['p(95)<1000'];
  thresholds[`http_req_failed{stage:${stage}}`] = ['rate<0.01'];
  start += stageSeconds + 5;
}
export const options = { scenarios, thresholds, summaryTrendStats: ['med', 'p(95)', 'p(99)', 'max'] };

const octet = () => Math.floor(Math.random() * 254) + 1;

export function apps() {
  const res = http.get(`${base}/v1/apps`, {
    headers: { Authorization: `Bearer ${token}`, 'X-Forwarded-For': `10.${octet()}.${octet()}.${octet()}` },
  });
  if (!check(res, { 'apps listed': (r) => r.status === 200 }) && !logged) {
    logged = true;
    console.warn(`first failure: ${res.status} ${String(res.body).slice(0, 200)}`);
  }
}
let logged = false;

export function handleSummary(data) {
  return { '/out/customer.json': JSON.stringify(data) };
}
