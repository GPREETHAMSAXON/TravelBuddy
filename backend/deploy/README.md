# Deploy TravelBuddy to one server

The whole backend (API, AI service, PostgreSQL, Valkey, SeaweedFS photo
storage, admin console) runs with Docker on one Ubuntu server. Caddy sits
in front and gets free HTTPS certificates by itself. The host names are
free too: `api.13-233-10-20.sslip.io` resolves to `13.233.10.20`, so there
is no domain to buy and no DNS to set up.

```
phone app ──https──▶ Caddy ─┬─▶ api:8080 ──▶ postgres, valkey, ai:8090
                            ├─▶ seaweedfs:8333   (media.<ip>.sslip.io)
                            └─▶ admin console    (admin.<ip>.sslip.io)
```

Only ports 22, 80 and 443 are open. Nothing else is reachable from the internet.

## Files

| File | What it is |
|---|---|
| `docker-compose.prod.yml` | the services, with restart policies and log limits |
| `Caddyfile` | HTTPS and routing for the three host names |
| `env.production.example` | every setting; `setup.sh` copies it to `.env` |
| `setup.sh` | first-time setup (safe to re-run) |
| `update.sh` | rebuild and restart after a code change (backs up first) |
| `backup.sh` | nightly database backup, keeps 7 (cron is set by `setup.sh`) |
| `otp.sh` | shows the latest sign-in codes from the API log |

`setup.sh` creates `.env`, `s3.json`, `admin-dist/` and `backups/` on the server.
They are in `.gitignore`; never commit them.

## 1. Create the server (AWS EC2, Mumbai)

1. AWS console, region **Asia Pacific (Mumbai) ap-south-1** → EC2 → Launch instance.
2. Name `travelbuddy`; image **Ubuntu Server 24.04 LTS (x86_64)**.
3. Instance type: **t3.small** (2 GB, runs on the credits for about 4 months)
   or **c7i-flex.large** (4 GB, about 6 weeks). Both are on the free plan list.
4. Key pair: create one, type RSA, format `.pem`; save it as `C:\Users\<you>\.ssh\travelbuddy.pem`.
5. Network settings → security group with three inbound rules:
   SSH 22 (source: My IP), HTTP 80 (anywhere), HTTPS 443 (anywhere).
6. Storage: 30 GiB gp3. Launch.
7. EC2 → Elastic IPs → Allocate → Associate with the instance. Use this IP
   from now on (it does not change when the server restarts).

## 2. Copy the backend to the server (from Git Bash on Windows)

```bash
cd "/e/New Volume/PROJECTS/TravelBuddy-main"
tar --exclude=node_modules --exclude=dist --exclude=.env --exclude=.git \
    -czf backend.tgz backend
chmod 400 ~/.ssh/travelbuddy.pem
scp -i ~/.ssh/travelbuddy.pem backend.tgz ubuntu@<ELASTIC_IP>:~
ssh -i ~/.ssh/travelbuddy.pem ubuntu@<ELASTIC_IP>
```

On the server:

```bash
mkdir -p ~/travelbuddy && tar -xzf ~/backend.tgz -C ~/travelbuddy
cd ~/travelbuddy/backend/deploy
sed -i 's/\r$//' *.sh Caddyfile env.production.example   # Windows line endings
chmod -R a+rX ~/travelbuddy/backend                      # Windows file permissions
chmod +x *.sh && ./setup.sh
```

`setup.sh` asks for an email (certificate notices) and your **Razorpay test
keys** (dashboard.razorpay.com → Test mode → API keys). Outside local mode
the fake payment provider is switched off, so test keys are required; test
mode never moves real money. The first run takes 10–15 minutes and ends
by printing your three URLs.

## 3. Make yourself an admin

Sign up in the app (or the console) with your email, then on the server:

```bash
cd ~/travelbuddy/backend/deploy
sudo docker compose -f docker-compose.prod.yml run --rm --no-deps \
  --entrypoint /usr/local/bin/admin api grant-admin you@example.com
```

Open `https://admin.<ip>.sslip.io`. Admins need two-step sign-in on a
server: the console shows a QR code the first time; scan it with Google
Authenticator.

## 4. Build the app against the server

```bash
flutter build apk --release --dart-define=API_BASE_URL=https://api.<ip-with-dashes>.sslip.io
# APK: build/app/outputs/flutter-apk/app-release.apk
```

