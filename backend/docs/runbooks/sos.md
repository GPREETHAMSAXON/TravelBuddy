# SOS escalation runbook

For whoever is on call for TravelBuddy safety. Keep this open on shift.

## What happens when someone presses SOS

1. Their emergency contacts get an SMS within seconds (and a push if they use the app). It holds a live-tracking link.
2. Every admin gets a push, **"SOS: <name>"**, and the incident appears at the top of `GET /v1/admin/sos`.
3. The person's phone sends its location every 10 seconds until the incident is closed.
4. If nobody acknowledges within **2 minutes**, every admin is pushed again (`sos.unacknowledged`), and every 2 minutes after that.

## Targets

| Step | Target |
| --- | --- |
| Contacts receive the SMS | under 10 seconds from the press |
| Someone acknowledges | under 2 minutes |
| First call to the person | under 3 minutes |
| Police involved, when needed | as soon as there is any sign of danger, without waiting for the call |

## On every incident

1. **Acknowledge** at once: `POST /v1/admin/sos/{id}/acknowledge`. The person's app and the tracking page then show that support is on it.
2. **Open the detail** (`GET /v1/admin/sos/{id}`). Check:
   - `lastLocation` and `trail`. **`signalLost: true`** means no fix for over a minute (no signal, battery, or the phone was taken).
   - `booking`: whether this happened on a trip, and **who the other person is**, with both verified phone numbers.
   - `alerts`: whether each contact's SMS went out. **`failed`** means the contact was never reached, so call them yourself.
   - `emergencyCalls`: whether the person already dialled 112 from the app.
3. **Call the person** on their phone (`user.phone`).
   - **Answers and safe:** resolve with `outcome: safe`, or `false_alarm`, and a note.
   - **Answers and in danger, or can't speak freely** (one-word answers, someone audible nearby): treat it as danger. Go to step 4.
   - **No answer:** call twice more over two minutes, then call the first emergency contact. With no reassurance, go to step 4.
4. **Escalate.** Call **112**, or the local police control room for the city (Visakhapatnam: dial 100 / 112). Give:
   - the person's name and phone;
   - the last location as coordinates, plus a Google Maps link from `lastLocation`, with its accuracy and age;
   - whether it happened on a trip, and the other person's name and phone;
   - the tracking link (`trackingUrl`), which shows the live position without the app.

   Then record it: `POST /v1/admin/sos/{id}/escalate {"note": "Called Vizag control room 21:05, ref 1234, officer Rao"}`. Escalated incidents keep their location history past the 90-day deletion.
5. **Stay with it.** Keep the detail open: new positions arrive every 10 s, and admins get a live `sos.location` event. Call the person or a contact every few minutes, and pass new positions to the police.
6. **Close it** only when the person is safe, or the police have taken over and confirmed: `POST /v1/admin/sos/{id}/resolve {"outcome": "handled" | "safe" | "false_alarm", "note": "..."}`. Contacts get an all-clear SMS, and the tracking page stops showing location.

## If the other person on the trip may be involved

- **Do not** contact the buddy (or traveller) the person was with before the police are involved. Nothing in the system tells them about the SOS.
- After the incident, suspend the other person's account (`POST /v1/admin/users/{userId}/suspend {"reason": "..."}`: it signs them out everywhere and hides them from search), and open a booking dispute if money is involved (`POST /v1/admin/bookings/{id}/resolve`).

## Things that go wrong

| Symptom | What to do |
| --- | --- |
| An alert shows `failed` | The SMS gateway gave up after about 4 minutes of retries. Call that contact yourself. Check the MSG91 dashboard and status page. |
| Many alerts `pending` for over a minute | The SMS gateway is down. Call contacts by phone and tell engineering. Alerts retry on their own. |
| `signalLost` with no answer | Treat as danger and escalate with the last known position and its age. |
| A user resolved it, but a contact called you worried | Call the user back to confirm in their own words; anyone holding their phone can press "I'm safe". |
| Someone reports SOS abuse | Resolve as `false_alarm` with a note. Repeated abuse goes to account review. Never ignore a press because of history. |

## Privacy

- Every detail view is recorded in the audit log. Open an incident only while handling it.
- Locations are deleted after 90 days, unless the incident was escalated.
- Share the tracking link only with the police and the person's contacts.
