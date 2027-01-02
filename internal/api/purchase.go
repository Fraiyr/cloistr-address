package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	nameval "git.aegis-hq.xyz/coldforge/cloistr-common/username"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/auth"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/btcpay"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/storage"
)

// PurchaseQuoteRequest represents a quote request
type PurchaseQuoteRequest struct {
	Username string `json:"username" binding:"required"`
}

// PurchaseQuoteResponse represents a purchase quote
type PurchaseQuoteResponse struct {
	Username  string `json:"username"`
	Available bool   `json:"available"`
	// NO omitempty on the money fields. A free-tier name is priced at 0, and
	// omitempty drops a 0 int from the JSON entirely -- so the client received
	// no price_sats at all and rendered `quote.price_sats?.toLocaleString()`
	// as an empty string, showing a bare "sats" with a 0 total. A price of zero
	// is a real answer and has to be transmitted as one; "absent" and "free"
	// are different states and the UI cannot distinguish them otherwise.
	// Credits gets the same treatment: 0 credits is meaningful, not missing.
	PriceSats int64  `json:"price_sats"`
	Tier      string `json:"tier,omitempty"`
	Credits   int64  `json:"credits"` // User's available credits
	// Additional is true when this account has already claimed its one free
	// name, so a normally-free name is being charged the additional-address
	// price. The UI needs this to explain the charge; without it the user just
	// sees a number where they expected "Free".
	Additional bool `json:"additional"`
}

// PurchaseInvoiceRequest represents an invoice creation request
type PurchaseInvoiceRequest struct {
	Username         string  `json:"username" binding:"required"`
	UseCredits       bool    `json:"use_credits,omitempty"`          // Apply credits to reduce price
	LightningAddress *string `json:"lightning_address,omitempty"`    // Optional: auto-configure proxy Lightning Address on registration
}

// PurchaseInvoiceResponse represents a created invoice
type PurchaseInvoiceResponse struct {
	InvoiceID      string `json:"invoice_id"`
	Username       string `json:"username"`
	AmountSats     int64  `json:"amount_sats"`
	CreditsApplied int64  `json:"credits_applied,omitempty"`
	PaymentRequest string `json:"payment_request,omitempty"` // BOLT11 invoice
	ExpiresAt      string `json:"expires_at"`
}

// CreditBalanceResponse represents user's credit balance
type CreditBalanceResponse struct {
	BalanceSats int64 `json:"balance_sats"`
}

// getPurchaseQuote returns a quote for purchasing a username
// POST /api/v1/purchase/quote
func (h *Handler) getPurchaseQuote(c *gin.Context) {
	ctx := c.Request.Context()
	pubkey := auth.GetPubkey(c)

	var req PurchaseQuoteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return
	}

	username := req.Username

	// Validate format
	if !nameval.IsValidHumanName(username) {
		c.JSON(http.StatusOK, PurchaseQuoteResponse{
			Username:  username,
			Available: false,
		})
		return
	}

	// Check availability
	available, err := h.store.IsUsernameAvailableFor(ctx, username, pubkey)
	if err != nil {
		slog.Error("failed to check username", "username", username, "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Service error"})
		return
	}

	response := PurchaseQuoteResponse{
		Username:  username,
		Available: available,
	}

	if available {
		// Priced FOR THIS PUBKEY: one free real name per account, so a free-tier
		// name costs the additional-address price once the account has claimed
		// one. A swallowed lookup error would quote price_sats: 0, which is
		// indistinguishable from a genuinely free name and sends the user to a
		// "Claim Free" button that cannot work.
		priced, err := h.priceNameFor(ctx, username, pubkey)
		if errors.Is(err, storage.ErrNotForSale) {
			c.JSON(http.StatusOK, PurchaseQuoteResponse{Username: username, Available: false})
			return
		}
		if err != nil {
			slog.Error("failed to price name", "username", username, "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Service error"})
			return
		}
		response.PriceSats = priced.PriceSats
		response.Tier = priced.Tier
		response.Additional = priced.Additional

		// Credits are additive: failing to read them understates the discount but
		// never overstates what the user owes, so this one stays non-fatal.
		credits, err := h.store.GetCredits(ctx, pubkey)
		if err != nil {
			slog.Error("failed to get credits", "error", err)
		}
		response.Credits = credits
	}

	c.JSON(http.StatusOK, response)
}

