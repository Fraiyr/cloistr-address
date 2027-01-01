Status: REQUIREMENTS DRAFT
Owner: cloistr-address
Tier: c
Signed-requirements:
Signed-design:

# Payments and plans

## For the operator: one decision

**May we build payments as described here?** "Yes" approves the rules below with their defaults. To change one, name its number.

What you have already decided, in short:

| | Price | By card | Bitcoin or Monero |
|---|---|---|---|
| **Free**: 1 GB, all apps, a name of 6 or more letters, relay history for at least 90 days | $0 | | |
| **Plus**: 50 GB, relay history for as long as it runs | $5 a month or $48 a year | renews by itself | 10% less, never renews by itself |
| A name of 4-5 letters (one is included in a paid year of Plus) | $10 once | yes | yes |
| A name of 3 letters | $25 once | yes | yes |
| A name of 2 letters | $100 once | yes | yes |
| 10 GB more for 30 days | $0.50 | no | yes |

About the history, so that nobody is misled: today nothing is deleted for its age, for anybody. Plus is therefore a promise for later, not a difference people see now. Deleting old notes of free accounts would be a separate decision of yours, with 30 days' notice.

It is built in three steps, and each works alone: **1.** dollar prices and Plus, paid in Bitcoin; **2.** cards; **3.** Monero.

**The defaults for what was still open**

1. **Before paying and renewing.** The page shows price, period, "renews until you cancel" and how to cancel, and asks for a separate yes. A confirmation to keep follows. Cancelling takes as few steps as buying, on the same page. For a yearly plan a reminder goes out 30 days before it renews.
2. **A card fails.** Plus goes on for 14 days while the card is tried again. We tell the person on the first day and three days before the end.
3. **Prices change.** Never inside a paid period. We tell people 21 to 28 days before, not 30: the notice may not be earlier than 30 days. Whoever renews at a higher price may still cancel for 14 days and gets the rest of the period back.
4. **Month to year, year to month.** The new period starts when the paid one ends. Nothing is refunded in the middle, except for our fault or a price rise. The 14-day refund is for the first purchase of Plus; names are not refunded, since they work at once.
5. **Bitcoin and Monero.** The amount holds for 15 minutes. Too little: pay the rest in that time, or it becomes credit. Too much: the rest becomes credit. Late but in full: it counts. A Monero payment counts after about 20 minutes, and the page need not stay open.
6. **Refunds by hand.** You press the button; the person gets the dollar value they paid, in the coin they paid with, within 14 days of asking.
7. **After Plus ends.** Nothing is deleted from Files, but nothing can be added while over 1 GB. Mail still arrives for 30 days, then it is refused as "mailbox full", so that the sender knows; sending still works, without attachments. The same holds for everybody over the limit, with or without a plan before; today Mail refuses nobody. The relay history is promised for 30 more days. The included name stays.
8. **Deleting an account.** The renewal is stopped first, on the day the person confirms. No refund except within the 14 days. Payment records stay 7 years, with no content of any kind.
9. **Names we take away.** For breaking the rules or imitating somebody: no refund. By our mistake: refund, or the name back.
10. **Sales tax.** By card, Stripe is the seller and adds the tax, shown before paying. With Bitcoin and Monero we are the seller, and ask one question: "Will you use this in New York State?", and if so, the ZIP code.
11. **No wallet.** Credit can only be spent on our own prices: no paying out, no sending on, no way to buy it.
12. **Who may buy.** From 16. A plan belongs to the key that bought it. Who loses the key loses the plan, as with everything else in Cloistr.
13. **What is known about a buyer.** Stripe learns name, card and e-mail, and its receipts come from "Link". We keep, with the key that holds the plan: what was bought, the dates, the amounts, a random number that finds the payment, and for the sales tax the place. Stripe never learns the Cloistr name or key.

**Three things I filled in myself**, since no price was given: a second name of 6 or more letters costs $1 once, in Bitcoin or Monero only (today 1,000 sats); the larger storage packs (50 and 100 GB) leave the shop, since Plus is the better offer; the 10% is for Plus only, not for names.

**What only you can do**, and when it starts to hold things up:
- Before step 1 sells anything: register Coldforge for New York sales tax.
- Before step 2: open the Stripe account and pass its review. Stripe decides case by case; whether it takes *names* as well as Plus is not certain. If not, names stay Bitcoin and Monero only.
- Before step 3: make the Monero wallet. Only its viewing half goes on the server.

