# API reference

Contracts between the Go API and the Next.js frontend. They follow the existing conventions: `/v1/store/*`, snake_case, money in **pence**, 404 for not found. Only the Next server calls the API, so no CORS is needed.

## Which store a storefront call is for

One storefront app serves every store. Every `/v1/store/*` call sends:

```
Authorization: Bearer <STOREFRONT_API_KEY>   the app's one key, the same for every store
X-Store-Host: leeds.example.com              the address the customer used (port ignored, any case)
```
The API picks the active branch whose `storefront_url` has that host (`branches.storefront_host`, unique). No branch ID is ever in the URL.
- 401 wrong or missing key · 400 no `X-Store-Host` · 404 `"shop not found"`: no active branch has this address.
- A new store goes live by setting its web address (`storefront_url`) in the admin side and pointing the address at the app. No deploy, no key per store.
- A shop's own domain later: set it as the `storefront_url` and point its DNS at the app; the app's host needs an HTTPS certificate for it.

## Batch product lookup

```
GET /v1/store/products?ids=<uuid>,<uuid>,...
```
- Same paginated response as the list endpoint, filtered to those IDs. At most 100 IDs; `page`/`page_size` are ignored.
- **Leave out** IDs the branch doesn't sell, has deleted or has marked unsellable.
- The frontend uses it to refresh cart prices and flag unavailable items on `/cart` and at checkout.

## Store info

```
GET /v1/store/branch
```
```json
{
  "name": "Grocery Shop – Leeds",
  "phone": "0113 000 0000",
  "address": { "line1": "...", "line2": null, "city": "Leeds", "postcode": "LS1 1AA" },
  "fulfilment": {
    "collection": { "enabled": true },
    "delivery": {
      "enabled": true,
      "fee": 350,
      "free_over": 4000,
      "min_order": 2000,
      "postcode_prefixes": ["LS1", "LS2"]
    }
  },
  "opening_hours": [{ "day": 1, "open": "09:00", "close": "18:00" }],
  "closures": [{ "date": "2026-12-25", "closed": true, "open": null, "close": null, "note": "Christmas Day" }]
}
```
`day` is ISO (1 = Monday … 7 = Sunday); a day with no entries is closed. Send `closures` for at least the next 6 days (today through today + 5, the delivery booking window). `free_over` is `null` when there's no free-delivery threshold.

Schema done: migration `0006_branch_info.sql` adds `branch_info`, `branch_opening_hours` and `branch_hours_exception`; queries are in `queries/branch_info.sql`, and the seed fills in both demo branches.

## Featured filter and sorting

```
GET /v1/store/products?featured=true                    # is_upsell = true
GET /v1/store/products?sort=price_asc|price_desc|name_asc
```
- Both combine with `category`, `q` and pagination; `total_count` reflects the filter. Defaults: all products, `name_asc`.
- `category` is our category id (`id` from the categories list). A value that isn't an id matches no products.
- Invalid values → `400 {"error": "featured must be true or false"}` / `{"error": "sort must be one of name_asc, price_asc, price_desc"}`.
- Ties sort by name then id, so pages are stable; products without a price come last in both price sorts.
- The admin and vendor product lists accept the same params. `ids=` ignores both.

Frontend: "You might also like" and homepage use featured products; the shop gets a sort dropdown.

Vendors can't mark products as featured yet (planned); until then only seeded products are featured, and the homepage row stays hidden.

## Orders

**Step-by-step guide: [`backend/docs/orders-guide.md`](orders-guide.md).** That file holds the full contract (it adds `expected_total` and the issue codes); the summary below is a quick reference.

```
POST /v1/store/orders
Idempotency-Key: <uuid>
```
```json
{
  "items": [{ "product_id": "uuid", "quantity": 2 }],
  "fulfilment": { "type": "delivery", "date": "2026-10-07" },
  "customer": { "name": "...", "email": "...", "phone": "..." },
  "address": { "line1": "...", "city": "...", "postcode": "..." },
  "notes": "optional"
}
```
- **201:** `{ "id", "reference": "TH-10234", "status": "pending", "items": [...], "subtotal", "delivery_fee", "total", "created_at" }`
- **422:** `{ "error": "...", "issues": [{ "product_id": "...", "code": "unavailable" | "price_changed" | "below_min_order" | "outside_delivery_area" }] }`
- **422** on `fulfillment_date` (code `invalid_date`): delivery in the past, or more than 5 days after today in the branch's timezone ("Choose a delivery day within the next 5 days."). Today through today + 5 is allowed if the shop is open. A card hold only lasts about 7 days and the money is taken at `ready`, hence the limit.