// createPurchaseInvoice creates an invoice for purchasing a username
// Race-based: First payment to complete wins the registration
// POST /api/v1/purchase/invoice
func (h *Handler) createPurchaseInvoice(c *gin.Context) {
	steps := newStepTimer()
	ctx := c.Request.Context()
	pubkey := auth.GetPubkey(c)

	var req PurchaseInvoiceRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid request: " + err.Error()})
		return
	}

	username := req.Username

	// Validate optional Lightning Address up front so we reject a bad one
	// before taking payment.
	if req.LightningAddress != nil && *req.LightningAddress != "" {
		if !isValidLightningAddress(*req.LightningAddress) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "Invalid Lightning Address format"})
			return
		}
	}

	// Validate format
	if !nameval.IsValidHumanName(username) {
		c.JSON(http.StatusBadRequest, gin.H{"error": invalidNameReason(username)})
		return
	}

	// Check availability (informational - race may still occur)
	available, err := h.store.IsUsernameAvailableFor(ctx, username, pubkey)
	steps.mark("availability")
	if err != nil {
		slog.Error("failed to check username", "username", username, "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Service error"})
		return
	}
	if !available {
		c.JSON(http.StatusConflict, gin.H{"error": "Username not available"})
		return
	}

	// Price for THIS pubkey, matching the quote: the first real name on an
	// account is free, later ones are not. Charging off the length-only tier
	// here would hand out unlimited free names no matter what the quote said.
	priced, err := h.priceNameFor(ctx, username, pubkey)
	steps.mark("price")
	if errors.Is(err, storage.ErrNotForSale) {
		c.JSON(http.StatusConflict, gin.H{"error": notForSale})
		return
	}
	if err != nil {
		slog.Error("failed to price name", "username", username, "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Service error"})
		return
	}
	price := priced.PriceSats

	// Apply credits if requested
	var creditsApplied int64
	if req.UseCredits {
		credits, err := h.store.GetCredits(ctx, pubkey)
		if err != nil {
			slog.Error("failed to get credits", "error", err)
		} else if credits > 0 {
			if credits >= price {
				creditsApplied = price
			} else {
				creditsApplied = credits
			}
		}
	}

	finalPrice := price - creditsApplied

	// If fully covered by credits (or free), register immediately.
	// creditsApplied may be zero here for a free-tier name; only call DeductCredits
	// when there is actually something to deduct — an UPDATE…RETURNING with amount=0
	// against a pubkey that has no pubkey_credits row returns sql.ErrNoRows, which
	// DeductCredits maps to ErrInsufficientCredits, incorrectly blocking registration.
	if finalPrice == 0 {
		if creditsApplied > 0 {
			// Deduct credits before registering so the balance can't be double-spent.
			err = h.store.DeductCredits(ctx, pubkey, creditsApplied, "purchase_full", username)
			if err != nil {
				if errors.Is(err, storage.ErrInsufficientCredits) {
					credits, _ := h.store.GetCredits(ctx, pubkey)
					c.JSON(http.StatusBadRequest, gin.H{
						"error":          "Insufficient credits",
						"available_sats": credits,
						"required_sats":  creditsApplied,
					})
					return
				}
				slog.Error("failed to deduct credits", "error", err)
				c.JSON(http.StatusInternalServerError, gin.H{"error": "Service error"})
				return
			}
		}

		// Attempt registration
		addr, err := h.store.AtomicRegisterAddress(ctx, username, h.cfg.Domain, pubkey, false)
		if err != nil {
			if creditsApplied > 0 {
				// Refund credits only if we actually deducted some. A failed
				// refund silently costs the user sats, so it is logged at ERROR
				// with everything needed to replay it by hand.
				refund(ctx, h, pubkey, creditsApplied, "purchase_failed_refund", username)
			}
			slog.Error("failed to register address", "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Service error"})
			return
		}
		if addr == nil {
			// Username was taken in a race; refund any credits that were deducted.
			refunded := true
			if creditsApplied > 0 {
				refunded = refund(ctx, h, pubkey, creditsApplied, "username_taken_refund", username)
			}
			resp := gin.H{"error": "Username was taken"}
			if creditsApplied > 0 {
				// Only claim the refund when it actually landed. Telling a user
				// their credits are back when the write failed is worse than
				// telling them nothing.
				if refunded {
					resp["message"] = "Credits have been refunded to your account"
				} else {
					resp["message"] = "Your credits could not be refunded automatically — please contact support"
				}
			}
			c.JSON(http.StatusConflict, resp)
			return
		}

		steps.mark("register")
		slog.Info("registered address via credits", append([]any{
			"username", username,
			"pubkey", pubkey,
			"credits_used", creditsApplied,
		}, steps.attrs()...)...)

		// Auto-configure Lightning proxy if the caller provided an address.
		h.autoConfigureLightning(ctx, addr.ID, pubkey, req.LightningAddress, username)

		c.JSON(http.StatusCreated, gin.H{
			"success":        true,
			"username":       username,
			"credits_used":   creditsApplied,
			"message":        "Address registered successfully",
			"payment_method": "credits",
		})
		return
	}

	// Check if BTCPay is configured, before any credit is taken.
	if !h.btcpay.IsConfigured() {
		slog.Error("BTCPay not configured")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Payment system unavailable"})
		return
	}

	// One purchase, one payable invoice. In one short locked transaction:
	// use the buyer's order for this name that is under way, or open one.
	orderID, err := newOrderID()
	if err != nil {
		slog.Error("failed to make order id", "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Service error"})
		return
	}
	after := ""
	for attempt := 1; ; attempt++ {
		slot, err := h.store.OpenOrFindOrder(ctx, orderID, pubkey, username, creditsApplied,
			btcpay.InvoiceExpirationMinutes*time.Minute, inFlightOrderAge, after)
		if err != nil {
			slog.Error("failed to open order", "pubkey", pubkey, "username", username, "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Service error"})
			return
		}
		if slot.Opened {
			if slot.CreditSats < creditsApplied {
				// The credit was spent since it was read: full price.
				creditsApplied = 0
				finalPrice = price
			}
			break
		}
		existing := slot.Existing
		if slot.InFlight != "" {
			// Another request (a double press, a second tab) is creating
			// this name's invoice: wait for it rather than make a second.
			var ended bool
			existing, ended = h.waitForOrderInvoice(ctx, slot.InFlight)
			if ended && attempt < 3 {
				// Its create failed: go past it and open our own order.
				after = slot.InFlight
				continue
			}
			if existing == nil {
				c.JSON(http.StatusServiceUnavailable, gin.H{"error": "A purchase of this name is already being set up. Please try again in a moment.", "retries": true})
				return
			}
		}
		if h.answerAwaitingInvoice(c, existing, username) {
			return
		}
		if attempt >= 3 {
			c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Lightning is temporarily unavailable, please try again", "retries": true})
			return
		}
		after = existing.OrderID // that invoice cannot be used; go past it
	}

	// Create BTCPay invoice with metadata for webhook processing.
	// The lightning_address key is picked up by the webhook on settlement
	// to auto-configure a proxy row in address_lightning.
	metadata := map[string]interface{}{
		// Tagged explicitly. settlementKind() still infers "address" from a bare
		// username so invoices minted before this key existed keep settling.
		MetaKind:          KindAddress,
		MetaUsername:      username,
		MetaPubkey:        pubkey,
		MetaOrderID:       orderID,
		"credits_applied": creditsApplied,
		"original_price":  price,
	}
	if req.LightningAddress != nil && *req.LightningAddress != "" {
		metadata[MetaLightningAddress] = *req.LightningAddress
	}

	steps.mark("credits_and_order")
	invoice, err := h.btcpay.CreateInvoice(ctx, finalPrice, metadata)
	steps.mark("create_invoice")
	if err != nil {
		slog.Error("failed to create BTCPay invoice", append([]any{
			"username", username,
			"pubkey", pubkey,
			"amount", finalPrice,
			"error", err,
		}, steps.attrs()...)...)
		// Give the credit back, even if the buyer has gone: BTCPay may have
		// made the invoice anyway, and if it is ever paid the webhook settles
		// the order then.
		h.returnOrderCredit(context.WithoutCancel(ctx), orderID)
		// No invoice will come for this order: a press right after must not
		// wait for it.
		if err := h.store.EndOrderAttempt(context.WithoutCancel(ctx), orderID); err != nil {
			slog.Error("failed to end order attempt", "order_id", orderID, "error", err)
		}
		// Distinguish "the Lightning backend is having a moment" from "this
		// request was wrong". The first is transient, retrying genuinely works,
		// and 500 tells the user nothing they can act on. It is reported as 503
		// so the UI can say "try again" and mean it.
		writeInvoiceError(c, err)
		return
	}

	// Record the invoice on the order. If this fails the order is still
	// settled by the invoice's webhooks; only the abandoned-order sweep may
	// return its credit early, and settling takes it again if it is paid.
	if err := h.store.SetOrderInvoice(context.WithoutCancel(ctx), orderID, invoice.ID); err != nil {
		slog.Error("failed to record order invoice", "order_id", orderID, "invoice_id", invoice.ID, "error", err)
	}

	// Get payment methods to retrieve BOLT11 invoice
	steps.mark("record_invoice")
	methods, err := h.btcpay.GetInvoicePaymentMethods(ctx, invoice.ID)
	steps.mark("payment_methods")
	if err != nil {
		// Same answer as a missing payment request, but logged as what it is.
		slog.Error("failed to get the invoice's payment methods", append([]any{
			"username", username, "invoice_id", invoice.ID, "order_id", orderID, "error", err,
		}, steps.attrs()...)...)
		h.returnOrderCredit(context.WithoutCancel(ctx), orderID)
		writeInvoiceError(c, fmt.Errorf("invoice %s payment methods: %w: %w",
			invoice.ID, btcpay.ErrPaymentMethodUnavailable, err))
		return
	}
	paymentRequest := btcpay.LightningPaymentRequest(methods)
	// The page can only take a Lightning payment. Without a payment request
	// there is nothing to pay, so this is the same retryable 503 as a
	// Lightning timeout, with the credit given back. The invoice stays with
	// BTCPay; if it is ever paid, the webhook settles the order then.
	if paymentRequest == "" {
		slog.Error("invoice has no Lightning payment request", append([]any{
			"username", username, "invoice_id", invoice.ID, "order_id", orderID, "payment_methods", len(methods),
		}, steps.attrs()...)...)
		h.returnOrderCredit(context.WithoutCancel(ctx), orderID)
		writeInvoiceError(c, fmt.Errorf("invoice %s has no Lightning payment request: %w",
			invoice.ID, btcpay.ErrPaymentMethodUnavailable))
		return
	}

	slog.Info("created BTCPay invoice", append([]any{
		"username", username,
		"pubkey", pubkey,
		"amount_sats", finalPrice,
		"credits_applied", creditsApplied,
		"invoice_id", invoice.ID,
	}, steps.attrs()...)...)

	response := PurchaseInvoiceResponse{
		InvoiceID:      invoice.ID,
		Username:       username,
		AmountSats:     finalPrice,
		CreditsApplied: creditsApplied,
		PaymentRequest: paymentRequest,
		ExpiresAt:      time.Unix(invoice.ExpirationTime, 0).Format(time.RFC3339),
	}

	c.JSON(http.StatusCreated, response)
}