## Problem

Me sells names and storage packs for fixed amounts of sats, only over Lightning. The dollar value changes with the market, people without Bitcoin cannot pay, and there is no plan: nothing renews, ends or can be cancelled. The relay cannot ask whether somebody has paid.

## Scope

In: the price list, orders, plans, providers, the checkout, the screens Plan, Receipts and Cancel, what other services ask Me, and the move from today's prices.

Out: whether and when the relay deletes anything for its age (its own spec and its own decision, against R40 to R44); deleting an account (`specs/account-deletion`).

Replaces in `specs/me-core`: the sats prices of R3.3; the Lightning-only checkout of R4.2; the 60-minute invoice. Everything else there stays, above all that a payment gives its thing once (R5.2 to R5.7).

## Requirements

### Prices

- **R1.** THE SYSTEM SHALL keep every price in whole US cents, in one list that every page and every check reads. No price is written into a page.
- **R2.** WHEN an order is made THE SYSTEM SHALL write down what is bought, the dollar price, the discount, the tax and the way of paying. A later price change SHALL NOT change that order.
- **R3.** THE SYSTEM SHALL have the payment server work the coin amount out from the dollar price when the checkout opens, and show both. WHEN no current rate can be had THE SYSTEM SHALL say "cannot take Bitcoin right now" and sell nothing at a guessed rate.
- **R4.** THE SYSTEM SHALL offer by card only what the list marks for cards: Plus and names of 2 to 5 letters. WHEN something is not offered by card THE SYSTEM SHALL say: "Not by card: a card payment costs about 30 cents plus a percentage, more than half of this price."

### Buying

- **R5.** THE SYSTEM SHALL show on one page, before any payment detail is asked for: what it is, the price, the period, for cards "renews until you cancel" and how to cancel, and for Bitcoin and Monero "ends on <date>, does not renew".
- **R6.** WHEN a purchase renews THE SYSTEM SHALL ask for a separate yes to the renewal, not ticked beforehand, and keep the wording agreed to with its time.
- **R7.** THE SYSTEM SHALL say beforehand that the card company is the seller, that receipts come from "Link", and what it learns.
- **R8.** WHEN a payment is complete THE SYSTEM SHALL show a confirmation that can be kept: what, price, period, next charge, last day to cancel, how to cancel. It stays under Receipts.
- **R9.** WHEN the buyer closes the page THE SYSTEM SHALL still finish the order, and show it at the next visit.
- **R10.** THE SYSTEM SHALL ask the buyer to confirm an age of 16 or more, and SHALL NOT ask for a date of birth.
- **R11.** WHEN Bitcoin or Monero is chosen and sales tax is switched on THE SYSTEM SHALL ask the one question of default 10, add the tax for that place, and show it on the receipt. WHEN the seller is not registered for it THE SYSTEM SHALL NOT offer Plus for Bitcoin or Monero.

### A plan

- **R12.** A plan SHALL have one holder (a public key), one product and one end date. Each paid period moves the end date on from the present end, or from today if it has passed.
- **R13.** THE SYSTEM SHALL give 50 GB in all while Plus runs. A storage pack comes on top.
- **R14.** WHEN a year of Plus is paid THE SYSTEM SHALL let the holder choose one free name of 4 or 5 letters, once for each paid year, within that year.
- **R15.** WHEN a holder whose card renews wants to pay with Bitcoin or Monero THE SYSTEM SHALL stop the card renewal first, and then add the new period after the paid one. Nobody SHALL pay twice for the same days.
- **R16.** WHEN the holder changes between month and year THE SYSTEM SHALL start the new period at the end of the paid one.
- **R17.** WHEN a renewal fails THE SYSTEM SHALL keep Plus for 14 days from the day of the charge while it is tried again. If a try works, the period counts from the original day. The holder is told on the first day and three days before the end, with a way to give another card.
- **R18.** WHEN a plan paid in Bitcoin or Monero nears its end THE SYSTEM SHALL remind the holder 7 days and 1 day before.
- **R19.** WHEN a yearly plan is to renew THE SYSTEM SHALL remind the holder 30 days before, with the date, the price and how to cancel.

### Cancelling and refunds