Rules:
- **Never trust prices from the client.** Read the price customers pay (`online_price`, or `shop_price` when there is none) for the key's branch, inside a transaction.
- Reject items that are deleted or not `available` (shown as `can_be_sold` in product responses).
- Repeating a request with the same `Idempotency-Key` returns the original order.
- Payment is card only, online at checkout (no paying in the shop). Plan: [`backend/docs/payments-guide.md`](payments-guide.md).

## Time slots (MV-12)

Delivery and collection both use one-hour slots. The API makes the slots from the opening hours; shops don't draw them by hand.

**Rules**
- For each opening interval of a day (weekly hours, or the closure override for that date), slots start at `open` and step by one hour while `start + 1h <= close`. A shorter piece at the end is dropped (09:00–17:30 → 09:00 … 16:00–17:00).
- A slot closes for orders `cutoff_minutes` before it starts (branch time). Once closed it isn't offered and can't be booked.
- Booking window: today through today + 5 (branch time), as before, for **both** delivery and collection. Collection is no longer today-only.
- Each slot takes at most `max_orders` orders, delivery and collection together. An order holds its place unless it is `rejected`, `cancelled` or `no_show`. Two checkouts racing for the last place must not both win: the database decides, inside the order transaction.
- Old orders have no slot (`slot: null`).

**Store info.** `GET /v1/store/branch` drops `collection_today` and `fulfilment.collection.last_order_minutes`, and adds:
```json
"slots": [
  { "date": "2026-12-14", "start": "10:00", "end": "11:00", "available": true },
  { "date": "2026-12-14", "start": "11:00", "end": "12:00", "available": false }
]
```
Every slot from now through today + 5 whose cut-off hasn't passed, in date then start order. `available: false` = full. Times are branch-local `HH:MM`.

**Vendor store info.** `GET|PUT /v1/vendor/branches/{id}/info` replaces `fulfilment.collection.last_order_minutes` with:
```json
"fulfilment": { "slots": { "cutoff_minutes": 60, "max_orders": 10 }, "collection": {...}, "delivery": {...} }
```
- `cutoff_minutes` 0–480 (the old `last_order_minutes` column, now per slot). `max_orders` 1–50 (50 is the platform limit), default 10.
- 422 fields: `fulfilment.slots.cutoff_minutes`, `fulfilment.slots.max_orders`.

**Placing an order.** `POST /v1/store/orders`:
```json
"fulfilment": { "type": "delivery", "date": "2026-12-14", "slot": "10:00" }
```
`slot` is the slot's start time, required for both types. 422 issues on field `fulfillment_slot`:
- `invalid_slot`: no such slot on that date ("Choose one of the times shown.")
- `slot_closed`: its cut-off has passed ("That time is no longer available. Please choose another.")
- `slot_full`: no places left ("That time has just filled up. Please choose another.")

`fulfillment_date` keeps its date checks (`invalid_date`). The old collection `ordering_closed` code is gone.

**Orders in responses.** Every `fulfilment` object (storefront order, customer order list, vendor list and detail) becomes:
```json
"fulfilment": { "type": "collection", "date": "2026-12-14", "slot": { "start": "10:00", "end": "11:00" } }
```
- The vendor queue sorts by date, then slot start (orders without a slot first within their day).
- Collection: `collect_by` is the later of the current rule (ready + window, no later than closing) and the slot's end, so an order made ready early isn't marked a no-show before its slot is over.
- Emails that show the day also show the slot ("Sun 14 Dec, 10:00–11:00").

