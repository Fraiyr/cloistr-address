package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"
)

// An address order is one attempt to buy a name through a BTCPay invoice
// (migration 015). Credit the buyer applies is taken when the order opens,
// before the invoice exists, so the order row is what says whether that
// credit is still taken and how the order ended. Every change below locks the
// row first: BTCPay redelivers and may deliver events out of order or at the
// same time, and each order must end exactly once.

// Order outcomes.
const (
	OrderOpen       = "open"
	OrderRegistered = "registered" // the buyer has the name
	OrderCredited   = "credited"   // the buyer has their sats back as credit
)

// Credit reasons written for orders. The paid sats of an order that cannot
// give the name keep the webhook's existing race_loss / registration_error.
const (
	CreditReasonOrderOpened   = "purchase_partial"      // credit taken when the order opens
	CreditReasonOrderReturned = "order_credit_returned" // the invoice went unpaid, or the order was credited
	CreditReasonOrderRetaken  = "order_credit_retaken"  // a late payment arrived after the credit went back
	CreditReasonOrderShort    = "order_credit_short"    // a late payment, with the credit spent meanwhile
	CreditReasonOrderPartPaid = "order_part_paid"       // an expired invoice was partly paid
)

// ErrOrderNotFound is returned for an order id with no row.
var ErrOrderNotFound = errors.New("address order not found")

// OrderSettlement is what settling an order did.
type OrderSettlement struct {
	Outcome      string   // OrderRegistered or OrderCredited
	Address      *Address // the new address, when this call registered it
	CreditedSats int64    // what this call credited the buyer
	Reason       string   // why it credited
	Already      bool     // the order had ended before this call; nothing changed
}

