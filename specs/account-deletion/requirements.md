Status: REQUIREMENTS DRAFT
Owner: cloistr-address
Tier: c
Signed-requirements:
Signed-design:

# What deleting a Cloistr account does to a person's name

## Problem

Someone who deletes their Cloistr account today loses their keys and their sign-in. Their name stays. `alice@cloistr.xyz` goes on pointing to the deleted account, in public, for good. Nobody can use it again, and nobody told her so. Mail to it is still accepted and stored, for a key that perhaps nobody holds any more: the sender believes it arrived.

Seen on production on 2026-12-31: three of three names of deleted test accounts still resolved. The signer, which deletes the account, does not tell Me, which keeps the names.

## For the operator to decide

Each has a default. "Yes to all" is an answer.

**D1. Does a name end with the account?** This is the real choice, because two things we say today pull apart.
- The deletion page tells people to keep a copy of their key, so that they can go on using their identity elsewhere. Me's front page sells a name as "Yours Forever. One payment, lifetime ownership."
- Yet somebody who deletes an account expects to be gone.

| Choice | What it means |
|---|---|
| The page asks, name by name (default) | An automatic name: "give up" is preselected. A name somebody **paid** for: "keep" is preselected. A chosen name that was free: nothing is preselected, the person says which. Keeping needs the key, and the page checks that the person has it before the account goes. "Yours Forever" stays true, and nobody stays public by accident. |
| Every name ends at once | Whoever kept the key can take it back, free. "Yours Forever" must then say "for as long as you keep your account". |

What a **kept** name still does without a Cloistr account:

| | Works? |
|---|---|
| The name points to the person's key | Yes, as before |
| Payments to the name | Yes: the forwarding address or wallet stays as set |
| Changing that, moving the name to another key | Yes, by signing in to Me with the key, from a browser extension or another signer |
| Mail | Yes: a mailbox belongs to the key, not to the account, and Mail signs people in by key. cloistr-mail confirmed this from its code; it is to be tried before the page may say it. |
| The password, and signing in with it | No, that was the account |

**D2. May somebody else ever have a name that was given up?** Default, as cloistr-mail advises: no, never. Letters, password resets and payments meant for the first person would reach the second, and nothing would warn either of them. Only the first person's key can take the name back, at any time. The price: good names are used up for good. Alternative: free for others after one year. An automatic name (`word-word-1234`) is never given to anybody else in either case.

**D3. What happens to credit?** Default: with at least one name kept, the credit stays with that key. With every name given up it ends, and the page says the amount before. Credit cannot be paid out today (withdrawals do not exist), so there is nothing else to offer. The same for paid storage that has not run out.