// getCredits returns the user's credit balance
// GET /api/v1/credits
func (h *Handler) getCredits(c *gin.Context) {
	ctx := c.Request.Context()
	pubkey := auth.GetPubkey(c)

	credits, err := h.store.GetCredits(ctx, pubkey)
	if err != nil {
		slog.Error("failed to get credits", "pubkey", pubkey, "error", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Service error"})
		return
	}

	c.JSON(http.StatusOK, CreditBalanceResponse{
		BalanceSats: credits,
	})
}

// withdrawCredits refuses every withdrawal, before touching the balance: there
// is no payout behind it, so accepting one would take the credits and pay nobody.
// POST /api/v1/credits/withdraw
func (h *Handler) withdrawCredits(c *gin.Context) {
	c.JSON(http.StatusServiceUnavailable, gin.H{
		"error": "Withdrawals are not available yet. Your credits have not been touched, and you can still spend them on addresses.",
		"code":  "withdrawals_unavailable",
	})
}

// refund returns credits that were deducted for a purchase that then failed.
//
// It reports whether the credits actually went back. Every call site used to
// ignore the error, so a failed refund left the user short with nothing in the
// logs to reconcile from — and one of them told the user "Credits have been
// refunded" regardless. The ERROR line carries enough to replay the credit by
// hand.
// newOrderID names an address order. It travels in the invoice metadata.
func newOrderID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "ord_" + hex.EncodeToString(b), nil
}