Without `android/key.properties` the release APK is signed with the debug
key. That's fine for installing on your own phones. No `adb reverse`
and no laptop are needed any more.

## Daily use

| Task | Command (in `~/travelbuddy/backend/deploy`) |
|---|---|
| See sign-in codes | `./otp.sh` (or `./otp.sh -f` to watch) |
| Status | `sudo docker compose -f docker-compose.prod.yml ps` |
| API logs | `sudo docker compose -f docker-compose.prod.yml logs -f api` |
| Restart | `sudo docker compose -f docker-compose.prod.yml restart api` |
| Back up now | `./backup.sh` |
| Ship new code | push to GitHub from your PC, then `./update.sh` on the server (pulls `main`, backs up, rebuilds) |

Everything restarts by itself after a reboot.

## Razorpay webhook (optional but recommended)

Razorpay test dashboard → Webhooks → Add: URL
`https://api.<ip>.sslip.io/v1/webhooks/razorpay`, secret = the value of
`grep RAZORPAY_WEBHOOK_SECRET .env`, events `payment.captured`,
`payment.failed`, `order.paid`, `refund.processed`, `refund.failed`.

## The friend's admin panel

`travel-buddy-admin-kappa.vercel.app` stays exactly as it is, on Vercel with
its own Supabase project. Nothing here changes it. It manages the
Supabase data (Firebase app users, reels, hotels, home content, its own
SOS and booking tables). It does not read or write this backend's
database. Users, bookings, KYC and SOS from the Flutter app on this server
are managed in this server's console (`admin.<ip>.sslip.io`). Linking the two
would need a bridge, which is a separate piece of work.

## Launch hardening

Run once (safe to run again):

```bash
cd ~/travelbuddy/backend/deploy && ./harden.sh
```

Firewall (22/80/443 only), SSH keys only plus fail2ban, nightly security
updates, nightly backups with a weekly restore test, nightly deletion of
old ID-document images, capped logs. Then:

| Script | What it does |
| --- | --- |
| `./loadtest.sh [peak]` | k6 load test of the public, read-only API (default 100 users at peak, ~4 min) |
| `./security-scan.sh` | OWASP ZAP baseline (passive) scan of the API, panel and console; reports in `reports/` |
| `./restore-test.sh` | Restores the latest backup into a throwaway database and checks it |
| `./restore.sh FILE` | Restores a backup into the live database (backs up first, asks to confirm) |

GitHub Actions also check the server every 15 minutes (`uptime.yml`, opens
a "Server down" issue) and scan dependencies and secrets on every push and
weekly (`security.yml`).

The privacy policy and terms are served at `https://<API_HOST>/legal/privacy`
and `/legal/terms` from `legal/`, with `GRIEVANCE_EMAIL` from `.env`
(defaults to `ACME_EMAIL`). Have them reviewed before launch.

### Off-server backups

Backups live on the server's disk, so a lost server loses them. To copy
each one to Amazon S3 as well:

1. AWS console → S3 → Create bucket (e.g. `travelbuddy-backups-<something>`,
   region Mumbai, Block all public access on). Under Management, add a
   lifecycle rule that deletes objects after 30 days.
2. IAM → Roles → Create role → AWS service, EC2 → no policies → name it
   `travelbuddy-backup`; then add an inline policy allowing `s3:PutObject`
   on `arn:aws:s3:::<bucket>/db/*`.
3. EC2 → the instance → Actions → Security → Modify IAM role → pick it.
4. On the server: `bash -c '. ./lib.sh; setval BACKUP_S3_BUCKET <bucket>'`
   (or add `BACKUP_S3_BUCKET=<bucket>` to `.env`), then `./backup.sh`.

## Going to `APP_ENV=production` later

```bash
./go-live.sh            # check only: lists what still stands in the way, with the script that fixes each
./go-live.sh --switch   # asks for the live Razorpay keys; rolls back by itself if the API won't start
./go-live.sh --back     # return to test mode
```

Production refuses sample partner offers, test payment keys, sign-in codes
written to logs, SOS alerts that can't text anyone (`./set-sms.sh`) and IDs
passed without review (`./set-kyc.sh manual`). Phone sign-in codes come from
Firebase in the app (`SMS_PROVIDER=firebase`); storage keeps its keys because
SeaweedFS runs on this server.
