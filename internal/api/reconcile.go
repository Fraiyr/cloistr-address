package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/btcpay"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/storage"
)

// ReconcileCounts is what one reconcile pass did. Counts only: the loop's
// log line carries no pubkeys or names.
type ReconcileCounts struct {
	Checked        int // open orders with an invoice, looked up on BTCPay
	Registered     int // paid orders that got their name here
	Credited       int // paid orders that could not have the name, credited here
	CreditReturned int // unpaid expired or invalid orders whose held credit went back here
	PartPaid       int // expired orders whose part payment was credited here
	Failed         int // orders that could not be looked up or settled; retried next pass
}

// ReconcileOrders asks BTCPay about every open order with an invoice opened
// between maxAge and minAge ago, and ends the ones BTCPay has ended, through
// the same locked, once-only storage steps as the webhook:
//   - Settled, or Expired and paid in full late: SettleAddressOrder (the name,
//     or the paid sats as credit if the name is gone).
//   - Expired or Invalid: ReturnOrderCredit, and for an Expired invoice paid
//     in part, CreditOrderPartPayment. The order stays open for a late payment.
//
// Operator-approved 2026-12-29 (card #618): before this, only the webhook
// settled a paid order, so a lost webhook left a payer with neither the name
// nor their credit. minAge leaves a fresh order to its webhook first. A
// failing order is counted and left for the next pass; the others go on.
func (h *Handler) ReconcileOrders(ctx context.Context, minAge, maxAge time.Duration) (ReconcileCounts, error) {
	var n ReconcileCounts
	orders, err := h.store.OpenInvoicedOrders(ctx, minAge, maxAge)
	if err != nil {
		return n, err
	}
	var errs []error
	fail := func(o storage.OpenInvoicedOrder, step string, err error) {
		n.Failed++
		errs = append(errs, fmt.Errorf("order %s: %s: %w", o.OrderID, step, err))
	}
	for _, o := range orders {
		n.Checked++
		inv, err := h.btcpay.GetInvoice(ctx, o.InvoiceID)
		if err != nil {
			fail(o, "look up invoice", err)
			continue
		}
		paidInFull := inv.Status == btcpay.StatusSettled ||
			(inv.Status == btcpay.StatusExpired && inv.AdditionalStatus == btcpay.AdditionalStatusPaidLate)
		switch {
		case paidInFull:
			paidSats, err := inv.Sats()
			if err != nil {
				fail(o, "read amount", err)
				continue
			}
			res, err := h.store.SettleAddressOrder(ctx, o.OrderID, o.InvoiceID, h.cfg.Domain, paidSats)
			if err != nil {
				fail(o, "settle", err)
				continue
			}
			if res.Already {
				continue
			}
			if res.Outcome == storage.OrderRegistered {
				n.Registered++
				if lnAddr, _ := inv.Metadata[MetaLightningAddress].(string); lnAddr != "" && res.Address != nil {
					h.autoConfigureLightning(ctx, res.Address.ID, res.Address.Pubkey, &lnAddr, o.Username)
				}
			} else {
				n.Credited++
			}
		case inv.Status == btcpay.StatusExpired || inv.Status == btcpay.StatusInvalid:
			returned, err := h.store.ReturnOrderCredit(ctx, o.OrderID)
			if err != nil {
				fail(o, "return credit", err)
				continue
			}
			if returned > 0 {
				n.CreditReturned++
			}
			if inv.Status == btcpay.StatusExpired && inv.AdditionalStatus == btcpay.AdditionalStatusPaidPartial {
				paid, err := h.btcpay.PaidSats(ctx, o.InvoiceID)
				if err != nil {
					fail(o, "read part payment", err)
					continue
				}
				credited, err := h.store.CreditOrderPartPayment(ctx, o.OrderID, o.InvoiceID, paid)
				if err != nil {
					fail(o, "credit part payment", err)
					continue
				}
				if credited > 0 {
					n.PartPaid++
				}
			}
		}
	}
	if n.Registered+n.Credited+n.CreditReturned+n.PartPaid+n.Failed > 0 {
		slog.Info("reconciled open orders with BTCPay",
			"checked", n.Checked, "registered", n.Registered, "credited", n.Credited,
			"credit_returned", n.CreditReturned, "part_paid", n.PartPaid, "failed", n.Failed)
	}
	return n, errors.Join(errs...)
}
