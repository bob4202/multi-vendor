# Grocery Shop

Online ordering for a multi-branch grocery shop: one storefront app for every branch (the web address picks the shop), a portal for shop staff and an admin side for running the platform. Products and prices sync from each branch's external inventory system.

| Part | Stack |
|---|---|
| `backend/` | Go, chi, Postgres, sqlc, goose |
| `frontend/` | Next.js 16, shadcn/ui, Tailwind v4 |

## Running locally

Needs Go, Node, Docker and `psql`.

```sh
make setup        # first time: .env files with generated secrets, deps, database, demo data
make dev          # Postgres, API (air live reload) and Next dev server
make dev-tunnel   # same, behind an ngrok tunnel so Stripe webhooks reach the API
make reset        # wipe the local database and reseed fresh demo data (asks first)
make e2e          # browser tests on a throwaway database (stop make dev first)
make help         # all targets: env, migrate, seed, admin, sqlc, typecheck, ...
```

`make setup` creates `backend/.env` and `frontend/.env` from their `.env.example` files. It generates `APP_ENCRYPTION_KEY`, `ADMIN_API_KEY` and the storefront app's key (`STOREFRONT_API_KEY`, copied to the frontend as `STOREFRONT_KEY`). The demo shops are http://localhost:3000 (Stratford), http://ilford.localhost:3000 and http://leeds.localhost:3000, all from the one `npm run dev`. It never overwrites a value you've already set, so it's safe to run again. Use `make env` to do just the `.env` part.

**CI** (GitHub Actions) runs on every pull request: gofmt, generated sqlc code up to date, `go vet`, build, migrations and `go test -race` against Postgres, and the frontend typecheck. `make test` and `make typecheck` run the same tests locally; `make test` builds a fresh `ecommerce_test` database each run, so dev data is never touched.

**Browser tests** (Playwright, `frontend/e2e/`): `make e2e` creates a fresh `ecommerce_e2e` database, seeds it, and starts the API with the fake payment provider plus a production build of the frontend on port 3100, then runs the tests. Your dev database isn't touched. It needs port 8080 free, because the fake payment page is served from there. First time only: `cd frontend && npx playwright install chromium`. Not in CI yet.

**Testing real Stripe payments locally:** set `NGROK_DOMAIN` in `backend/.env` to your free static ngrok domain and add `stripe` to `PAYMENT_PROVIDERS`, then run `make dev-tunnel`. It runs the tunnel so Stripe's Connect webhook can reach you. In the Stripe dashboard, point the Connect webhook at `{your ngrok domain}/v1/webhooks/stripe/connect`. Requests show up at http://127.0.0.1:4040.

`make reset` deletes everything in the local database and seeds it again. It asks you to type the database name (`FORCE=1 make reset` skips that) and refuses any database that isn't on localhost. Restart `make dev` afterwards.

### Demo logins

After seeding, every login uses the password `shop-demo-2026` (or `SEED_VENDOR_PASSWORD` if it was set when seeding).

**Vendor portal** (`/vendor`):

| Login | Role | Sees |
|---|---|---|
| `owner@group.example` | owner | Stratford + Ilford (vendor "Grocery Shop Group") |
| `manager.stratford@group.example` | manager | Stratford |
| `staff.ilford@group.example` | staff | Ilford (orders only, store details read-only) |
| `owner@leeds.example` | owner | Leeds (separate vendor "Grocery Shop Leeds Ltd") |

The seed also prints a one-time invite link for `manager.leeds@leeds.example`, to try the invite flow at `/vendor/invite/<token>`.

**Admin side** (`/admin`): only exists where `ADMIN_PORTAL=enabled` is set in `frontend/.env`. Sign in as `admin@groceryshop.example`. For real admins, run `make admin EMAIL=you@example.com NAME="Your Name"`; there is no sign-up page.

**Emails** go to Mailpit locally: http://localhost:8025.

**Inventory sync** works through providers, like payments: each branch picks its inventory system in the admin side, and `INVENTORY_PROVIDERS` in `backend/.env` decides which ones the server offers. Demo branches use `fake` (no records, so "Sync now" works without a real system). `connect` also needs `INVENTORY_CONNECT_URL`, the API's base URL with `{host}` for each branch. A new system is one new package in `backend/internal/inventory/`.

