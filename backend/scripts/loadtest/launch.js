// k6 load test: 10x the expected Visakhapatnam launch peak.
//
// Launch forecast (master plan): ~2,000 daily actives, peak ~20 requests/s.
// This script holds 200 requests/s for 10 minutes against staging, using the
// traffic mix the app produces (home feed and buddy search dominate).
//
// Prerequisites
//   1. Staging only. Load volume data first:
//        psql "$DATABASE_URL" -v confirm=not-production -f scripts/loadtest/volume.sql
//   2. Let the load generator's IP past the WAF rate rule and raise the API
//      rate limits for the run (RATE_LIMIT_RPS, AUTH_RATE_LIMIT_*), or every
//      request after the first few hundred is a 429 and the run proves nothing.
//   3. k6 v1.x: https://grafana.com/docs/k6/latest/set-up/install-k6/
//
// Run
//   k6 run -e BASE_URL=https://api.staging.travelbuddy.app scripts/loadtest/launch.js
//   k6 run -e BASE_URL=... -e RATE=40 -e DURATION=2m scripts/loadtest/launch.js   (smoke)
//
// Pass criteria (also enforced as thresholds, so k6 exits non-zero on failure):
//   p95 < 300 ms for reads, p95 < 500 ms for writes, errors < 1%.
import http from 'k6/http';
import { check } from 'k6';
import { SharedArray } from 'k6/data';
import exec from 'k6/execution';

const BASE = __ENV.BASE_URL || 'http://localhost:8080';
const RATE = Number(__ENV.RATE || 200);
const DURATION = __ENV.DURATION || '10m';
const USERS = Number(__ENV.USERS || 300); // distinct accounts to log in
const PASSWORD = __ENV.LOADTEST_PASSWORD || 'LoadTest-Only-2026!';
const CITY = 'visakhapatnam';

export const options = {
  setupTimeout: '5m',
  scenarios: {
    launch: {
      executor: 'ramping-arrival-rate',
      startRate: Math.ceil(RATE / 10),
      timeUnit: '1s',
      preAllocatedVUs: Math.ceil(RATE / 2),
      maxVUs: RATE * 3,
      stages: [
        { target: RATE, duration: '1m' }, // ramp
        { target: RATE, duration: DURATION }, // hold
        { target: 0, duration: '30s' },
      ],
    },
  },
  thresholds: {
    'http_req_failed{kind:read}': ['rate<0.01'],
    'http_req_failed{kind:write}': ['rate<0.01'],
    'http_req_duration{kind:read}': ['p(95)<300', 'p(99)<800'],
    'http_req_duration{kind:write}': ['p(95)<500'],
  },
  summaryTrendStats: ['avg', 'p(50)', 'p(95)', 'p(99)', 'max'],
};

// loadtest-00001..00400 are buddies; the rest are travellers.
const accounts = new SharedArray('accounts', () => {
  const out = [];
  for (let i = 0; i < USERS; i++) {
    const n = i % 5 === 0 ? 1 + (i % 400) : 401 + ((i * 7919) % 19600);
    out.push({ email: `loadtest-${String(n).padStart(5, '0')}@loadtest.travelbuddy.test`, buddy: n <= 400 });
  }
  return out;
});

// Log everyone in once. Access tokens live 15 minutes, which covers the run;
// logins are paced so the argon2 hasher is not the thing being measured.
export function setup() {
  const sessions = [];
  for (const a of accounts) {
    const r = http.post(`${BASE}/v1/auth/login`, JSON.stringify({ email: a.email, password: PASSWORD }), {
      headers: { 'Content-Type': 'application/json' },
      tags: { kind: 'setup', name: 'login' },
    });
    if (r.status !== 200) {
      throw new Error(`login ${a.email}: ${r.status} ${r.body}`);
    }
    sessions.push({ token: r.json('accessToken'), buddy: a.buddy });
  }
  return { sessions };
}

function day(offset) {
  const d = new Date(Date.now() + offset * 86400000);
  return d.toISOString().slice(0, 10);
}

function get(s, path, name) {
  const r = http.get(`${BASE}${path}`, {
    headers: { Authorization: `Bearer ${s.token}` },
    tags: { kind: 'read', name },
  });
  check(r, { [`${name} 200`]: (x) => x.status === 200 });
  return r;
}

function post(s, path, body, name) {
  const r = http.post(`${BASE}${path}`, JSON.stringify(body), {
    headers: { Authorization: `Bearer ${s.token}`, 'Content-Type': 'application/json' },
    tags: { kind: 'write', name },
  });
  check(r, { [`${name} 2xx`]: (x) => x.status >= 200 && x.status < 300 });
  return r;
}

// Weighted mix, out of 100.
const travellerMix = [
  [26, (s) => get(s, `/v1/cities/${CITY}/home`, 'home')],
  [16, (s) => get(s, `/v1/buddies?city=${CITY}&date=${day(1 + (exec.scenario.iterationInTest % 14))}&start=10:00&duration=one_to_three_hours`, 'buddies')],
  [8, (s) => get(s, `/v1/search?q=beach&city=${CITY}`, 'search')],
  [6, (s) => get(s, `/v1/places?city=${CITY}&limit=20`, 'places')],
  [10, (s) => get(s, '/v1/travellers/me/bookings?limit=20', 'my-bookings')],
  [10, (s) => get(s, '/v1/conversations?limit=20', 'inbox')],
  [8, (s) => chatThread(s)],
  [8, (s) => get(s, '/v1/notifications?limit=20', 'notifications')],
  [4, (s) => bookingDetail(s)],
  [2, (s) => get(s, '/v1/me', 'me')],
  [2, (s) => sendMessage(s)],
];
const buddyMix = [
  [30, (s) => get(s, '/v1/buddies/me/dashboard', 'buddy-dashboard')],
  [25, (s) => get(s, '/v1/buddies/me/bookings?limit=20', 'buddy-bookings')],
  [15, (s) => get(s, '/v1/buddies/me/earnings', 'buddy-earnings')],
  [20, (s) => get(s, '/v1/conversations?limit=20', 'inbox')],
  [10, (s) => get(s, '/v1/notifications?limit=20', 'notifications')],
];

function firstConversation(s) {
  const r = get(s, '/v1/conversations?limit=5', 'inbox');
  const items = r.status === 200 ? r.json('items') : [];
  return items && items.length ? items[0] : null;
}

function chatThread(s) {
  const c = firstConversation(s);
  if (c) get(s, `/v1/conversations/${c.id}/messages?limit=30`, 'messages');
}

function bookingDetail(s) {
  const r = get(s, '/v1/travellers/me/bookings?limit=5', 'my-bookings');
  const items = r.status === 200 ? r.json('items') : [];
  if (items && items.length) get(s, `/v1/bookings/${items[0].id}`, 'booking');
}

function sendMessage(s) {
  const c = firstConversation(s);
  if (!c) return;
  const id = `k6-${exec.vu.idInTest}-${exec.scenario.iterationInTest}`;
  post(s, `/v1/conversations/${c.id}/messages`, { body: 'See you at the RK Beach entrance.', clientId: id }, 'send-message');
}

function pick(mix) {
  let roll = Math.random() * mix.reduce((t, [w]) => t + w, 0);
  for (const [w, fn] of mix) {
    roll -= w;
    if (roll <= 0) return fn;
  }
  return mix[0][1];
}

export default function (data) {
  const s = data.sessions[exec.scenario.iterationInTest % data.sessions.length];
  pick(s.buddy ? buddyMix : travellerMix)(s);
}
