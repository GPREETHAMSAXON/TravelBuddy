<div align="center">

<img src="https://capsule-render.vercel.app/api?type=waving&height=220&color=0:0F766E,50:0EA5E9,100:6366F1&text=TravelBuddy&fontColor=ffffff&fontSize=64&fontAlignY=36&desc=Local%20buddies%20%C2%B7%20safe%20trips%20%C2%B7%20one%20platform&descAlignY=58&descSize=18&animation=fadeIn" alt="TravelBuddy" width="100%"/>

<a href="https://github.com/GPREETHAMSAXON/TravelBuddy">
  <img src="https://readme-typing-svg.demolab.com?font=Inter&weight=600&size=20&duration=3200&pause=900&color=0EA5E9&center=true&vCenter=true&width=720&lines=Travellers+meet+verified+local+buddies;Go+modular+monolith+%C2%B7+210+API+operations;Bookings%2C+payments%2C+SOS+and+an+AI+assistant;One+push+%E2%86%92+signed+APK+%E2%86%92+in-app+update" alt="What TravelBuddy is"/>
</a>

<br/>

[![Backend CI](https://github.com/GPREETHAMSAXON/TravelBuddy/actions/workflows/backend.yml/badge.svg)](https://github.com/GPREETHAMSAXON/TravelBuddy/actions/workflows/backend.yml)
[![Android build](https://github.com/GPREETHAMSAXON/TravelBuddy/actions/workflows/android.yml/badge.svg)](https://github.com/GPREETHAMSAXON/TravelBuddy/actions/workflows/android.yml)
[![Latest APK](https://img.shields.io/github/v/release/GPREETHAMSAXON/TravelBuddy?label=APK&color=0EA5E9)](https://github.com/GPREETHAMSAXON/TravelBuddy/releases/latest)

![Go](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![Flutter](https://img.shields.io/badge/Flutter-3-02569B?logo=flutter&logoColor=white)
![PostgreSQL](https://img.shields.io/badge/PostgreSQL-18%20%C2%B7%20PostGIS%20%C2%B7%20pgvector-4169E1?logo=postgresql&logoColor=white)
![Python](https://img.shields.io/badge/AI-FastAPI-009688?logo=fastapi&logoColor=white)
![React](https://img.shields.io/badge/Admin-React%20%2B%20Vite-61DAFB?logo=react&logoColor=black)
![OpenAPI](https://img.shields.io/badge/OpenAPI-3.1-6BA539?logo=openapiinitiative&logoColor=white)
![Razorpay](https://img.shields.io/badge/Payments-Razorpay-0C2451?logo=razorpay&logoColor=white)

</div>

<img src="https://raw.githubusercontent.com/andreasbm/readme/master/assets/lines/aqua.png" width="100%" alt=""/>

## ✨ What it is

TravelBuddy connects travellers with **verified local buddies** in Indian cities, starting with Visakhapatnam. A traveller discovers places, picks a buddy who matches their languages and interests, books and pays in the app, chats in real time, and carries an **SOS button** that shares live location with their emergency contacts. Buddies earn through held payouts that release after the trip.

| | |
| --- | --- |
| 🧭 **Discover** | Cities, places, experiences, reels and a live map, with typo-tolerant search |
| 🤝 **Match** | Buddies ranked by language, interests, age, gender, rating and distance |
| 🪪 **Trust** | KYC review queue, passport MRZ parsing, Verified Buddy and Verified Explorer badges |
| 📅 **Book** | A booking state machine with a database rule against double-booking |
| 💳 **Pay** | Razorpay orders, signed webhooks, a double-entry ledger, held payouts, refunds |
| 🆘 **Stay safe** | SOS with location every 10 seconds, alert SMS with a tracking link, escalation |
| 🤖 **Ask** | An AI travel assistant grounded in live catalog data through tool calls |
| 🛠️ **Run it** | His content panel and our operations console, both on one backend |

## 🏗️ System architecture

```mermaid
flowchart TB
    subgraph Clients
        APP["📱 Flutter app<br/>travellers and buddies"]
        PANEL["🖥️ Admin panel<br/>content and operations"]
        CONSOLE["🧰 Backend console<br/>KYC, payouts, SOS"]
    end

    CADDY["🔒 Caddy<br/>automatic HTTPS · api / panel / admin / media"]

    subgraph Core["Go API · modular monolith"]
        direction LR
        ID["Identity<br/>& sessions"]
        PRO["Profiles<br/>& availability"]
        VER["Verification<br/>(KYC)"]
        CAT["Catalog<br/>& matching"]
        BOOK["Bookings<br/>& chat"]
        PAY["Payments<br/>& ledger"]
        SAFE["Safety<br/>& SOS"]
        PNL["Panel API<br/>& content feeds"]
    end

    AI["🤖 AI assistant<br/>Python FastAPI"]

    subgraph Data
        PG[("PostgreSQL 18<br/>PostGIS · pgvector")]
        VK[("Valkey<br/>events · limits")]
        S3[("SeaweedFS S3<br/>photos · documents · reels")]
    end

    subgraph Outside["Outside services"]
        RZP["Razorpay"]
        SMS["MSG91 SMS"]
        MAIL["SMTP email"]
        FCM["FCM push"]
        LLM["LLM provider"]
    end

    APP & PANEL & CONSOLE --> CADDY --> Core
    Core <--> AI
    Core --> PG & VK & S3
    AI --> PG
    AI --> LLM
    PAY <--> RZP
    SAFE --> SMS
    ID --> SMS & MAIL
    BOOK --> FCM
```

**Design choices**

- **One modular monolith, not microservices.** 21 modules share one process and one database but talk through interfaces, so a module can be split out later without a rewrite.
- **Contract first.** Every route is in `backend/openapi/travelbuddy.yaml`; CI fails if code and contract disagree, and the console's TypeScript types are generated from it.
- **The database enforces the rules that matter.** Exclusion constraints stop double-booking, foreign keys are indexed, and money moves only through balanced ledger entries.
- **Reliable side effects.** Notifications leave through an outbox table, so a crash never loses an SOS alert or sends one twice.

## 🔄 Key flows

<details>
<summary><b>Booking lifecycle</b></summary>

```mermaid
stateDiagram-v2
    [*] --> requested: traveller books
    requested --> accepted: buddy accepts
    requested --> declined: buddy declines
    requested --> expired: no answer in 12 h
    requested --> cancelled
    accepted --> confirmed: payment captured
    accepted --> cancelled
    confirmed --> cancelled: refund rules apply
    confirmed --> in_progress: trip starts
    in_progress --> completed: trip ends
    in_progress --> disputed: issue raised
    completed --> disputed: issue raised
    completed --> [*]
```

</details>

<details>
<summary><b>Payment and payout</b></summary>

```mermaid
sequenceDiagram
    autonumber
    participant T as Traveller app
    participant API as Go API
    participant R as Razorpay
    participant L as Ledger
    T->>API: POST /v1/bookings/{id}/payment-order
    API->>R: create order
    R-->>API: order id
    API-->>T: order id + key id
    T->>R: Checkout (card / UPI)
    R-->>T: payment id + signature
    T->>API: confirm (signature checked)
    R->>API: webhook payment.captured (HMAC checked)
    API->>L: traveller → escrow, commission → platform
    Note over API,L: after the trip
    API->>L: escrow → buddy payout (held, then released)
    API->>API: daily reconciliation against Razorpay
```

</details>

<details>
<summary><b>SOS</b></summary>

```mermaid
sequenceDiagram
    participant T as Traveller app
    participant API as Go API
    participant O as Outbox
    participant C as Emergency contacts
    participant A as Admins
    T->>API: start SOS (location)
    API->>O: alert job
    O->>C: SMS with live tracking link
    O->>A: push + console alert
    loop every 10 s
        T->>API: location update
    end
    API->>A: escalate if unacknowledged
    T->>API: end SOS (safe / false alarm)
```

</details>

<details>
<summary><b>From a push to users</b></summary>

```mermaid
flowchart LR
    DEV["git push main"] --> CHG{"What changed?"}
    CHG -->|"lib/, android/"| AND["android.yml<br/>analyze · test · signed APK"]
    AND --> REL["GitHub release app-vN"] --> UPD["Installed apps<br/>show update prompt"]
    CHG -->|"backend/"| BE["backend.yml<br/>Go · migrations · contract · AI evals · admin · Terraform"]
    BE --> SRV["./update.sh on the server<br/>rebuild · migrate · restart"]
    CHG -->|"content-admin/"| SRV
    PANELUSE["Content edited in the panel"] --> DB[("PostgreSQL")] --> FEED["/v1/content/*"] --> APPS["App shows it on next refresh"]
    SYNC["Daily upstream-sync.yml"] --> PR["Pull request from his repos"] --> DEV
```

</details>

## 📊 By the numbers

| | |
| --- | --- |
| Go API | 21 modules · ~29k lines · 210 operations on 171 paths |
| Database | 17 migrations · 70 tables · PostGIS + pgvector |
| Tests | 151 Go test functions · 204 AI eval questions · migrations run up, down, up in CI |
| Flutter app | 105 files · ~27k lines · English, Hindi, Telugu |
| Admin | His React panel (content + operations) and our console (KYC, payouts, SOS) |

## 🗂️ Repository layout

| Path | What it is |
| --- | --- |
| `lib/`, `android/`, `ios/`, … | The Flutter app |
| `backend/api/` | Go API; modules under `internal/` |
| `backend/ai/` | AI assistant service and its eval set |
| `backend/admin/` | Backend console (React): KYC, payouts, SOS |
| `backend/openapi/` | The API contract |
| `backend/deploy/` | One-server deploy kit: `setup.sh`, `update.sh`, `backup.sh`, `set-razorpay.sh`, Caddy, Compose |
| `backend/infra/` | Terraform for the production layout |
| `backend/docs/` | Runbooks, DPDP checklist, pen-test scope, load test |
| `content-admin/` | His admin panel (React + Vite), now on the Go backend · git subtree of vijaysampath3/TravelBuddy_admin |
| `.github/workflows/` | `backend.yml`, `android.yml`, `upstream-sync.yml` |

## 🚀 Getting started

<details>
<summary><b>Run the app against a local backend</b></summary>

1. Start the backend: in Git Bash, `cd backend && make up && make seed`.
2. Start an Android emulator (or connect a phone), then from the repo root:

   ```bash
   flutter pub get
   flutter run
   ```

   A debug build talks to `http://10.0.2.2:8080` on the Android emulator and `http://localhost:8080` on the iOS simulator, web and desktop. For a real phone on the same Wi-Fi:

   ```bash
   flutter run --dart-define=API_BASE_URL=http://192.168.1.20:8080
   ```

   Sign-in codes are printed in the API log locally: `cd backend && make logs`.

   On the web use `flutter run -d edge --web-port 3000` (the API allows browser calls from ports 3000 and 5173 only). Photo uploads, payments and background SOS tracking need Android or iOS.

</details>

<details>
<summary><b>Deploy or update the test server</b></summary>

From Git Bash on the PC:

```bash
ssh -i ~/Downloads/travelbuddy.pem ubuntu@16.4.172.179
cd ~/travelbuddy/backend/deploy
git -C ~/travelbuddy pull
./update.sh            # rebuilds the API, console and panel, runs migrations
./import-content.sh    # once: copies his Supabase content into our database
```

| Host | Serves |
| --- | --- |
| `api.16-4-172-179.sslip.io` | Go API |
| `panel.16-4-172-179.sslip.io` | Admin panel (his UI) |
| `admin.16-4-172-179.sslip.io` | Backend console |
| `media.16-4-172-179.sslip.io` | Public photos and reels |

</details>

<details>
<summary><b>Optional services</b></summary>

| Feature | Without setup | To switch it on |
| --- | --- | --- |
| Payments | "Pay" shows an error | On the server run `./set-razorpay.sh` and type your Razorpay test keys (never commit them). Add a webhook to `https://api.<host>/v1/webhooks/razorpay`. The app gets the key ID from each payment order. Test card: 4111 1111 1111 1111, any future date, any CVV. |
| Sign-in codes and SOS SMS | Printed to the API log | MSG91 and SMTP credentials in the server's `.env` |
| Push notifications | The bell and live updates still work | Run `flutterfire configure`, enable iOS Push, and give the backend `FCM_CREDENTIALS_JSON` |
| Google sign-in | The button explains it is not set up | OAuth client IDs in the backend's `GOOGLE_CLIENT_IDS` |
| AI assistant answers | Assistant reports it is unavailable | An LLM provider key in the server's `.env` |

</details>

<details>
<summary><b>Checks</b></summary>

```bash
flutter analyze && flutter test          # app
cd backend && make test                  # Go, AI and contract checks
cd content-admin && npm run build        # panel
```

</details>

<details>
<summary><b>Release builds and store checklist</b></summary>

```bash
flutter build appbundle --dart-define=API_BASE_URL=https://api.<your-domain>
```

A release build refuses to start without an `https://` `API_BASE_URL`. `TERMS_VERSION` and `PRIVACY_VERSION` must match the server's (default `2026-12-01`). Other settings: `TERMS_URL`, `PRIVACY_URL`, `SUPPORT_EMAIL`, `GRIEVANCE_EMAIL`.

Signing: keep the key and `android/key.properties` out of git. CI signs every build with one key from repository secrets, so updates install over each other; uninstall a PC-built APK once before the first CI build.

- [ ] Final `applicationId` and bundle ID (replace `com.example.travelbuddy`)
- [ ] App icon, splash screen, version in `pubspec.yaml`
- [ ] Play Data safety and App Store privacy labels
- [ ] Background-location declaration with a video of the SOS flow
- [ ] Demo traveller and buddy accounts for reviewers
- [ ] Terms, privacy, grievance contact and account deletion reachable in the app
- [ ] Crash reporting before the staged rollout (10%, 50%, 100%)

</details>

<details>
<summary><b>Staying in sync with his repositories</b></summary>

Every morning `upstream-sync.yml` checks vijaysampath3/TravelBuddy (app) and vijaysampath3/TravelBuddy_admin (`content-admin/`) and opens a pull request for new commits. Run it any time from **Actions → Upstream sync → Run workflow**. By hand:

```bash
git fetch upstream && git merge upstream/main
git fetch admin-upstream && git subtree pull --prefix=content-admin admin-upstream main
```

Files that exist only in his app (Firebase sign-in, Supabase bookings and SOS) were removed here on purpose: if one conflicts as "deleted in HEAD", keep it deleted. Interface changes merge without backend work; a new field or table in his panel needs a migration and a route in `backend/api/internal/panel`.

</details>

## 🧭 Roadmap

```mermaid
timeline
    title Master plan progress
    Built : 0 Foundations : 1 Identity : 2 Profiles : 4 Catalog : 5 Booking and chat
    Built, needs providers : 3 KYC vendor : 6 Razorpay test run : 7 SOS SMS : 8 LLM key
    Next : 9 Load test, pen test, DPDP, production hosting
    Later : 10 Scale and partners
```

<div align="center">

<img src="https://capsule-render.vercel.app/api?type=waving&height=110&color=0:6366F1,50:0EA5E9,100:0F766E&section=footer" alt="" width="100%"/>

Built by [G. Preetham Saxon](https://github.com/GPREETHAMSAXON) · content app and panel UI by [vijaysampath3](https://github.com/vijaysampath3)

</div>
