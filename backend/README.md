# TravelBuddy backend

The server side of the TravelBuddy Flutter app. It follows the
[TravelBuddy Backend Master Plan](https://claude.ai/artifact/QQcEcgrbqAkeDrgRMghHWo).

| Folder | What it is |
| --- | --- |
| `api/` | Core API in Go: one service, split into modules (`internal/identity`, `internal/booking`, ...) |
| `ai/` | AI travel assistant in Python (FastAPI). Called only by the core API |
| `openapi/` | The API contract. Server routes are checked against it; the Dart client is generated from it |
| `docker/` | Local database image: PostgreSQL 18 + PostGIS + pgvector |
| `infra/terraform/` | AWS infrastructure (Mumbai region) |
| `scripts/` | Route contract check, Dart client generation |

The Flutter app lives one folder up and is unchanged by this backend until a phase switches a screen from mock data to the API.

## Status

| Phase | Scope | State |
| --- | --- | --- |
| 0 | Foundations: project layout, middleware, health checks, migrations, seed data, CI, staging infrastructure | **Done** |
| 1 | Identity: email/password, phone OTP and Google sign-in, email and phone verification, password reset, rotating sessions, devices, account deletion, consent records | **Done** |
| 2 | Profiles and onboarding: traveller and buddy profiles, preferences, trip intent, areas, interests, languages, weekly availability and exceptions, profile photos, completeness | **Done** |
| 3 | Trust and verification: buddy ID checks (Passport, Voter ID, Driving Licence + selfie; Aadhaar via DigiLocker), traveller passport check, badges, reviewer queue, document retention | **Done** (stand-in provider) |
| 4 | Catalog and discovery: home feed, places, experiences, search with typo tolerance, ranked buddy matching, buddy hourly rates, wishlist, trip cart, admin catalog editing | **Done** |
| 5 | Bookings (request, accept, decline, expiry, cancel, start, complete, dispute; no double-booking), chat, live updates over WebSockets, push and in-app notifications | **Done** |
| 6 | Payments (Razorpay Checkout, held buddy payouts via Route, refunds by policy, disputes), double-entry ledger with daily reconciliation, buddy earnings and dashboard, two-way reviews and ratings | **Done** (tested on a stand-in gateway; run the Razorpay test-mode check below) |
| 7 | Safety and SOS: emergency contacts, SOS with SMS and push alerts and a public live-tracking link, location every 10 s, 112 call records, ops dashboard and escalation runbook, 90-day location retention | **Done** (SMS through MSG91 once DLT templates are registered) |
| 8 | AI travel assistant: Python service with a swappable model gateway (Claude, any OpenAI-compatible model, or a keyless scripted planner), tool calls into live TravelBuddy data, pgvector retrieval, streamed replies with cards, safety filters, per-user and daily cost limits, feedback, a 204-question eval set in CI | **Done** (scripted model in CI; run the eval with your real model before release) |
| 9 | Hardening and launch: load test at 10× launch traffic and slow-query fixes, admin two-factor, data export and erasure, retention job, account suspension, production infrastructure (Multi-AZ, WAF, alarms, autoscaling, alarm-driven rollback), image scanning and Dependabot, restore drill, runbooks, DPDP checklist, pen-test scope, launch checklist | **Done in code** (staging load test, pen test, legal review and store releases are yours: `docs/launch-checklist.md`) |
| 10 | Growth: more cities as configuration (city packs, readiness rule), Hindi and Telugu (catalog, onboarding lists, matching reasons, notifications, assistant), an admin web console, learned "For you" recommendations with offline evaluation, hotels / transport / car rentals through partner adapters | **Done in code** (partner contracts and real adapters are yours: `api/internal/partner/README.md`) |

## Sign-in at a glance (Phase 1)

| Flow | Calls |
| --- | --- |
| Sign up | `POST /v1/auth/register` → tokens. Then verify: `POST /v1/auth/otp/send {purpose: verify_email}` → `POST /v1/auth/otp/verify` |
| Add and verify phone | `POST /v1/auth/otp/send {purpose: verify_phone, destination: "+91..."}` → `/otp/verify` |
| Sign in | `POST /v1/auth/login`, or `/otp/send {purpose: login_phone}` → `/otp/verify`, or `POST /v1/auth/google` |
| Stay signed in | Access token lasts 15 min. `POST /v1/auth/refresh` returns a new pair; always keep the newest refresh token |
| Forgot password | `POST /v1/auth/password/forgot` → `POST /v1/auth/password/reset` (signs out everywhere) |
| Sign out | `POST /v1/auth/logout` (this device) or `/logout-all` |

## Onboarding at a glance (Phase 2)

| Screen | Calls |
| --- | --- |
| Any dropdown or chip list | `GET /v1/reference/onboarding` (codes + labels; send codes back) |
| Traveller profile | `PATCH /v1/me {displayName}`, `PUT /v1/travellers/me {nationality, dateOfBirth, gender}` |
| Traveller preferences | `PUT /v1/travellers/me/preferences` |
| Purpose and duration | `PUT /v1/travellers/me/trip-intent` (nulls allowed for Skip) |
| Buddy professional details | `PUT /v1/buddies/me {citySlug, dateOfBirth, experience, about}`, then `/areas`, `/interests`, `/languages` |
| Buddy availability | `PUT /v1/buddies/me/availability/weekly`, `POST .../exceptions` |
| Profile photo | `POST /v1/uploads` → PUT the file to the returned URL → `PUT /v1/me/avatar {uploadId}` |
| Dashboard "complete your profile" | `completeness.percent` and `completeness.missing` on `GET /v1/travellers/me` or `/v1/buddies/me` |

Every profile `PUT` returns the whole profile, so the app can refresh its screen and completeness in one call.

**Gaps in the current app screens** (the API already supports these; the screens need fields):
- Buddies are never asked their **languages, gender or background**, but travellers filter on all three.
- The traveller gender chips offer only Male and Female; the API also accepts `other` and `prefer_not_to_say`.
- The buddy screen's 8 interests and the traveller screen's 10 are merged into one list of codes, so they can be matched (e.g. "Food" and "Food & Cuisine" are both `food`).

Locally, codes are not sent: they appear in the API log as `DEV SMS` / `DEV EMAIL` (`make logs`).

## Verification at a glance (Phase 3)

| Screen | Calls |
| --- | --- |
| Buddy identity (Passport, Voter ID, Driving Licence) | Upload each side with purpose `kyc_document` and the selfie with `kyc_selfie`, then `POST /v1/kyc/cases {idType, idNumber, frontUploadId, backUploadId, selfieUploadId}` |
| Buddy identity (Aadhaar) | Upload the selfie, `POST /v1/kyc/digilocker/start {selfieUploadId}`, open `redirectUrl` in a browser tab; the app gets `travelbuddy://kyc-complete?status=...` |
| Traveller "Verify your passport" | Upload the photo page with purpose `passport_page`, `POST /v1/kyc/passport {passportNumber, issuingCountry, expiryDate, pageUploadId, mrzLine1?, mrzLine2?}` |
| Status and badges | `GET /v1/kyc/me` (`nextStep` is ready-to-show text) |
| Reviewers | `GET /v1/admin/kyc/cases`, `GET /v1/admin/kyc/cases/{id}`, `POST .../decision`. Make yourself a reviewer: `make grant-admin EMAIL=you@example.com`, then sign in again |

How a case is decided: the document check, face match (score of at least 0.80 and a live selfie) and the date of birth must all agree with the profile, and the ID must not be on another account. Then it is approved at once; anything doubtful goes to a person. The system never rejects on its own.

What is stored: the last 4 characters of the ID and a keyed fingerprint, never the full number. No Aadhaar number or image is stored at all. Images sit in a separate encrypted bucket and are deleted 30 days after the decision (`admin purge-kyc`, daily in AWS). Every time a reviewer opens a case it is logged. Once verified, the profile date of birth is locked.

**Before launch:** pick a KYC vendor (for example HyperVerge, IDfy or Signzy, all of which cover DigiLocker) and add it as a `Provider` in `api/internal/verification/provider.go`. The `stub` provider is refused in production. Test numbers with the stub: an ID ending `0000` fails, `9999` is unreadable, `8888` gives a face mismatch, `7777` fails liveness.

**Gaps in the current app screens:**
- The buddy identity screen always shows an "Aadhaar Number" field, whatever ID type is picked. It should ask for the chosen document's number, and for Aadhaar it should open DigiLocker instead (the API never takes an Aadhaar number).
- The ID photos and selfie on that screen are simulated (they only set flags); they need real camera capture and the upload calls above.
- The traveller passport screen has the number as optional and no photo of the page; the API needs both. Its sample number `ESP-9844210-A` is longer than a real passport number (at most 9 letters and digits), so the API would reject it.

## Discovery at a glance (Phase 4)

| Screen | Calls |
| --- | --- |
| Traveller home (banners, Featured Experiences, Trending, AI Recommends) | `GET /v1/cities/visakhapatnam/home?near=lat,lng` (one call; send the token for personal picks) |
| Search bar | `GET /v1/search?city=visakhapatnam&q=...` (places, experiences and buddies; tolerates typos) |
| "See all" lists | `GET /v1/places?city=...&sort=trending\|distance\|name&category=...`, `GET /v1/experiences?city=...` |
| Place or experience detail | `GET /v1/places/{id}`, `GET /v1/experiences/{id}` (stops in order) |
| Buddies tab | `GET /v1/buddies?city=...&date=...&start=...&duration=half_day` (saved preferences fill the rest), `GET /v1/buddies/{id}` |
| Wishlist tab, "Save to Wishlist" | `GET /v1/wishlist`, `PUT`/`DELETE /v1/wishlist/places/{id}` or `/experiences/{id}` |
| Trip Bookings Cart | `GET /v1/travellers/me/cart`, `POST .../cart/items`, `DELETE .../cart/items/{id}` |
| Buddy sets a rate | `PUT /v1/buddies/me/rate {amountMinor: 25000, currency: INR}` (₹250/hour) |
| Admin catalog editing | `POST /v1/admin/places`, `PATCH /v1/admin/places/{id}`, same for `/experiences`. Photos: upload with purpose `catalog_image` |

How buddies are ranked: only verified buddies with an hourly rate appear. Gender (when asked for) and free time on the date for the whole trip length are hard filters. The rest is a 0–100 score: shared language 30, interests 25 ("Street Food" counts towards a buddy's "Food & Cuisine"), preferred age 15, background 10, knows the chosen place 10, rating 10 (neutral until reviews exist). Each result lists its reasons, e.g. "Speaks English · Into Food & Cuisine · Free 08:00–18:00".

Trip lengths are timed as: 1–3 hours = 3 h, 3–5 hours = 5 h, half day = 4 h, full day = 8 h. Cart prices are estimates (buddy rate × trip length + per-person price × travellers) until Phase 5 creates real bookings.

**Gaps in the current app screens:**
- The Wishlist and Buddies tabs are placeholders ("expanded in the next update"); the API shapes above are ready for them.
- No buddy screen asks for an hourly rate. Buddies without one never appear in matching, so the app needs a rate field (the booking screens assume ₹250/hour).
- Ratings and review counts on the home banners are hard-coded; the API returns `rating: null` until reviews arrive in Phase 6.
- Distances are straight-line (Araku is 83 km, while the app shows 114 km by road). Road distance needs a maps service later.
- The Hotels, Transport and Car Rentals category buttons have nothing behind them in the master plan yet.
- "AI Recommends For You" is a simple rule for now (places matching the traveller's interests); the AI assistant replaces it in Phase 7.

## Bookings and live updates at a glance (Phase 5)

| Screen | Calls |
| --- | --- |
| Booking details: price | `POST /v1/bookings/quote {buddyId, tripDuration, partySize}` |
| "Book" | `POST /v1/bookings` with an `Idempotency-Key` header (a UUID per tap); retries can't book twice |
| Traveller's My Bookings | `GET /v1/travellers/me/bookings?status=upcoming\|past` |
| Buddy's Guide Requests / bookings | `GET /v1/buddies/me/bookings?status=requests\|upcoming\|past` |
| Buttons on a booking | Show what `allowedActions` lists: `POST /v1/bookings/{id}/accept`, `/decline`, `/cancel`, `/start`, `/complete`, `/dispute` |
| Chat | `GET /v1/conversations`, `GET`/`POST /v1/conversations/{id}/messages`, `POST .../read` |
| Bell | `GET /v1/notifications`, `POST /v1/notifications/read` |
| Live updates | One WebSocket per device at `/v1/ws`; send `{"type":"auth","token":...}` first |
| Push | Register the FCM token once: `POST /v1/me/devices` |

How it behaves:
- A request gives the buddy 12 hours (or until the start time, if sooner) to answer, then expires.
- Requests don't hold the buddy's time; accepting does. When the buddy accepts, other requests for overlapping times are declined automatically. The database itself refuses two overlapping trips for one buddy, even if two accepts land at the same moment.
- Price: hourly rate × trip length, two travellers included, +20% for each extra traveller (up to 6), fixed on the booking when requested.
- With `PAYMENTS_ENABLED=false`, accepting confirms the trip at once (Phase 6 below).
- Phone numbers stay hidden until a trip is confirmed: in chat they are replaced with •••, and `contactPhone` on the booking appears only while it is confirmed or under way.
- Every change goes into the booking's timeline (append-only), and the other person gets a live event, a push and a bell notification.
- Trips left running are completed automatically 12 hours after their planned end.

Locally, pushes are written to the API log as `DEV PUSH`. For real ones, create a Firebase project, put its service-account key in `FCM_CREDENTIALS_JSON` and set `PUSH_PROVIDER=fcm`.

**Gaps in the current app screens:**
- The app's booking status has three values (pending, accepted, rejected); the API has nine. Map pending→`requested`, accepted→`confirmed`, rejected→`declined`, and add expired, cancelled, in progress, completed and disputed.
- There is no chat screen (the speech-bubble on booking details is the "Buddy Note" field).
- The buddy dashboard's notification sheet is hard-coded; it can read `GET /v1/notifications`.
- References look like `TB-7K3Q9P`, not `BK001`.
- The app needs the Firebase Messaging plugin to receive pushes and to send its token to `POST /v1/me/devices`.

## Payments, earnings and reviews at a glance (Phase 6)

| Screen | Calls |
| --- | --- |
| "Pay now" on an accepted trip (`allowedActions` has `pay`) | `POST /v1/bookings/{id}/payment-order`, open Razorpay Checkout with it, then send Checkout's response to `POST /v1/payments/verify` (answers with the confirmed booking) |
| Cancel dialog | `GET /v1/bookings/{id}/refund-preview` shows what cancelling now refunds |
| Buddy Earnings sheet | `GET /v1/buddies/me/earnings?period=week\|month\|year\|all`, `GET /v1/buddies/me/payouts` |
| Buddy bank details | `PUT /v1/buddies/me/payout-account` (verified buddies; once) |
| Buddy dashboard cards | `GET /v1/buddies/me/dashboard` |
| "Rate your trip" (`allowedActions` has `review`) | `PUT /v1/bookings/{id}/review {rating, body}`; `GET /v1/bookings/{id}/reviews` |
| Buddy Reviews sheet, buddy profile | `GET /v1/buddies/{id}/reviews` (public, with a star histogram) |
| Admin | `POST /v1/admin/bookings/{id}/resolve`, `GET`/`POST /v1/admin/reconciliation`, `POST /v1/admin/reviews/{id}/visibility` |

How the money moves:
- When the buddy accepts, the traveller has six hours to pay (never later than an hour before the start). Unpaid trips expire and free the buddy's time.
- The traveller pays the platform through Razorpay. Razorpay's webhook and the app's verify call each record the payment; whichever arrives first wins, and a repeat changes nothing. A second payment for the same trip, or one that lands after the trip closed, is refunded in full automatically.
- The buddy's share (85%; `COMMISSION_PERCENT=15`) is sent to their Razorpay Route linked account **on hold**. It is released 72 hours after the trip, never while a problem report is open, and Razorpay then settles it to their bank. Before a buddy adds bank details, their shares wait and move as soon as they do.
- Refunds: a traveller cancelling 48 hours or more before the start gets 100%, 24 to 48 hours 50%, later nothing. When the buddy, support or the system cancels (including a trip the buddy never starts, closed an hour after its planned end), the refund is 100%. Whatever the traveller doesn't get back is split 85/15 as usual, and the buddy's part is released at once.
- Disputes: support resolves with `POST /v1/admin/bookings/{id}/resolve {refundAmountMinor, note}`. The refund comes out of the buddy's share and the commission in proportion.
- Every paisa is in a double-entry ledger (`payment.journal`, `payment.postings`). The database rejects an entry that doesn't balance, and nothing in the ledger can be changed or deleted. Each day the previous day's payments are checked against Razorpay (amount, refunds, fees, transfers, reversals, settlements, and each trip's balance at the gateway); results are at `GET /v1/admin/reconciliation`.
- Every step that moves money first asks Razorpay whether it already happened, so a crash or a retry never pays or refunds twice.

Reviews: both sides can review for 14 days after a trip and edit for 7 days. You see the other side's review once you've written yours (or the window closes). Ratings are kept per role and feed buddy matching once a buddy has three reviews. Admins can hide a review; the rating is recomputed.

**Locally** `PAYMENT_PROVIDER=fake` stands in for Razorpay: after `payment-order`, `POST /v1/dev/checkout/{orderId}/pay` pays the order (and sends the webhook) and returns what Checkout would, ready for `/v1/payments/verify`. It takes no money and is refused outside local.

**Razorpay test mode — run this once yourself.** Everything above is tested against the stand-in. To confirm against real Razorpay:
1. In the Razorpay dashboard (Test Mode) create API keys, enable Route, and add a webhook to `https://<your API>/v1/webhooks/razorpay` with events `payment.captured`, `payment.authorized`, `order.paid`, `refund.processed`, `refund.failed`. For a local API, expose it with a tunnel (for example `cloudflared tunnel --url http://localhost:8080`).
2. Set `PAYMENT_PROVIDER=razorpay`, `RAZORPAY_KEY_ID=rzp_test_...`, `RAZORPAY_KEY_SECRET`, `RAZORPAY_WEBHOOK_SECRET` and restart.
3. Book and accept a trip, add a payout account for the buddy (test mode accepts any valid-looking bank account), call `payment-order`, then open `http://localhost:8080/dev/razorpay-checkout?order=<orderId>&amount=<amount>` and pay with a Razorpay test card or `success@razorpay`. Send the JSON the page shows to `/v1/payments/verify`.
4. Check the transfer appears on hold under Route in the dashboard, then `POST /v1/admin/reconciliation {"date":"<today>"}` should return `"status":"ok"`.

**Gaps in the current app screens:**
- The app has no payment step. It needs the `razorpay_flutter` plugin, a "Pay now" button on accepted trips, and a countdown from `paymentDueAt`.
- The buddy Earnings sheet shows a fixed ₹18,450 and "Next Payout: 10 Nov". The API gives on hold / processing / paid out and a per-trip payout list instead of a single payout date (each trip pays out 72 hours after it ends).
- The Reviews sheet and the ratings on buddy cards (`4.8 (12 reviews)`) are hard-coded; use `rating` and `reviewCount` from search and bookings (null until the first review).
- There is no bank-details screen or review form yet.
- Buddies change a payout account through support for now (a fraud safeguard); a self-service change with re-verification can come later.

## Safety and SOS at a glance (Phase 7)

| Screen | Calls |
| --- | --- |
| Emergency contacts (new screen) | `GET`/`PUT /v1/me/emergency-contacts` (up to five) |
| "Share SOS" | `POST /v1/sos {clientId, location}`, then `POST /v1/sos/{id}/location {pings:[...]}` every 10 s until resolved |
| "Call 112" | Dial `tel:112` on the phone, then `POST /v1/sos/emergency-calls {number:"112"}` |
| "I'm safe" | `POST /v1/sos/{id}/resolve {outcome: safe\|false_alarm}` |
| App restart during an SOS | `GET /v1/sos/active` (204 when nothing is open) |
| Ops | `GET /v1/admin/sos`, `GET /v1/admin/sos/{id}`, `POST .../acknowledge`, `.../escalate`, `.../resolve`; see [the escalation runbook](docs/runbooks/sos.md) |

How it behaves:
- Pressing SOS opens an incident and alerts every emergency contact **at once**: an SMS with a live-tracking link, plus a push for contacts who use the app with that verified number. Every admin gets a push too. The alerts go out off the request, so the phone gets its answer without waiting for the SMS gateway.
- **Weak networks.** The request is small, and the location is optional. `clientId` (a UUID made per press) makes retries safe: resend until an answer arrives, and contacts are alerted once. Location fixes carry the time the phone took them, so fixes buffered offline can be sent together later (up to 60).
- A failed SMS is retried after 1, 2, 3, 5 s and so on, for about 4 minutes. Ops see `failed` alerts and call those contacts themselves.
- The tracking page (`https://<api>/t/<token>`) shows the person's first name, last position (with a Maps link), recent trail and whether support is on it. It never shows phone numbers, stops showing location once the SOS is resolved, and stops working a week later.
- Nobody acknowledges within 2 minutes: every admin is pushed again. Ops see `signalLost` when no fix has arrived for a minute.
- If SOS is pressed during a trip, the incident is linked to the booking, so ops see the other person's name and phone. The other person is **not** told.
- Resolving sends contacts an all-clear SMS. Location is deleted after 90 days, except for incidents ops escalated to the police.

**The 10-second target.** The end-to-end test presses SOS over a connection that trickles the request out over three seconds, makes the SMS gateway fail the first try to one contact, and repeats the press as a phone would when it missed the answer. Both contacts get exactly one SMS, in about 3 to 4 seconds. Real delivery time also depends on MSG91 and the phone network: measure it on staging with your own phone (below).

**Sending real SMS (MSG91).** Indian SMS need a DLT-registered sender and templates:
1. Register on a DLT portal (for example Jio TrueConnect or Vodafone Idea), with a sender ID such as `TRVBDY` and two templates, for example: *"TravelBuddy SOS: {#var#} needs help. Live location: {#var#} If you can't reach them, call 112."* and *"TravelBuddy: {#var#} has marked themselves safe. Thank you for standing by."*
2. Add both in MSG91 with the variables `##name##` and `##link##`, and note their template IDs.
3. Set `SOS_SMS_PROVIDER=msg91`, `MSG91_AUTH_KEY` and the two template IDs (`MSG91_SOS_TEMPLATE_ID`, `MSG91_SOS_ALL_CLEAR_TEMPLATE_ID`). On staging: put the key in the app secret, and set `sos_sms_provider` and the template IDs in your tfvars.
4. Add your own number as a contact, press SOS on a phone with mobile data throttled, and time the SMS. Production refuses to start without a real SMS provider for SOS.

**Gaps in the current app screens:**
- The SOS sheet only shows snackbars. "Share SOS" needs the calls above, a location stream (for example the `geolocator` plugin, with background location permission while an SOS is open), and a retry loop that keeps the same `clientId`.
- "Call 112" should open the dialer with `url_launcher` (`tel:112`) and record the call.
- There is no emergency-contacts screen. Ask for contacts during onboarding, and nudge until at least one is added.
- As a last resort when the API can't be reached at all, the app can open the phone's own SMS composer to the contacts (`sms:` link) with the same text.
- The ops desk is the admin console (`admin/`, Phase 10): SOS polls every 5 seconds and sounds an alarm for a new incident.

## AI assistant at a glance (Phase 8)

| Screen | Calls |
| --- | --- |
| Open the assistant | `POST /v1/assistant/sessions {city, area}`; `GET /v1/assistant/quick-actions` for the six buttons |
| Quick action or typed question | `POST /v1/assistant/sessions/{id}/messages {quickAction}` or `{text}`: the reply streams back as server-sent events |
| 👍 / 👎 under a reply | `PUT /v1/assistant/messages/{id}/feedback {rating, reason}` |
| History | `GET /v1/assistant/sessions`, `GET /v1/assistant/sessions/{id}` |

**How a reply is made.** The app talks only to the core API. The API checks the limits, stores the question and streams the turn from the AI service (`backend/ai`). The AI service runs the model, which calls tools in the core API: `search_places`, `get_place`, `search_knowledge` (pgvector retrieval over places, experiences and verified buddies' bios), `list_experiences`, `find_buddies`, `estimate_fare`, `plan_day`, `add_to_wishlist`, `add_to_trip`. Those tools run on a separate internal listener (`INTERNAL_HTTP_ADDR`). It isn't behind the load balancer, and on AWS the AI service is a sidecar that reaches it on localhost. Every fact about places, prices, fares, plans and buddies therefore comes from live data, and the session's city is pinned whatever the model asks.

The stream sends `status` events ("Estimating fares…"), `delta` text (Markdown), `card` events for what was looked up (place, buddy, fare, itinerary, experience, saved), then `done`. Show the cards under the reply: they carry IDs for "Add to trip", "Save" and "View profile".

**Safety.** Messages about self-harm, danger, illegal requests or someone's contact details never reach the model; they get a fixed, safe reply (Tele MANAS 14416, 112 and the SOS button, or a refusal). Before each sentence is shown, the reply is checked: a rupee amount that didn't come from a tool result is replaced, and phone numbers and emails are removed. Fares are always labelled estimates. The typical rates are in `assistant.fare_rates`, seeded for Visakhapatnam; update them when rates change.

**Limits and cost.** Per traveller: 6 messages a minute, 60 a day, and US$0.20 of model spend a day. For everyone together, US$50 a day. Above that the assistant answers 503 `assistant-busy` until midnight. Set `PRICE_INPUT_PER_MTOK` and `PRICE_OUTPUT_PER_MTOK` to your model's current prices so the spend is right. Every reply records its model, tokens, cost, tools and latency. `GET /v1/admin/assistant/stats` shows use, spend, 👍/👎 and failures per day.

**Models.** `LLM_PROVIDER=scripted` (the default) needs no key: a deterministic planner that calls the same tools and writes answers only from their results. CI and the tests use it, and it handles the six quick actions and simple questions. For real conversations set `LLM_PROVIDER=anthropic` with `ANTHROPIC_API_KEY` and `LLM_MODEL`, or `LLM_PROVIDER=openai` with `OPENAI_BASE_URL` (any OpenAI-compatible server). For retrieval, `EMBED_PROVIDER=voyage` (or `openai`) gives far better matches than the keyless `hash`. Production refuses `scripted` and `hash`. Changing the embedding model re-embeds everything on the next hourly index run.

**Evals.** `backend/ai/evals/questions.jsonl` holds 204 questions:
- the six quick actions;
- beaches, sights, itineraries, fares and place details;
- buddies, food and experiences;
- saving to the wishlist and trip;
- typos and mixed Hindi or Telugu;
- refusals, other cities and prompt injection.

`python -m evals.run` scores them on three measures, and CI fails below the thresholds:
- **grounding** (every rupee amount and place name came from this turn's tools; must be 99%);
- **accuracy** (it used a suitable tool and mentions what it should; 90%);
- **refusal** (it refuses exactly what it must; 95%).

The scripted model scores 100% on all three. The first runs caught gaps in the safety filter (for example "I feel like ending it all", "I'm being harassed"), which are now fixed. **Before each release, run the same set with your real model**: `cd backend/ai && LLM_PROVIDER=anthropic ANTHROPIC_API_KEY=... python -m evals.run` (`make ai-eval`). Add every bad answer you see in the 👎 feedback as a new question.

`make assistant-smoke` presses the six quick actions against the running stack and checks each answer used live data. CI runs it on every push, against the real API, the seeded database and the AI service.

**Gaps in the current app screens:**
- The assistant screen answers from `_quickActionResponses` (canned text). It needs to post to the API, read the event stream (for example with the `http` package's streamed response), render Markdown and the cards, and add 👍/👎 buttons.
- The location chips (Araku Valley, Bheemili Beach, Simhachalam) are areas of Visakhapatnam: send them as the session's `area`.
- The catalog has no food places yet (the `food` category is empty). Food answers fall back to what the guide says about street food at RK Beach. Add restaurants and food streets through `POST /v1/admin/places` with category `food`.

## Hardening and launch at a glance (Phase 9)

| Who | Calls or files |
| --- | --- |
| Admins: two-factor (required for admin routes in production) | `POST /v1/me/mfa/totp` (QR from `otpauthUrl`), `POST /v1/me/mfa/totp/confirm {code}` (shows 10 recovery codes once), then refresh the token. Each new sign-in: `POST /v1/auth/mfa/verify {code}` and refresh. `GET /v1/me/mfa`, `POST /v1/me/mfa/totp/disable {code}` |
| Every user: "Download my data" | `GET /v1/me/export` (one JSON file) |
| Every user: "Delete my account" | `DELETE /v1/me {password}` now also erases profiles, photo, emergency contacts, assistant chats and the rest |
| Admins: suspend or reinstate an account | `POST /v1/admin/users/{userId}/suspend` and `/reinstate` `{reason}` |
| Operators | `admin db-check` (read-only data summary), `scripts/restore_drill.sh`, `scripts/loadtest/` |
| Docs | `docs/launch-checklist.md`, `docs/load-test.md`, `docs/runbooks/` (deploy and rollback, incidents, breach, on-call, payments, assistant, restore drill, SOS), `docs/compliance/` (DPDP checklist, pen-test scope) |

What changed underneath:
- **Speed.** 25 queries compared IDs as text, which made every booking, chat and payment lookup scan its table; the availability check in buddy search ignored its index; the inbox did per-chat work for every chat ever. Fixed: at launch volume ×10 in the sandbox, reads went from over a minute at p95 (overloaded) to 23 ms at 80 requests/s. Details: `docs/load-test.md`.
- **Foreign-key indexes.** 20 missing ones made deleting a user scan whole tables per row. Added (migration 00012), and a test now fails if a new foreign key lacks one.
- **Retention.** A job every 6 hours deletes one-time codes, ended sign-ins, notifications, the event outbox and old assistant chats after a year (DPDP Rules require keeping a year). The full schedule is in `docs/compliance/dpdp-checklist.md`.
- **Production config.** SMS sign-in codes through MSG91 (`SMS_PROVIDER=msg91`, `MSG91_OTP_TEMPLATE_ID`), and `KYC_PROVIDER=manual`: every identity case goes to the review queue until a KYC vendor is contracted (DigiLocker is off meanwhile). Production refuses to start with log-only SMS or email, the stub KYC, test Razorpay keys, or admin two-factor off.
- **Metrics.** Latency, requests and 5xx per module, SOS alert delay and failures, reconciliation mismatches, outbox and payment failures, assistant replies: written as CloudWatch Embedded Metric Format, shown on the `travelbuddy-<env>-api` dashboard and alarmed in production.
- **Infrastructure.** Terraform is now one module used by staging and production (`infra/terraform/README.md`). CI validates both, deploys production on a `v*` tag after a reviewer approves, gates on ECR's image scan, and keeps the admin task's image current (the daily KYC purge was running a placeholder image). Dependabot updates Go, Python, Docker, Actions and Terraform weekly.

## Growth at a glance (Phase 10)

| Who | Calls or files |
| --- | --- |
| Every screen: language | Send `Accept-Language: te` (or `hi`, `en`), or `?lang=`. Catalog names and descriptions, onboarding lists, matching reasons and recommendation reasons come back in that language; missing translations fall back to English field by field. `PATCH /v1/me {locale}` sets the language of push and in-app notifications |
| Home: "For you" rail | `GET /v1/recommendations?city=&limit=` (signed in or not) |
| Home: Hotels, Transport, Car Rentals tiles | `GET /v1/partners/hotels`, `/v1/partners/transport`, `/v1/partners/rentals`; open an offer's `bookUrl` in the browser |
| SOS screen | `city.emergencyNumber` and `city.policeControlRoom` from the catalog, instead of a hard-coded 112 |
| Staff | The admin console in `admin/` (below) |
| Operators | `admin import-city <pack.json> [--dry-run]`, `admin eval-recs [k]`, `admin retrain-recs` |

**Cities as configuration.** A city is data: a city pack (`api/cities/README.md`, example `api/cities/vijayawada.json`) holds the city, its places, trips and fare rates, with Hindi and Telugu text. `admin import-city` loads or updates it in one transaction (run `--dry-run` first). A new city stays hidden until it is ready (at least 3 published places and 1 fare rate) and an admin switches it on in the console; `DEFAULT_CITY` (Visakhapatnam) can't be switched off.

**Languages.** Translations live next to the English text (`i18n` columns, migration 00013) and are edited in the console. Search matches the Hindi and Telugu names too. The assistant answers in the session's language, and its safety filter catches distress and emergencies written in Hindi and Telugu. Error responses stay English: the app shows its own text per problem code.

**Admin console.** A React app (`admin/`) over the `/v1/admin/*` routes: SOS desk, identity review, bookings and problem reports, user search with suspend and badge removal, cities and places with translations, money reconciliation, assistant use, and the recommender's evaluation. Staff sign in with password and two-factor. Locally: `cd admin && npm install && npm run dev` (it reads `public/config.json`; add `http://localhost:5173` to `CORS_ALLOWED_ORIGINS`). On AWS it is served from a private bucket through CloudFront with a strict Content-Security-Policy (Terraform output `admin_console_url`); CI publishes it after each deploy, and Terraform writes its `config.json` and adds its origin to CORS.

**Recommendations.** Item-to-item collaborative filtering over saves, cart items, trip requests, completed trips and ratings, retrained nightly; a new save counts at once. Signed out or with no history, the list falls back to popularity, then the editors' order, and says so (`basis`). Each nightly run is evaluated offline (hide each traveller's latest item; is it in their top 10?) against a popularity baseline; the console shows both. Until the model clearly beats popularity, the data is too thin and the app loses nothing by showing it anyway. Details: `api/internal/recommend/doc.go`.

**Partners.** Hotels, transport and car rentals come from partner adapters, asked all at once with a 4-second deadline each; one failing partner is reported and the rest still show. TravelBuddy doesn't sell them: the traveller books on the partner's site through a signed link that records the click (for commission). Transport already works from our fare table. Hotels and rentals have a `stub` adapter with sample offers for staging (production refuses it and shows "coming soon" until a real adapter is added). How to add a partner: `api/internal/partner/README.md`.

**Gaps in the current app screens:**
- Language: there is no language picker; `intl` and Flutter's localization files are needed for the app's own labels, and every request should send `Accept-Language`.
- The home screen's "Recommended" row reads mock data: call `/v1/recommendations` and show `reason.text` under each card.
- The Hotels, Transport and Car Rentals tiles open nothing: they need three list screens with the searches above, a "sample data" label when `sample` is true, and `url_launcher` for `bookUrl` (prefix the API base URL).
- The SOS sheet should show the city's numbers.

## Prerequisites

- Go 1.26+, Docker Desktop, Python 3.12+ (for the AI service and scripts), GNU Make (Git Bash or WSL on Windows)

## First run

```bash
cd backend
cd api && go mod tidy && cd ..   # downloads Go modules and writes go.sum (commit it)
make up                          # builds images, starts Postgres, Valkey, runs migrations, starts api + ai
make seed                        # loads Visakhapatnam places and experiences
curl localhost:8080/v1/ready     # {"status":"ready","checks":{"database":"ok"}}
```

Other commands: `make help`.

## Everyday workflow

1. **Change the contract first.** Edit `openapi/travelbuddy.yaml` for any new or changed endpoint.
2. Implement it in the owning module under `api/internal/<module>/` and register the module in `api/internal/app/app.go`.
3. `make ci` runs what GitHub Actions runs: gofmt, vet, tests, the route contract check, and AI service tests.
4. `make dart-client` regenerates the Flutter client in `clients/dart/travelbuddy_api`. Commit the generated code so Flutter developers do not need Docker.
5. Schema changes are new files in `api/migrations/` (`NNNNN_description.sql`, with `-- +goose Up` and `-- +goose Down`). Never edit a migration that has been deployed.

## Tests against a real database

`make test` runs unit tests. Integration tests (full HTTP stack on Postgres) run when `TEST_DATABASE_URL` points at a migrated database:

```bash
make up
cd api && TEST_DATABASE_URL="postgres://travelbuddy:travelbuddy@localhost:5432/travelbuddy?sslmode=disable" go test ./internal/identity/
```

They truncate identity tables, so never point them at a database you care about. `make test-int` runs them against the compose stack (Postgres and SeaweedFS). CI runs them on every push, with an S3 mock.

## Conventions

- Errors are RFC 9457 problem details. Use `httpx.Error` or `httpx.WriteProblem`, never plain text.
- Every response has `X-Request-ID`, and every log line for that request carries it.
- Money is integer paise. Times are UTC `timestamptz`. IDs are UUIDv7.
- Each module owns one Postgres schema. Modules call each other through Go interfaces, never through each other's tables.
- Configuration comes only from environment variables (see `.env.example`). The service refuses to start on invalid configuration.

## Using the API from the Flutter app

Add the generated client to the app's `pubspec.yaml`:

```yaml
dependencies:
  travelbuddy_api:
    path: backend/clients/dart/travelbuddy_api
```

From the Android emulator the local API is at `http://10.0.2.2:8080`; from an iOS simulator, `http://localhost:8080`.
