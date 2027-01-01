# Mail and the storage limit

**Draft, 2027-01-01. Not to be built before `specs/payments-and-plans` is signed.**
It carries out R45 and R45a of that spec on Mail's side. Where the two differ, that spec decides.

## What counts

| Counts for the person | Does not count |
|---|---|
| The text of every message, including drafts and Trash | Attachments whose content was never saved |
| Attachments Mail uploaded for them (received mail, and mail sent without encryption) | Attachments the person uploaded with their own key: Files counts those |
| | Notices Mail writes itself about storage |

- The page shows the number with "including Trash" next to it, and a button "Empty Trash".
- Files neither charges nor limits Mail's own key. That change and Mail's new count go live together. Otherwise attachments count twice, or for nobody.
- A notice is marked in its database row by Mail's own code. Nothing in an incoming message can set that mark.
- When a message is not stored after all, Mail removes the attachments it had already uploaded for it.

## Measuring

Every mailbox is measured every 6 hours, as today. A mailbox is also measured about a minute after something is deleted for good, so that a tidied mailbox soon receives again. Several deletions within that minute lead to one measurement.

## The 30 days

- Me keeps `over_since` and `mail_refused_from` (table `quota_over`). Mail only reads them.
- **Whoever is over only because Trash and attachments now count** gets the full 30 days from the day the page shows the new number. The page and the notice say why it grew: "Your number is higher than before because Trash and attachments now count. You did not do anything."
- `mail_refused_from` is never earlier than 30 days after the first notice was written. Switching refusing on later therefore never hits somebody who was not told.

## Notices

- On the page: a line from the first day until the person is under the limit, with the date.
- In the inbox: on day 1, 7 days before, 1 day before, and on the day refusing starts. Each is written once. None is written once the person is under the limit again.
- Mail writes them straight into the mailbox, so they arrive in a full one too. They count nothing.

## Refusing and sending

- The check is made for each recipient at `RCPT`. After `mail_refused_from` the answer is `552 5.2.2 Mailbox full`. Other recipients of the same message still get it.
- If the dates are missing or cannot be read, the mail is accepted.
- From the same day, sending works without attachments. The page says so before the person writes, and the server refuses a file with the same sentence.
- Reading, downloading and deleting always work.

## Order

1. Count and show the new number. Nothing is refused.
2. Notices.
3. Refusing, behind a setting that is off. It is switched on separately.

## Tests

- **Count:** a fixed mailbox with text, draft, Trash, both kinds of attachment, one never saved and one notice gives the exact number. Emptying Trash lowers it within about a minute.
- **Notices:** each once, also with two servers running and after a restart. They do not change the count. An incoming message that imitates one is counted.
- **Dates:** the day before and the day itself, with the clock moved. Somebody over only through the new count gets 30 full days.
- **RCPT:** full and not full in one message; dates missing; Me switched off; the setting off.
- **Sending:** refused with a file, sent without one.
- **Back under the limit:** mail is accepted again, the line goes away, and no further notice comes.
- **Together with Files:** one attachment counts exactly once.
- Each test is seen to fail with its part taken out.

## Open

1. **cloistr-blossom:** who is charged for Mail's uploads today, and when its side can change.
2. **cloistr-address:** the table above, with the rule that the date follows the first notice. Mail has to report when it wrote that one.
3. **Who writes to the inbox:** R48 sends notices to the person's Cloistr mail by default. To avoid two of each, Mail writes the storage ones, and Me shows them on its own pages and uses only the other way the buyer gave.
4. **Number of notices:** R45a names three. This draft has a fourth, 1 day before.