- **R20.** THE SYSTEM SHALL offer Cancel on the Plan screen, done in two presses, with no questions in the way. It says the last day of Plus and what happens after it.
- **R21.** WHEN cancelled THE SYSTEM SHALL stop the renewal at once, confirm it, and keep Plus to the end of the paid period. Until then it can be taken back. WHEN the card company cannot be reached THE SYSTEM SHALL say "not cancelled yet, we keep trying", and do so.
- **R22.** WHEN a holder asks within 14 days of their first purchase of Plus THE SYSTEM SHALL refund it in full and end Plus: by card at once and by itself; with Bitcoin or Monero by hand, within 14 days of asking, for the dollar value paid.
- **R23.** WHEN a refunded year had given a free name THE SYSTEM SHALL treat the name as in R28.
- **R24.** WHEN a price rises for running plans THE SYSTEM SHALL tell each holder 21 to 28 days before it first applies to them, with the old and new price and how to cancel; and after the first higher charge SHALL let them cancel for 14 days and refund the unused days.
- **R25.** A refund by hand SHALL be made by an administrator, to an address the buyer gave while signed in, and be written in the audit log. It SHALL NOT be possible twice for one payment.

### Payments taken back

- **R26.** WHEN a card payment is reversed or refunded from outside (by the bank, or by Stripe, which may refund on its own) THE SYSTEM SHALL end what that payment gave: Plus at once. Nothing is deleted.
- **R27.** WHEN a reversal is decided in our favour THE SYSTEM SHALL give back the days that were left.
- **R28.** WHEN the payment for a name is reversed THE SYSTEM SHALL tell the holder and give 30 days to pay again. Until then the name works. Afterwards it ends, by the rule for given-up names in `specs/account-deletion`.
- **R29.** A name bought by card, or chosen free with a year paid by card, SHALL NOT move to another key for 120 days; the page says so before the purchase and gives the date. WHEN a reversal comes after the name has moved THE SYSTEM SHALL leave the new holder alone.

### Bitcoin and Monero in particular

- **R30.** THE SYSTEM SHALL hold a coin amount for 15 minutes and show the time left. Up to 1% too little counts as paid.
- **R31.** WHEN less arrives THE SYSTEM SHALL show what is missing; after the time has run out it becomes credit. WHEN more arrives THE SYSTEM SHALL turn the rest into credit.
- **R32.** WHEN the full coin amount arrives late, or is confirmed late, THE SYSTEM SHALL give what was bought; if that is no longer possible (the name is gone) it becomes credit, or a refund by hand if the buyer prefers.
- **R33.** THE SYSTEM SHALL count Lightning at once, Bitcoin on the chain after one confirmation, Monero after ten. Until then the page says "Payment seen, waiting for confirmation" and that it may be closed.
- **R34.** Credit SHALL be spent only on our own prices, at the rate of that moment. There is no way to buy it, pay it out, or send it to somebody, and it does not mix with a card payment.

### Providers

- **R35.** THE SYSTEM SHALL keep orders and plans apart from any payment company, so that one can be added, switched off or replaced without changing what people hold. Switched off, existing plans run on to their end.
- **R36.** THE SYSTEM SHALL accept a provider's message only with a valid signature, and take it only as a hint: what was paid is asked from the provider itself before anything is given or ended.
- **R37.** A message that comes twice, late or in the wrong order SHALL end in the same result as once and in order. A reversal SHALL find its order however many months later.
- **R38.** THE SYSTEM SHALL itself ask each provider regularly about open orders, running renewals and recent reversals, so that a lost message costs nobody anything.
- **R39.** THE SYSTEM SHALL give a provider only the product, the price and a random reference, never a Cloistr name or a public key. WHEN a person has their data deleted at Stripe, the plan stops renewing and runs to its end.

### What other services ask

- **R40.** THE SYSTEM SHALL answer inside the cluster, for up to 500 keys at once: which plan, until when it is paid, and until when its history is to be kept (the grace of R42 is already in that date, and a card being tried again counts as running). It names every key it was asked for, and says "never had a plan" in a word, not by an empty field.
- **R41.** THE SYSTEM SHALL answer "no plan" and "cannot say" differently. A service SHALL delete nothing on "cannot say", for a key missing in the answer, or on an answer older than a day.
- **R42.** After a plan's end THE SYSTEM SHALL report 30 days of grace for the relay history, and remind the holder at the start and 7 days before its end.
- **R43.** WHEN Plus starts again in those days THE SYSTEM SHALL end the grace with the payment itself, and nothing is lost.
- **R44.** THE SYSTEM SHALL promise free accounts a relay history of at least 90 days, and Plus for as long as it runs and 30 days more. It SHALL NOT say anywhere that free accounts lose older notes, as long as the relay deletes none for their age. A storage pack does not lengthen the history.
- **R45.** WHEN somebody is over their limit, because a plan ended or for the first time, THE SYSTEM SHALL refuse new files at once, and write down for that person since when they are over and from when mail is refused: 30 days later. Both are cleared as soon as they are under the limit again, and with a payment in the same step as the plan or pack it gives.
- **R45a.** Until that day mail is accepted. From then on it is refused with "552 mailbox full", and sending goes on without attachments. WHEN the two dates cannot be read THE SYSTEM SHALL accept the mail. Reading, downloading and deleting always work. The person is told at the start, 7 days before and on the day.