// returnOrderCredit gives an order's credit back. A failure is logged at
// ERROR: the credit stays with the order, and the invoice's expiry webhook
// tries again.
func (h *Handler) returnOrderCredit(ctx context.Context, orderID string) {
	returned, err := h.store.ReturnOrderCredit(ctx, orderID)
	if err != nil {
		slog.Error("failed to return order credit", "order_id", orderID, "error", err)
		return
	}
	if returned > 0 {
		slog.Info("order credit returned", "order_id", orderID, "amount_sats", returned)
	}
}

func refund(ctx context.Context, h *Handler, pubkey string, amount int64, reason, username string) bool {
	if err := h.store.AddCredits(ctx, pubkey, amount, reason, username); err != nil {
		slog.Error("REFUND FAILED - credits owed to user",
			"pubkey", pubkey,
			"amount_sats", amount,
			"reason", reason,
			"username", username,
			"error", err,
		)
		return false
	}
	return true
}

// autoConfigureLightning creates a proxy Lightning Address row for a newly
// registered address. Best-effort: a failure here means the user has to
// configure lightning manually via PUT /api/v1/addresses/lightning, which is
// no worse than the status quo. We log at WARN, not ERROR, because the address
// itself was registered successfully.
func (h *Handler) autoConfigureLightning(ctx context.Context, addressID int64, owner string, lnAddress *string, username string) {
	if lnAddress == nil || *lnAddress == "" {
		return
	}
	err := h.store.UpsertLightningConfig(ctx, addressID, owner, "proxy", *lnAddress)
	if err != nil {
		slog.Warn("failed to auto-configure lightning proxy on registration",
			"address_id", addressID,
			"username", username,
			"lightning_address", *lnAddress,
			"error", err,
		)
		return
	}
	slog.Info("auto-configured lightning proxy on registration",
		"username", username,
		"lightning_address", *lnAddress,
	)
}

