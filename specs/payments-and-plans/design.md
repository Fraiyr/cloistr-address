Status: DESIGN DRAFT
Owner: cloistr-address
Tier: c
Signed-requirements:
Signed-design:

# Payments and plans: design

Draft, written beside the requirements. It is settled only after they are signed.

## The idea in four sentences

An **order** says what somebody wants to buy and at what price. A **provider** turns an order into a place to pay, and can be asked at any time what was really paid. One function compares that answer with what we have given, and corrects the difference, under a lock on the order. Messages from a provider only say "look now".

So a message that is repeated, late, out of order or lost changes nothing in the result (R36 to R38).

## Tables

All new, added by migrations that the running release can live with. `address_orders` and its invoices stay as they are until the last one has ended (R52).

| Table | Holds | Once only through |
|---|---|---|
| `products`, `username_tiers` | new columns: `price_cents`, `by_card`, `coin_discount_pct`. `price_sats` stays beside them until the switch | |
| `pay_orders` | random reference, key, what (plan, name, pack), list price, discount, tax, tax place, credit held, provider and its reference, state, the renewal text agreed to and when | the reference |
| `pay_entries` | money facts, only ever added: payment, refund, reversal, reversal undone; cents, coin amount, rate, time | provider + its id + kind |
| `pay_messages` | each provider message: id, kind, when received, when worked off. No body | provider + message id |
| `plan_periods` | key, product, from, to, the payment behind it, when voided | the payment |
| `plan_renewals` | key, provider and its reference, state: on, stopping, stopped, failing since | one "on" for each key |
| `plan_names` | which paid year gave which free name | the period |
| `notices` | kind, key, due, sent, read | kind + key + the date it is about |

`addresses` gets `no_transfer_until` (R29).

**The end of a plan is worked out, never stored by hand**: the latest end of the periods that are not voided. A reversal voids its period; a reversal decided for us adds a period with the days that were left (R26, R27).

**Storage.** One row in `quota_grants` for each holder, source `subscription`, reference `plan:<key>`, 50 GB, ending with the plan (14 days later while a card fails, R17). `effective_quota()` takes a `subscription` row as the floor, not as an extra, so that Plus is 50 GB in all and packs come on top (R13).

## The seam

```go
type Provider interface {
    Name() string
    Open(ctx, Order) (Checkout, error)          // where to pay; safe to repeat for one order
    Look(ctx, ref string) (Truth, error)        // what was paid, returned, reversed; does it renew
    StopRenewal(ctx, ref string) error
    ResumeRenewal(ctx, ref string) error        // only until the period's end
    Refund(ctx, paymentRef string, cents int64) (Entry, error) // ErrByHand for coins
    Hint(header http.Header, body []byte) (Hint, error)        // checks the signature, returns only a reference
}
```

`Apply(order, truth)` is the only code that gives or takes anything. `Look` failing leaves everything as it is: a paid plan goes on (Risks).

- **BTCPay** (Bitcoin; Monero in step 3): invoices in USD, so that the server works the coins out (R3); 15 minutes; 1% tolerance. Monero is one more payment method on the same provider, not a provider of its own.
- **Stripe**: a Checkout session with Managed Payments, in the browser on Stripe's page, so no card data and no Stripe script on ours. Our random reference is the only thing of ours in it (R39). Tax on top. Renewal reminder set to 30 days.

## What runs by the clock

| Every | What |
|---|---|
| 5 minutes | open orders: `Look`, `Apply` |
| hour | renewals due, failing or stopping; notices due |
| day | all running renewals; reversals and refunds of the last 30 days, by the provider's own list |

Two pods run it; a database lock lets one work.

## For other services

`POST /internal/v1/plans/check` with `{"pubkeys": [...]}`, up to 500, and the internal secret as today. Form agreed with cloistr-relay:

```
{"as_of": <unix>, "plans": {"<pubkey>": {"plan": "plus"|"free", "paid_until": <unix>|null, "history_kept_until": <unix>|"never_had"}}}
```

Every key asked for is in the answer. If Me cannot say, it answers 503 and no list (R41).

**Over the limit** (R45): a table `quota_over` with key, `over_since`, `mail_refused_from`. It is written where usage is written (`recordQuotaUsage`), where a grant is given (`Apply`, in the same transaction), and by the hourly pass for plans that ran out. Mail reads it with its own database role; a missing row means "accept".

- **The date follows the first notice.** Mail reports when it really wrote the first one (`POST /internal/v1/quotas/noticed`, repeatable, the first report counts). `mail_refused_from` is 30 days after that, and empty until then, so nobody is refused who was not told. Whoever pays or gets under the limit loses the row, and with it the report: the next time starts afresh.
- **One letter, not two.** Mail writes the storage notices into the inbox itself. Me shows them on its pages and sends them only by another way the buyer gave. A fourth notice, one day before, comes on top of the three of R45a.
- Mail's side: `specs/mail-storage-limit/design.md` (cloistr-mail's draft).

## Switches

`dollar prices`, `Plus`, `cards`, `Monero`, `registered for sales tax`: each off by default, in the configuration. Plus for coins needs the last one (R11). Turning one off stops new sales only (R35).

## Pages (cloistr-me-ui)

`/plan` (R46, with Cancel), `/receipts` (R47), `/buy/...` in place of `/purchase/:name`, whose old links go on working. Amounts come from the server as cents and as finished text for coins.

## Order of work

Before the signature, unseen (R53):
1. Settlement refuses to read an amount that is not in sats as sats. Without this, the first dollar invoice would credit 10 sats for 10 dollars.
2. `price_cents` beside `price_sats`, read by nothing.
3. BTCPay behind the seam, with today's behaviour and today's tests.

Then step 1 (orders, periods, pages, `/internal/v1/plans`), step 2, step 3, as in the requirements.

## The payment server for tests

- **In the test job:** a throwaway BTCPay on a private chain (regtest), started by the job and gone with it: BTCPay, its database, NBXplorer, one Bitcoin node, and two Lightning nodes with a channel, one to be paid and one that pays. The earlier ruling that staging has none stays. Monero's test network joins it in step 3.
- **On staging, for the walk before step 1 goes live** (to be asked of aegis when step 1 is nearly built): the same set as one small deployment, reachable only from Me on staging and from its browser page; storage of a few GB that may be lost; a store with its own API key and webhook secret, never production's; and a way for us to mine a block and to pay an invoice. To be measured first: memory, and the load on the disk.

## To be found out before the design is signed

- Credit against a dollar price needs the rate before the invoice exists. May our BTCPay key read the store's rates?
- How Monero confirmations are set in the plugin (R33 says ten), and that a 1% tolerance works for it.
- How Me sends a letter to a Cloistr address, and learns that it did not arrive (R48).
- Whether the platform's old tables `subscriptions`, `payments` and `payment_items` are used by anybody. They count in sats; the plan is to leave them alone.
- How long Stripe keeps its list of events, which sets how long we may be away.
