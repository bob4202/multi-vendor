# Checkout & payments: implementation guide

Plan written 2026-10-20. The contract below is what the frontend gets built against, so update the frontend when changing it.

---

## Summary

Build a new `internal/payment` package around a small `Provider` interface, with Stripe as the first adapter and Dojo added later without touching orders. The checkout code calls a `payment.Service`, never Stripe directly. Each provider only translates calls to its own API and turns its webhooks into one shared event shape.

This follows the decision already in [`api.md`](api.md) (Customer side): **hold the total at checkout, capture the final amount at `ready`, release it if the order is cancelled before then.** A `ready` order can't be cancelled, so the money is kept (fresh goods, labour done); the store can choose to refund part of it. Substitutions only lower the total, so a partial capture always covers the final amount.

Four decisions shape the rest of this guide:

- **Each shop takes payments on its own account.** A vendor's owner signs up with Stripe (later Dojo) from the vendor portal, using Stripe Connect. Money goes straight to the shop's account, the shop pays the provider's fees, and the platform never holds funds. We store only the shop's account id (no secret), build a provider client per shop for each call, and get all payment events through the platform's one Connect webhook.
- **Hosted payment page first** (Stripe Checkout, later Dojo's hosted checkout). Card data never touches our servers or the Next app, and the frontend needs no Stripe SDK. Every provider fits one shape: "create a session, get a redirect URL".
- **Payment state lives in its own table**, not in `orders.status`. An order gets one new status, `awaiting_payment`, so the shop never sees an unpaid card order.
- **Capture, void and refund run through a job queue**, the same pattern as `notification_outbox`. A slow or failing provider never blocks a vendor's button press, and retries are safe.

## What we have today

Ordering works end to end, but no payment code, columns or config exist yet. The pieces a payment layer will plug into:

| Area             | What exists                                                                        | Where                                              | What payments needs from it                                        |
| ---------------- | ---------------------------------------------------------------------------------- | -------------------------------------------------- | ------------------------------------------------------------------ |
| Placing an order | `PlaceOrder`: idempotency key, server-side prices, `expected_total`, 422 issues    | `internal/store/service.go`                        | Every order starts as `awaiting_payment` with a `payment_deadline` |
| Order table      | `status`, `subtotal`, `delivery_fee`, `total` in pence, `accept_deadline`          | migrations `0007`, `0008`, `0011`                  | New status and a link to a `payments` row                          |
| Status rules     | `transitions` map, `ChangeOrderStatus`, row-locked `TransitionOrderStatus`         | `internal/portal/orders.go`                        | Queue a capture on `ready`, a void on `rejected` and `cancelled`   |
| Timeouts         | `ExpireOverdue` (5 min accept), `ExpireUncollected` (no-show), substitution expiry | `internal/store/service.go` `RunExpiry`            | One more job: expire unpaid `awaiting_payment` orders              |
| Substitutions    | `charged_total` per line; subtotal = sum of `charged_total`                        | `internal/store/substitutions.go`                  | The amount to capture at `ready`                                   |
| Background work  | `notification_outbox` with `FOR UPDATE SKIP LOCKED`                                | migration `0011`, `internal/notify`                | Copy the pattern for `payment_jobs`                                |
| Secrets at rest  | `crypto.SecretBox` (AES-256-GCM, `APP_ENCRYPTION_KEY`) for inventory system keys          | `internal/crypto/secret.go`, `httpapi/branches.go` | Not used for payments: shop accounts hold no secrets               |
| Live updates     | Postgres trigger, `NOTIFY order_events`, SSE to customer and vendor                | `internal/events`, `httpapi/live.go`               | Payment changes touch `orders`, so screens update for free         |
| Checkout UI      | `/checkout` form, `placeOrder` server action, swipe to confirm                     | `frontend/app/(storefront)/checkout`               | Payment method choice, then a redirect                             |
| Order page       | `/orders/[id]` with countdown, SSE, `useLive`                                      | `frontend/components/order`                        | "Confirming payment" and "payment failed, try again" states        |

## Architecture

Use a **service with pluggable providers**, not a "payment controller" that knows every provider. HTTP handlers stay thin, `payment.Service` holds the rules (amounts, states, retries), and each provider is an adapter that only speaks its own API.

```mermaid
flowchart TD
  SF["Storefront (Next server)<br/>checkout, order page"] --> H
  VP["Vendor portal (Next server)<br/>status changes, refunds, payment account"] --> H
  H["HTTP handlers (httpapi)<br/>orders, payment-session, refunds,<br/>/v1/webhooks/stripe/connect"]
  H --> R["Order rules<br/>store, portal"]
  H --> S["payment.Service<br/>states, amounts, events"]
  R --> S
  S --> J["Jobs worker<br/>capture, void, refund"]
  subgraph P["Provider interface (factory registry)"]
    ST["Stripe<br/>hosted Checkout"]
    DJ["Dojo<br/>later"]
    FK["Fake<br/>tests, local dev"]
  end
  S --> P
  J --> P
  P --> X["Each vendor's own<br/>Stripe / Dojo account"]
  X -. webhooks .-> H
```

Only the adapters inside the provider box know about a provider. Everything above them works the same for Stripe, Dojo or the fake provider. All state lives in Postgres: `orders`, `payments`, `payment_events`, `payment_jobs`, `vendor_payment_accounts`.

### Package layout

```
backend/internal/payment/
  provider.go      // Provider interface, shared types (Session, Event, errors)
  registry.go      // map[name]Factory, filled in main.go from PAYMENT_PROVIDERS
  onboarding.go    // Onboarder interface (sign-up and the Connect webhook), StartStripeOnboarding
  service.go       // StartCheckout, HandleEvent, QueueCapture/Void/Refund
  jobs.go          // payment_jobs worker (capture, void, refund, retries)
  stripe/stripe.go // Stripe adapter
  dojo/dojo.go     // later
  fake/fake.go     // in-memory provider for tests and local dev
backend/internal/httpapi/
  payments.go      // payment-session, vendor refunds, vendor payment settings
  webhooks.go      // POST /v1/webhooks/stripe/connect
```

### The interface

Keep it to what _every_ card provider can do. Anything provider-specific stays inside its adapter.

```go
package payment

type Provider interface {
    Name() string // "stripe", "dojo", "fake"

    // CreateSession starts a hosted payment page that authorises (holds)
    // the amount without capturing it.
    CreateSession(ctx context.Context, in SessionInput) (Session, error)

    // Capture takes up to the authorised amount; the rest is released.
    Capture(ctx context.Context, ref string, amount int64, idemKey string) error
    // Void releases an uncaptured hold.
    Void(ctx context.Context, ref string, idemKey string) error
    // Refund returns money from a captured payment.
    Refund(ctx context.Context, ref string, amount int64, idemKey string) (refundRef string, err error)

    // CheckSession asks what became of a session, for when its event never came.
    // ok = false while the session is still open.
    CheckSession(ctx context.Context, sessionID string) (ev Event, ok bool, err error)
}

type SessionInput struct {
    PaymentID   uuid.UUID // our payments.id; also the idempotency key
    Amount      int64     // pence
    Currency    string    // "gbp"
    Reference   string    // TH-10234, shown on the card statement
    Email       string
    SuccessURL  string
    CancelURL   string
    ExpiresAt   time.Time
}

type Session struct {
    ProviderRef string // Stripe Checkout Session id, Dojo payment intent id
    RedirectURL string
}

type EventKind string

const (
    EventAuthorised EventKind = "authorised"
    EventFailed     EventKind = "failed"
    EventExpired    EventKind = "expired"
    EventCaptured   EventKind = "captured"
    EventVoided     EventKind = "voided"
    EventRefunded   EventKind = "refunded"
)

type Event struct {
    ID          string    // provider's event id, for dedupe
    Kind        EventKind
    PaymentID   uuid.UUID // ours, sent to the provider as metadata
    ProviderRef string    // which session/intent
    PaymentRef  string    // the charge reference Capture/Void/Refund need
    Amount      int64
    Raw         []byte
}
```

### Per-shop accounts (Stripe Connect)

There's no global provider. The registry holds a **factory** per provider name, and the service builds a provider for one shop account for each call.

```go
// Credentials say which shop account a provider acts for.
// The platform's own key comes from config; a shop's row holds no secrets.
type Credentials struct {
    AccountID         uuid.UUID // vendor_payment_accounts.id
    ProviderAccountID string    // the shop's account on the provider (acct_...)
    Live              bool
}

// Factory builds a Provider for one shop account. No network calls.
type Factory func(c Credentials) (Provider, error)

// Registry maps "stripe", "dojo", "fake" to their factory.
type Registry map[string]Factory
```

Sign-up and the one platform webhook are a second interface, `payment.Onboarder` (`internal/payment/onboarding.go`): `Provider`, `CreateAccount`, `OnboardingLink` and `ParseConnectWebhook`.

- **Which account to use:** a new checkout uses the vendor's `active` account. Capture, void, refund and webhooks use the account stored on the payment row, even if the vendor has since reconnected.
- **No secrets on the row.** A shop's row holds only its provider account id. The platform key and webhook secret live in `.env`. `crypto.SecretBox` is not used for payments; it still encrypts the stock system's keys for branches (`internal/sync`).
- **Stripe gotcha:** never set the global `stripe.Key`. Create a client per call, with the shop's account named on every request, or one shop's request could act on another shop's account under load.
- **Stripe logging:** stripe-go prints its own `[ERROR] Request error…` line for every Stripe error, outside our logger. Clients are built with `quietBackends` (logger level `LevelNull`) so it doesn't; we log what matters ourselves.

### Rules for the service

- **Never call a provider inside a database transaction.** Write our row first, call the provider with our id as the idempotency key, then update the row. A crash in between is fixed by the retry or by the webhook.
- **Webhooks are the source of truth** for "paid". The customer coming back to the success URL only shows a "confirming" screen.
- **Each payment row points at the vendor payment account it was made with.** Switching a vendor from Stripe to Dojo, or to a new account, must not break capture or refund of orders already held.
- `payment.Service` depends on `store`/`portal` through small callbacks (e.g. `OnAuthorised(orderID)`), so `payment` doesn't import the order packages and there's no import cycle.

## Data model

One migration (`0012_payments.sql`) adds four tables and a `payment_deadline` column on orders. The SQL below is the original sketch: the migration file is the source of truth (it adds `branch_id`, `redirect_url`, `expires_at`, `failure_code` and more indexes to `payments`, and a lease-based job queue). Money stays in pence as `BIGINT`, like the rest of the schema.

```sql
-- +goose Up
ALTER TABLE orders
    ADD COLUMN payment_deadline TIMESTAMPTZ; -- when an unpaid order is dropped

-- Add 'awaiting_payment' to orders_status_check (drop + re-add the constraint).

-- Each vendor's own provider account (Stripe Connect). No secrets are stored.
CREATE TABLE vendor_payment_accounts (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    vendor_id          UUID NOT NULL REFERENCES vendors(id),
    provider           TEXT NOT NULL,           -- 'stripe', 'dojo', 'fake'
    provider_account_id TEXT NOT NULL,          -- the shop's account at the provider (acct_...)
    live               BOOLEAN NOT NULL,        -- live account or test account
    display_name       TEXT,                    -- business name from the provider
    status             TEXT NOT NULL DEFAULT 'connecting'
        CHECK (status IN ('connecting', 'active', 'disabled', 'invalid')),
    last_error         TEXT,                    -- e.g. the shop disconnected us in Stripe
    created_by         UUID REFERENCES vendor_users(id) ON DELETE SET NULL,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now()
);
-- One account takes new checkouts. Old rows stay, because held payments
-- still need their account to capture, void or refund.
CREATE UNIQUE INDEX vendor_payment_accounts_one_active_idx
    ON vendor_payment_accounts (vendor_id) WHERE status = 'active';

-- One row per attempt. A failed or abandoned attempt stays; a retry makes a new row.
CREATE TABLE payments (
    id                 UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    order_id           UUID NOT NULL REFERENCES orders(id) ON DELETE RESTRICT,
    provider           TEXT NOT NULL,            -- 'stripe', 'dojo', 'fake'
    payment_account_id UUID NOT NULL REFERENCES vendor_payment_accounts(id),
    provider_ref       TEXT,                     -- checkout session / payment intent
    payment_ref        TEXT,                     -- charge ref used for capture/void/refund
    status             TEXT NOT NULL DEFAULT 'created'
        CONSTRAINT payments_status_check CHECK (status IN (
            'created', 'authorised', 'failed', 'expired',
            'captured', 'voided', 'partially_refunded', 'refunded', 'capture_failed'
        )),
    currency           TEXT NOT NULL DEFAULT 'gbp',
    amount_authorised  BIGINT NOT NULL CHECK (amount_authorised >= 0),
    amount_captured    BIGINT NOT NULL DEFAULT 0 CHECK (amount_captured >= 0),
    amount_refunded    BIGINT NOT NULL DEFAULT 0 CHECK (amount_refunded >= 0),
    authorised_at      TIMESTAMPTZ,
    captured_at        TIMESTAMPTZ,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (amount_captured <= amount_authorised),
    CHECK (amount_refunded <= amount_captured)
);
CREATE UNIQUE INDEX payments_provider_ref_uidx ON payments (provider, provider_ref);
-- At most one live (held or paid) payment per order.
CREATE UNIQUE INDEX payments_one_live_idx ON payments (order_id)
    WHERE status IN ('authorised', 'captured', 'partially_refunded', 'capture_failed');

-- Every webhook we accept, for dedupe and debugging.
CREATE TABLE payment_events (
    provider     TEXT NOT NULL,
    event_id     TEXT NOT NULL,
    payment_id   UUID REFERENCES payments(id),
    kind         TEXT NOT NULL,
    payload      JSONB NOT NULL,
    received_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (provider, event_id)
);

-- One row per refund the provider made (PAY-27, migration 0014).
CREATE TABLE payment_refunds (
    id         UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id UUID NOT NULL REFERENCES payments(id) ON DELETE RESTRICT,
    refund_id  TEXT NOT NULL UNIQUE,   -- the provider's id (Stripe re_…)
    amount     BIGINT NOT NULL CHECK (amount > 0),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Work for the provider, done by one worker (FOR UPDATE SKIP LOCKED).
CREATE TABLE payment_jobs (
    id              UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    payment_id      UUID NOT NULL REFERENCES payments(id),
    kind            TEXT NOT NULL CHECK (kind IN ('capture', 'void', 'refund')),
    amount          BIGINT,          -- capture and refund
    reason          TEXT,            -- refund
    requested_by    UUID REFERENCES vendor_users(id) ON DELETE SET NULL,
    status          TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'done', 'failed')),
    attempts        INT NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    last_error      TEXT,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX payment_jobs_due_idx ON payment_jobs (next_attempt_at) WHERE status = 'queued';
```

Notes:

- **Idempotency key** for every provider call is `payments.id` (session) or `payment_jobs.id` (capture, void, refund). A retried job sends the same key, so the provider never charges twice.
- **Order history**: write an `order_status_events` row for payment milestones. Add `'payment'` to the `kind` check so the vendor timeline shows "Card held £24.50", "Captured £22.10", "Refunded £5.00".
- **Notifications**: the trigger already queues `status_<status>` emails. Make sure no email goes out for `awaiting_payment`, and add a `payment_failed` kind if you want to nudge the customer.
- **Changing or removing the account:** connecting a new Stripe account sets the old row to `disabled`. A `disabled` row takes no new checkouts but still captures, voids and refunds its own payments. If Stripe says the shop disconnected us (`account_invalid`), mark the row `invalid`, hide card at checkout, and show the owner a "reconnect" warning.
- **Old pasted-key rows (migration `0020_remove_pasted_keys`):** it dropped the key and webhook columns and made `provider_account_id` required. Fake rows got `acct_fake_<vendor id without dashes>`. Old Stripe rows were set to `disabled` with `retired_key_<row id>` and a `last_error` telling the owner to connect with Stripe. They stay only for payments that point at them.

## Order and payment lifecycle

A card order only reaches the shop once the card is held. From then on it follows today's statuses unchanged, and payment work hangs off the transitions that already exist.

```mermaid
stateDiagram-v2
  state "cancelled (nothing to undo)" as cancelled_unpaid
  state "rejected / cancelled (void the hold)" as voided
  state "ready (capture the total)" as ready
  state "cancelled (refund)" as refunded

  [*] --> awaiting_payment: card order placed
  awaiting_payment --> pending: card held (webhook)
  awaiting_payment --> cancelled_unpaid: payment deadline passes
  pending --> accepted: shop accepts
  pending --> voided: reject or 5 min timeout
  accepted --> picking
  accepted --> voided: cancel
  picking --> voided: cancel
  picking --> ready: mark ready
  ready --> completed: collected
  ready --> out_for_delivery: delivery
  out_for_delivery --> completed
  ready --> no_show: not collected
  ready --> refunded: cancel
```

| When                                      | Order status                                                    | Payment action                                                  | Payment status after              |
| ----------------------------------------- | --------------------------------------------------------------- | --------------------------------------------------------------- | --------------------------------- |
| Customer places a card order              | `awaiting_payment` (new), `payment_deadline` = now + 30 min     | Create `payments` row, then provider session                    | `created`                         |
| Webhook: card held                        | `awaiting_payment` → `pending`, `accept_deadline` = now + 5 min | Record amount and `payment_ref`                                 | `authorised`                      |
| Webhook: failed, or session expired       | stays `awaiting_payment`                                        | Customer can retry: a new `payments` row and session            | `failed` / `expired`              |
| `payment_deadline` passes, still unpaid   | `cancelled`, reason `payment_not_completed`                     | None                                                            | unchanged                         |
| Shop rejects, or the 5 min accept timeout | `rejected` / `cancelled`                                        | Queue `void`                                                    | `voided`                          |
| Shop cancels from `accepted` or `picking` | `cancelled`                                                     | Queue `void`                                                    | `voided`                          |
| Shop marks `ready`                        | `ready`                                                         | Queue `capture` for the current `total` (after substitutions)   | `captured`                        |
| Collected, or no-show                     | `completed` / `no_show`                                         | None: already captured; no refund on no-show per terms          | `captured`                        |
| Cancel after `ready`                      | only after a failed charge (PAY-20)                             | After a failed charge: `void` what's left of the hold           | `voided`                          |
| Vendor refunds part of an order           | unchanged                                                       | Queue `refund` (owner/manager only)                             | `partially_refunded` / `refunded` |
| Capture fails (hold expired, card closed) | `ready` stays                                                   | Mark `capture_failed`; handover blocked; retry or cancel        | `capture_failed`                  |

Two things to handle on purpose:

- **Holds expire.** A Stripe card hold lasts about 7 days. Collection is same-day, so that's fine. Decided 2026-11-11: delivery can only be booked up to **5 days ahead** (PAY-22), so the money is always taken at `ready` while the hold is still there. If a capture fails anyway, the shop can try again or cancel (PAY-20).
- **Webhook before the customer returns, or never.** The order page polls/streams `GET /orders/{id}`, so it shows "Confirming payment" until the webhook flips the order to `pending`. Add a small reconcile job: for `created` payments older than 10 minutes, ask the provider for the session status, in case a webhook was lost.

The vendor's `transitions` map stays as it is. `awaiting_payment` is not in it, because only the payment service moves an order out of that status. Hide `awaiting_payment` orders from the vendor queue and the vendor SSE feed. In "My orders", show them as "Payment not finished" with a link back to the order.

## API contract

Same conventions as the rest of [`api.md`](api.md): storefront key for `/v1/store/*`, snake_case, pence, 422 with `issues`.

### Storefront

```
GET /v1/store/branch
  + "payments": { "enabled": true }
    (false when the vendor has no active payment account: checkout is
     closed, because card is the only way to pay)

POST /v1/store/orders
  → 201 with "status": "awaiting_payment"; no accept countdown yet
  503 when the vendor has no active account

POST /v1/store/orders/{id}/payment-session
  { "success_url": "https://shop.../orders/{id}?payment=return",
    "cancel_url":  "https://shop.../orders/{id}?payment=cancelled" }
  → 201 { "redirect_url": "https://checkout.stripe.com/...", "expires_at": "..." }
  409 when the order isn't awaiting_payment (already paid, cancelled),
      the payment window closed, or another request is creating the session
  Calling it again while a session is open returns the same session

GET /v1/store/orders/{id}   (and the SSE event body)
  + "payment_deadline": "..." | null
  + "payment": {
      "status": "created" | "authorised" | "failed" | "expired" | "captured"
              | "voided" | "partially_refunded" | "refunded" | "capture_failed",
      "amount_authorised": 2450, "amount_captured": 2210, "amount_refunded": 0
    } | null

GET /v1/store/me/orders
  needs_action = true while awaiting_payment
```

The Next server builds `success_url` and `cancel_url` from the request host, so the API never needs to know the storefront's URL. Order creation and the payment session are split so a customer whose card failed can retry without placing a new order.

### Webhooks

```
POST /v1/webhooks/stripe/connect
  No storefront key. One webhook for every shop, signed with the
  platform's STRIPE_CONNECT_WEBHOOK_SECRET. The event names the shop's account.
  Signature checked on the raw body.
  → 200 once stored (also for duplicates, events we ignore and unknown accounts)
  → 400 bad signature
  → 404 Stripe Connect is off on this server
  → 500 only when our database fails, so the provider retries
```

This is the only route a third party calls, so it must be reachable from the internet. Either expose just `/v1/webhooks/*` from the API, or relay it through a Next route handler that forwards the raw body and signature header untouched.

### Vendor

```
GET  /v1/vendor/branches/{id}/orders  and  …/orders/{orderId}
  + "payment" (same shape as the storefront)
  orders in awaiting_payment are never listed

POST /v1/vendor/branches/{id}/orders/{orderId}/refunds    (owner, manager)
  { "amount": 500, "reason": "Damaged item" }
  → 202 order detail (refund queued)
  422 field amount when amount > captured - refunded
  409 when the payment isn't captured yet (cancel the order instead)

GET    /v1/vendor/payments            (owner, manager: ViewPayments)
  → { "provider": "stripe", "live": true, "display_name": "Grocery Shop Ltd" | null,
      "status": "connecting" | "active" | "invalid",
      "last_error": null, "connected_at": "..." } | null

POST   /v1/vendor/payments/stripe/onboarding   (owner only: ManagePayments)
  → 200 { "url": "...", "expires_at": "..." }
  Steps: see "Stripe Connect sign-up" below. Full contract in api.md.

DELETE /v1/vendor/payments            (owner only)
  → 204; card checkout turns off, payments already held still finish
```

### Admin

```
GET  /v1/admin/vendors/{id}/payments   → same shape as the vendor GET, read-only
  Admins cannot connect or change the account. An invalid account shows on the
  overview's "needs attention" list.
```

### Config (`backend/.env`)

- `PAYMENT_PROVIDERS=stripe`: which providers are on (`fake` locally)
- `APP_ENV`: `development`, `staging` or `production` (required). Production refuses a test platform key.
- `STRIPE_SECRET_KEY` (the platform key), `STRIPE_CONNECT_WEBHOOK_SECRET`, `PORTAL_BASE_URL`: needed when `stripe` is enabled
- `PAYMENT_WINDOW_MINUTES` (30)

Shops hold no keys. Only the platform's Stripe key and webhook secret live in `.env`.

## Stripe implementation

Use **Stripe Checkout** (hosted page) with a manually captured PaymentIntent, via the official `github.com/stripe/stripe-go` library. Built in `internal/payment/stripe` (PAY-24) on stripe-go v87, with one client per call that uses the platform key and names the shop's account (never the global `stripe.Key`).

### Interface method to Stripe call

| Our method      | Stripe call                                              | Key settings                                                                                                                                                                                                                                                                           |
| --------------- | -------------------------------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `CreateSession` | Create Checkout Session                                  | `mode=payment`, one line item "Order TH-10234" for the total, `payment_intent_data.capture_method=manual`, `metadata.payment_id` on the session **and** `payment_intent_data.metadata`, `allowed_payment_method_types=[card]` (card only, whatever the shop turns on; Apple Pay and Google Pay count as card), `customer_email`, `expires_at` = the later of `payment_deadline` and now + 31 min (Stripe refuses under 30 min; a payment after our deadline is voided by the webhook), idempotency key = `payments.id` |
| `Capture`       | Capture PaymentIntent                                    | `amount_to_capture` = order total after substitutions; the rest is released automatically. Idempotency key = `payment_jobs.id`                                                                                                                                                         |
| `Void`          | Cancel PaymentIntent                                     | Only while uncaptured. Already cancelled counts as done. Idempotency key = `payment_jobs.id`                                                                                                                                                                                            |
| `Refund`        | Create Refund                                            | `payment_intent`, `amount`, idempotency key = `payment_jobs.id`                                                                                                                                                                                                                        |
| `ParseConnectWebhook` (on `Onboarder`) | `webhook.ConstructEventWithOptions(body, Stripe-Signature, secret, …)` | Read the raw body before any JSON decoding. `IgnoreAPIVersionMismatch: true`: a shop's account may send an older API version, which plain `ConstructEvent` refuses |

### Webhook events to map

| Stripe event                               | Our `EventKind`              | Notes                                                                |
| ------------------------------------------ | ---------------------------- | -------------------------------------------------------------------- |
| `checkout.session.completed`               | (ignored)                    | The customer finished the page; the hold itself comes from the next event, which carries everything |
| `payment_intent.amount_capturable_updated` | `authorised`                 | Only when `status = requires_capture` and `amount_capturable > 0`. Carries the PaymentIntent id (`payment_ref`) and the held amount |
| `payment_intent.payment_failed`            | `failed`                     | The Checkout page stays open, so a later hold still applies (`MarkPaymentAuthorised` accepts `failed`) |
| `checkout.session.expired`                 | `expired`                    |                                                                      |
| `payment_intent.canceled`                  | `voided`                     | Confirms our void, or Stripe dropping an expired hold                |
| `payment_intent.succeeded`                 | `captured`                   | Confirms our capture                                                 |
| `refund.created`                           | `refunded`                   | one refund: its id and amount. No metadata of ours, so the payment is found by `payment_intent` (= `payments.payment_ref`), within the account that sent it. `failed` / `canceled` refunds are ignored |
| `refund.failed`                            | `refund_failed`              | a refund Stripe accepted that later failed (e.g. closed card): the customer didn't get it back. Found like `refund.created`. The refund is marked failed and stops counting (MV-6) |

`payment_id` comes from the object's metadata. Everything else returns 200 and is ignored, including events with no `payment_id` of ours (payments the shop takes some other way on the same Stripe account). Use one line item for the whole order, not one per product: the amount is what matters, and substitutions change lines after payment anyway.

### Errors the worker must not retry

Stripe errors that can never succeed become `payment`'s errors, so the jobs worker gives up straight away; everything else (network, rate limits, Stripe down) is retried. The mapping is per call (`internal/payment/stripe/errors.go`), because the same code means different things:

| Call    | Stripe says                                                                                     | Our error            |
| ------- | ----------------------------------------------------------------------------------------------- | -------------------- |
| Capture | `charge_already_captured`, or `payment_intent_unexpected_state` with the intent `succeeded`     | `ErrAlreadyCaptured` |
| Capture | `charge_expired_for_capture`, `amount_too_large`, `resource_missing`, other unexpected states   | `ErrNotCapturable`   |
| Void    | `payment_intent_unexpected_state`: `canceled` → done (nil), `succeeded` → `ErrAlreadyCaptured`  |                      |
| Refund  | `amount_too_large`, or **no code** with `param = amount`                                        | `ErrRefundTooLarge`  |
| Refund  | `charge_already_refunded`, disputed, unexpected state, `resource_missing`, **no code** (uncaptured) | `ErrNotRefundable` |

Checked in test mode: two refund errors arrive with no code at all, so the docs' code list isn't enough. Error text keeps only Stripe's code and message: Stripe's own `Error()` is the whole JSON response, client secret included.

### How the refunded total is kept

Two writers report each refund: the refund job (after `provider.Refund` returns the refund's id) and the provider's `refund.created` webhook. They can arrive in either order, and either can be retried. Both do the same thing, with the payment locked: insert the refund into `payment_refunds` (`ON CONFLICT (refund_id) DO NOTHING`), and only if that inserted a row, set `payments.amount_refunded` to the **sum** of the payment's refunds (`SetPaymentRefundedTotal`). The second writer finds the refund already there and changes nothing, so a refund is counted once whatever the order. A refund made in the provider's dashboard only arrives by webhook and is counted the same way. The refund job always marks itself done, even when the webhook got there first. Tests: `internal/payment/refund_race_test.go` (each order of job and webhook, two refunds in one batch, dashboard refunds).

**A refund that fails later (MV-6).** Stripe can accept a refund and fail it days later (`refund.failed`). Then the refund's `payment_refunds` row gets `failed_at` (inserted already failed if no "created" came yet, so a late one can't count it), and the total is summed again from refunds that didn't fail: the payment goes back to `partially_refunded` or `captured`, and what's left to refund grows again. The order history gets one `payment` line ("The refund of £x failed …"), so the shop can refund again. A refund that comes back from `Refund` already `failed` or `canceled` is a job that gives up (job_failed alert). Tests: `internal/payment/refund_failed_test.go`. A refund canceled later only comes as `refund.updated` (status `canceled`) and is handled the same way. The Connect webhook in the Stripe dashboard must send `refund.failed` and `refund.updated`.

### Handling a webhook

1. Read the raw body and call `ParseConnectWebhook` (the signature is checked with the platform secret). Bad signature → 400. Find the shop's rows from the event's account id (see "The Connect webhook").
2. `INSERT INTO payment_events … ON CONFLICT DO NOTHING`. Already there → 200, stop.
3. In one transaction: lock the `payments` row (`FOR UPDATE`), apply the event only if it moves the status forward, and update the order (e.g. `awaiting_payment` → `pending` with a fresh `accept_deadline`).
4. If the order was already cancelled when `authorised` arrives (customer paid after the deadline), queue a `void` straight away.
5. Return 200.

### Stripe Connect settings (MV-11)

Shops connect through Stripe Connect (direct charges: the shop stays the seller). Accounts are made with Stripe's Accounts v2 API, because Stripe refuses new Connect accounts on v1: `dashboard: full`, the shop pays Stripe's fees and its own losses (`fees_collector` and `losses_collector` are `stripe`), with the merchant `card_payments` capability. That is what v1 called a Standard account. Payments still use the v1 APIs with the shop's `Stripe-Account` header.
The platform has one key (`STRIPE_SECRET_KEY`) and one webhook secret (`STRIPE_CONNECT_WEBHOOK_SECRET`).
Both are checked at startup when `PAYMENT_PROVIDERS` includes stripe, and production refuses a test key.
Each shop's Stripe account id (`acct_...`) is stored on its `vendor_payment_accounts` row (`provider_account_id`).

### Stripe Connect sign-up (MV-97)

`POST /v1/vendor/payments/stripe/onboarding`, built in `payment.Service.StartStripeOnboarding` (`internal/payment/onboarding.go`):

1. Take a per-vendor lock (`pg_advisory_xact_lock`), so a second click waits for the first.
2. Look for the vendor's Connect row. `active`: 409, nothing to do. `connecting` or `invalid`: reuse its Stripe account.
3. None, or only `disabled` ones: reuse the old Stripe account if there is one, else create the account (Accounts v2) with the idempotency key `connect-account-{vendor_id}`. Insert a `connecting` row and commit.
4. Create an Account Link to `{PORTAL_BASE_URL}/vendor/payments/stripe/return` (or `/refresh` when it expires). The paths are fixed in code, never taken from the request.
5. If Stripe answers `account_invalid`, the shop disconnected us in Stripe and that account is gone for good. Turn its rows off (`DisableLostConnectAccount`), create a new account with the key `connect-account-{vendor_id}-{lost acct}` (the plain key would get the lost account back for 24 hours), and make the link for that.

Step 3 calls Stripe while the lock is held. That breaks the "no provider call in a transaction" rule on purpose: an advisory lock holds no rows, and making an account is not a charge. If the commit fails after Stripe made the account, the retry sends the same idempotency key and gets the same account back.

The row stays `connecting` until Stripe's `account.updated` event says the account can take payments (Connect 4, MV-99). Coming back to the return page proves nothing.

### The Connect webhook (MV-99)

One webhook for every shop: `POST /v1/webhooks/stripe/connect`. In Stripe's dashboard, add an endpoint for **events on connected accounts** with this URL, and put its signing secret in `STRIPE_CONNECT_WEBHOOK_SECRET`. Locally: `stripe listen --forward-connect-to localhost:8080/v1/webhooks/stripe/connect`.

Subscribe to `connectWebhookEvents` (`internal/payment/stripe/onboarding.go`): the six payment events from the table above, plus `account.updated` and `account.application.deauthorized`. `TestConnectWebhookEventsAreHandled` fails if one of them isn't handled.

Built in `payment.Service.HandleConnectWebhook` (`internal/payment/webhook.go`):

1. Check the signature with the platform secret, **before** reading anything. A made-up event can't make us look up accounts.
2. An event with no `account` is about the platform itself: ignored.
3. `account.updated` with `charges_enabled: true`: the shop's newest `connecting` row turns `active`, in the same transaction that retires its old account and queues the `key_connected` / `key_changed` email. Any other row status: nothing happens, so a resent or late event can't turn a lost account back on.
4. `account.application.deauthorized` (the shop disconnected us in Stripe): the row turns `invalid` and the `account_invalid` email goes out, once. Held payments can't be captured any more: their capture jobs fail, the orders show `capture_failed`, and Stripe releases the holds itself after 7 days.
5. Payment events: found through **any** row of that Stripe account (a payment may be from before a reconnect), never another account's. Then applied with `applyEvent`, deduped in `payment_events`.
6. An account we don't know: 200 and a log line, so Stripe stops resending.

### Payments on the shop's account (MV-98)

A Connect account's provider uses the platform key, and every request carries the shop's `Stripe-Account` header ("direct charges": the shop is the seller, the money lands in its balance, no platform fee). The header is added once, in the client's backends (`accountBackends` in `internal/payment/stripe/stripe.go`), not in each call, so a new call can't forget it. A request with no params can't carry it and is refused. `TestConnectCallsNameTheShop` checks checkout, check-session, capture, void and refund.

"Key revoked" (PAY-28) on a Connect account: only Stripe's `account_invalid` error means the shop disconnected us, and marks the account `invalid`. A 401 or 403 without it is our platform key, so it stays a plain error: the job retries and admins get the failed-job email, and no shop's card payments are turned off.

### The fake provider acts like Connect

Locally, without Stripe, the `fake` provider takes the place of Connect. Each fake shop has a fake account id (`acct_fake_...`).

- With `stripe` in `PAYMENT_PROVIDERS`, the Connect button uses Stripe. With only `fake`, the API uses `fake.Onboarder` (`internal/payment/fake/fake.go`).
- `POST /v1/vendor/payments/stripe/onboarding` then creates the fake account and turns the shop on **at once**. It uses the same path as Stripe's "ready" event, so the `key_connected` alert and email still go out.
- It returns `{"url": "/vendor/payments/stripe/return", ...}`: a path on the portal itself, so `PORTAL_BASE_URL` is not needed. The portal accepts this one relative path, besides https `*.stripe.com` links.
- The fake's Pay / Decline page (`/fake-pay/{ref}`) applies its event inside the API. It finds every row of the shop's account, then applies the event, the same way the Connect webhook does.

`DELETE /v1/vendor/payments` only disables the account. Held payments still finish on it.

### Local testing

- To use real Stripe locally, set the platform test key and `STRIPE_CONNECT_WEBHOOK_SECRET`. Run `make dev-tunnel` (ngrok), and in the Stripe dashboard point the Connect webhook at `{tunnel}/v1/webhooks/stripe/connect`. Or run `stripe listen --forward-connect-to localhost:8080/v1/webhooks/stripe/connect`. Then connect a vendor in the portal with Stripe's test sign-up.
- Test cards: `4242 4242 4242 4242` (works), `4000 0025 0000 3155` (asks for 3-D Secure), `4000 0000 0000 9995` (declined).
- `stripe trigger payment_intent.payment_failed` for the failure paths.
- The `fake` provider returns a redirect to a local "Pay / Decline" page and applies its own events. Use it for integration tests so they never call Stripe.

## Adding Dojo or other providers later

A new provider is one new adapter package and one factory in the registry. Orders, jobs and the frontend stay unchanged. That only holds if the provider can do the five things in the interface: hosted page, hold, partial capture, void and refund.

To add one:

1. Check it supports **manual capture with a partial amount**. If not, the adapter captures straight away and refunds the difference at `ready`. Hide that inside the adapter, or let the service ask through an optional `Capabilities()` method.
2. Implement `payment.Provider` (`CreateSession`, `Capture`, `CheckSession`, `Void`, `Refund`) in `internal/payment/<name>/<name>.go`. It acts for one shop account, given in `Credentials.ProviderAccountID`.
3. Map its events to our six `EventKind`s. Put our `payments.id` in its metadata or reference field so events find their row. Rows are found by (`provider`, `provider_account_id`).
4. Implement `payment.Onboarder` (`Provider` name, `CreateAccount`, `OnboardingLink`, `ParseConnectWebhook`) for sign-up and the provider's one platform webhook. Give it its own webhook route.
5. Register its factory in the registry (`buildPaymentRegistry` in `cmd/api/main.go`) and add it to `PAYMENT_PROVIDERS`. Run the same integration tests as the `fake` provider against its sandbox.

The fake (`internal/payment/fake`) is the smallest example of both interfaces.

Dojo has a payment-intent API with a hosted checkout page and its own webhooks, so it should fit this shape. Its manual capture and partial capture rules weren't checked for this guide: confirm them in Dojo's API docs before building.

Avoid adding methods to `Provider` for one provider's extras (saved cards, Apple Pay settings). Put those in the adapter's own config or an optional extra interface checked with a type assertion.

## Frontend work

Built against the contract above, with mock data until the endpoints are live. No Stripe JS SDK is needed, because the hosted page handles the card.

| Where                              | Change                                                                                                                                                                                                                                    |
| ---------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `components/checkout/`             | The button reads "Continue to payment"; checkout shows "This shop isn't taking online orders right now" when `branch.payments.enabled` is false                                                                                           |
| `checkout/actions.ts` `placeOrder` | Call `payment-session` with URLs built from the request host, then `redirect()` to `redirect_url`. Keep the cart until payment succeeds                                                                                                   |
| `/orders/[id]`                     | States for `awaiting_payment`: "Confirming payment" after `?payment=return`; "Payment not finished" with "Try again" (new session) after `?payment=cancelled` or a failure; the `payment_deadline` countdown via the existing `Countdown` |
| `components/order/PriceBreakdown`  | "Card held £24.50", then "Charged £22.10", plus refunds                                                                                                                                                                                   |
| `/account` "My orders"             | "Payment not finished" badge                                                                                                                                                                                                              |
| Vendor order list and detail       | Payment status badge; `capture_failed` warning "Card couldn't be charged: don't hand over"; payment lines in history                                                                                                                                     |
| Vendor `RefundDialog`              | Amount (money input helpers), reason; owners and managers only                                                                                                                                                                            |
| Vendor "Payments" settings page    | Owners connect with Stripe (the Connect button). Shows business name, test or live, and status, plus reconnect and disconnect. Admin vendor detail gets a read-only status |
| `lib/order-status.ts`              | Label and colour for `awaiting_payment`                                                                                                                                                                                                   |

The cart is cleared today when the order is placed. For card orders it'll be cleared when the order page first sees `pending`, so a customer who backs out of the payment page still has their cart.

## TODO checklist

Work top to bottom. Each phase ends with something you can test, and the `fake` provider means Stripe isn't needed until phase 4. **B** = backend, **F** = frontend.

### Phase 1: foundations (no provider yet)

- [x] B1 Migration `0012_payments.sql`: `payment_deadline`, `awaiting_payment` status, `vendor_payment_accounts`, `payments`, `payment_events`, `payment_jobs`, `'payment'` history kind
- [x] B2 sqlc queries: insert/get/lock payment, record event, enqueue/claim/finish job, get active/by-id vendor payment account; `make sqlc`
- [x] B3 `internal/payment`: `Provider`, types, factory registry, the `fake` provider
- [x] B4 Keep `awaiting_payment` out of the vendor list, vendor SSE, expiry of `pending` orders, and status emails
- [x] B5 Unit tests for the state rules (which event moves which status)

### Phase 2: taking a card hold

- [x] B6 `PlaceOrder`: refuse when the branch has no active payment account; insert as `awaiting_payment` with `payment_deadline` (add both to `InsertOrder`), no accept countdown
- [x] B7 `POST /orders/{id}/payment-session` → `payment.Service.StartCheckout`
- [x] B8 `POST /v1/webhooks/stripe/connect`: raw body, dedupe, lock, apply; `authorised` → order `pending` with a fresh `accept_deadline`. Plus the fake provider's Pay / Decline page at `/fake-pay/{ref}`
- [x] B9 Job: cancel unpaid orders after `payment_deadline` (reason `payment_not_completed`)
- [x] B10 `payment` block on store order responses and vendor order detail (vendor list badges come with F4); `payments.enabled` on `/store/branch`
- [x] F1 Types and API client additions
- [x] F2 Redirect from `placeOrder` to the payment page, keep the cart until paid (no method picker: card only)
- [x] F3 Order page payment states and "Try again"

### Phase 3: capture, void, refund

- [x] B11 `payment_jobs` worker (claim with `SKIP LOCKED`, backoff, `last_error`), started next to the outbox worker
- [x] B12 Hook `ChangeOrderStatus`, `RejectOrder`, `ExpireOverdue`: queue `capture` at `ready` and `void` on reject/cancel/accept timeout, in the same transaction as the status change. No automatic refund on cancel after `ready`
- [x] ~~B13 Early capture for far-off deliveries~~ dropped (2026-11-11): delivery is limited to 5 days ahead instead (PAY-22)
- [x] B14 `capture_failed` handling and the vendor warning flag
- [x] B15 `POST …/orders/{orderId}/refunds` (owner, manager), with history entry
- [x] F4 Vendor payment card and badges, `capture_failed` warning, `RefundDialog`, history lines. List badges light up once the list sends `payment` (PAY-21)
- [x] B15b After a failed charge: `POST …/payment/retry`, and `ready → cancelled` with a void (PAY-20)
- [x] F4b Portal buttons "Try charging again" and "Cancel order" on a failed charge (F8)
- [x] B13b Delivery bookable at most 5 days ahead (PAY-22)
- [ ] F5 Price breakdown: held, charged, refunded

### Phase 4: Stripe

- [x] B16 `internal/payment/stripe` adapter with a client per call (table in "Stripe implementation")
- [x] B17 Stripe Connect sign-up: `payment.Onboarder`, one Connect webhook (MV-97, MV-99)
- [x] B18 `GET/DELETE /v1/vendor/payments` and `POST /v1/vendor/payments/stripe/onboarding`, `ManagePayments` permission for owners
- [x] B19 Mark an account `invalid` on auth errors (401/403 from any call); hide card at checkout while it is (PAY-28)
- [x] B20 Reconcile job for sessions stuck in `created` for 10+ minutes (MV-1: `CheckSession` on `Provider`, `RunReconcile` beside `RunJobs`, applied through `applyEvent`)
- [x] B21 Admin read-only `GET /v1/admin/vendors/{id}/payments` and the "needs attention" item (PAY-29)
- [x] F6 Vendor Payments settings page (F9); admin read-only status in PAY-29 (B21)
- [ ] B22 End-to-end with a test key, `stripe listen` and the test cards: connect, pay, fail, 3-D Secure, abandon, reject, substitute then capture, refund, reconnect while a payment is held

### Phase 5: going live

- [ ] B23 Expose only `/v1/webhooks/*` publicly (or the Next relay)
- [ ] B24 Update terms (`TERMS_VERSION`): the shop, not the platform, takes the payment; card holds, captures and refunds
- [ ] F7 Docs: contract in `api.md`, README roadmap
- [x] B25 Alerts for failed `payment_jobs`, `capture_failed` and `invalid` accounts (MV-5): the change and a `payment_alerts` row are saved in one transaction, then the notification worker emails every platform admin and the vendor's owners at once, with retries
- [x] PAY-34 Tell the owners when the payment key is connected, changed or removed (MV-92): a `key_connected` / `key_changed` / `key_removed` alert in the same transaction, with who did it; same worker and recipients as B25

### Later

- [ ] Dojo adapter and `Onboarder` (see "Adding Dojo or other providers later")
- [x] Apple Pay / Google Pay: Stripe treats them as cards, so they pass the card-only filter and show once the vendor turns them on in their Stripe dashboard (MV-14)

## Open questions

These change the build, so they're worth settling before phase 1.

- [x] **Whose account takes the money?** Decided: always the shop's own account, linked with Stripe Connect (Standard, direct charges). Every shop is the merchant of record and pays its own card fees. Platform fees from README "Later" will need separate billing, or a Connect fee added later.
- [ ] **Per vendor or per branch?** One account per vendor is assumed, matching customer accounts. Branches that are separate companies would need an account each.
- [ ] **Who can connect the account:** owner only (assumed), or managers too.
- [ ] **Test keys in production:** refuse them, or allow them for demo vendors only.
- [x] **Keep "pay in store"?** Decided 2026-10-21: no. Online orders are paid online, by card only. There's no `payment_method` column; orders placed before payments have no `payments` row.
- [x] **Vendors without their own Stripe/Dojo (later):** the platform will offer its own account for a higher monthly subscription. Fits as another kind of `vendor_payment_accounts` row (e.g. `managed_by = 'platform'` plus the provider's connected-account id), added in a later migration. Payments point at the account row, so orders, jobs and webhooks don't change.
- [x] **Deliveries far ahead:** decided 2026-11-11: delivery can only be booked up to 5 days ahead (PAY-22), so no early capture.
- [ ] **Payment window:** 30 minutes to finish paying before the order is dropped. Shorter is fine for same-day collection.
- [ ] **Who can refund:** owner and manager only (assumed), or staff too.
- [ ] **Card fees on refunds and no-shows:** Stripe keeps its fee on a refund. Is that the shop's cost, and do the terms need to say so?
