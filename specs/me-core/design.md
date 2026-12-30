Status: REQUIREMENTS SIGNED
Owner: cloistr-address
Tier: none
Signed-requirements: cloistr-orchestrator 2026-12-30 a421b3ce57c1d951564eb7481b9e3b3f6d00c298f15fdaf16729894e489ea1a2
Signed-design:

# Me core: design

The design as built. It names the files each requirement in `requirements.md` lives in.

## Pieces

- **cloistr-me** (Go, `cmd/address`), in namespace `cloistr`, two pods. A release rolls them one at a time (R9.2, see Releases).
  - Routes are in `internal/api/handler.go`.
  - Public: `/.well-known/nostr.json` (`nip05.go`), `/.well-known/lnurlp/*` (`lnurlp.go`), `/api/v1/addresses/check`, `/pricing/tiers` and `/products/storage`.
  - Signed (NIP-98, `internal/auth`): addresses, purchase, credits, transfer and tenants.
  - Internal (bearer secret): `/internal/v1/*`.
  - Admin: `/admin/v1/*`, internal networks only at the edge.
  - Webhook: `/api/v1/webhook/payment`.
- **cloistr-me-ui** (React/Vite), with routes `/`, `/register`, `/lookup`, `/purchase/:name`, `/success/:name`, `/dashboard`. It calls the API on the same origin, and signs in through the shared `@cloistr/ui` login box and the signer.
- **Database**: the shared `cloistr` Postgres. Me's tables are `addresses`, `address_lightning`, `address_relays`, `address_orders` (migration 015), `pubkey_credits` with `credit_history`, `username_tiers`, `nip98_used_events`, and the `me_schema_migrations` record.
- **BTCPay** at pay.coldforge.xyz (2.4.x). Me's key holds `cancreateinvoice` and `canviewinvoices`. Staging has no BTCPay, by ruling.

## Buying a name (R4)

`internal/api/purchase.go:createPurchaseInvoice` runs these steps, each timed (`steptimer.go`, R4.12):
1. Check the name is available for this caller.
2. Price it (`priceNameFor`).
3. If the price after credits is 0, take the credits and register at once (`AtomicRegisterAddress`). The answer has no `invoice_id`, and the page goes straight to success (R4.1).
4. Otherwise, in one short transaction under `pg_advisory_xact_lock` (`storage.OpenOrFindOrder`), use the buyer's open order for the name if it has an invoice awaiting payment (answered by `answerAwaitingInvoice`, R4.4); wait for it if another request is still creating its invoice; or open a new order. Nothing is held across the BTCPay call, so this holds through PgBouncer in transaction pooling too (tested through PgBouncer 1.26).
5. The new order holds the applied credit (full price if the credit was spent meanwhile).
6. Create the BTCPay invoice (`internal/btcpay/client.go:CreateInvoice`). The "payment method unavailable" 400 is retried once, and a timeout never is (R4.10). The budget is 21 s, at 10 s per attempt (R4.11).
7. Record the invoice id on the order.
8. Look up the BOLT11 (`LightningPaymentRequest`, which matches both the 1.x and the 2.x method ids). Without one, answer 503 and return the credit (R4.3).

`cmd/address/main.go` sets the server's write timeout to `btcpay.PurchaseCallBudget` (27 s) plus 2 s, inside the 30 s route.

The page (`src/pages/Purchase.tsx`) polls `/purchase/status/:id` every 3 s. Only the server's status ends an invoice, and a check of an older invoice is ignored (R4.6, R4.7).

## Settling (R5)

Every change to an order locks its row (`internal/storage/orders.go`). An order ends once, as registered or credited.
- **The webhook** (`internal/api/webhook.go`):
  - settled: `SettleAddressOrder`;
  - expired or invalid: `ReturnOrderCredit`, plus `CreditOrderPartPayment` for a part payment;
  - a payment after expiry: credited, or settled if it covers the invoice.
- **The reconcile pass** (`internal/api/reconcile.go`, started from `cmd/address/main.go:reconcileOrders`) does the same from BTCPay's own status. It runs every 5 minutes, over orders 10 minutes to 7 days old, so a lost webhook cannot strand a payer (R5.9).
- **The abandoned-order sweep** (`sweepAbandonedOrders`) returns the credit of orders that never got an invoice (R5.6).

## Sign-up (R2)

The box, account creation and the session cookies all belong to `@cloistr/ui`. Register remembers the name the visitor pressed Get on, and goes on to it once `authState.pubkey` appears (R2.3).

## Rejected

- **Marking an old invoice Invalid on renewal.** It needs `canmodifyinvoices` on Me's key, which is a payment-permission change. Returning the invoice that still awaits payment (R4.4) closes the same hole without it. The ruling of 2026-12-29 took this option.
- **Settling only from the status endpoint the page polls.** That only works while the buyer keeps the page open. The reconcile pass does not depend on the buyer.
- **A testnet BTCPay on staging.** Ruled out: staging stays without a store. Purchases are proven up to the invoice on production with unpaid orders.
- **Retrying a timed-out create.** A request abandoned mid-flight may already have made an invoice, and a retry could mint a second one. Only the 400, which creates nothing, is retried.
- **A separate me-ui spec.** One spec covers both repos, because every requirement crosses them. cloistr-me-ui points here.

## Releases

Set in cloistr-config `base/me` (R9.2). A new pod must serve for 30 s before an old one is stopped, and an old pod keeps serving for 30 s after it is told to stop. The pauses are that long because the router follows pod changes late: 27 s when measured. A pod exits at start unless the database answers, so it cannot become ready without it. Readiness does not keep checking the database: in an outage both pods would leave the router, and people would get its bare 503 instead of Me's (R1.7).

Old and new code overlap for about two minutes, so a migration must keep the previous release working: add first, remove a release later. Settlement is safe across pods because it locks the order's row in the database.

## Connection pooling

Me connects through PgBouncer on 6432. The `cloistr` database is pinned to session pooling in Atlas (`roles/pgbouncer/defaults/main.yml`), and Me depends on that twice:

- **lib/pq's unnamed prepared statements.** Through transaction pooling they fail under concurrent load ("unnamed prepared statement does not exist", "bind message supplies 1 parameters, but prepared statement requires 2"), even with `max_prepared_statements` set, which tracks only named statements. `binary_parameters=yes` avoids this.
- **The migration runner's session lock (R9.1).**

The purchase lock no longer depends on it. Moving `cloistr` to transaction pooling would need `binary_parameters=yes` and a migration runner that connects around PgBouncer.
