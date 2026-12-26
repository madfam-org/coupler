# Zoom trigger — meeting.ended → nauta time drafts

The first inbound trigger in the ATP charter. Coupler receives Zoom's
`meeting.ended` webhook, verifies it, and relays it as a **time-entry draft**
to nauta's machine door (`/api/integrations/coupler/time-draft`). A platform
operator confirms or discards each draft in the nauta cockpit; nothing coupler
relays ever touches the hours ledger by itself (nauta D15).

## Flow

```
Zoom cloud ──meeting.ended (HMAC-signed)──▶ coupler-gateway /v1/triggers/zoom
                                               │  verify x-zm-signature (±5 min)
                                               │  compute wall-clock minutes
                                               ▼
                nauta /api/integrations/coupler/time-draft (service token)
                                               │  dedupe on (source, externalRef)
                                               │  attribute by participant email
                                               ▼
                     TimeEntryDraft ──operator confirm──▶ TimeEntry (ledger)
```

Retry semantics: nauta 5xx → coupler answers Zoom 5xx (Zoom retries, event
survives an outage). Nauta 4xx → coupler answers 200 `refused_downstream`
(a permanent refusal must not become a retry storm) and logs loudly.

## Operator setup

The base projects only the Janua service token. Both overlays omit the Zoom
component by default. The gateway's optional environment references let the
pod start without a trigger. They do **not** make an ExternalSecret property
optional. If one referenced property is absent, ESO stops refreshing the
whole projection, including the Janua token.

1. Prepare the Zoom Marketplace app and a disabled webhook subscription for
   `meeting.ended` at `https://coupler-api.madfam.io/v1/triggers/zoom`.
   Keep the subscription disabled through the following checks.
2. Use approved Enclii secret intake to store the app's webhook secret as
   `secret/coupler` property `zoom_webhook_secret_token`. Provision a shared
   service token through intake for Coupler's `nauta_service_token` and
   Nauta's `COUPLER_SERVICE_TOKEN`. If a required intake target is unavailable,
   stop and request its registration. Never put values in Git or PRs.
3. Verify Nauta's projection and deployment first. Check
   `enclii secrets intake coupler-key-presence --json` with an authorized
   operator profile. Both flags must be true. The check reports key names
   only. Confirm the correct app and token pairing with the custodian.
4. Add this to the chosen overlay's `kustomization.yaml` in a reviewed change.
   Enable each environment separately. Update the default expectation in
   the projection test for that overlay and retain coverage of both modes.

   ```yaml
   components:
     - ../../components/zoom-trigger
   ```

5. Run `python3 scripts/test-zoom-projection.py` with Kustomize and PyYAML
   installed. After deployment, verify a new Ready refresh with three entries
   using `enclii ops secrets external coupler-gateway-secrets -n coupler --json`.
   Roll the gateway through Enclii to pick up the new environment. Validate
   the Zoom endpoint and confirm a test delivery reaches the draft inbox
   exactly once before enabling the subscription.

To disable, pause the Zoom subscription first. Remove the component from
the overlay, wait for a successful one-entry refresh and roll the gateway.
Verify that the trigger returns 503 and the gateway remains healthy before
retiring any credentials.

## Failure doctrine

- No `ZOOM_WEBHOOK_SECRET_TOKEN` → every request answers 503 (fail closed).
- Bad or stale signature (>5 min skew) → 401, nothing dispatched.
- Verified event with no dispatch target configured → 500, so Zoom retries
  until the target exists; a verified meeting must not vanish silently.
- Duplicate deliveries collapse in nauta on `(source, externalRef)` —
  the Zoom meeting UUID.

## What this deliberately does not do

- No Zoom API calls (no OAuth scopes, no janua ConnectedAccount yet). The
  webhook payload alone carries what a draft needs; API enrichment
  (participant lists, recordings) is a later phase and will ride janua
  delegation like every other connector.
- No billability judgment. Coupler relays; the operator decides.
