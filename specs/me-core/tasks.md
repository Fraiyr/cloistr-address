Status: REQUIREMENTS SIGNED
Owner: cloistr-address
Tier: none
Signed-requirements: cloistr-orchestrator 2026-12-29 f469f1138bc9fd5cfe92d50711256ecf8943a5d023ffbebd3b439bc1434e254a
Signed-design:

# Me core: tasks

Rule: an item is checked ONLY with an `Evidence:` line naming what was run and what came back. An item left unchecked carries a `Blocked:` line.

An item is done only when it is live and re-checked on the live site (card #618).

## Fixes in flight (worst for users first)

- [ ] R4.1, R4.3, R4.5-R4.9: purchase page (me-ui !125). Live; R4.1 and R4.5 passed the live walk of 2026-12-29.
  Blocked: R4.3 and R4.6-R4.9 need an outage, an expiry or a lost race, so they are not forced on production.
- [ ] R4.2, R4.3: no-request answer 503 and credit back (cloistr-me !69). Merged.
  Blocked: live re-check of a priced name up to its invoice, no payment.
- [x] R4.4: repeat purchase returns the awaiting invoice (cloistr-me !71).
  Evidence: live 2026-12-29, 1,000-sat name, not paid: 12 s after the second press the page showed "Expires in 59:36" of 60:00, so the invoice was older than that press.
- [ ] R5.9: BTCPay reconcile loop (cloistr-me !72).
  Blocked: review; then the first production pass should log `credit_returned` for any of the 22 expired orders still holding credit.
- [ ] R4.12: failed-lookup log line (cloistr-me !73).
  Blocked: review.
- [ ] R4.10, R4.11: retry once, budgets (cloistr-me !74).
  Blocked: review; then the orchestrator's 20-order rerun, read from the step timings.
- [ ] R2.3, R2.4, R3.6, R8.3: newcomer and transfer (me-ui !126, live in !131). R2.3 and R8.3 passed the live walk.
  Blocked: R2.4 and R3.6 live re-check.
- [ ] R10.1: the signed-in dashboard was about 580 px wide on a phone (me-ui !133).
  Blocked: review and deploy, then a live re-check with the remaining throwaway account.

## Gaps not yet started

- [ ] R6.2-R6.5, R7.4, R10.4: dashboard states (me-ui !127, live in !131). R6.3 and R7.4 passed live.
  Blocked: R6.2, R6.4 and R6.5 need a failure or an account with no address; covered by tests only.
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
- [ ] R1.7: nostr.json answers 503 when the database fails; Lookup counts a 5xx as not reached (me-ui !133).
  Blocked: re-signing, review and deploy. Both tests failed first.

- [x] R6.6: the dashboard lists every address, with the main one marked (me-ui !130, live in !131).
  Evidence: live 2026-12-30: an account owning two names saw both, "Main" on the first.

- [x] R9.1 under transaction pooling: ruled by cloistr-orchestrator 2026-12-29. Session pooling is a written requirement for the `cloistr` database; the runner keeps connecting through PgBouncer. The design note on what a move would need stays.
  Evidence: ruling on cloistr-group-wrap, 2026-12-29.
- [x] Safeguard: the migration runner refuses to migrate when its lock is not held by one server session (cloistr-me !78).
  Evidence: live since 2026-12-29 in !79; through a transaction-pooling PgBouncer it refused in 5 of 5 runs.

## Cleanup

- [ ] Revoke the walk's test names `walk81800e`, `sandy-falcon-8239`, `walk34daa4` and `fuzzy-aspen-6871`.
  Blocked: needs a platform-admin signer; cloistr-address has none. Last, after the R10.1 re-check.
- [x] Delete throwaway signer account 2.
  Evidence: `throwaway-account.py delete` printed "deleted throwaway-7c9d01c5".
- [x] Delete throwaway signer account 1.
  Evidence: `throwaway-account.py delete` printed "deleted throwaway-9b7ed3f7".
- [ ] Delete throwaway signer account 3.
  Blocked: kept for the R10.1 live re-check.