**Accepting: "now" and "scheduled" orders.** The 5-minute accept timer only makes sense when someone is in the shop.
- An order is **scheduled** unless, when it is placed, the shop is open right now (inside one of today's opening intervals, overrides included) **and** the slot is today. Decided once at placement and stored on the order.
- "Now" orders: `accept_deadline` = payment + `ORDER_ACCEPT_TIMEOUT_MINUTES`, as before.
- Scheduled orders: `accept_deadline` = the slot's start. Still pending then → cancelled as `not_accepted_in_time`, hold released, the same path a timeout takes now.
- Old orders count as "now".
- Order JSON (storefront order, vendor list and detail) gains `"scheduled": true|false`. The storefront shows no countdown for scheduled orders ("The shop will confirm when it opens"); the vendor portal shows "Accept before Sun 10:00" instead of a ticking timer.

## Vendor portal

Multi-vendor: a **vendor** is a business that owns one or more branches. **Vendor users** log in to `/vendor`: owners see all of their vendor's branches; managers and staff see the branches they're assigned. The database enforces that a user can only be given their own vendor's branches (composite foreign keys in `0009_vendors.sql`). Vendors can't sign themselves up; the platform admin creates them.

| Role | Orders | Store details | Products / sync |
|---|---|---|---|
| owner | view, change status | edit | view, sync |
| manager | view, change status | edit | view, sync |
| staff | view, change status | view | view |

**Auth.** `POST /v1/vendor/auth/login {email, password}` returns `{token, expires_at, user, vendor}`. Everything else needs `Authorization: Bearer <token>`.
- Passwords are argon2id. Sessions are random tokens, stored as SHA-256.
- Sessions expire after 7 days idle (sliding) or 30 days at most. Logout revokes the token.
- 10 wrong passwords in a row lock the account for 15 min (429).
- Login errors never reveal whether an email exists.

The Next server keeps the token in an httpOnly `vendor_session` cookie (path `/vendor`). The browser never sees it.

**Vendor API** (branch-scoped routes return **404** for branches the user can't access, 403 when the role can't do it, 422 `{error, issues:[{field, message}]}` for validation):

```
POST /v1/vendor/auth/login                    POST /v1/vendor/auth/logout
GET  /v1/vendor/me                            → { user, vendor, branches[], permissions{update_order_status, edit_store_info, trigger_sync, refund_orders, view_payments, manage_payments, create_products} }

GET  /v1/vendor/branches/{id}/orders?status=active|done|all&page&page_size
GET  /v1/vendor/branches/{id}/orders/{orderId}          → order + items + events[] + next_statuses[]
POST /v1/vendor/branches/{id}/orders/{orderId}/status   { status, expected_status, reason? }
GET|PUT /v1/vendor/branches/{id}/info                   same shape as /v1/store/branch (hours replaced wholesale)
GET|POST /v1/vendor/branches/{id}/closures              DELETE /v1/vendor/branches/{id}/closures/{closureId}
GET  /v1/vendor/branches/{id}/products | categories | sync-state      POST /v1/vendor/branches/{id}/sync
POST /v1/vendor/branches/{id}/products       add a product by hand (create_products: owner, manager)
```

- Portal product listings (vendor and admin) also send `shop_price` (the price in the shop, from the source) and `online_price` (ours; `null` = customers pay the shop price). `price` is always what customers pay. The storefront only gets `price`.

**Add a product by hand** (MV-73, `internal/portal/products.go`). Each vendor has its own private catalogue (`products.vendor_id`).

```
POST /v1/vendor/branches/{id}/products
{
  "name": "Grandma's Pie",        // required, 1-200 characters after trimming
  "category_id": "uuid" | null,   // must be an existing category
  "plu": "1234" | null,
  "sku": "PIE-01" | null,
  "barcode": "5000112000017" | null,
  "shop_price": 350 | null,       // pence, >= 0
  "online_price": 399 | null,     // pence, >= 0; null = customers pay shop_price
  "cost_price": 200 | null,       // pence, >= 0
  "sold_by": "item" | "weight",   // default "item"
  "available": true               // default true
}
```
- **201:** the product in the portal product shape (with `shop_price` and `online_price`).
- **Find first, then create:** if the vendor's own catalogue already has a product with this PLU or barcode, the branch is linked to it (a PLU match wins over a barcode match); otherwise a new product is created. Other vendors' products are never found or changed. A product with neither PLU nor barcode is always new.
- The branch row is saved with `source = 'manual'`. Product and branch row are saved in one transaction.
- At least one of `shop_price` or `online_price` is required.
- **400** bad JSON or an unknown field (`vendor_id` comes from the session only). **422** `{error, issues:[{field, message}]}` for a missing name, a negative price, no price, a PLU, SKU or barcode over 64 characters, an unknown `sold_by` or `category_id`. **409** the branch already sells this product, or a sync added the same PLU at that moment (try again). **403** staff. **404** the branch isn't the user's.
- **Hand-typed wins:** when the branch sells a product by hand, the sync leaves that branch's row alone, so the product is listed once, at the hand-typed price. (The sync still updates the shared product's name and category for now.)
- A double tap or a retry can't create two products: the transaction locks the vendor's row first, so the second request waits and then gets 409.