// answerAwaitingInvoice answers a repeat purchase with the buyer's invoice
// for the name that still awaits payment, and reports whether it answered.
// An invoice already paid and being confirmed answers 409 instead: a second
// invoice would take the money twice. An expired or invalid one is left to
// its webhook, and the purchase goes ahead with a new order.
func (h *Handler) answerAwaitingInvoice(c *gin.Context, order *storage.AwaitingOrder, username string) bool {
	ctx := c.Request.Context()
	lookup, cancel := context.WithTimeout(ctx, btcpay.AwaitingInvoiceTimeout)
	defer cancel()
	invoice, err := h.btcpay.GetInvoice(lookup, order.InvoiceID)
	if err != nil {
		slog.Error("failed to look up the awaiting invoice", "invoice_id", order.InvoiceID, "order_id", order.OrderID, "error", err)
		writeInvoiceError(c, fmt.Errorf("look up awaiting invoice %s: %w: %w", order.InvoiceID, btcpay.ErrPaymentMethodUnavailable, err))
		return true
	}
	switch invoice.Status {
	case btcpay.StatusNew:
		amountSats, err := invoice.Sats()
		if err != nil {
			slog.Error("the awaiting invoice is not in sats", "invoice_id", order.InvoiceID, "order_id", order.OrderID, "error", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Service error"})
			return true
		}
		methods, err := h.btcpay.GetInvoicePaymentMethods(lookup, order.InvoiceID)
		if err != nil {
			slog.Error("failed to get the awaiting invoice's payment methods", "invoice_id", order.InvoiceID, "order_id", order.OrderID, "error", err)
			writeInvoiceError(c, fmt.Errorf("awaiting invoice %s payment methods: %w: %w", order.InvoiceID, btcpay.ErrPaymentMethodUnavailable, err))
			return true
		}
		pr := btcpay.LightningPaymentRequest(methods)
		if pr == "" {
			// BTCPay answered, and this invoice will never be payable: give
			// its order's credit back (once) and let a new purchase go ahead.
			// The old invoice stays with BTCPay; if it is ever paid, the
			// webhook or the reconcile pass still settles it once.
			slog.Warn("awaiting invoice has no Lightning payment request; opening a new order",
				"invoice_id", order.InvoiceID, "order_id", order.OrderID)
			h.returnOrderCredit(context.WithoutCancel(ctx), order.OrderID)
			return false
		}
		slog.Info("returned the invoice still awaiting payment", "invoice_id", order.InvoiceID, "order_id", order.OrderID)
		c.JSON(http.StatusCreated, PurchaseInvoiceResponse{
			InvoiceID:      order.InvoiceID,
			Username:       username,
			AmountSats:     amountSats,
			CreditsApplied: order.CreditSats,
			PaymentRequest: pr,
			ExpiresAt:      time.Unix(invoice.ExpirationTime, 0).Format(time.RFC3339),
		})
		return true
	case btcpay.StatusProcessing, btcpay.StatusSettled:
		c.JSON(http.StatusConflict, gin.H{"error": "A payment for this name is already being confirmed. It can take a few minutes."})
		return true
	}
	return false
}

// inFlightOrderAge: an open order with no invoice yet, younger than this, is
// another request still creating its invoice. Older, it was abandoned (the
// sweep returns its credit) and a new order opens.
const inFlightOrderAge = btcpay.PurchaseCallBudget + 5*time.Second

// waitForOrderInvoice waits for another request to record its order's
// invoice, as long as a create can take, and returns it; ended is true as
// soon as that request's create failed.
func (h *Handler) waitForOrderInvoice(ctx context.Context, orderID string) (order *storage.AwaitingOrder, ended bool) {
	deadline := time.Now().Add(btcpay.PurchaseCallBudget - btcpay.AwaitingInvoiceTimeout)
	for {
		o, ended, err := h.store.OrderInvoice(ctx, orderID)
		if err == nil && (o != nil || ended) {
			return o, ended
		}
		if time.Now().After(deadline) {
			return nil, false
		}
		select {
		case <-ctx.Done():
			return nil, false
		case <-time.After(200 * time.Millisecond):
		}
	}
}
