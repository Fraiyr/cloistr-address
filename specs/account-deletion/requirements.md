Status: REQUIREMENTS DRAFT
Owner: cloistr-address
Tier: c
Signed-requirements:
Signed-design:

# What deleting a Cloistr account does

## Problem

Someone who deletes their Cloistr account today loses their sign-in, their keys and their app connections. Everything else stays: mail, files, tasks, calendar, posts, and their name. The page warns about the keys and says nothing of the rest. Afterwards the person can no longer delete it, because they can no longer sign in.

The name is the most visible part. `alice@cloistr.xyz` goes on pointing to the deleted account, in public, for good. Mail to it is still accepted and stored, perhaps for nobody: the sender believes it arrived. Seen on production on 2026-12-31: three of three names of deleted test accounts still resolved.

No service is told of a deletion.

## For the operator to decide

Each has a default. "Yes to all" is an answer.

**D1. Does deleting the account delete everything everywhere?** Default: yes. The page lists it service by service, with two things the person may keep: their names (D4) and their public posts. Alternative: only the sign-in goes, and the person chooses for the rest.

**D2. What happens to things others own a part of?** Default: shared boards, lists, calendars and group conversations stay for the others, without the person's name on them. Copies others already have, such as mail in their mailboxes, stay too. The page says both.

**D3. May somebody else ever have a name that was given up?** Default: no, never. Letters, password resets and payments meant for the first person would reach the second, and nothing would warn either of them. The first person's key can take the name back at any time. The price: good names are used up for good. Alternative: free for others after one year. An automatic name (`word-word-1234`) is never given to anybody else in either case.

**D4. Does a name end with the account?** Two things we say today pull apart. The deletion page tells people to keep a copy of their key, to go on using their identity elsewhere, and Me sells names as "Yours Forever. One payment, lifetime ownership." Yet somebody who deletes an account expects to be gone. Default: the page asks, name by name.
- An automatic name: "give up" is preselected.
- A name somebody paid for: "keep" is preselected.
- A chosen name that was free: nothing is preselected.
- Keeping needs the key, and the page checks that the person has it.

Alternative: every name ends, and "Yours Forever" becomes "for as long as you keep your account".

**D5. Is there time to change one's mind?** Default: seven days. The person is signed out everywhere at once. Until the last day nothing is deleted, and whoever signs in again is asked whether to stop it. This is for the case that somebody else pressed the button. Names go on working in those days, so that no mail is lost if it is stopped; whoever wants to vanish at once can take them offline on the first day. Alternative: at once, with no way back.

**D6. Credit, and what we keep.** Default: credit cannot be paid out (withdrawals do not exist). It stays with the key if a name is kept, else it ends, and the page says the amount before. We keep: a given-up name with its public key, so that it can stay blocked; payment records, for the accounts; Me's audit log, which cannot be changed without breaking it; and backups until they run out. The page says all four, the last with its real number of days, which aegis has to name.

## What a kept name still does without an account

| | Works? |
|---|---|
| The name points to the person's key | Yes, as before |
| Payments to the name | Yes: the forwarding address or wallet stays as set |
| Changing that, or moving the name to another key | Yes, by signing in to Me with the key, from a browser extension or another signer |
| New mail to the name | Yes, for whoever signs in to Mail with the key in the same way. Confirmed by cloistr-mail from its code; to be tried before the page may say it |
| The password, and signing in with it | No, that was the account |

## Scope

In scope: the promise as a whole; and in detail the names in Me and how services are told.

Each service writes its own short spec for what it deletes, against the promise decided here. Appendix A says what each holds.

People who sign in with their own browser extension or signer have no Cloistr account, so there is nothing to delete and nothing here changes for them.

## Requirements

They follow the defaults.

### The page before the deletion

- **R1.** THE SYSTEM SHALL list, service by service, what will be deleted, what the person can keep, and what stays (D2, D6). It SHALL NOT claim a service that does not yet delete: until then it says "This does NOT remove your ... Delete it there first", for each.
- **R2.** THE SYSTEM SHALL list every name of the account's keys with the choice of D4, and say what happens to payments and mail sent to each.
- **R3.** WHEN a name is to be kept THE SYSTEM SHALL first check that the person has its key: by a signature from their extension or other signer, or by comparing their written copy inside the page. The key SHALL NOT be sent anywhere or stored.
- **R4.** WHEN Me cannot be reached THE SYSTEM SHALL say so and still allow the deletion. Nobody could choose then, so every name stops, and a paid one stays blocked for others whatever D3 says, until its key takes it back.
- **R5.** WHEN an invoice for a name is open THE SYSTEM SHALL say that it must not be paid any more. A payment that comes after the deletion is recorded and shown to an administrator; it registers no name.
- **R6.** "Paid" means that an order for the name was completed with money or credit. With no such record the name counts as chosen and free.

### The days of grace

- **R7.** WHEN the person confirms THE SYSTEM SHALL end every session in every service, and say the day and hour of the deletion.
- **R8.** WHEN the person signs in before that THE SYSTEM SHALL ask whether to stop the deletion. Stopped, everything is as before.
- **R9.** WHEN the person chose "take my names offline now" THE SYSTEM SHALL stop answering for them within one minute; stopping the deletion brings them back.

