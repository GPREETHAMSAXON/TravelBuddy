# City packs

A new city needs no code change: it is a row in `catalog.cities`, its places, experiences and fare rates, all of which an admin can create in the admin console. A **city pack** does the same from one JSON file, so a city can be prepared, reviewed in a pull request and loaded in one step.

```bash
# check against the real database, change nothing
admin import-city cities/vijayawada.json --dry-run
# load it (run again after editing: rows are matched by slug and updated)
admin import-city cities/vijayawada.json
```

Locally: `go run ./cmd/admin import-city cities/vijayawada.json` with `DATABASE_URL` set. In AWS: the admin ECS task with the command overridden (see `docs/runbooks/` and the Terraform output `admin_task_family`); the file has to be in the image, so commit it under `api/cities/`.

Importing never switches a city on and never deletes anything. It prints what it created or updated, what the city still needs before it can go live, and which rows have no Hindi or Telugu yet.

## Going live

1. Import the pack (or build the city in the admin console).
2. Add photos to each place and experience in the admin console (packs carry no images).
3. Check the city in the console: **Missing** must be empty (at least 3 published places and fare rates).
4. Onboard and verify the first buddies there. Search shows buddies only once they are verified.
5. Switch the city on in the console (`PATCH /v1/admin/cities/{slug} {"isActive": true}`). It then appears in `GET /v1/cities` and the app's city picker.

`DEFAULT_CITY` (default `visakhapatnam`) is the city used when a client names none; it can't be switched off.

## Format

```json
{
  "city": {
    "slug": "vijayawada", "name": "Vijayawada", "state": "Andhra Pradesh",
    "timezone": "Asia/Kolkata", "center": {"lat": 16.5062, "lng": 80.648},
    "emergencyNumber": "112", "policeControlRoom": "100",
    "translations": {"hi": {"name": "...", "state": "..."}, "te": {"name": "...", "state": "..."}}
  },
  "places": [
    {
      "slug": "prakasam-barrage", "name": "Prakasam Barrage", "category": "viewpoint",
      "tagline": "...", "shortDescription": "...", "description": "...",
      "location": {"lat": 16.5068, "lng": 80.6045}, "address": "...",
      "priceFrom": {"amountMinor": 10000, "currency": "INR"}, "priceNote": "...",
      "featuredTag": "", "isFeatured": false, "trendingScore": 70, "isPublished": true,
      "translations": {"hi": {"name": "...", "tagline": "..."}, "te": {...}}
    }
  ],
  "experiences": [
    {
      "slug": "vijayawada-heritage-day", "title": "...", "summary": "...", "description": "...",
      "durationDays": 1, "tags": ["heritage"], "priceFrom": {"amountMinor": 149900, "currency": "INR"},
      "isFeatured": true, "sortOrder": 0, "stops": ["kanaka-durga-temple", "prakasam-barrage"],
      "translations": {"hi": {"title": "...", "summary": "..."}, "te": {...}}
    }
  ],
  "fareRates": [
    {"vehicle": "auto", "label": "Auto", "baseMinor": 3000, "baseKm": 1.5, "perKmMinor": 1500,
     "minMinor": 3000, "nightPercent": 50, "seats": 3}
  ]
}
```

- Money is in paise (`amountMinor`), currency `INR`. `priceFrom: null` means free or no price.
- `category` is one of: beach, hills, viewpoint, heritage, culture, nature, adventure, food.
- `vehicle` is one of: bike_taxi, auto, mini_cab, sedan, suv.
- Translatable fields: city `name`, `state`; place `name`, `tagline`, `shortDescription`, `description`, `address`, `priceNote`, `featuredTag`; experience `title`, `summary`, `description`. Locales `hi` and `te`. Anything not translated shows in English.
- Unknown fields are refused, so a typo fails the import instead of being ignored.

## `vijayawada.json`

An example pack for Vijayawada: 5 places, a one-day heritage experience and fare rates. **Check coordinates, prices and fares on the ground before going live**, and have the Hindi and Telugu reviewed by native speakers; they were written as a starting point.
