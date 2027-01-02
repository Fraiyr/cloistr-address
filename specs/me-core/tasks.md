Status: REQUIREMENTS SIGNED
Owner: cloistr-address
Tier: none
Signed-requirements: cloistr-orchestrator 2026-12-31 a473343682c7ef9b3a98ddb071a4d25c786ce4b42e20c6b7f91dc6b544ac0269
Signed-design:

# Me core: tasks

Rule: an item is checked ONLY with an `Evidence:` line naming what was run and what came back. An item left unchecked carries a `Blocked:` line.

An item is done only when it is live and re-checked on the live site (card #618).

## Fixes in flight (worst for users first)

- [ ] R4.1, R4.3, R4.5-R4.9: purchase page (me-ui !125). Live; R4.1 and R4.5 passed the live walk of 2026-12-29.
  Blocked: R4.3 and R4.6-R4.9 need an outage, an expiry or a lost race, so they are not forced on production.
- [x] R4.2: a priced name up to its invoice (cloistr-me !69).
  Evidence: live 2026-12-31, a 5,000-sat name, not paid: QR code, "Open in Wallet", "Copy Invoice" and "Expires in 59:51".
- [ ] R4.3: no payment request answers 503 and gives the credit back (cloistr-me !69). Live.
  Blocked: needs BTCPay to fail, so it is not forced on production; tests only.
- [x] R4.4: repeat purchase returns the awaiting invoice (cloistr-me !71).
  Evidence: live 2026-12-29, 1,000-sat name, not paid: 12 s after the second press the page showed "Expires in 59:36" of 60:00, so the invoice was older than that press.
- [ ] R5.9: BTCPay reconcile loop (cloistr-me !72). Live and running: a pass of 2026-12-31 05:05 UTC looked up 22 open orders, 2 timed out at BTCPay and were left for the next pass. No order held credit.
  Blocked: that it settles a paid order whose webhook was lost has not been seen live; no payment is sent.
- [x] R4.12: each purchase step's time is logged (cloistr-me !73).
  Evidence: live 2026-12-31 05:08 UTC: order 3,518 ms, create 7,614 ms, record 617 ms, payment methods 838 ms, total 12,597 ms. The failed-lookup line itself is covered by tests only.
- [ ] R4.10, R4.11: retry once, budgets (cloistr-me !74). Live. R4.11: a purchase of 12.6 s ended inside the 30 s route on 2026-12-31; before !74 the limit was 15 s.
  Blocked: R4.10 needs BTCPay to answer "unavailable", tests only; the orchestrator's 20-order rerun.
- [x] R2.3, R2.4, R3.6, R8.3: newcomer and transfer (me-ui !126, live in !131).
  Evidence: R2.3 and R8.3 passed the live walk. Live 2026-12-31, signed in on /register: "You are signed in.", and neither "Welcome back" nor "NIP-05" nor "Lightning Address" on the page.
- [x] R10.1, dashboard and transfer: the full npub made them about 580 px wide on a phone (me-ui !133).
  Evidence: live 2026-12-30, signed in at 390 px: 0 px over on the dashboard, the confirmation and the result.
- [x] R10.1, purchase and success: a long name made them up to 248 px too wide; found by the new CI check `scripts/phone-width-check.cjs`, which measures every page in a real browser (me-ui !134).
  Evidence: live 2026-12-30 with a 23-character name at 390 px: 0 px over on both.
- [x] Someone signs out, or another person signs in, while a page is open: nothing of the first person stays, least of all an invoice the next one could pay (me-ui !137, live).
  Evidence: `src/pages/SignedOutElsewhere.test.tsx`, 7 pass, 5 of them failed before. Live 2026-12-31: a signer link signs in and survives a reload; a sign-out in Me closed an open Vault in 1.5 s without a reload. The invoice itself is covered by tests only.
- [x] A `word-word-1234` name is refused as kept for automatic names, not as badly formed (cloistr-me !85, live).
  Evidence: live 2026-12-31: "Names like word-word-1234 are given out automatically and can't be chosen. Please pick another."
- [x] Limits for Lightning forwarding and wallet connections (cloistr-me !85, cloistr-config !251, live).
  Evidence: live 2026-12-31, a test account forwarding to a public name for 127.0.0.1 and to me.cloistr.xyz: both "Failed to reach payment provider", the log names the rule. Not tried live: a real invoice, the limits on how many at once, a wallet.

## Gaps not yet started

- [ ] R6.2-R6.5, R7.4, R10.4: dashboard states (me-ui !127, live in !131). R6.3, R7.4 and R6.5 passed live: a forced 403 read "That was refused. If it keeps happening, sign out and sign in again."
  Blocked: two raw texts were left, a dropped connection and a server fault (me-ui !134, live; not forced there). R6.2 and R6.4 are covered by tests only.
- [x] R10.3: Lookup names the providers it could not reach (me-ui !128, live in !131).
  Evidence: live 2026-12-30, Primal and Snort blocked in the browser: "Could not reach: Primal, Nostr.band, Snort."
- [x] R1.3: rewritten per the ruling of 2026-12-29; every active address answers.
  Evidence: `go test -run TestNIP05_ ./internal/api/` PASS for both tests (branch test/nip05-every-active-address); the log showed the second address with nip05_active false.
- [x] Test gaps, server: R1.1, R1.2, R1.4, R5.1.
  Evidence: `go test ./internal/api/` PASS for the four tests in `internal/api/core_gaps_test.go`; the live walk had passed R1.1, R1.2 and R1.4.
- [x] R8.4: the 7-day transfer wait was never enforced (cloistr-me !80).
  Evidence: live 2026-12-30: 425 with `cooldown_ends` 7 days ahead for a name moved minutes earlier. Only one address had ever been transferred before that, a test name, so nobody was caught by it.
- [x] Test gaps, ui: R2.5, R6.1 (page tests).
  Evidence: `src/pages/PageStates.test.tsx`, 5 pass (me-ui !133).
- [ ] R1.7: nostr.json answers 503 when the database fails (cloistr-me !81, merged); Lookup counts a 5xx as not reached (me-ui !133, live). Signed 2026-12-30.
  Blocked: a live database failure is not forced; tests only. Both failed first.

- [x] R6.6: the dashboard lists every address, with the main one marked (me-ui !130, live in !131).
  Evidence: live 2026-12-30: an account owning two names saw both, "Main" on the first.

- [x] R9.1 under transaction pooling: ruled by cloistr-orchestrator 2026-12-29. Session pooling is a written requirement for the `cloistr` database; the runner keeps connecting through PgBouncer. The design note on what a move would need stays.
  Evidence: ruling on cloistr-group-wrap, 2026-12-29.
- [x] Safeguard: the migration runner refuses to migrate when its lock is not held by one server session (cloistr-me !78).
  Evidence: live since 2026-12-29 in !79; through a transaction-pooling PgBouncer it refused in 5 of 5 runs.

- [x] R9.2: releases without a gap (cloistr-config !231 staging, !232 production).
  Evidence: staging: 0 of 4,294 lookups failed through two restarts. Production, release of cloistr-me !83, 2026-12-30 19:11:55 to 19:16:28 UTC: 0 of 3,004 requests failed.

## Cleanup

- [ ] Revoke the walk's test names `walk81800e`, `sandy-falcon-8239`, `walk34daa4` and `fuzzy-aspen-6871`. No live account holds them.
  Blocked: needs a platform admin; cloistr-orchestrator collects it for the operator.
- [x] Delete throwaway signer account 2.
  Evidence: `throwaway-account.py delete` printed "deleted throwaway-7c9d01c5".
- [x] Delete throwaway signer account 1.
  Evidence: `throwaway-account.py delete` printed "deleted throwaway-9b7ed3f7".
- [x] Delete throwaway signer account 3.
  Evidence: the delete call timed out, then the account's sign-in answered 401 "invalid credentials".