### At the end

- **R10.** THE SYSTEM SHALL check first that nothing would hold the deletion up half-way, and then go in this order: what needs the person's signature, while the signer can still give it (a "forget me" request to our relay, which SHALL also remove messages to the person and what the relay noted about them, unless the posts are kept; files); then the names; then the other services; then the keys and the account.
- **R11.** WHEN a service does not answer THE SYSTEM SHALL finish the account and go on asking that service until it has.
- **R12.** For a name given up THE SYSTEM SHALL stop answering (nostr.json, Lightning Address, mail) and delete its settings, the stored wallet connection first. All of it or nothing, and once, however often it is told.
- **R13.** A kept name SHALL go on without a gap, with its settings.
- **R14.** WHEN a key of the account is still held by another Cloistr account THE SYSTEM SHALL leave that key's names and data alone. An imported share of a threshold key does not count as holding it: anybody can import one under a key that is not theirs.

### Afterwards

- **R15.** WHEN mail arrives for an ended name THE SYSTEM SHALL refuse it with "User unknown", so that the sender learns of it. An ended `alice+work` stays refused and does not fall to `alice`.
- **R16.** WHEN somebody looks an ended name up THE SYSTEM SHALL say "This name is not in use", and to a buyer "not available", without saying why.
- **R17.** WHEN somebody signs in to Me with the key of a blocked name THE SYSTEM SHALL offer it back, free, with one press. A late message about the old deletion SHALL NOT end it again.
- **R18.** THE SYSTEM SHALL NOT conclude from a silent key that its account was deleted.
- **R19.** A session or token given out before the deletion SHALL NOT work after it, in any service.

### How services are told

- **R20.** THE SYSTEM SHALL delete the last keys and the account and write down who must be told in one database step. The note holds a random number, the time, the public keys nobody else holds, and the names to keep. No user name, no mail address.
- **R21.** THE SYSTEM SHALL send it to each service of its configuration, signed with the signer's own service key, inside the cluster only, and repeat it, ever more slowly, until that service answers that it is done, and what it could NOT remove.
- **R22.** A service SHALL accept it only from the signer's key, meant for this service and unchanged, and SHALL ask once a day for any it missed.
- **R23.** WHEN a service has not answered after an hour THE SYSTEM SHALL raise an alert. The note is erased 30 days after the last answer, and at the latest after 90 days, then with an alert if an answer is missing.
- **R24.** That somebody deleted an account is not public. THE SYSTEM SHALL NOT write it to a log beside a key or a name.

### From before

- **R25.** Accounts deleted before this is live left no note, and R18 forbids guessing. What they left stays until somebody asks. Our own test names are removed by hand.

## Order of building

1. The fault that leaves an account with a threshold key half-deleted (cloistr-signer), and an honest sentence on today's page. Both small; neither waits for this decision.
2. Me hears of a deletion: names, wallet connections, forwarding. Mail then refuses by itself.
3. The same message for every service, with the days of grace.
4. The "forget me" request to the relay.
5. The page lists each service as "deleted" once it is.

## Risks

- **Somebody else deletes the account**, with a stolen session and password. Hence D5; and R17 for the name.
- **A forged message deletes a person's data.** Hence R14, R22. For data other than names there is no way back: a service checks with the signer before it deletes.
- **A deletion that stops half-way.** Hence R10, R20 and R23.
- **"Everything" is a large word.** Hence R1: the page never says more than is true that day.

## How we will know it works

A throwaway account with something in every service, a kept name and a given-up one: delete it, on staging and on production. Look for its key and names in each service, send a mail to each name, try to claim the name from another account, take it back with the key. Once more with the deletion stopped on the second day, and once with Me switched off.

## Non-goals

- Paying out credit; selling or auctioning ended names.
- Removing posts from relays that are not ours, or from other people's devices.

## Appendix A: what stays today

From cloistr-audit, read in the code on 2026-12-31. Not looked at: backups, live data, what is switched on in production.

| Service | What stays after a deletion | How a person can remove it today, before |
|---|---|---|
| Signer | Leftovers that run out by themselves; logs; the shared user and access rows | |
| Vault | Everything, contents encrypted | "Delete account" in Vault, whole |
| Me | Names, owner history, wallet connection, forwarding address, relay hints, credit, orders, audit log; the payment server's invoices | A name can be moved to another key; nothing else |
| Mail | All mail, drafts, contacts; new mail still arrives | Mail by mail |
| Files | All files, readable by whoever has the link; quota and payment rows | File by file |
| Stash | Its files (above) and its list on the relay | File by file |
| Tasks | Lists, tasks, boards, comments, settings with a mail address | Piece by piece |
| Calendar | Events and answers; "delete" only hides them | Not really |
| Contacts | One encrypted list on the relay | Yes |
| Pages, Space | Pages, posts, group messages on the relay | One by one |
| Relay | All of the person's events, messages to them, group memberships | Their own events only |
| Web of trust | Follow links and scores, public | No |
| Discovery and caches | Copies, mostly for up to 24 hours; Calendar's have no end | |
| Logs | Public keys, addresses, some mail addresses | |