// OpenAddressOrder records an order for username and takes creditSats from
// the buyer's credit for it, in one transaction. ErrInsufficientCredits when
// the balance no longer covers it; nothing is recorded then.
func (s *Storage) OpenAddressOrder(ctx context.Context, orderID, pubkey, username string, creditSats int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // ErrTxDone after Commit is expected

	if creditSats > 0 {
		if err := deductCreditsTx(ctx, tx, pubkey, creditSats, CreditReasonOrderOpened, orderID); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO address_orders (order_id, pubkey, username, credit_sats, credit_held)
		VALUES ($1, $2, $3, $4, $5)
	`, orderID, pubkey, username, creditSats, creditSats > 0); err != nil {
		return fmt.Errorf("failed to record order: %w", err)
	}
	return tx.Commit()
}

type lockedOrder struct {
	pubkey, username, outcome string
	creditSats, paidCredited  int64
	creditHeld                bool
}

func lockOrder(ctx context.Context, tx *sql.Tx, orderID string) (*lockedOrder, error) {
	o := &lockedOrder{}
	err := tx.QueryRowContext(ctx, `
		SELECT pubkey, username, outcome, credit_sats, credit_held, paid_credited_sats
		FROM address_orders WHERE order_id = $1
		FOR UPDATE
	`, orderID).Scan(&o.pubkey, &o.username, &o.outcome, &o.creditSats, &o.creditHeld, &o.paidCredited)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrOrderNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("failed to lock order: %w", err)
	}
	return o, nil
}

// ReturnOrderCredit gives an open order's credit back, for an invoice that
// expired, was invalid or could not be created. It returns what it gave back:
// 0 when the credit was already back, or the order had ended. The order stays
// open, since BTCPay can still settle the invoice late.
func (s *Storage) ReturnOrderCredit(ctx context.Context, orderID string) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // ErrTxDone after Commit is expected

	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return 0, err
	}
	if o.outcome != OrderOpen || !o.creditHeld {
		return 0, nil
	}
	if err := addCreditsTx(ctx, tx, o.pubkey, o.creditSats, CreditReasonOrderReturned, orderID); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE address_orders SET credit_held = FALSE, updated_at = NOW() WHERE order_id = $1
	`, orderID); err != nil {
		return 0, fmt.Errorf("failed to update order: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("failed to commit: %w", err)
	}
	return o.creditSats, nil
}

// SetOrderInvoice records the BTCPay invoice made for an open order. An
// order with an invoice is left to that invoice's webhooks; one without is
// returned by ReturnAbandonedOrderCredits.
func (s *Storage) SetOrderInvoice(ctx context.Context, orderID, invoiceID string) error {
	if _, err := s.db.ExecContext(ctx, `
		UPDATE address_orders SET invoice_id = $2, updated_at = NOW()
		WHERE order_id = $1 AND invoice_id IS NULL
	`, orderID, invoiceID); err != nil {
		return fmt.Errorf("failed to record order invoice: %w", err)
	}
	return nil
}

// ReturnAbandonedOrderCredits gives back the credit of every open order that
// still has no invoice recorded olderThan after it opened: the process
// stopped between taking the credit and recording the invoice, so no webhook
// will return it. Each order stays open, as with ReturnOrderCredit, so if
// BTCPay did make an invoice and it is paid, settling takes the credit again.
// It returns how many orders and sats it returned, and an error naming each
// order it could not return; those stay held, and the next sweep tries again.
func (s *Storage) ReturnAbandonedOrderCredits(ctx context.Context, olderThan time.Duration) (int, int64, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT order_id FROM address_orders
		WHERE outcome = 'open' AND credit_held AND invoice_id IS NULL
		  AND created_at < NOW() - make_interval(secs => $1)
		ORDER BY created_at, order_id
	`, olderThan.Seconds())
	if err != nil {
		return 0, 0, fmt.Errorf("failed to find abandoned orders: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return 0, 0, fmt.Errorf("failed to read abandoned order: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Close(); err != nil {
		return 0, 0, fmt.Errorf("failed to read abandoned orders: %w", err)
	}
	if err := rows.Err(); err != nil {
		return 0, 0, fmt.Errorf("failed to read abandoned orders: %w", err)
	}

	// An order that fails is logged and left held for the next sweep; the
	// others still go back.
	n, total := 0, int64(0)
	var errs []error
	for _, id := range ids {
		// ReturnOrderCredit locks the row and checks it again.
		returned, err := s.ReturnOrderCredit(ctx, id)
		if err != nil {
			slog.Error("failed to return credit of order with no invoice", "order_id", id, "error", err)
			errs = append(errs, fmt.Errorf("order %s: %w", id, err))
			continue
		}
		if returned > 0 {
			n++
			total += returned
		}
	}
	return n, total, errors.Join(errs...)
}

// CreditOrderPartPayment credits the buyer of an open order for what has
// been paid towards its expired invoice, paidSats in all so far, less what
// was credited for it before. It returns what it credited.
func (s *Storage) CreditOrderPartPayment(ctx context.Context, orderID, invoiceID string, paidSats int64) (int64, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // ErrTxDone after Commit is expected

	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return 0, err
	}
	more := paidSats - o.paidCredited
	if o.outcome != OrderOpen || more <= 0 {
		return 0, nil
	}
	if err := addCreditsTx(ctx, tx, o.pubkey, more, CreditReasonOrderPartPaid, invoiceID); err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE address_orders SET paid_credited_sats = $2, invoice_id = $3, updated_at = NOW() WHERE order_id = $1
	`, orderID, paidSats, invoiceID); err != nil {
		return 0, fmt.Errorf("failed to update order: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("failed to commit: %w", err)
	}
	return more, nil
}

// SettleAddressOrder ends an order whose invoice was paid paidSats. The buyer
// gets the name, with the order's credit staying taken; or, when the name is
// taken or cannot be registered, the paid sats and the order's credit back as
// credit. Whatever went back to the buyer when the invoice expired (the
// order's credit, and any part payment) is taken again; if it has been spent
// since, the name is not given and the rest of the payment is credited. An
// order that has already ended changes nothing.
func (s *Storage) SettleAddressOrder(ctx context.Context, orderID, invoiceID, domain string, paidSats int64) (*OrderSettlement, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // ErrTxDone after Commit is expected

	o, err := lockOrder(ctx, tx, orderID)
	if err != nil {
		return nil, err
	}
	if o.outcome != OrderOpen {
		return &OrderSettlement{Outcome: o.outcome, Already: true}, nil
	}

	held := o.creditHeld
	retake := o.paidCredited
	if !held {
		retake += o.creditSats
	}
	if retake > 0 {
		// Savepoint: a failed deduction must not abort the transaction.
		if _, err := tx.ExecContext(ctx, `SAVEPOINT retake`); err != nil {
			return nil, fmt.Errorf("savepoint: %w", err)
		}
		err := deductCreditsTx(ctx, tx, o.pubkey, retake, CreditReasonOrderRetaken, orderID)
		switch {
		case err == nil:
			held = o.creditSats > 0
		case errors.Is(err, ErrInsufficientCredits):
			if _, err := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT retake`); err != nil {
				return nil, fmt.Errorf("rollback to savepoint: %w", err)
			}
			// The part payment is already credited: credit the rest, and the
			// order's credit if it is still taken.
			return s.creditOrder(ctx, tx, orderID, invoiceID, o, paidSats-o.paidCredited, o.creditHeld, CreditReasonOrderShort)
		default:
			return nil, err
		}
	}

	if _, err := tx.ExecContext(ctx, `SAVEPOINT register`); err != nil {
		return nil, fmt.Errorf("savepoint: %w", err)
	}
	addr, regErr := registerAddressTx(ctx, tx, o.username, domain, o.pubkey, false)
	if regErr != nil || addr == nil {
		reason := CreditReasonRaceLoss
		if regErr != nil {
			reason = CreditReasonRegistrationError
			if _, err := tx.ExecContext(ctx, `ROLLBACK TO SAVEPOINT register`); err != nil {
				return nil, fmt.Errorf("registration failed (%v); rollback to savepoint: %w", regErr, err)
			}
		}
		return s.creditOrder(ctx, tx, orderID, invoiceID, o, paidSats, held, reason)
	}

	if _, err := tx.ExecContext(ctx, `
		UPDATE address_orders
		SET outcome = 'registered', credit_held = $2, invoice_id = $3, paid_credited_sats = 0, updated_at = NOW()
		WHERE order_id = $1
	`, orderID, held, invoiceID); err != nil {
		return nil, fmt.Errorf("failed to update order: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit: %w", err)
	}
	return &OrderSettlement{Outcome: OrderRegistered, Address: addr}, nil
}

// creditOrder ends the order with the paid sats, and its credit if still
// taken, back as credit; then commits tx.
func (s *Storage) creditOrder(ctx context.Context, tx *sql.Tx, orderID, invoiceID string, o *lockedOrder, paidSats int64, held bool, reason string) (*OrderSettlement, error) {
	credited := int64(0)
	if paidSats > 0 {
		if err := addCreditsTx(ctx, tx, o.pubkey, paidSats, reason, invoiceID); err != nil {
			return nil, err
		}
		credited += paidSats
	}
	if held && o.creditSats > 0 {
		if err := addCreditsTx(ctx, tx, o.pubkey, o.creditSats, CreditReasonOrderReturned, orderID); err != nil {
			return nil, err
		}
		credited += o.creditSats
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE address_orders
		SET outcome = 'credited', credit_held = FALSE, invoice_id = $2, paid_credited_sats = 0, updated_at = NOW()
		WHERE order_id = $1
	`, orderID, invoiceID); err != nil {
		return nil, fmt.Errorf("failed to update order: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("failed to commit: %w", err)
	}
	return &OrderSettlement{Outcome: OrderCredited, CreditedSats: credited, Reason: reason}, nil
}

func addCreditsTx(ctx context.Context, tx *sql.Tx, pubkey string, amountSats int64, reason, referenceID string) error {
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO pubkey_credits (pubkey, balance_sats)
		VALUES ($1, $2)
		ON CONFLICT (pubkey) DO UPDATE SET
			balance_sats = pubkey_credits.balance_sats + $2,
			updated_at = NOW()
	`, pubkey, amountSats); err != nil {
		return fmt.Errorf("failed to update credits: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO credit_history (pubkey, amount_sats, reason, reference_id)
		VALUES ($1, $2, $3, $4)
	`, pubkey, amountSats, reason, referenceID); err != nil {
		return fmt.Errorf("failed to record credit history: %w", err)
	}
	return nil
}

func deductCreditsTx(ctx context.Context, tx *sql.Tx, pubkey string, amountSats int64, reason, referenceID string) error {
	var balance int64
	err := tx.QueryRowContext(ctx, `
		UPDATE pubkey_credits
		SET balance_sats = balance_sats - $2, updated_at = NOW()
		WHERE pubkey = $1 AND balance_sats >= $2
		RETURNING balance_sats
	`, pubkey, amountSats).Scan(&balance)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrInsufficientCredits
	}
	if err != nil {
		return fmt.Errorf("failed to deduct credits: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO credit_history (pubkey, amount_sats, reason, reference_id)
		VALUES ($1, $2, $3, $4)
	`, pubkey, -amountSats, reason, referenceID); err != nil {
		return fmt.Errorf("failed to record credit history: %w", err)
	}
	return nil
}

// OpenInvoicedOrder is an open order that has a BTCPay invoice.
type OpenInvoicedOrder struct {
	OrderID, InvoiceID, Username string
}

// OpenInvoicedOrders lists open orders with an invoice, opened between
// maxAge and minAge ago, oldest first. The reconcile pass asks BTCPay about
// each, so a paid order whose webhook was lost is still settled.
func (s *Storage) OpenInvoicedOrders(ctx context.Context, minAge, maxAge time.Duration) ([]OpenInvoicedOrder, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT order_id, invoice_id, username FROM address_orders
		WHERE outcome = 'open' AND invoice_id IS NOT NULL
		  AND created_at <= NOW() - make_interval(secs => $1)
		  AND created_at > NOW() - make_interval(secs => $2)
		ORDER BY created_at, order_id
	`, minAge.Seconds(), maxAge.Seconds())
	if err != nil {
		return nil, fmt.Errorf("failed to list open invoiced orders: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []OpenInvoicedOrder
	for rows.Next() {
		var o OpenInvoicedOrder
		if err := rows.Scan(&o.OrderID, &o.InvoiceID, &o.Username); err != nil {
			return nil, fmt.Errorf("failed to read open invoiced order: %w", err)
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// AwaitingOrder is a buyer's open, invoiced order for a name.
type AwaitingOrder struct {
	OrderID, InvoiceID string
	CreditSats         int64 // credit the order still holds (0 once returned)
}

// PurchaseSlot is what OpenOrFindOrder found or did for one buyer and name.
type PurchaseSlot struct {
	Opened     bool           // a new order was opened under the given id
	CreditSats int64          // credit the new order holds (may be less than asked)
	Existing   *AwaitingOrder // an open order that has an invoice
	InFlight   string         // an open order still waiting for its invoice
}

// OpenOrFindOrder decides, for one buyer and one name, whether this purchase
// uses an order already under way or opens a new one, and opens it, in ONE
// short transaction holding a transaction-scoped advisory lock. Nothing is
// held across the BTCPay call, and the lock goes with the transaction, so it
// holds through PgBouncer in transaction pooling and can never be left behind
// on a pooled connection (cloistr-pr on !71).
//
// Among the buyer's open orders for the name opened within `within` (and
// after the order `after`, when given):
//   - the newest with an invoice is returned as Existing;
//   - one without an invoice, younger than `inFlight` and untouched since it
//     opened (updated_at = created_at), is returned as InFlight: another
//     request is creating its invoice. A failed create marks its order
//     (EndOrderAttempt), so it no longer counts;
//   - otherwise a new order orderID is opened, holding creditSats, or no
//     credit if the balance no longer covers it.
func (s *Storage) OpenOrFindOrder(ctx context.Context, orderID, pubkey, username string, creditSats int64, within, inFlight time.Duration, after string) (*PurchaseSlot, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to begin transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }() // ErrTxDone after Commit is expected

	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext('cloistr-me purchase'), hashtext($1))`,
		pubkey+":"+username); err != nil {
		return nil, fmt.Errorf("purchase lock: %w", err)
	}
	var (
		id, invoice sql.NullString
		held        int64
		young       bool
	)
	err = tx.QueryRowContext(ctx, `
		SELECT order_id, invoice_id, CASE WHEN credit_held THEN credit_sats ELSE 0 END,
		       created_at > NOW() - make_interval(secs => $4) AND updated_at = created_at
		FROM address_orders
		WHERE pubkey = $1 AND username = $2 AND outcome = 'open'
		  AND created_at > NOW() - make_interval(secs => $3)
		  AND ($5 = '' OR created_at > (SELECT created_at FROM address_orders WHERE order_id = $5))
		ORDER BY created_at DESC, order_id DESC
		LIMIT 1
	`, pubkey, username, within.Seconds(), inFlight.Seconds(), after).Scan(&id, &invoice, &held, &young)
	switch {
	case err == nil && invoice.Valid:
		return &PurchaseSlot{Existing: &AwaitingOrder{OrderID: id.String, InvoiceID: invoice.String, CreditSats: held}}, tx.Commit()
	case err == nil && young:
		return &PurchaseSlot{InFlight: id.String}, tx.Commit()
	case err != nil && !errors.Is(err, sql.ErrNoRows):
		return nil, fmt.Errorf("failed to find an open order: %w", err)
	}

	// Open the order, taking the applied credit; full price if it is gone.
	if creditSats > 0 {
		err := deductCreditsTx(ctx, tx, pubkey, creditSats, CreditReasonOrderOpened, orderID)
		if errors.Is(err, ErrInsufficientCredits) {
			creditSats = 0
		} else if err != nil {
			return nil, err
		}
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO address_orders (order_id, pubkey, username, credit_sats, credit_held)
		VALUES ($1, $2, $3, $4, $5)
	`, orderID, pubkey, username, creditSats, creditSats > 0); err != nil {
		return nil, fmt.Errorf("failed to record order: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &PurchaseSlot{Opened: true, CreditSats: creditSats}, nil
}

// OrderInvoice returns an open order once it has an invoice, or nil; ended
// is true when its create failed (EndOrderAttempt) and no invoice will come.
func (s *Storage) OrderInvoice(ctx context.Context, orderID string) (order *AwaitingOrder, ended bool, err error) {
	var invoice sql.NullString
	var held int64
	err = s.db.QueryRowContext(ctx, `
		SELECT invoice_id, CASE WHEN credit_held THEN credit_sats ELSE 0 END, updated_at <> created_at
		FROM address_orders WHERE order_id = $1
	`, orderID).Scan(&invoice, &held, &ended)
	if err != nil {
		return nil, false, fmt.Errorf("failed to read order: %w", err)
	}
	if !invoice.Valid {
		return nil, ended, nil
	}
	return &AwaitingOrder{OrderID: orderID, InvoiceID: invoice.String, CreditSats: held}, false, nil
}

// EndOrderAttempt marks an order whose invoice create failed as no longer in
// progress, whether or not it held credit. It stays open: if BTCPay made the
// invoice anyway and it is paid, the webhook or the reconcile pass settles it.
// Nothing else touches updated_at between opening an order and recording its
// invoice except returning its credit, which also means the create is over.
func (s *Storage) EndOrderAttempt(ctx context.Context, orderID string) error {
	if _, err := s.db.ExecContext(ctx, `
		UPDATE address_orders SET updated_at = clock_timestamp()
		WHERE order_id = $1 AND invoice_id IS NULL
	`, orderID); err != nil {
		return fmt.Errorf("failed to end order attempt: %w", err)
	}
	return nil
}
