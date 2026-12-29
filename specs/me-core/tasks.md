Status: REQUIREMENTS SIGNED
Owner: cloistr-address
Tier: none
Signed-requirements: cloistr-orchestrator 2026-12-29 f469f1138bc9fd5cfe92d50711256ecf8943a5d023ffbebd3b439bc1434e254a
Signed-design:

# Me core: tasks

Rule: an item is checked ONLY with an `Evidence:` line naming what was run and what came back. An item left unchecked carries a `Blocked:` line.

An item is done only when it is live and re-checked on the live site (card #618).

## Fixes in flight (worst for users first)

- [ ] R4.1, R4.3, R4.5-R4.9: purchase page (me-ui !125).
  Blocked: with cloistr-pr; then a live re-check (a free claim reaches success) with the walk's throwaway account.
- [ ] R4.2, R4.3: no-request answer 503 and credit back (cloistr-me !69). Merged.
  Blocked: live re-check of a priced name up to its invoice, no payment.
- [ ] R4.4: repeat purchase returns the awaiting invoice (cloistr-me !71).
  Blocked: review, then a live re-check (two presses give one invoice).
- [ ] R5.9: BTCPay reconcile loop (cloistr-me !72).
  Blocked: review; then the first production pass should log `credit_returned` for any of the 22 expired orders still holding credit.
- [ ] R4.12: failed-lookup log line (cloistr-me !73).
  Blocked: review.
- [ ] R4.10, R4.11: retry once, budgets (cloistr-me !74).
  Blocked: review; then the orchestrator's 20-order rerun, read from the step timings.
- [ ] R2.3, R2.4, R3.6, R8.3, R10.1: newcomer and transfer (me-ui newcomer MR, committed locally).
  Blocked: git was down at 16:22 UTC; push when it is back. Then a live re-check at 390 px.

## Gaps not yet started

- [ ] R6.2-R6.5, R7.4, R10.4: dashboard states, npub, sign-up link, plain-word errors, withdrawal copy (me-ui fix/dashboard-states, committed locally; 8 tests red, then the suite green at 110).
  Blocked: the git release hold; push when cloistr-orchestrator releases this group, then a live re-check.
- [ ] R10.3: Lookup names the providers it could not reach (me-ui fix/lookup-unreachable, committed locally; 3 tests red, then the suite green at 105).
  Blocked: the git release hold, then a live re-check.
- [x] R1.3: rewritten per the ruling of 2026-12-29; every active address answers.
  Evidence: `go test -run TestNIP05_ ./internal/api/` PASS for both tests (branch test/nip05-every-active-address); the log showed the second address with nip05_active false.
- [x] Test gaps, server: R1.1, R1.2, R1.4, R5.1.
  Evidence: `go test ./internal/api/` PASS for the four tests in `internal/api/core_gaps_test.go`; the live walk had passed R1.1, R1.2 and R1.4.
- [ ] R8.4: the 7-day transfer wait was never enforced, because the primary-address lookup did not load `last_transfer_at`. Fixed; `TestTransfer_WaitsSevenDaysAfterTheLastOne` failed first (200, not 425).
  Blocked: review and deploy, then a live re-check.
- [ ] Test gaps, ui: R2.5, R6.1 (page tests).
  Blocked: after the combined me-ui MR (!131) merges, since it changes the same pages.

- [ ] R6.6: the dashboard lists every address, with the main one marked.
  Blocked: being built next.

- [x] R9.1 under transaction pooling: ruled by cloistr-orchestrator 2026-12-29. Session pooling is a written requirement for the `cloistr` database; the runner keeps connecting through PgBouncer. The design note on what a move would need stays.
  Evidence: ruling on cloistr-group-wrap, 2026-12-29.
- [ ] Safeguard: on start the migration runner proves its lock holds one server session (same pg_backend_pid across statements, and the lock visible in pg_locks for that pid), and refuses to migrate with a clear message if not.
  Blocked: being built (own MR after !71).

## Cleanup

- [ ] Revoke the walk's test names `walk81800e` and `sandy-falcon-8239`.
  Blocked: needs an admin key; the command was sent to cloistr-orchestrator.
- [x] Delete throwaway signer account 2.
  Evidence: `throwaway-account.py delete` printed "deleted throwaway-7c9d01c5".
- [ ] Delete throwaway signer account 1.
  Blocked: kept for the R4.1 live re-check.
