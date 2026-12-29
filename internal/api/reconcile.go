package api

import (
	"context"
	"time"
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

// ReconcileOrders is a placeholder (tests first).
func (h *Handler) ReconcileOrders(ctx context.Context, minAge, maxAge time.Duration) (ReconcileCounts, error) {
	return ReconcileCounts{}, nil
}
