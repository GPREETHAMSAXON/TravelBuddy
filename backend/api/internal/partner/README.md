# Partner adapters

Hotels, transport and car rentals reach the app through adapters, one per
partner. The service (`service.go`) asks every configured adapter of a
vertical at once, with a 4-second deadline each, merges the offers and
sorts them by price. Nothing is stored except clicks on "book".

## What exists

| Name | Vertical | What it does |
| --- | --- | --- |
| `fares` | transport | Typical fares from `assistant.fare_rates` (auto, cab, …), marked `estimate: true`. Nothing to book. |
| `stub` | hotels, rentals | Sample offers marked `sample: true` and "(test data)", with links to example.com. Local and staging only: production refuses it. |

## Adding a partner

You need a signed agreement and API access from the partner first. Then:

1. **Adapter.** Add `<name>.go` here implementing `HotelProvider`,
   `TransportProvider` or `RentalProvider` (`types.go`). Rules:
   - Honour the context deadline; use one `http.Client` with timeouts.
   - Return prices in paise (`catalog.Money`), taxes included if the partner
     says so (`TaxesIncluded`), and the partner's booking page in `Link`
     (https only). Put the partner's offer ID in `Ref`.
   - Return an error, not an empty list, when the partner fails: the
     service reports it in `providers` and the screen says one source is
     missing.
   - Never send the traveller's name, phone or email to a search API.
2. **Name.** Add it to the switch in `app.Partners` (`internal/app/app.go`)
   and to `known` in `config.PartnerConfig.validate`.
3. **Keys.** Read them in `config` (one variable per key), add them to the
   app secret in AWS Secrets Manager and to `base_secrets` in
   `infra/terraform/modules/stack/ecs.tf` (or a conditional list, like
   `sms_secrets`).
4. **Switch on.** Add the name to `partner_hotel_providers` (or the rental
   or transport list) in the environment's Terraform, staging first.
5. **Test.** An `httptest.Server` that replays the partner's documented
   responses, including errors and timeouts. Check the commission report
   against `GET /v1/admin/partners/clicks` after the first month.

## Clicks and privacy

`GET /v1/partners/go/{token}` checks the signature (`PARTNER_LINK_SECRET`),
logs vertical, partner, offer ID, time and the signed-in user (if any), and
redirects. Tokens expire after 24 hours. Clicks are deleted after 400 days
by the retention job, and the user link is cleared when an account is
erased. Tell travellers in the privacy notice that following a partner
offer takes them to that partner, whose own terms apply.