**Card payments** use the `fake` provider locally (`PAYMENT_PROVIDERS=fake` in `backend/.env`), with its own Pay / Decline page.

## Features

**Storefront** (one app for every branch; the web address picks the shop)
- Home page with the shop's collection and delivery terms up front; About page with hours, contact and delivery areas
- Shop with categories, search, sorting and a featured row; product pages with gallery, quantity picker and related products
- Basket per branch, with suggestions and progress towards the delivery minimum and free delivery; checkout for collection or delivery in a one-hour time slot up to 5 days ahead, prices re-checked by the API
- Customer accounts with email-code sign-in and order history
- Live order page (SSE): accept countdown, collection code, substitution answers, email and Web Push updates
- Card payment on the provider's hosted page; the shop only sees an order once the card is held

**Vendor portal** (`/vendor`)
- Owners, managers and staff with their own logins and roles
- Live order queue with accept countdown, new-order sound and overdue flags; status changes with full history
- Collection hand-over by code, substitutions, automatic no-shows
- Card payment status on each order, refunds (owners and managers), and a block on handing over an order whose card couldn't be charged, with "Try charging again" and "Cancel order" on it
- Store details, opening hours and closures; products with inventory sync status and "Sync now"

**Platform admin** (`/admin`)
- Onboarding wizard: vendor, branch and inventory connection, store details, owner invite, web address, first sync
- Vendors (active / deactivated), branches and people; overview of what needs attention (card payments off, failed syncs, missing setup, stuck invites)
- Every admin action is recorded with who did it

## How it fits together

- Each branch's products sync on a schedule from its inventory system (through an `inventory.Provider`) into `products` (shared catalogue) and `branch_products` (per-branch price and availability). These use our own fields (`shop_price` from the source, `online_price` that we control and customers pay when set, `available`, `sold_by`, our own categories); each connector maps its system's record into them and keeps the original in `raw`. `branch_products.source` says where a product came from: a connector name, or `manual`. Nothing is ever written back.
- One storefront app serves every branch. It sends the address the customer used (`X-Store-Host`) with its one key, and the API picks the branch whose web address (`storefront_url`) has that host. A new shop goes live with data only, no deploy. Only the Next server calls the API, so the key and session tokens never reach the browser.
- Orders wait for the shop to accept them (`ORDER_ACCEPT_TIMEOUT_MINUTES`, default 5), then move through picking and ready to completed. Background jobs handle timeouts, unpaid orders, substitutions and no-shows.
- Emails and push notifications go out from a `notification_outbox` table; payment capture, void and refund calls go through a `payment_jobs` queue. Payment problems (a charge, refund or void that gave up, a Stripe account that disconnected us) and every payment account connected, changed or removed email platform admins and the shop's owners from a `payment_alerts` table.

## Docs

- [`backend/docs/api.md`](backend/docs/api.md): API contracts (storefront, vendor, admin, webhooks)
- [`backend/docs/payments-guide.md`](backend/docs/payments-guide.md): card payments plan and checklist
- [`backend/docs/weighed-items-guide.md`](backend/docs/weighed-items-guide.md): selling by weight (butcher counter): plan and checklist
- [`backend/docs/orders-guide.md`](backend/docs/orders-guide.md): the earlier order build plan

## Roadmap

- **Card payments:** Stripe next (see the payments guide). Done: delivery bookable up to 5 days ahead, retry or cancel a failed charge from the portal, shop owners connect their own Stripe account with Stripe Connect from the vendor portal (Payments page; managers can look), payment problems emailed to admins and owners
- **Weighed items:** products sold per kg and ordered by weight, weighed at the counter, scale receipt photos and a giveaway report for management (see the weighed items guide)
- Vendors marking products as featured
- User management: adding, removing and disabling staff, changing roles; password reset by email
- Support for more inventory systems
- Logging and error tracking (Sentry, plus shipping the API's JSON logs)
- Platform billing: monthly fees and/or a per-order cut, payouts via Stripe Connect
- Product search by PLU or barcode
- Product size and price per kg, vendor dashboard, vendor product availability toggle (contracts under "Proposed" in api.md)
- Privacy policy page (needed before launch), Contact and FAQ
- Fix ESLint (eslint 10 doesn't work with the React plugin in eslint-config-next)

## License

Copyright (c) 2026 Thet Naung Soe. All rights reserved. The code is public for viewing only; see [LICENSE](LICENSE).
