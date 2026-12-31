Status: REQUIREMENTS DRAFT
Owner: cloistr-address
Tier: c
Signed-requirements:
Signed-design:

# What deleting a Cloistr account does to a person's name

## Problem

Someone who deletes their Cloistr account today loses their keys and their sign-in. Their name stays. `alice@cloistr.xyz` goes on pointing to the deleted account, in public, for good. Nobody can use it again, and nobody told her so.

Seen on production on 2026-12-31: three of three names of deleted test accounts still resolved. The signer, which deletes the account, does not tell Me, which keeps the names.

## For the operator to decide

Each has a default. "Yes to all" is an answer.

**D1. Does a name end with the account?** This is the real choice, because two things we say today pull apart.
- The deletion page tells people to keep a copy of their key, so that they can go on using their identity elsewhere. Me's front page sells a name as "Yours Forever. One payment, lifetime ownership."
- Yet somebody who deletes an account expects to be gone.

| Choice | What it means |
|---|---|
| A (default, from cloistr-orchestrator) | Every name ends at once. Whoever kept the key can take it back within a year, free. "Yours Forever" must then say "for as long as you keep your account". |
| B (suggested by cloistr-address) | The page asks. "Give up my names" is preselected; "Keep them with my key" is possible for whoever kept the key. "Yours Forever" stays true, and nobody stays public by accident. |

**D2. How long is a chosen name blocked for others?** Default: one year. Mail, payments and trust meant for the old person would otherwise reach the next one. An automatic name (`word-word-1234`) is never given to anybody else.

**D3. What happens to credit?** Default: it ends with the account, and the page says the amount before. Credit cannot be paid out today (withdrawals do not exist), so there is nothing else to offer. The same for paid storage that has not run out.

**D4. What do we keep?** Default: the blocked name with the key it belonged to, for the year; the record of payments, for the accounts; and the audit log, which cannot be changed afterwards without breaking it, and which holds the public key. The page says this too.

## Scope

In scope: names, their Lightning and relay settings, credit, open orders and storage allowances in Me; the page text before the deletion; how the signer tells Me.

Out of scope: what each other app deletes (mail kept in Mail, files, tasks, posts). The page must not promise it. Whether other apps should hear of a deletion too is a spec of its own; the message below is made so that they can.

People who sign in with their own browser extension or signer have no Cloistr account, so there is nothing to delete and nothing here changes for them.

## Requirements

The lines follow the defaults. Where a decision changes one, it says so.

### Before the deletion

- **R1.** WHEN a person opens "Delete account" THE SYSTEM SHALL list every name the account's keys hold, by name, and say what happens to each, to Lightning payments sent to it, to mail sent to it, to credit (the amount) and to paid storage (until when), and what is kept (D4).
- **R2.** WHEN Me cannot be reached to list them THE SYSTEM SHALL say that the names could not be loaded and that they end as well, and SHALL still allow the deletion: leaving must not depend on another service.
- **R3.** WHEN an invoice for a name is open THE SYSTEM SHALL say that it must not be paid any more. A payment that arrives after the deletion is recorded and shown to an administrator; it registers no name.
- **R4.** (B only) THE SYSTEM SHALL offer "Keep my names with my key" only together with the statement "I have my own copy of my keys".

### At the deletion

- **R5.** WHEN an account is deleted THE SYSTEM SHALL stop answering for its names: nostr.json, the Lightning Address and mail delivery. In the ordinary case within one minute. When Me is down at that moment, within one minute of its return.
- **R6.** The stored wallet connection goes first, then the forwarding address, the relay settings and the display name. They are deleted, not switched off.
- **R7.** WHEN somebody looks the name up in Me THE SYSTEM SHALL say "This name is not in use", without saying that there was an account or why it ended.
- **R8.** WHEN a key of the deleted account is still held by another Cloistr account THE SYSTEM SHALL leave that key's names alone.
- **R9.** WHEN mail arrives for an ended name THE SYSTEM SHALL refuse it as for a name that never was, so that the sender learns of it.
- **R10.** THE SYSTEM SHALL do all this once, however often it is told, and all of it or nothing.

### Afterwards

- **R11.** WHILE a chosen name is blocked THE SYSTEM SHALL offer it to nobody else, and SHALL show it as "not available", like any taken name. After D2's time it is an ordinary free name again.
- **R12.** An automatic name of a deleted account SHALL never be given to another key.
- **R13.** WHEN somebody signs in to Me with the same key within that time THE SYSTEM SHALL offer the name back, free, with one press. Settings do not come back. An old message about the deletion that arrives late SHALL NOT end the name again.
- **R14.** Me SHALL NOT conclude from a silent key that its account was deleted.

### How Me learns of it

- **R15.** WHEN the signer deletes an account THE SYSTEM SHALL write down, in the same database step, that Me must be told: a random deletion number, the time, the public keys nobody else holds, and (B only) the choice. No user name, no mail address.
- **R16.** THE SYSTEM SHALL send it to Me signed by the signer's own key and repeat it, ever more slowly, until Me answers that it is done. The deletion itself never waits for Me and never fails because of it.
- **R17.** Me SHALL accept it only from the signer's key, for a request made for Me and unchanged, and only inside the cluster.
- **R18.** ONCE a day Me SHALL ask the signer for the deletions of the last 30 days and catch up on any it missed. After 30 days, and only when Me has answered, the signer erases its note.
- **R19.** WHEN a deletion has waited longer than an hour THE SYSTEM SHALL raise an alert: a person was promised that their name is gone.

### Names left from before

- **R20.** Accounts deleted before this is live left no note, so their names cannot be found reliably, and R14 forbids guessing. They stay until somebody asks. The names of our own test accounts are removed by hand, with the four already on the list.

## Risks

- **A forged or mistaken message ends somebody's name.** Hence R17, R8 and R13: within the year the holder of the key gets the name back with one press. An administrator can do so too.
- **A person deletes an account and still counts on the name.** Hence R1 and, with B, R4.
- **Mail reads the names straight from Me's table**, and its question whether a name exists (`UsernameExists`) also counts ended ones. So R9 needs a change in cloistr-mail, live before R5 or together with it.

## How we will know it works

One walk on staging and one on production with a throwaway account that has a chosen name, an automatic name, a Lightning forward and mail: delete it, then look up each, send a mail, try to claim the name with another account, and take it back with the same key. One run with Me stopped during the deletion.

## Non-goals

- Paying out credit.
- Selling or auctioning ended names.
- Deleting public posts: they are on relays, also other people's.
