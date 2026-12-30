Status: REQUIREMENTS SIGNED
Owner: cloistr-address
Tier: none
Signed-requirements: cloistr-orchestrator 2026-12-30 100fa7bdd326b903dede995300aa1973b7f7d114ce7afe89ca56871a130c2524
Signed-design:

# Me core: identity addresses (cloistr-me + cloistr-me-ui)

Baseline spec for card #618 (operator order 2026-12-29). It covers what Me does today and what has been asked for. One exception: the BTCPay reconcile loop (R5.9) changes how a payment is recognised, so it was put to the operator, who approved it on 2026-12-29. It is in tier none here because that approval is already given.

The other spec in this repo, `specs/fleet-storage-tenants/`, covers storage tenants. It is referenced, not repeated here (R9.4).

## Problem

Me sells `name@cloistr.xyz` addresses. Each address gives NIP-05 verification and a Lightning Address, and the web app at me.cloistr.xyz is where people buy and manage them. It had no spec. The live walk on 2026-12-29 found:
- every newcomer's free claim hung forever;
- a paid checkout went blank;
- Lightning settings could not be saved (an edge block, since lifted);
- a paid order whose webhook was lost could never be recovered;
- the page called brand-new users "back", lost their chosen name at sign-in, and ran off the screen at phone width.

## Scope

In scope:
- The public identity endpoints, choosing and buying a name, the dashboard (Lightning, relays, credits, transfer, storage top-ups), lookup, settlement with BTCPay, and the migration runner.
- Usability at 390 px and at 1400 px.

Out of scope:
- Hosted Lightning (stays a stub by ruling).
- Credit withdrawals (refused by design until a payout exists).
- The admin console UI.
- Email itself (cloistr-mail).
- The shared header and its notification bell (cloistr-common).

## How to read the lines