### Screens

- **R46.** **Plan**: what you have, until when, what is used, next charge and amount, how it is paid; change, cancel, update the card.
- **R47.** **Receipts**: every payment and refund with date, thing, dollars, tax, coin amount and rate, seller; each can be saved.
- **R48.** Notices of this spec SHALL appear in Me, and go to the address the buyer chose for them at the purchase (their Cloistr mail by default). WHEN a notice cannot be delivered THE SYSTEM SHALL show it in Me at the next visit, on every page until it is read, and try the other way the buyer gave, if any. A notice that the rules ask for before a charge (R19, R24) and that could not be delivered SHALL be shown to an administrator in time to act.
- **R49.** WHEN plans or receipts cannot be loaded THE SYSTEM SHALL say so, and never show "no plan".

### Records, deletion, moving over

- **R50.** THE SYSTEM SHALL keep payment records for 7 years after the payment: order, product, dates, amounts, tax and its place, provider and reference. After an account's deletion the key in them is replaced by the random reference.
- **R51.** WHEN an account is to be deleted THE SYSTEM SHALL stop every renewal first; the deletion SHALL NOT finish while one may still charge. If the deletion is stopped, the page asks whether to renew again.
- **R52.** WHEN dollar prices begin THE SYSTEM SHALL honour every open invoice at its sats price. Names already bought stay as bought, storage packs run to their end, credit keeps its sats.
- **R53.** Until step 1 is switched on, nobody SHALL see or pay anything different from today.

## Steps

1. **Groundwork.** Orders and plans apart from the provider; the dollar list; Plus for Bitcoin; the screens; the answer for other services; the promise about the relay history. Before the signature only what nobody notices: the seam, and dollar prices stored beside the sats.
2. **Cards.** Stripe Managed Payments for Plus and names: renewals, failed cards, reversals, refunds.
3. **Monero.** Through the payment server's plugin, which has one wallet for the whole server.

## How we will know it works

- **No real money:** Stripe's test mode with its clock moved on (renewal, failed card, reversal, refund); the payment server on a private test chain (too little, too much, late, unconfirmed); Monero's test network.
- Every message is also delivered twice, in the wrong order, and not at all.
- On staging, in a browser, by somebody new: buy, find the receipt, cancel, buy again.
- Once on production for each step: one real purchase by us, then refunded.
- For the relay and Mail: a plan that ends, with the clock moved on; somebody who goes over the limit and under it again; and Me switched off, when nothing may be deleted and no mail refused.

## Risks

- **What people use is not counted rightly yet.** Files in the trash do not count, and attachments are probably charged to Mail itself and not to the person. Both must be closed before step 1 sells Plus: otherwise people pay by a number that is wrong. cloistr-blossom and cloistr-mail are on it.
- **Stripe refuses names, or us.** Step 2 then covers Plus only, or another company takes its place behind the seam.
- **Stripe acts as the seller on its own**: it may refund within 60 days without asking us. Hence R26.
- **People store 50 GB for one month's price and then leave it there.** Nothing is deleted, as decided, so we pay for it. We count it monthly and come back with numbers if it grows.
- **A plan paid in Bitcoin ends because nobody saw the reminder.** Hence the 30 days of grace, and that nothing in Files is deleted.
- **The rate falls within the 15 minutes.** We bear it.
- **Wrongly ending a paid plan** is worse than a late end: whenever a provider cannot be asked, the plan goes on.

## Non-goals

- Gifts, family or team plans, coupons, discounts for a large payment.
- A balance that can be paid out or sent.
- The paid Signer plans of the older price document: they are not sold, and this spec does not start them.