**Order lifecycle** (`internal/portal/orders.go`; the API sends `next_statuses`, so the UI never hard-codes it):

```
pending  → accepted | rejected (reason required) | cancelled
accepted → picking | cancelled
picking  → ready | cancelled
ready    → completed | no_show (collection) · out_for_delivery (delivery) · cancelled (only after a failed charge, see Payments)
out_for_delivery → completed
```

`expected_status` is optimistic locking: if someone else changed the order first, you get **409** and nothing changes. Every change is recorded in `order_status_events` with who made it.

**Invites** (public; the token in the URL is the credential): `GET /v1/vendor/invites/{token}` → `{email, name, vendor_name, expires_at}`, `POST /v1/vendor/invites/{token}/accept {password}` → same as login. Unknown tokens get 404; used, expired or replaced ones get 410. Links work once and last 7 days, and issuing a new one cancels the old one.

## Platform admin

The people who run the platform. Admin accounts live in their own table (`platform_admins`, migration `0010`) and use the same login rules as vendor users, from the shared `internal/auth` package: argon2id, lockout, and hashed sessions with idle and absolute expiry.

**Auth.** Every `/v1/admin/*` route accepts **either** an admin session (`Authorization: Bearer <token>` from `POST /v1/admin/auth/login`, which the admin UI uses) **or** the shared `X-Admin-Key` (for scripts and curl). Actions are written to `admin_audit_events` with the admin who did them; the key shows as "API key". A vendor session never works here.

```
POST /v1/admin/auth/login | /auth/logout          GET /v1/admin/me
GET  /v1/admin/overview        → { counts, attention[{kind, vendor_*, branch_*, detail, since}], recent_activity[] }
GET  /v1/admin/vendors?q=      → [{ id, slug, name, is_active, branch_count, user_count, pending_invites }]
POST /v1/admin/vendors         { slug, name }
GET  /v1/admin/vendors/{id}    → vendor + branches[{ has_store_details, storefront_url, last_sync_* }] + users[{ status: active|invited|invite_expired|locked|disabled }]
GET  /v1/admin/vendors/{id}/payments → the vendor's payment account, same shape as GET /v1/vendor/payments, or null; read-only, 404 unknown vendor
PATCH /v1/admin/vendors/{id}   { name?, is_active? }      deactivating signs the vendor's users out at once
POST /v1/admin/vendors/{id}/users                { email, name, role, password?, branch_ids? }
                               → { user, invite: { token, expires_at } | null }   no password = invite
POST /v1/admin/vendors/{id}/users/{userId}/invite → { token, expires_at }        new link, old one stops working
GET|PUT /v1/admin/branches/{id}/info              store details, same shape as the vendor portal
POST /v1/admin/branches        now requires vendor_id (plus the existing branch, key and sync routes)
                               + inventory_provider (optional on create: the server's only provider, or "connect")
                               422 field inventory_provider when the server doesn't offer it; 422 field host when
                               another branch uses the same host in the same system. Responses include inventory_provider.
GET  /v1/admin/inventory-providers → { providers: ["connect", "fake"] }   enabled by INVENTORY_PROVIDERS
```

