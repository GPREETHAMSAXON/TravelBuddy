# TravelBuddy app

The Flutter app for TravelBuddy. The backend (Go API, AI service, admin
console) is in `backend/`; see `backend/README.md`.

## Run against your local backend

1. Start the backend: in Git Bash, `cd backend && make up && make seed`.
2. Start an Android emulator (or connect a phone), then from this folder:

   ```bash
   flutter pub get
   flutter run
   ```

   A debug build talks to `http://10.0.2.2:8080` on the Android emulator and
   `http://localhost:8080` on the iOS simulator, web and desktop. For a real
   phone on the same Wi-Fi, pass your PC's LAN address:

   ```bash
   flutter run --dart-define=API_BASE_URL=http://192.168.1.20:8080
   ```

   Sign-in codes (email and SMS) are not sent locally; they are printed in the
   API log: `cd backend && make logs`.

   On the web use `flutter run -d edge --web-port 3000` (the API allows
   browser calls from ports 3000 and 5173 only). Photo uploads, payments and
   background SOS tracking need Android or iOS.

## Optional services

| Feature | Without setup | To switch it on |
| --- | --- | --- |
| Push notifications | The bell and live updates still work | Create a Firebase project, run `flutterfire configure` (adds `android/app/google-services.json` and `ios/Runner/GoogleService-Info.plist`), enable the iOS Push capability and upload the APNs key to Firebase. Give the backend that project's service-account key (`FCM_CREDENTIALS_JSON`). |
| Payments | "Pay" shows an error | Put Razorpay test keys on the backend (`RAZORPAY_KEY_ID`, `RAZORPAY_KEY_SECRET`, `RAZORPAY_WEBHOOK_SECRET`). The app gets the key ID from each payment order, never from a build setting. Test card: 4111 1111 1111 1111, any future date, any CVV. |
| Google sign-in | The button explains it is not set up | OAuth client IDs for Android, iOS and web; list them in the backend's `GOOGLE_CLIENT_IDS`. |

## Checks

```bash
flutter analyze
flutter test
```

## Release builds

Point a release at the production API and never at HTTP:

```bash
flutter build appbundle --dart-define=API_BASE_URL=https://api.<your-domain>
```

`TERMS_VERSION` and `PRIVACY_VERSION` (also `--dart-define`) must match the
server's; the defaults are `2026-12-01`.

A release build refuses to start without an `https://` `API_BASE_URL`.
Other `--dart-define` settings: `TERMS_URL`, `PRIVACY_URL`, `SUPPORT_EMAIL`,
`GRIEVANCE_EMAIL` (linked from the Account screen).

Signing: create an upload key and `android/key.properties` (never commit it):

```properties
storeFile=C:/keys/travelbuddy-upload.jks
storePassword=...
keyAlias=upload
keyPassword=...
```

### Store checklist

- [ ] Final Android `applicationId` and iOS bundle ID (Firebase, Google sign-in and Razorpay depend on them); replace `com.example.travelbuddy`.
- [ ] App icon, splash screen, version and build number in `pubspec.yaml`.
- [ ] Release builds use `https://api.<domain>`; no HTTP logging (debug only); cleartext is allowed only in the debug manifest.
- [ ] Play Data safety and App Store privacy labels: name, email, phone, date of birth, photos, identity documents, precise location (SOS only), payment info (handled by Razorpay), chat messages, AI assistant processing outside India.
- [ ] Google Play background-location declaration with a short video of the SOS flow (location is shared from a foreground service only while SOS is on).
- [ ] Demo traveller and demo buddy accounts on production for reviewers, with notes explaining SOS and identity checks.
- [ ] Terms, Privacy and grievance contact reachable in the app (Account screen); account deletion in the app (Account screen).
- [ ] Crash reporting (for example Firebase Crashlytics) before the staged rollout.
- [ ] Staged rollout: 10%, 50%, 100% over a week, watching crashes and the API dashboard.
- [ ] Admins who handle SOS install the app, sign in with their admin account and allow notifications.

## Code layout

| Folder | What is in it |
| --- | --- |
| `lib/api/` | HTTP client (tokens, refresh, errors), JSON models, one file per API area |
| `lib/services/` | Live updates (WebSocket), push, location, SOS tracking, Razorpay |
| `lib/session/` | Who is signed in, start-up, choosing the first screen |
| `lib/l10n/` | English, Hindi and Telugu labels |
| `lib/screens/` | Screens; `auth/` sign-up and codes, `discover/` places, buddies, wishlist, cart and partners, `bookings/` trips, chat and notifications, `buddy/` earnings, bank details and hours, `safety/` SOS |
| `lib/widgets/` | Shared widgets |
| `test/` | Tests; `fake_server.dart` scripts API responses |
