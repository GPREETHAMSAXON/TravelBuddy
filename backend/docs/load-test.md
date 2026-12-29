# Load test and slow-query work (Phase 9)

**Target:** 10× the launch forecast. The master plan expects about 2,000 daily users in Visakhapatnam at launch, peaking near 20 requests/s, so the test holds **200 requests/s**. Pass: p95 under 300 ms for reads, under 500 ms for writes, under 1% errors.

## What is in the repo

| File | What it does |
| --- | --- |
| `scripts/loadtest/volume.sql` | About a year of data at 10× launch: 20,000 users (400 verified buddies), 100,000 bookings, 100,000 chats with 500,000 messages, 400,000 notifications, ~100,000 assistant messages, and the matching ledger. Every account is `loadtest-NNNNN@loadtest.travelbuddy.test`, password `LoadTest-Only-2026!`. Refuses to run without `-v confirm=not-production`. |
| `scripts/loadtest/volume_remove.sql` | Removes all of it (and anything the test wrote as those users). |
| `scripts/loadtest/launch.js` | k6 script: logs in 300 accounts, ramps to 200 requests/s, holds 10 minutes, with thresholds that fail the run if the targets are missed. |

## How to run it against staging

1. Load the data (about a minute on a laptop; a few on `db.t4g.medium`):
   ```bash
   psql "$STAGING_DATABASE_URL" -v confirm=not-production -f scripts/loadtest/volume.sql
   ```
   Staging's database is private. Run `psql` from a one-off ECS task, or through an SSM port-forward to a bastion.
2. Let the load generator through. Set `waf_rate_exempt_cidrs = ["<your IP>/32"]` (if staging has `waf_enabled`) and raise the API's own limits for the run: `RATE_LIMIT_RPS=100000`, `RATE_LIMIT_BURST=100000`, `AUTH_RATE_LIMIT_RPS=100`, `AUTH_RATE_LIMIT_BURST=1000`. One machine is one IP, and every request after the first few hundred would otherwise be a 429.
3. Run k6 (v1.x):
   ```bash
   k6 run -e BASE_URL=https://api.staging.<domain> scripts/loadtest/launch.js
   ```
   k6 exits non-zero if a threshold fails. Watch the `travelbuddy-staging-api` CloudWatch dashboard during the run.
4. Put the rate limits back, then remove the data:
   ```bash
   psql "$STAGING_DATABASE_URL" -v confirm=not-production -f scripts/loadtest/volume_remove.sql
   ```

## Results so far (sandbox, before staging exists)

k6 can't be installed in the build sandbox, so the same traffic mix was driven by a small Python client against the real API binary, PostgreSQL 16 and Valkey, with the volume data loaded. All of it shared **2 vCPUs** with the load generator, so absolute latencies are pessimistic. The staging run above is the real acceptance test.

### Slow queries found and fixed

`pg_stat_statements` at 100 requests/s, mean time per call:

| Query | Before | After | Fix |
| --- | --- | --- | --- |
| Buddy availability: accepted trips on the day (buddy search) | 210 ms | 11 ms | The day filter applied the city's time zone to every booking, so no index could be used. It now also bounds the trip range in UTC (one day of margin), which uses the existing `bookings_no_double_booking` GiST index. |
| Booking detail, booking lists, chat thread, message lookup, payment order, notification fan-out (25 queries) | 50–180 ms | 0.5–2 ms | They compared `id::text = $1`, which can't use a primary key or foreign-key index: every lookup scanned the table. They now compare `id = platform.as_uuid($1)`, which uses the index and still treats a malformed id as "not found" (new test: `TestMalformedIDsAreNotFound`). |
| Chat inbox | 112 ms | 1.6 ms | The last message and unread count were computed for every chat a user ever had, then sorted. The page of 100 is now picked first. |
| Deleting a user (account deletion, DPDP erasure) | over 10 minutes for 20k users | under 2 minutes | 20 foreign keys had no index on the referencing column (e.g. `messaging.messages.sender_id`), so every deleted row scanned the child table. Indexes added in migration 00012, and `TestForeignKeysAreIndexed` now fails if a new one is missing. The data export's "messages you sent" also uses the new index. |

### Latency after the fixes, 80 requests/s (sandbox)

| Endpoint | p50 | p95 | p99 |
| --- | --- | --- | --- |
| Buddy search (`/v1/buddies`) | 22 ms | 34 ms | 42 ms |
| Buddy dashboard | 11 ms | 18 ms | 26 ms |
| Home feed | 7 ms | 11 ms | 17 ms |
| My bookings | 7 ms | 10 ms | 14 ms |
| Inbox | 3 ms | 8 ms | 10 ms |
| Chat messages | 3 ms | 4 ms | 5 ms |
| Notifications | 3 ms | 4 ms | 7 ms |
| Send a message (write) | 6 ms | 9 ms | 10 ms |
| **All reads** | | **23 ms** | |

No errors. Before the fixes the same machine could not hold 100 requests/s (p95 over a minute, with requests queueing for database connections).

### CPU cost, used to size production

At 80 requests/s the API process used about **2.2 ms of CPU per request** and PostgreSQL about **2.0 ms**. At 200 requests/s that is roughly 0.45 vCPU for the API and 0.4 vCPU for the database. Production runs two 1 vCPU tasks (one per availability zone, autoscaling to 6 at 55% CPU) and `db.t4g.large` (2 vCPU), which leaves about 4× headroom over the 10× target.

At 200 requests/s in the sandbox the Python load generator itself ran out of CPU (it fell behind its own schedule), so that run says nothing about the server. That is the run to repeat on staging with k6.
