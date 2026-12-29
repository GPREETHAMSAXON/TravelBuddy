// k6 load test for TravelBuddy's public, read-only API: what every app
// open does (health, home/map/reels feeds, cities, places, search, partner
// hotels). It sends no sign-ins, payments or messages, so it is safe to
// run against the live server.
//
// Run with ./loadtest.sh (it runs k6 in Docker on the server's own network,
// so each virtual user gets its own address and the per-IP rate limit
// doesn't turn the test into a rate-limit test).
import http from 'k6/http';
import { check, sleep, group } from 'k6';

const BASE = __ENV.BASE || 'http://api:8080';
const PEAK = parseInt(__ENV.PEAK || '100', 10);

export const options = {
  scenarios: {
    browse: {
      executor: 'ramping-vus',
      startVUs: 0,
      stages: [
        { duration: '30s', target: Math.round(PEAK / 4) },
        { duration: '1m', target: PEAK },
        { duration: '2m', target: PEAK },
        { duration: '30s', target: 0 },
      ],
      gracefulRampDown: '10s',
    },
  },
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<800', 'p(99)<2000'],
    'http_req_duration{name:feed}': ['p(95)<600'],
  },
  summaryTrendStats: ['avg', 'med', 'p(90)', 'p(95)', 'p(99)', 'max'],
};

function ip() {
  // One stable private address per virtual user.
  const n = __VU;
  return `10.${(n >> 16) & 255}.${(n >> 8) & 255}.${n & 255}`;
}

export default function () {
  const params = (name) => ({ headers: { 'X-Forwarded-For': ip(), 'Accept-Language': 'en' }, tags: { name } });
  const ok = (r) => r.status === 200;

  group('open the app', () => {
    check(http.get(`${BASE}/v1/health`, params('health')), { health: ok });
    const feeds = http.batch([
      ['GET', `${BASE}/v1/content/home`, null, params('feed')],
      ['GET', `${BASE}/v1/content/map`, null, params('feed')],
      ['GET', `${BASE}/v1/content/reels`, null, params('feed')],
    ]);
    feeds.forEach((r) => check(r, { feed: ok }));
  });
  sleep(1 + Math.random() * 2);

  group('explore', () => {
    const cities = http.get(`${BASE}/v1/cities`, params('cities'));
    check(cities, { cities: ok });
    check(http.get(`${BASE}/v1/places?limit=20`, params('places')), { places: (r) => r.status === 200 || r.status === 400 });
    check(http.get(`${BASE}/v1/partners/hotels`, params('hotels')), { hotels: (r) => r.status < 500 });
    check(http.get(`${BASE}/v1/search?q=beach`, params('search')), { search: (r) => r.status < 500 });
  });
  sleep(2 + Math.random() * 3);
}