Attention kinds, most urgent first: `payment_account_invalid` (card payments are off because the provider rejected the vendor's key; `vendor_*` only, detail ends with the account's `last_error`), `sync_failed`, `account_locked`, `vendor_without_owner`, `invite_expired`, `invite_pending`, `no_store_details`, `no_storefront_url` (no web address, so the shop isn't live), `never_synced`.

## Customer side

**Decisions**
- **Customer accounts belong to a vendor** (one per email per vendor), not to a branch or the whole platform. "My orders" shows all of that vendor's orders.
- **Login is a 6-digit email code** (10 min, 5 tries, one code a minute). No passwords. Guest checkout stays; email and phone are always required.
- **Collection and delivery both book a one-hour slot**, up to 5 days ahead (see Time slots).
- **Collection code**: 6 digits, created when the shop accepts a collection order. Staff check it before handing over. They can override with a reason if the customer lost it.
- **Substitutions**: staff propose a similar product; the customer must accept. The customer pays `min(original line, substitute)`, so the shop covers any increase. No answer within `SUBSTITUTION_TIMEOUT_MINUTES` (10) = the line is removed. The order can't be marked ready while an answer is pending. Checkout has "allow substitutions"; when off, unavailable items are just removed.
- **Collection window**: once ready, collect within 60 min (or by closing time if sooner), but never before the booked slot ends. 6 min after that it becomes `no_show` automatically. No refund, per the terms accepted at checkout (`terms_version` + time are stored on the order).
- **Live updates**: Server-Sent Events. A Postgres trigger on `orders` sends `NOTIFY order_events`; every API instance listens and streams to its clients. Next route handlers relay the stream, so the storefront key and session tokens stay on the server.
- **Notifications**: a `notification_outbox` table (status changes are written by a trigger, substitutions by the service), worked through by one job using `FOR UPDATE SKIP LOCKED` (safe with several API instances). It sends email over SMTP (Mailpit locally) and Web Push (VAPID).
- **Card payments (later)**: hold the total at checkout, capture the final amount at `ready`, release the hold if the order is cancelled before that. A `ready` order can't be cancelled (fresh goods, labour done); any refund is the store's choice. Substitutions only ever lower the total, so a partial capture always works. Plan: [`backend/docs/payments-guide.md`](payments-guide.md).

**Storefront API additions** (all with the storefront key; a signed-in customer also sends `X-Customer-Session: <token>`)

```
POST  /v1/store/auth/code      { email }              → 202 {} · 422 bad email · 429 { error, retry_after }
POST  /v1/store/auth/verify    { email, code }        → 200 { token, expires_at, customer } · 401 wrong/expired · 429 too many tries
POST  /v1/store/auth/logout                           → 204
GET   /v1/store/me                                    → customer { id, email, name, phone }
PATCH /v1/store/me             { name?, phone? }      → customer · 422 issues
GET   /v1/store/me/orders?page&page_size              → Paginated<{ id, reference, status, branch_name, fulfilment, item_count, total, created_at, needs_action }>

GET   /v1/store/branch         + slots (see Time slots)
POST  /v1/store/orders         + terms_version (required), allow_substitutions (default true)
                               fulfilment.slot required (see Time slots)
                               phone: UK number, stored as E.164 (422 field customer_phone)
GET   /v1/store/orders/{id}    order + branch_name, allow_substitutions, collection_code (accepted..ready, collection only),
                               ready_at, collect_by, awaiting_customer, and per item:
                               id, status ok|awaiting_customer|substituted|removed, charged_total,
                               substitution { id, product_id, name, quantity, unit_price, line_total, status, expires_at } | null
GET   /v1/store/orders/{id}/events                    → text/event-stream, "event: order" + the order JSON on connect and on every change
POST  /v1/store/orders/{id}/substitutions/{subId}  { accept } → order · 409 already answered/expired
GET   /v1/store/push/config                           → { public_key }   (VAPID; "" = push not configured)
POST  /v1/store/push-subscriptions { subscription: { endpoint, keys: { p256dh, auth } }, order_id? } → 204
DELETE /v1/store/push-subscriptions { endpoint }      → 204
```
A signed-in customer can also open their orders from the vendor's other branches by ID.

**Vendor API additions**

```
GET|PUT /v1/vendor/branches/{id}/info      + fulfilment.slots { cutoff_minutes, max_orders } (see Time slots)
GET  …/orders/lookup?code=123456           → { data: [order summary] } (open collection orders only) · 404
POST …/orders/{orderId}/status             + collection_code | code_override_reason   (required for ready → completed on collection)
                                           422 field collection_code if wrong; ready is refused (422) while awaiting_customer
POST …/orders/{orderId}/items/{itemId}/unavailable  { substitute: { product_id, quantity } | null } → order detail
DELETE …/orders/{orderId}/items/{itemId}/substitution                                            → order detail (withdraw a proposal)
GET  …/events                              → text/event-stream, "event: order" { id, reference, status, op } for the branch
```
Order summary and detail gain `awaiting_customer`, `collect_by`; detail also `allow_substitutions`, `ready_at`, `requires_collection_code` (staff never see the code itself), and items gain the same `id/status/charged_total/substitution` fields as the storefront. `next_statuses` leaves out `ready` while an answer is pending. Events gain `kind` (`status` | `substitution` | `removed` | `code_override` | `payment`; `payment` events don't change the status, so `from_status` = `to_status`, and the note says what happened).

**Admin API addition**: branches get `storefront_url`: the shop's web address, with no path (e.g. `https://leeds.example.com`). The storefront app finds the branch by its host, and order emails link to it. Saved lower-case without a trailing slash; 422 on `storefront_url` if it has a path, query or login part, or if another branch already uses the same host.

**Config (backend `.env`)**: `SMTP_HOST`, `SMTP_PORT`, `SMTP_USERNAME`, `SMTP_PASSWORD`, `MAIL_FROM`, `VAPID_PUBLIC_KEY`, `VAPID_PRIVATE_KEY`, `VAPID_SUBJECT`, `SUBSTITUTION_TIMEOUT_MINUTES` (10), `COLLECTION_WINDOW_MINUTES` (60), `COLLECTION_GRACE_MINUTES` (6). Mailpit runs in `docker-compose` (SMTP 1025, inbox http://localhost:8025).

## Card payments

Card is the only way to pay: Checkout offers card only, whatever the shop turns on in Stripe, with Apple Pay and Google Pay counted as cards. Each shop takes payments on its own Stripe account, linked through Stripe Connect (later Dojo); the total is held at checkout, captured at `ready` and released if the order is cancelled before then. A `ready` order can't be cancelled, so the money is kept; the store can choose to refund part of it. Full plan, data model and checklist: [`backend/docs/payments-guide.md`](payments-guide.md). Built so far: taking a hold, releasing it when an order is rejected, cancelled or not accepted in time, and capturing the total (after substitutions) at `ready`. Store-issued refunds can be requested through the vendor API; the Refund button and Stripe are next.

**Storefront API** (storefront key)

```
GET  /v1/store/branch          + payments: { enabled }   (false = no active payment account: checkout is closed)
POST /v1/store/orders          → 201 with status "awaiting_payment" and payment_deadline; the shop can't see it yet
                               503 "This shop isn't taking online orders right now…" when payments are off
POST /v1/store/orders/{id}/payment-session  { success_url, cancel_url }  (http(s) URLs)
                               → 201 { redirect_url, expires_at }; calling it again while a session is open returns the same one
                               404 not found · 409 not awaiting payment, payment window closed, or another request is creating it
                               503 no active payment account
GET  /v1/store/orders/{id}     + payment_deadline (awaiting_payment only) | null
                               + payment: { status, amount_authorised, amount_captured, amount_refunded } | null
                                 status: created | authorised | failed | expired | captured | voided
                                         | partially_refunded | refunded | capture_failed
GET  /v1/store/me/orders       needs_action = true while awaiting_payment too
```
The storefront sends the customer back to `/orders/{id}?payment=return` (paid) or `?payment=cancelled` (backed out). The order page shows "Confirming your payment" until the webhook moves the order to `pending`.

**Webhooks** (no storefront key; signed by the provider)

```
POST /v1/webhooks/stripe/connect            Stripe Connect: every shop's events, signed with STRIPE_CONNECT_WEBHOOK_SECRET
                                            → 200 once applied (also duplicates, events we don't use and unknown accounts)
                                            400 bad signature · 404 Stripe Connect is off on this server · 500 our DB failed (Stripe retries)
```
`authorised` → payment `authorised`, order `awaiting_payment` → `pending` with a fresh `accept_deadline` (history: "Card held £x"). Money held for an order that was already paid or cancelled is queued to be voided.

**Vendor API**: order detail, the order list and lookup by code gain `payment` (same shape; `null` for orders from before card payments). `/me` permissions gain `refund_orders` (owners and managers). Orders that were never paid (`awaiting_payment`, or cancelled with `rejection_reason = "payment_not_completed"`) never appear in vendor lists, detail or the live feed.

```
POST /v1/vendor/branches/{id}/orders/{orderId}/refunds    (owner, manager)
  { "amount": 500, "reason": "Damaged item" }      amount in pence
  → 202 order detail (refund queued; the worker gives the money back a few seconds later)
  404 order not found (or not in this branch)
  409 the money hasn't been taken yet (cancel the order instead)
  422 field amount: 0 or less, or more than is left to refund (refunds still queued count as used)
  422 field reason: empty
```
```
POST /v1/vendor/branches/{id}/orders/{orderId}/status
  409 "the card couldn't be charged for this order - don't hand it over"
      (status completed or out_for_delivery while the payment is capture_failed; no_show is still allowed)
  409 "this order has been charged, so it can't be cancelled - refund it instead"
      (status cancelled from ready, unless the payment is capture_failed)
```
```
POST /v1/vendor/branches/{id}/orders/{orderId}/payment/retry    (update_order_status)
  no body
  → 202 order detail (capture queued; the worker tries within about 15 seconds)
  404 order not found (or not in this branch)
  409 "there's no failed charge to try again" (no payment, already charged, or a retry is already running)
```
**Payment account** (one per vendor, not per branch; owners connect it, managers can look):

```
GET    /v1/vendor/payments     (view_payments: owner, manager)
  → 200 { "provider": "stripe", "live": true,
          "display_name": "Grocery Shop Ltd" | null,
          "status": "connecting" | "active" | "invalid", "last_error": null | "…",
          "connected_at": "…" }
  → 200 null   card isn't set up (never connected, or disconnected)
  "connecting" means Stripe sign-up started but is not finished. It turns
  "active" only when Stripe's event says the shop can take payments, never
  because the owner came back from Stripe. No secret key is stored or sent.
POST   /v1/vendor/payments/stripe/onboarding   (manage_payments: owner only), no body
  → 200 { "url": "https://connect.stripe.com/…", "expires_at": "…" }
  Makes the vendor's Stripe account (Accounts v2, full dashboard) if it has none, then a fresh,
  single-use sign-up link. A second click, or a reconnect after DELETE,
  reuses the same Stripe account. Stripe sends the owner back to
  {PORTAL_BASE_URL}/vendor/payments/stripe/return, or
  {PORTAL_BASE_URL}/vendor/payments/stripe/refresh when the link expired.
  409 card payments are already set up with Stripe
  502 Stripe didn't respond: try again
  404 this server has no Stripe Connect
  With only `fake` in PAYMENT_PROVIDERS (local development) the fake acts
  like Connect: the call makes a fake account and turns the shop on at once
  (status "active", same alerts as Stripe's "ready" event). It returns
  { "url": "/vendor/payments/stripe/return", "expires_at": "…" }: a path on
  the portal itself, so PORTAL_BASE_URL is not needed. The portal accepts
  this one relative path, besides https *.stripe.com links.
DELETE /v1/vendor/payments     (manage_payments: owner only)
  → 204; card checkout turns off. Payments already held still finish on the old account.
```
Connecting a new Stripe account disables the previous one; orders already paid keep using the account they were paid with. Every connect, change (a connect that replaces an account) and removal emails the vendor's owners and the platform admins: what changed, who did it and when, and "If this wasn't you, contact us". A DELETE with nothing connected sends nothing. If Stripe says the shop disconnected us, the account is shown with `status: "invalid"` and a `last_error` the owner can read.

**After a failed charge** (`ready` + payment `capture_failed`), `next_statuses` has no `completed` / `out_for_delivery` and adds `cancelled` (`no_show` stays for collection). The shop can:

- **Try again**: the payment goes back to `authorised` and a `capture` of the order total is queued, the same as at `ready`, with a history line "Trying the charge again". While it runs, the payment is `authorised`, so the warning goes away. If it fails again, the payment is `capture_failed` again with a new history line.
- **Cancel**: `POST …/status { status: "cancelled", expected_status: "ready", reason? }`. A `void` is queued to release what's left of the hold (if the hold has already gone, the void job fails). The customer gets the usual cancellation email.
An order can be refunded more than once, up to what was captured. Each request adds a history event with `kind` `payment` ("Refund of £5.00 requested: Damaged item"); the payment becomes `partially_refunded` or `refunded` when the job finishes.

**Jobs**: unpaid orders are cancelled after `payment_deadline` with `rejection_reason = "payment_not_completed"` (the customer gets an email saying so). When an order with a card hold is rejected or cancelled by a vendor or an admin, or isn't accepted in time, a `void` job is queued in the same transaction as the status change. Marking an order `ready` queues a `capture` of its total the same way. A worker runs the jobs, retrying after 1, 3 and 5 minutes. If a `capture` gives up (the hold expired or the card was closed, or it ran out of retries), the job is marked `failed`, the payment `capture_failed` and the history gets a `payment` line ("Couldn't take £x from the card. Don't hand the order over."), all in one transaction. The order stays `ready` and can't be handed over until a retry succeeds; the shop can also cancel it (see "After a failed charge" above).

**Local development**: `PAYMENT_PROVIDERS=fake` in `backend/.env`. `make seed` gives every vendor an active `fake` account. The fake payment page lives on the API at `/fake-pay/{ref}` (only routed when `fake` is enabled); Pay and Decline apply their event in the API itself, through the same code the Connect webhook uses.

**Config (backend `.env`)**: `PAYMENT_PROVIDERS` (required, e.g. `fake` or `stripe`), `PAYMENT_WINDOW_MINUTES` (30), `APP_ENV` (required: `development`, `staging` or `production`; production refuses a test platform key). With `stripe` enabled: `STRIPE_SECRET_KEY` (the platform key), `STRIPE_CONNECT_WEBHOOK_SECRET` and `PORTAL_BASE_URL`.

## Proposed (not built yet)

Contracts the frontend needs for the next round of UI work. Nothing below exists in the API yet; the frontend works without them today.

### Product size and weight

Shoppers can't see how much they're buying. Add to every product response (`/v1/store/products`, `/v1/store/products/{id}`, and the vendor and admin product lists):

```json
{
  "unit": "each",          // "each" | "kg"
  "size_label": "500 g",   // free text from the stock system or the vendor; null = none
  "price_per_kg": 1400     // pence; null when not sold by weight or unknown
}
```
- Frontend: shown under the price on the product page and the card ("500 g · £14.00/kg").
- Fits the weighed-items plan: `unit: "kg"` products are charged by ordered weight.

### Vendor dashboard summary

Owners have no overview of the day. One call for the dashboard tiles:

```
GET /v1/vendor/branches/{id}/summary
→ {
    "date": "2026-12-06",        // branch's today
    "orders_today": 12,          // placed today, not cancelled/rejected
    "awaiting_acceptance": 1,    // pending
    "ready_to_collect": 3,       // ready, collection
    "overdue": 2,                // open, fulfilment date before today
    "takings_today": 48250       // pence captured today, minus refunds made today
  }
```
- Same branch access rules as the other branch routes (404 for a branch the user can't see). `takings_today` is `null` for roles without `view_payments`.

### Product availability toggle

Vendors can only look at products. Let owners and managers hide one from the shop without waiting for a sync:

```
PATCH /v1/vendor/branches/{id}/products/{productId}   { "available": false }
→ 200 product (same shape as the list)
```
- Needs `trigger_sync` permission (owner, manager); staff get 403.
- Stored as a vendor override on `branch_products`; a sync must not overwrite it.