- Each line is one requirement, written in the WHEN/SHALL form.
- `Test:` names the test that checks it, using `me:` for cloistr-me and `ui:` for cloistr-me-ui. `GAP` means nothing checks it yet.
- `Live:` is what the walk on production saw on 2026-12-29 (two throwaway accounts made through the product's own sign-up, no money spent): PASS, FAIL or NOT CHECKED, with what was seen. A FAIL names the MR that fixes it; it counts as fixed only once that MR is live and re-checked.

## R1. Identity endpoints (public)

| # | Requirement | Test | Live |
|---|---|---|---|
| R1.1 | WHEN `GET /.well-known/nostr.json?name=X` names an active address THE SYSTEM SHALL return its pubkey and relays (the default relays if none are set), on me.cloistr.xyz and cloistr.xyz | `me:internal/api/core_gaps_test.go:TestNIP05_AnswersWithTheKeyAndRelays` | PASS: both hosts answered with the key and `wss://relay.cloistr.xyz` |
| R1.2 | WHEN the name is unknown or empty THE SYSTEM SHALL return `{"names":{}}` | `me:internal/api/core_gaps_test.go:TestNIP05_UnknownOrEmptyNameGivesNoNames` | PASS |
| R1.3 | WHEN nostr.json is asked for any active address a person owns or bought THE SYSTEM SHALL answer with their key, whether or not it is their main one; `nip05_active` only marks the main address, for display and defaults. WHEN an address is revoked (inactive) THE SYSTEM SHALL NOT answer for it. (Ruling 2026-12-29: a paid-for name that stops verifying is a broken product.) | `me:internal/api/nip05_every_address_test.go:TestNIP05_EveryActiveAddressOfABuyerAnswers`, `TestNIP05_ARevokedAddressDoesNotAnswer` | PASS in code: the second address (flag off) answers; a revoked one does not. Addresses never expire (`expires_at` is never written), so no expired case exists. |
| R1.4 | WHEN `GET /.well-known/lnurlp/X` names an address with Lightning on THE SYSTEM SHALL return a payRequest; when Lightning is off or the name is unknown, a status ERROR in words | `me:internal/api/core_gaps_test.go:TestLNURLP_PayRequestWhenOnAndWordsWhenNot` | PASS: "not configured", then a payRequest once proxy was saved |
| R1.5 | WHEN the LNURL callback is asked for an amount in range THE SYSTEM SHALL return an invoice through proxy or NWC; hosted SHALL answer "coming soon" | GAP (the NWC client only: `me:internal/nwc/client_test.go`) | NOT CHECKED: no payment was sent |
| R1.6 | WHEN a transfer moves an address THE SYSTEM SHALL answer nostr.json with the new owner's key at once | `me:internal/api/transfer_wallet_test.go:TestTransfer_DropsThePreviousOwnersSettings` | PASS |
| R1.7 | WHEN the database fails while nostr.json looks up a name THE SYSTEM SHALL answer 503 with `Retry-After` and `Cache-Control: no-store`, and never as if the name were unknown; Lookup SHALL show a provider that answers 5xx as not reached (ruling 2026-12-29) | `me:internal/api/nip05_unavailable_test.go:*`; `ui:src/pages/Lookup.test.tsx:counts a provider that answers "unavailable" as not reached...` | NOT CHECKED: a database failure is not forced on production |

## R2. Sign-up and sign-in

| # | Requirement | Test | Live |
|---|---|---|---|
| R2.1 | WHEN a signed-out visitor presses Get on an available name THE SYSTEM SHALL open the sign-in box: "Sign in with Cloistr", "New here? Create an account", other methods, and a link for people without a Nostr identity | GAP (the box is @cloistr/ui) | PASS at 390 px and at 1400 px |
| R2.2 | WHEN a newcomer creates an account in the box THE SYSTEM SHALL sign them in with a new signer key | GAP | PASS, in about 8 s |
| R2.3 | WHEN a newcomer signs in after pressing Get THE SYSTEM SHALL go on to that name's purchase without a second press | `ui:src/pages/Register.test.tsx:goes on to the chosen name once the newcomer has signed in` | PASS 2026-12-29: a new account went on to its chosen name without a second press (me-ui !131) |
| R2.4 | WHEN a visitor is signed in THE SYSTEM SHALL NOT greet them as returning | `ui:src/pages/Register.test.tsx:does not greet a signed-in visitor as returning` | FAIL: a brand-new account was shown "Welcome back!" (fix: me-ui newcomer MR) |
| R2.5 | WHEN the dashboard or purchase page is opened signed out THE SYSTEM SHALL ask the visitor to sign in, in words | `ui:src/pages/PageStates.test.tsx:signed out (R2.5)` | PASS |
| R2.6 | WHEN a request carries NIP-98 THE SYSTEM SHALL refuse a missing, malformed, stale, wrong-URL or wrong-method header with 401; bind the body by its payload tag; and accept each signed event once | `me:internal/auth/nip98_test.go:TestValidateRequest_*`; `me:internal/api/nip98_once_test.go:*`; `me:internal/api/user_payload_test.go:*` | PASS: an unsigned PUT got 401 |
| R2.7 | WHEN a signed-in pubkey first uses Me THE SYSTEM SHALL give it an automatic address that does not use up the free name | `me:internal/storage/postgres_identity_test.go:TestIdentityEnsureAutoAddress` | PASS: the automatic name appeared after the chosen one was transferred away |

## R3. Choosing a name and its price

| # | Requirement | Test | Live |
|---|---|---|---|
| R3.1 | WHEN a typed name has a disallowed character or is shorter than 2 THE SYSTEM SHALL say why, in words, without asking the server | `ui:src/components/UsernameInput.test.tsx:*`; `ui:src/lib/validators.test.ts:*` | PASS |
| R3.2 | WHEN a valid name is typed THE SYSTEM SHALL show "Checking availability...", then "Available!" with its price and tier, or the server's reason | `ui:src/components/UsernameInput.test.tsx:*`; `me:internal/api/availability_reason_test.go:*` | PASS: "Free (Standard)"; for a second name, "1k sats (Standard)" |
| R3.3 | WHEN a caller has no real name yet THE SYSTEM SHALL price a 6+ character name at 0 and later ones at 1,000 sats; 2, 3 and 4-5 character names at 50,000, 10,000 and 5,000 | `me:internal/api/nameprice_test.go:TestPriceNameFor_*`; `me:internal/api/availability_price_test.go:*` | PASS: the API and the pricing grid agree |
| R3.4 | WHEN the price lookup fails THE SYSTEM SHALL answer 500 and never price 0 | `me:internal/api/availability_price_test.go:TestCheckUsernameAvailability_PriceLookupFailureIsNotFree` | NOT CHECKED |
| R3.5 | WHEN a name is reserved for a pubkey THE SYSTEM SHALL offer it only to that pubkey | `me:internal/api/availability_owner_test.go:*`; `me:internal/storage/reserved_for_owner_test.go:*` | NOT CHECKED |
| R3.6 | THE SYSTEM SHALL describe the address by what it does for a person, not by protocol names | `ui:src/pages/Register.test.tsx:says what the address does for a person, not the protocol names` | FAIL: "NIP-05 Verification" and "Lightning Address" (from cloistr-tooling's walk; fix: me-ui newcomer MR) |
| R3.7 | THE SYSTEM SHALL say "one-time payment, no renewals" only while nothing sold as an address expires | GAP | PASS: nothing expires or renews an address (`expires_at` is never written). Top-ups last 30 days and say so. The wording is kept by ruling. |

## R4. Buying a name

| # | Requirement | Test | Live |
|---|---|---|---|
| R4.1 | WHEN a free name, or one paid in full from credits, is claimed THE SYSTEM SHALL register it at once, and the page SHALL go to the success page | `ui:src/pages/Purchase.test.tsx:takes a free claim straight to the success page...` (and the credits case) | PASS 2026-12-29: a new account's free claim reached the success page |
| R4.2 | WHEN a paid name is bought THE SYSTEM SHALL answer with a Lightning payment request, shown as a QR code, a wallet link and copyable text, with a countdown | `me:internal/api/invoice_settlement_test.go:TestInvoice_AnswersWithThePaymentRequest` | PASS 2026-12-29: QR code, wallet link, copyable text and countdown shown. Not paid. |
| R4.3 | WHEN the invoice has no payment request, or its lookup fails THE SYSTEM SHALL answer 503 "Lightning is temporarily unavailable" and return the held credit, and the page SHALL say so with Try again | `me:internal/api/invoice_settlement_test.go:TestInvoice_WithoutAPaymentRequestIs503AndReturnsTheCredit`; `ui:src/pages/Purchase.test.tsx:says Lightning is unavailable...` | NOT CHECKED after the fixes |
| R4.4 | WHEN the same buyer asks again for a name whose invoice awaits payment THE SYSTEM SHALL return that invoice (with the credit it holds), not mint a second, and SHALL make one invoice for simultaneous first requests; if it is paid and being confirmed, 409; if BTCPay answers but that invoice has no Lightning payment request, its credit goes back and a new order opens. A Lightning address given on the repeat is not applied: the awaiting invoice keeps the one given with it. | `me:internal/api/invoice_reuse_test.go:*`; `me:internal/api/invoice_reuse_mustfix_test.go:*` | PASS 2026-12-29 for a repeat press: the second showed an invoice older than the press itself, so it was the first one. The other cases NOT CHECKED live. |
| R4.5 | WHILE an invoice is being created THE SYSTEM SHALL say "Creating your invoice…" and ignore further presses | `ui:src/pages/Purchase.test.tsx:says the invoice is being made...` | PASS 2026-12-29: shown for over 12 s on the first press |
| R4.6 | WHEN the countdown ends THE SYSTEM SHALL only say it is checking, and SHALL offer "Get a new invoice" only after the server reports the invoice expired | `ui:src/pages/Purchase.test.tsx:does not offer a new invoice off the page clock alone...` | FAIL in the code: it said "Click Pay Now" with no button shown (me-ui !125) |
| R4.7 | WHEN a status check of an earlier invoice answers after a renewal THE SYSTEM SHALL ignore it | `ui:src/pages/Purchase.test.tsx:ignores a check of the old invoice...` | NOT CHECKED (me-ui !125) |
| R4.8 | WHEN the name went to someone else first THE SYSTEM SHALL say what was paid became credit | `ui:src/pages/Purchase.test.tsx:says the name went to someone else...`; `me:internal/api/invoice_settlement_test.go:TestInvoice_NameTakenReturnsPaymentAndCreditOnce` | NOT CHECKED |
| R4.9 | THE SYSTEM SHALL show the tier and the payment status in words, not ids | `ui:src/pages/Purchase.test.tsx:shows the tier and the payment status in words...` | FAIL: "standard" and "Status: pending" (me-ui !125) |
| R4.10 | WHEN BTCPay answers "payment method unavailable" THE SYSTEM SHALL retry the create once (that 400 creates nothing), and SHALL never retry a timeout | `me:internal/btcpay/budget_test.go:TestBudget_RetriesTheUnavailable400ExactlyOnce`; `me:internal/btcpay/client_test.go:TestCreateInvoice_HangIsBoundedAndNotRetried` | NOT CHECKED (!74) |
| R4.11 | THE SYSTEM SHALL give the create, retry included, room for the measured 14.3 s, and keep the whole purchase inside the 30 s route | `me:internal/btcpay/budget_test.go:TestBudget_FitsTheMeasuredSlowPurchase` | FAIL: 4 of 20 orders took 10-13 s against 15 s, and the server write timeout was 15 s (!74) |
| R4.12 | THE SYSTEM SHALL log each purchase step's time | `me:internal/api/purchase_timing_test.go:*` | PASS in code (!70 live; !73 for the failed-lookup log line); no production purchase since |

## R5. Settlement with BTCPay

| # | Requirement | Test | Live |
|---|---|---|---|
| R5.1 | WHEN a webhook's signature is invalid THE SYSTEM SHALL answer 401 | `me:internal/api/core_gaps_test.go:TestWebhook_BadSignatureIsRefused` | NOT CHECKED |
| R5.2 | WHEN an address invoice settles THE SYSTEM SHALL register the name exactly once, however often or concurrently it is delivered | `me:internal/api/invoice_settlement_test.go:TestInvoice_SettledGivesTheNameOnce`, `TestInvoice_ConcurrentDeliveries` | NOT CHECKED: no payment sent |
| R5.3 | WHEN the name was taken first THE SYSTEM SHALL credit the paid sats and the held credit, once per invoice | `me:internal/api/invoice_settlement_test.go:TestInvoice_NameTakenReturnsPaymentAndCreditOnce`; `me:internal/api/webhook_credit_test.go:*` | NOT CHECKED |
| R5.4 | WHEN an invoice expires or is invalid THE SYSTEM SHALL return the held credit once, and credit any part payment | `me:internal/api/invoice_settlement_test.go:TestInvoice_UnpaidReturnsTheCreditOnce`, `TestInvoice_PartPaymentIsCreditedOnExpiry` | PASS by count: the day's 22 orders all expired unpaid |
| R5.5 | WHEN a part payment's credit is spent and the invoice is then paid in full THE SYSTEM SHALL return the held credit (the audit case: 250, not 150) | `me:internal/storage/orders_test.go:TestSettleAddressOrder_SpentPartPaymentReturnsTheHeldCredit` | NOT CHECKED |
| R5.6 | WHEN an order took credit but never got an invoice THE SYSTEM SHALL return the credit after 75 minutes, one failing order not blocking the rest | `me:internal/storage/orders_test.go:TestReturnAbandonedOrderCredits*` | NOT CHECKED |
| R5.7 | WHEN invoice creation fails THE SYSTEM SHALL return the held credit | `me:internal/api/invoice_settlement_test.go:TestInvoice_NotCreatedReturnsTheCreditOnce` | NOT CHECKED |
| R5.8 | WHEN a storage top-up invoice settles THE SYSTEM SHALL grant its quota once, for 30 days | `me:internal/api/invoice_settlement_test.go:TestTopUp_SettledInvoiceGrantsOnce`; `me:internal/api/settlement_test.go:*` | NOT CHECKED |
| R5.9 | EVERY 5 minutes THE SYSTEM SHALL ask BTCPay about open orders 10 minutes to 7 days old and end the ones BTCPay has ended: settle paid ones through the webhook's once-only path (a race between the two settles once), credit expired part payments without registering them, and log counts only | `me:internal/api/reconcile_test.go:TestReconcile_*` (7) | NOT CHECKED (!72). Before it, a lost webhook left a payer with no name and no credit, for good. |

## R6. Dashboard

| # | Requirement | Test | Live |
|---|---|---|---|
| R6.1 | THE SYSTEM SHALL show "Loading...", then the address; with no address, "No Address Found" and a way to get one; on failure, the error and Retry | `ui:src/pages/PageStates.test.tsx:the dashboard, signed in (R6.1)` | PASS for loading and a loaded address. The other states were NOT CHECKED live. |
| R6.2 | WHEN the credits request fails THE SYSTEM SHALL still show the address and settings | `ui:src/pages/Dashboard.test.tsx:still shows the address and settings...` | NOT CHECKED live |
| R6.3 | THE SYSTEM SHALL show the linked key as an npub, not truncated hex | `ui:src/pages/Dashboard.test.tsx:shows the linked key as an npub` | PASS 2026-12-30 |
| R6.4 | WHEN "No Address Found" offers to get one THE SYSTEM SHALL link to /register | `ui:src/pages/Dashboard.test.tsx:sends someone with no address to the sign-up page` | NOT CHECKED live |
| R6.5 | WHEN an error reaches the screen THE SYSTEM SHALL say it in words, never "API error: 403" or a raw server string | GAP | FAIL: "API error: 403" was shown |
| R6.6 | WHEN a person owns more than one active address THE SYSTEM SHALL list every one on the dashboard, with the main one (`nip05_active`) marked. Paying for a second name and not finding it anywhere is a defect (ruling 2026-12-29). | `ui:src/pages/Dashboard.test.tsx:lists every address the person owns...` | PASS 2026-12-30: an account with two addresses saw both, the main one marked |

## R7. Lightning, relays, credits, storage

| # | Requirement | Test | Live |
|---|---|---|---|
| R7.1 | WHEN a user saves proxy, NWC or disabled THE SYSTEM SHALL change only the caller's own primary address, and the change SHALL survive a reload | `me:internal/api/transfer_wallet_test.go:TestTransfer_PreviousOwnerCannotPutTheirWalletBack`; `ui:src/components/LightningConfig.test.tsx:*` | FAIL, then PASS after the edge block was lifted at 13:23 UTC: the change saved, survived a reload, was served publicly and was restored; another owner's address was untouched |
| R7.2 | WHEN an NWC string is entered THE SYSTEM SHALL hide it, never prefill it, and encrypt it at rest | `ui:src/components/LightningConfig.test.tsx:hides the connection string...`; `me:internal/crypto/*` | NOT CHECKED |
| R7.3 | WHEN there are no relay hints THE SYSTEM SHALL say so | `ui:src/components/RelayHints.test.tsx:*` | PASS |
| R7.4 | THE SYSTEM SHALL say withdrawals are not available yet, rather than offering one the server always refuses | `me:internal/api/transfer_wallet_test.go:TestWithdraw_IsRefusedAndTakesNothing` (server) | PASS 2026-12-30: the card says "Withdrawals are not available yet." |
| R7.5 | WHEN storage top-ups are listed, bought, paid or expired THE SYSTEM SHALL show the catalog price, the checkout and the result in words; empty and failed look different | `ui:src/components/StorageTopups.test.tsx:*`; `me:internal/api/product_status_test.go:*` | PASS for the list (500, 2,250 and 4,000 sats). Buy was NOT CHECKED. |

## R8. Transfer

| # | Requirement | Test | Live |
|---|---|---|---|
| R8.1 | THE SYSTEM SHALL accept an npub or hex key, and refuse an nsec, a non-hex key or the caller's own key, in words | `ui:src/components/AddressTransfer.test.tsx:*`; `me:internal/api/transfer_pubkey_test.go:*` | PASS for an npub. The refusals were NOT CHECKED live. |
| R8.2 | THE SYSTEM SHALL require the name typed exactly before transferring | `ui:src/components/AddressTransfer.test.tsx:does not transfer until the name is typed exactly` | PASS |
| R8.3 | WHEN a transfer succeeds THE SYSTEM SHALL move the address, drop its Lightning and relay settings, refuse the old owner (409), and tell the user it is done | `me:internal/api/transfer_wallet_test.go:*`; `ui:src/components/AddressTransfer.test.tsx:says the transfer happened and to whom...` | PASS 2026-12-30: "... now belongs to npub1..." stayed on screen, with and without another address left |
| R8.4 | WHEN an address moved less than 7 days ago THE SYSTEM SHALL answer 425 with the date it can move again | `me:internal/api/core_gaps_test.go:TestTransfer_WaitsSevenDaysAfterTheLastOne` | PASS 2026-12-30: a name moved minutes earlier got 425 and the page said "You can transfer this address again after 2027-01-06." Before cloistr-me !80 the wait was never enforced. |

## R9. Operations

| # | Requirement | Test | Live |
|---|---|---|---|
| R9.1 | WHEN a pod starts THE SYSTEM SHALL apply only new migrations, one starter at a time; refuse a changed or stray file; survive the 300 s idle-session timeout; and give up on the lock after 15 min. "One starter at a time" relies on a session lock, which holds only where the database connection keeps one server session: Me reaches Postgres through PgBouncer (port 6432), and Atlas pins the `cloistr` database to session pooling. | `me:internal/migrate/migrate_test.go:*` | PASS on Postgres and under session pooling. Through a test PgBouncer in TRANSACTION pooling the lock does NOT hold: two starters raced (`TestRun_ConcurrentStartersApplyEachFileOnce` failed) and a held lock did not make a starter wait. Production is safe only while `cloistr` stays in session mode (the live mode could not be read from this machine; Atlas `roles/pgbouncer/defaults/main.yml` sets it). |
| R9.2 | WHEN a release rolls THE SYSTEM SHALL keep a ready pod serving throughout; migrations SHALL work with the previous release, and a release whose migration cannot SHALL say so and roll with Recreate once. WHILE two pods serve side by side THE SYSTEM SHALL settle one paid invoice once, whichever pods its webhook and the reconcile pass reach. (Ruling 2026-12-30.) | cloistr-config `tests/test_me_rollout.py`; `me:internal/api/two_pods_test.go:TestTwoPods_*` | PASS on staging 2026-12-30: 0 of 4,294 lookups failed through two restarts; before, 482 of 1,034 failed over 60 s. Production NOT CHECKED until its MR is live. |
| R9.3 | THE SYSTEM SHALL serve `/metrics` only inside the cluster | edge rule `cloistr_edge_internal_paths` | NOT CHECKED |
| R9.4 | Storage tenants: see `specs/fleet-storage-tenants/` | there | — |

## R10. Usability

| # | Requirement | Test | Live |
|---|---|---|---|
| R10.1 | AT 390 px THE SYSTEM SHALL fit every page without sideways scrolling | GAP (needs a browser) | PASS for /, /register, /lookup, /purchase, /success and 404. FAIL 2026-12-30 for the signed-in dashboard: the full npub made it about 580 px wide. With the fix laid over the live page it fits, transfer screens included; re-check once deployed. |
| R10.2 | AT 1400 px THE SYSTEM SHALL lay out pricing and features in rows with nothing overlapping | GAP | PASS |
| R10.3 | WHEN a list loads, is empty, or could not be reached THE SYSTEM SHALL show three different things | `ui:src/pages/Lookup.test.tsx:*`; `ui:src/components/StorageTopups.test.tsx` | PASS 2026-12-30 for Lookup: with two providers blocked it named them as not reached. For Pricing, loading and failed look the same by design. |
| R10.4 | THE SYSTEM SHALL show errors in plain words, saying what happened and what to do | per screen | See R4.9 and R6.5 |

## Non-goals

- Changing "Yours forever, no renewals" (ruled 2026-12-29: true for addresses).
- Pointing staging at a BTCPay store (ruled 2026-12-29).
- Giving Me's BTCPay key `canmodifyinvoices` (R4.4 makes it unnecessary).