**D4. What do we keep?** Default: a given-up name with the public key it belonged to, for as long as it is blocked (with D2's default: for good); the record of payments, for the accounts; and the audit log, which cannot be changed afterwards without breaking it, and which holds the public key. The page says this too.

## Scope

In scope: names, their Lightning and relay settings, credit, open orders and storage allowances in Me; the page text before the deletion; how the signer tells Me.

Out of scope: what each other app deletes (mail kept in Mail, files, tasks, posts). The page must not promise it. cloistr-audit is listing what stays behind in the other services; that list goes to the operator together with this spec, so that a deletion is decided once. Whether other apps should hear of a deletion too is a spec of its own; the message below is made so that they can.

People who sign in with their own browser extension or signer have no Cloistr account, so there is nothing to delete and nothing here changes for them.

## Requirements

The lines follow the defaults. Where a decision changes one, it says so.

### Before the deletion

- **R1.** WHEN a person opens "Delete account" THE SYSTEM SHALL list every name the account's keys hold, each with the choice "keep" or "give up" preselected as in D1, and say what happens to it either way, to Lightning payments sent to it, to mail sent to it, to credit (the amount) and to paid storage (until when), and what is kept (D4). It says that copies in other people's mailboxes stay.
- **R2.** WHEN Me cannot be reached to list them THE SYSTEM SHALL say so, and SHALL still allow the deletion: leaving must not depend on another service. Nobody could choose then, so every name stops answering, and a paid name stays blocked for others whatever D2 says, until the holder of the key takes it back (R13). The page says this.
- **R3.** WHEN an invoice for a name is open THE SYSTEM SHALL say that it must not be paid any more. A payment that arrives after the deletion is recorded and shown to an administrator; it registers no name.
- **R4.** WHEN a name is to be kept THE SYSTEM SHALL first check that the person has its key: from their browser extension or other signer, by a signature; or from their written copy, compared inside the page. The key itself SHALL NOT be sent anywhere or stored. Without that check the name cannot be kept, and the page says how to export the key.
- **R4a.** "Paid" means that an order for the name was completed with money or credit. WHERE no such record exists the name counts as chosen and free: nothing is preselected.

### At the deletion

- **R5.** WHEN an account is deleted THE SYSTEM SHALL stop answering for the names given up: nostr.json, the Lightning Address and mail delivery. In the ordinary case within one minute. When Me is down at that moment, within one minute of its return.
- **R6.** For a name given up, the stored wallet connection goes first, then the forwarding address, the relay settings and the display name. They are deleted, not switched off.
- **R6a.** A kept name SHALL go on without a gap, with its settings.
- **R7.** WHEN somebody looks an ended name up in Me THE SYSTEM SHALL say "This name is not in use", without saying that there was an account or why it ended.
- **R8.** WHEN a key of the deleted account is still held by another Cloistr account THE SYSTEM SHALL leave that key's names alone. "Held" counts ordinary keys and shared (threshold) keys. A share somebody merely imported SHALL NOT count: anybody can import one under a key that is not theirs, and could so keep another person's name alive.
- **R9.** WHEN mail arrives for an ended name THE SYSTEM SHALL refuse it as for a name that never was ("User unknown"), so that the sender learns of it. Mail does this by itself once Me marks the name as ended.
- **R9a.** WHEN an ended name was itself of the form `alice+work` THE SYSTEM SHALL go on refusing mail to it, and SHALL NOT let it fall to `alice`, who may be somebody else.
- **R10.** THE SYSTEM SHALL do all this once, however often it is told, and all of it or nothing.

### The order

- **R10a.** THE SYSTEM SHALL delete in this order: first what the apps hold, while the person can still sign for it (some files can be deleted only with a signature by their key); then the names; then the account and its key. What an app could not remove is shown to the person before the last step, and they decide whether to go on.

This spec builds the second step. The first needs the same kind of call from every app: one that may be repeated and answers what it could NOT remove. Which apps, and what stays behind, comes from cloistr-audit's list.

### Afterwards

- **R11.** THE SYSTEM SHALL offer a given-up name to nobody else, and SHALL show it as "not available", like any taken name. (With D2's alternative: for one year, then it is an ordinary free name.)
- **R12.** An automatic name that was given up SHALL never be given to another key.
- **R13.** WHEN somebody signs in to Me with the key of a name that is blocked THE SYSTEM SHALL offer the name back, free, with one press. Settings do not come back. An old message about the deletion that arrives late SHALL NOT end the name again.
- **R14.** Me SHALL NOT conclude from a silent key that its account was deleted.

### How Me learns of it

- **R15.** WHEN the signer deletes an account THE SYSTEM SHALL delete the last keys and the account and write down who must be told in one database step, so that neither happens without the other. The note holds: a random deletion number, the time, the public keys nobody else holds, and for each the names to keep, or that nobody could be asked (R2). Keys and names are read at the start and kept, so that a deletion that stopped half-way can be repeated. No user name, no mail address. Me ends every other name of those keys, also one that came after the page was opened.
- **R16.** THE SYSTEM SHALL send it, signed by the signer's own service key, to every receiver in its configuration (today: Me) and repeat it to each, ever more slowly, until that one answers that it is done. The deletion itself never waits for a receiver and never fails because of one.
- **R17.** Me SHALL accept it only from the signer's service key, which Me gets from its configuration (staging and production differ), for a request made for Me and unchanged, and only inside the cluster.
- **R18.** ONCE a day Me SHALL ask the signer for the deletions still noted and catch up on any it missed. The signer SHALL erase a note 30 days after the last answer, and at the latest after 90 days, answered or not, with an alert if one was missing.
- **R19.** WHEN a deletion has waited longer than an hour THE SYSTEM SHALL raise an alert: a person was promised that their name is gone.
- **R19a.** That somebody deleted an account at Cloistr is not public. THE SYSTEM SHALL NOT write it to any log beside a key or a name; Me's audit entry says that the name ended, not why.

### Names left from before

- **R20.** Accounts deleted before this is live left no note, so their names cannot be found reliably, and R14 forbids guessing. They stay until somebody asks. The names of our own test accounts are removed by hand, with the four already on the list.

## Risks

- **A forged or mistaken message ends somebody's name.** Hence R17, R8 and R13: the holder of the key gets the name back with one press. An administrator can do so too.
- **A person deletes an account and still counts on the name.** Hence R1 and R4.
- **Good names are used up for good** (D2's default). Whoever wants to take many names pays for all but the first of each account, but automatic sign-up could still burn free ones.

## How we will know it works

One walk on staging and one on production with a throwaway account that has a chosen name, an automatic name, a Lightning forward and mail: keep one name and give up another, delete the account, then look up each, send a mail to each, sign in with the kept key, try to claim the name with another account, and take it back with the same key. One run with Me stopped during the deletion.

## Non-goals

- Paying out credit.
- Selling or auctioning ended names.
- Deleting public posts: they are on relays, also other people's.
