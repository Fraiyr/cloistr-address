package btcpay

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/config"
)

// Client handles BTCPay Server API interactions
type Client struct {
	baseURL       string
	apiKey        string
	storeID       string
	webhookSecret string
	httpClient    *http.Client

	// Timeouts live on the client so tests can shrink them. Production values
	// come from the constants below; nothing else overrides them.
	budget         time.Duration
	attemptTimeout time.Duration
	retryWait      time.Duration
}

// InvoiceRequest represents a request to create an invoice
type InvoiceRequest struct {
	Amount   int64                  `json:"amount"`
	Currency string                 `json:"currency"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
	Checkout *InvoiceCheckout       `json:"checkout,omitempty"`
}

// InvoiceCheckout configures checkout behavior
type InvoiceCheckout struct {
	SpeedPolicy       string   `json:"speedPolicy,omitempty"`       // HighSpeed, MediumSpeed, LowMediumSpeed, LowSpeed
	PaymentMethods    []string `json:"paymentMethods,omitempty"`    // e.g., ["BTC-LightningNetwork"]
	ExpirationMinutes int      `json:"expirationMinutes,omitempty"` // Default 15
	RedirectURL       string   `json:"redirectURL,omitempty"`
}

// Invoice represents a BTCPay invoice response
type Invoice struct {
	ID                   string                 `json:"id"`
	StoreID              string                 `json:"storeId"`
	Amount               float64                `json:"amount,string"`
	Currency             string                 `json:"currency"`
	Status               string                 `json:"status"` // New, Processing, Expired, Invalid, Settled
	AdditionalStatus     string                 `json:"additionalStatus"`
	CreatedTime          int64                  `json:"createdTime"`
	ExpirationTime       int64                  `json:"expirationTime"`
	MonitoringExpiration int64                  `json:"monitoringExpiration"`
	CheckoutLink         string                 `json:"checkoutLink"`
	Metadata             map[string]interface{} `json:"metadata"`
}

// ErrNotInSats is an invoice priced in something other than sats, where sats
// were asked for.
var ErrNotInSats = errors.New("btcpay: invoice is not priced in sats")

// Sats is the invoice's price in sats. It refuses any other currency: the
// number of a 10 dollar invoice, taken for sats, would credit its buyer 10 sats.
func (i *Invoice) Sats() (int64, error) {
	if i.Currency != currencySats {
		return 0, fmt.Errorf("invoice %s, currency %q: %w", i.ID, i.Currency, ErrNotInSats)
	}
	return int64(i.Amount), nil
}

const currencySats = "SATS"

// InvoicePaymentMethod represents payment details for an invoice.
//
// BTCPay 2.x renamed the identifying field: it answers "paymentMethodId" with
// "BTC-LN", where 1.x answered "paymentMethod" with "BTC-LightningNetwork".
// Both are decoded so the BOLT11 is found whichever version is answering.
type InvoicePaymentMethod struct {
	PaymentMethodID   string `json:"paymentMethodId"` // BTCPay 2.x, e.g. "BTC-LN"
	PaymentMethod     string `json:"paymentMethod"`   // BTCPay 1.x, e.g. "BTC-LightningNetwork"
	Destination       string `json:"destination"`     // BOLT11 invoice for Lightning
	PaymentLink       string `json:"paymentLink"`
	Rate              string `json:"rate"`
	PaymentMethodPaid string `json:"paymentMethodPaid"`
	TotalPaid         string `json:"totalPaid"`
	Due               string `json:"due"`
	Amount            string `json:"amount"`
}

// IsLightning reports whether this payment method is BTC over Lightning, under
// either BTCPay's 2.x id ("BTC-LN") or its 1.x id ("BTC-LightningNetwork").
func (m InvoicePaymentMethod) IsLightning() bool {
	for _, id := range []string{m.PaymentMethodID, m.PaymentMethod} {
		switch id {
		case "BTC-LN", "BTC-LightningNetwork":
			return true
		}
	}
	return false
}

// Name is the method's id as BTCPay gave it: the 2.x id, else the 1.x one.
func (m InvoicePaymentMethod) Name() string {
	if m.PaymentMethodID != "" {
		return m.PaymentMethodID
	}
	return m.PaymentMethod
}

// LightningPaymentRequest returns the BOLT11 of the first Lightning payment
// method that carries one, or "" if there is none.
//
// Matching only the 1.x id is what broke purchases after the upgrade to
// BTCPay 2.4: the invoice HAD a BOLT11, listed under "BTC-LN", and every
// purchase answered with an empty payment request.
func LightningPaymentRequest(methods []InvoicePaymentMethod) string {
	for _, m := range methods {
		if m.IsLightning() && m.Destination != "" {
			return m.Destination
		}
	}
	return ""
}

// WebhookEvent represents a webhook notification from BTCPay
type WebhookEvent struct {
	DeliveryID         string                 `json:"deliveryId"`
	WebhookID          string                 `json:"webhookId"`
	OriginalDeliveryID string                 `json:"originalDeliveryId,omitempty"`
	IsRedelivery       bool                   `json:"isRedelivery"`
	Type               string                 `json:"type"` // InvoiceCreated, InvoiceReceivedPayment, InvoiceProcessing, InvoiceExpired, InvoiceSettled, InvoiceInvalid
	Timestamp          int64                  `json:"timestamp"`
	StoreID            string                 `json:"storeId"`
	InvoiceID          string                 `json:"invoiceId"`
	Metadata           map[string]interface{} `json:"metadata,omitempty"`
	ManuallyMarked     bool                   `json:"manuallyMarked,omitempty"`
	OverPaid           bool                   `json:"overPaid,omitempty"`
	AfterExpiration    bool                   `json:"afterExpiration,omitempty"` // InvoicePaymentSettled: paid after the invoice expired
}

// Invoice status constants
const (
	StatusNew        = "New"
	StatusProcessing = "Processing"
	StatusExpired    = "Expired"
	StatusInvalid    = "Invalid"
	StatusSettled    = "Settled"

	// AdditionalStatusPaidLate: an expired invoice paid in full afterwards.
	AdditionalStatusPaidLate = "PaidLate"
)

// Webhook event types
const (
	EventInvoiceCreated         = "InvoiceCreated"
	EventInvoiceReceivedPayment = "InvoiceReceivedPayment"
	EventInvoiceProcessing      = "InvoiceProcessing"
	EventInvoiceExpired         = "InvoiceExpired"
	EventInvoiceSettled         = "InvoiceSettled"
	EventInvoiceInvalid         = "InvoiceInvalid"
	EventInvoicePaymentSettled  = "InvoicePaymentSettled"
)

// NewClient creates a new BTCPay client
func NewClient(cfg config.BTCPayConfig) *Client {
	return &Client{
		baseURL:       strings.TrimSuffix(cfg.URL, "/"),
		apiKey:        cfg.APIKey,
		storeID:       cfg.StoreID,
		webhookSecret: cfg.WebhookSecret,
		httpClient: &http.Client{
			// Kept as a backstop only. The real bound is the per-attempt
			// context below, which is what makes a slow BTCPay fail inside the
			// edge proxy's patience rather than outside it.
			Timeout: 30 * time.Second,
		},
		budget:         invoiceBudget,
		attemptTimeout: perAttemptTimeout,
		retryWait:      transientRetryWait,
	}
}

// IsConfigured returns true if BTCPay is configured
func (c *Client) IsConfigured() bool {
	return c.baseURL != "" && c.apiKey != "" && c.storeID != ""
}

// Timeout budget for talking to BTCPay.
//
// # WHY THESE NUMBERS
//
// The old client had a single 30s http.Client timeout and no deadline of its
// own. That is LONGER than the edge proxy in front of this service is willing
// to wait, and the consequence was measured in production: a second-name
// purchase took 24.5s, this service logged a perfectly good HTTP 201 carrying a
// BOLT11 — and the user got an opaque "502 Bad Gateway", because the proxy had
// already given up. The invoice existed and nobody could pay it.
//
// An inner timeout longer than the outer one can only ever produce a gateway
// error instead of an error this service is able to explain. So the whole
// sequence is bounded well inside the edge budget, and we answer in our own
// words when it does not fit.
//
// Sizing: a healthy create measured 1.2s–7.7s against the production store, and
// BTCPay's own Lightning reply budget is 5s. On 2026-12-29, during a storage
// stall, LND missed that 5s, BTCPay answered the "payment method unavailable"
// 400, and the slowest purchase that still succeeded took 14.3s (card #618).
// So an attempt may take 9.5s (a 9.3s success after a 5s 400), one retry is
// made, and invoiceBudget fits a slow 400 plus a whole retry. With the
// payment-methods lookup the whole call stays inside the 30s route
// (PurchaseCallBudget, checked by TestBudget_FitsTheMeasuredSlowPurchase).
const (
	invoiceBudget      = 19500 * time.Millisecond
	perAttemptTimeout  = 9500 * time.Millisecond
	transientRetryWait = 500 * time.Millisecond

	// Hard cap on attempts, independent of the clock.
	//
	// A time-only guard is not enough: when BTCPay rejects FAST the loop fits
	// dozens of attempts inside the budget. A test measured 30 in 200ms. That
	// is a retry storm aimed at a Lightning node that is already struggling —
	// precisely the wrong response to the failure we are retrying.
	maxInvoiceAttempts = 2
)

// RouteTimeout is the cluster route's limit in front of Me (the OpenShift
// router's default 30 s; the cloistr-me-api route sets no timeout). A call
// that runs past it reaches the buyer as a gateway error, not Me's answer.
const RouteTimeout = 30 * time.Second

// paymentMethodsTimeout bounds the follow-up lookup of the BOLT11.
const paymentMethodsTimeout = 5 * time.Second

// AwaitingInvoiceTimeout bounds the look at a buyer's awaiting invoice
// (status and payment request) before a new purchase (!71). Two quick reads.
const AwaitingInvoiceTimeout = 3 * time.Second

// PurchaseCallBudget is the longest a purchase spends talking to BTCPay:
// the look at an awaiting invoice, the create (with its retry) and the
// payment-methods lookup.
const PurchaseCallBudget = AwaitingInvoiceTimeout + invoiceBudget + paymentMethodsTimeout

// ErrPaymentMethodUnavailable is BTCPay refusing to build the Lightning payment
// method because LND did not answer in time.
//
// Reported as HTTP 400 with a body naming the node timeout:
//
//	BTC-LN: NodeInfo failed to be fetched: The lightning node did not reply in
//	a timely manner
//
// This is TRANSIENT and, critically, NON-DESTRUCTIVE. Measured against the
// production store: ten creates yielding nine successes and one such 400 left
// exactly nine invoices behind. The failed attempt creates NOTHING, and that is
// what makes retrying it safe — a retry cannot leave a user holding duplicate
// invoices.
var ErrPaymentMethodUnavailable = errors.New("btcpay: lightning payment method unavailable")

// ErrInvoiceTimeout is BTCPay not answering an invoice create within our
// deadline. Seen while the Lightning node was still starting: the same
// transient trouble as ErrPaymentMethodUnavailable, so callers answer it the
// same way. It is still never retried here: unlike the 400, an abandoned create
// may have made an invoice server-side.
var ErrInvoiceTimeout = errors.New("btcpay: invoice create timed out")

// isTimeout reports whether a transport error was a deadline or client timeout,
// as opposed to, say, a refused connection.
func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var ne net.Error
	return errors.As(err, &ne) && ne.Timeout()
}

// isTransientLNFailure reports whether a BTCPay error response is the Lightning
// timeout above rather than a real rejection.
//
// Deliberately narrow. A blanket "retry any 400" would replay genuinely invalid
// requests, and would also retry failures that DO leave an invoice behind.
func isTransientLNFailure(status int, body string) bool {
	if status != http.StatusBadRequest {
		return false
	}
	return strings.Contains(body, "did not reply in a timely manner") ||
		strings.Contains(body, "Payment method unavailable")
}

// errorCode is what BTCPay's own codes look like, such as invoice-not-found.
var errorCode = regexp.MustCompile(`^[a-z][a-z0-9-]{1,60}$`)

// refused is the error for an answer that is not a success. It leaves out
// BTCPay's text, which quotes the order, and so a person, into our log.
func refused(status int, body []byte) error {
	var answer struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(body, &answer) != nil || !errorCode.MatchString(answer.Code) {
		return fmt.Errorf("BTCPay returned status %d, no code", status)
	}
	return fmt.Errorf("BTCPay returned status %d, code %s", status, answer.Code)
}

// send performs one BTCPay request within the caller's deadline.
func (c *Client) send(ctx context.Context, method, url string, body []byte) (int, []byte, error) {
	var rdr io.Reader
	if body != nil {
		rdr = bytes.NewReader(body)
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, url, rdr)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to create request: %w", err)
	}
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/json")
	}
	httpReq.Header.Set("Authorization", "token "+c.apiKey)

	resp, err := c.httpClient.Do(httpReq)
	if err != nil {
		return 0, nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, fmt.Errorf("failed to read response: %w", err)
	}
	return resp.StatusCode, respBody, nil
}

// InvoiceExpirationMinutes is how long an invoice made by CreateInvoice can
// be paid before it expires.
const InvoiceExpirationMinutes = 60

// CreateInvoice creates a new invoice for the specified amount in satoshis.
//
// Retries ONLY ErrPaymentMethodUnavailable, and only while the budget allows a
// whole further attempt. A timeout or transport failure is never retried:
// unlike the 400, a request abandoned mid-flight may already have created an
// invoice server-side, and retrying would mint a second one nobody asked for.
func (c *Client) CreateInvoice(ctx context.Context, amountSats int64, metadata map[string]interface{}) (*Invoice, error) {
	req := InvoiceRequest{
		Amount:   amountSats,
		Currency: currencySats,
		Metadata: metadata,
		Checkout: &InvoiceCheckout{
			SpeedPolicy:       "HighSpeed",                      // Immediate confirmation for Lightning
			PaymentMethods:    []string{"BTC-LightningNetwork"}, // Lightning only
			ExpirationMinutes: InvoiceExpirationMinutes,
		},
	}

	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, c.budget)
	defer cancel()

	url := fmt.Sprintf("%s/api/v1/stores/%s/invoices", c.baseURL, c.storeID)

	for attempt := 1; ; attempt++ {
		attemptCtx, attemptCancel := context.WithTimeout(ctx, c.attemptTimeout)
		status, respBody, err := c.send(attemptCtx, "POST", url, body)
		attemptCancel()

		if err != nil {
			if isTimeout(err) {
				return nil, fmt.Errorf("btcpay create invoice: %w: %w", ErrInvoiceTimeout, err)
			}
			return nil, fmt.Errorf("btcpay create invoice: %w", err)
		}

		if status == http.StatusOK || status == http.StatusCreated {
			var invoice Invoice
			if err := json.Unmarshal(respBody, &invoice); err != nil {
				return nil, fmt.Errorf("failed to unmarshal response: %w", err)
			}
			if attempt > 1 {
				slog.Info("btcpay invoice created after retry",
					"attempts", attempt, "invoice_id", invoice.ID)
			}
			return &invoice, nil
		}

		if !isTransientLNFailure(status, string(respBody)) {
			return nil, refused(status, respBody)
		}

		lastErr := fmt.Errorf("%w (attempt %d): %w", ErrPaymentMethodUnavailable, attempt, refused(status, respBody))
		slog.Warn("btcpay lightning unavailable, retrying if budget allows",
			"attempt", attempt, "status", status)

		if attempt >= maxInvoiceAttempts {
			return nil, lastErr
		}

		// Only start another attempt if a whole one still fits. Beginning one we
		// cannot finish burns the remaining budget and still fails.
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) < c.attemptTimeout+c.retryWait {
			return nil, lastErr
		}
		select {
		case <-time.After(c.retryWait):
		case <-ctx.Done():
			return nil, lastErr
		}
	}
}

// GetInvoice retrieves an invoice by ID
func (c *Client) GetInvoice(ctx context.Context, invoiceID string) (*Invoice, error) {
	ctx, cancel := context.WithTimeout(ctx, c.attemptTimeout)
	defer cancel()

	url := fmt.Sprintf("%s/api/v1/stores/%s/invoices/%s", c.baseURL, c.storeID, invoiceID)
	status, respBody, err := c.send(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, refused(status, respBody)
	}

	var invoice Invoice
	if err := json.Unmarshal(respBody, &invoice); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return &invoice, nil
}

// GetInvoicePaymentMethods retrieves payment methods for an invoice (includes BOLT11)
func (c *Client) GetInvoicePaymentMethods(ctx context.Context, invoiceID string) ([]InvoicePaymentMethod, error) {
	ctx, cancel := context.WithTimeout(ctx, paymentMethodsTimeout)
	defer cancel()

	url := fmt.Sprintf("%s/api/v1/stores/%s/invoices/%s/payment-methods", c.baseURL, c.storeID, invoiceID)
	status, respBody, err := c.send(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, refused(status, respBody)
	}

	var methods []InvoicePaymentMethod
	if err := json.Unmarshal(respBody, &methods); err != nil {
		return nil, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return methods, nil
}

// VerifyWebhookSignature verifies the HMAC-SHA256 signature of a webhook
func (c *Client) VerifyWebhookSignature(body []byte, signature string) bool {
	if c.webhookSecret == "" {
		return false
	}

	// BTCPay sends signature as "sha256=<hex>"
	signature = strings.TrimPrefix(signature, "sha256=")

	mac := hmac.New(sha256.New, []byte(c.webhookSecret))
	mac.Write(body)
	expectedMAC := hex.EncodeToString(mac.Sum(nil))

	return hmac.Equal([]byte(expectedMAC), []byte(signature))
}

// ParseWebhookEvent parses a webhook event from the request body
func (c *Client) ParseWebhookEvent(body []byte) (*WebhookEvent, error) {
	var event WebhookEvent
	if err := json.Unmarshal(body, &event); err != nil {
		return nil, fmt.Errorf("failed to unmarshal webhook: %w", err)
	}
	return &event, nil
}

// AdditionalStatusPaidPartial: an invoice paid in part.
const AdditionalStatusPaidPartial = "PaidPartial"

// PaidSats is what has been paid towards an invoice priced in SATS, by all
// payment methods together. BTCPay gives each method's totalPaid (the
// invoice's total, in that method's currency) and its rate to the invoice's
// currency; the largest product is taken, rounded down. It looks the invoice
// up first, since the rates alone do not say that currency is sats.
func (c *Client) PaidSats(ctx context.Context, invoiceID string) (int64, error) {
	invoice, err := c.GetInvoice(ctx, invoiceID)
	if err != nil {
		return 0, err
	}
	if _, err := invoice.Sats(); err != nil {
		return 0, err
	}
	methods, err := c.GetInvoicePaymentMethods(ctx, invoiceID)
	if err != nil {
		return 0, err
	}
	var paid int64
	for _, m := range methods {
		total, ok := new(big.Rat).SetString(m.TotalPaid)
		if !ok {
			return 0, fmt.Errorf("payment method %s: totalPaid %q", m.Name(), m.TotalPaid)
		}
		if total.Sign() == 0 {
			continue
		}
		rate, ok := new(big.Rat).SetString(m.Rate)
		if !ok || rate.Sign() <= 0 {
			return 0, fmt.Errorf("payment method %s: rate %q", m.Name(), m.Rate)
		}
		sats := new(big.Rat).Mul(total, rate)
		n := new(big.Int).Quo(sats.Num(), sats.Denom())
		if !n.IsInt64() {
			return 0, fmt.Errorf("payment method %s: %s sats", m.Name(), n)
		}
		if n.Int64() > paid {
			paid = n.Int64()
		}
	}
	return paid, nil
}
