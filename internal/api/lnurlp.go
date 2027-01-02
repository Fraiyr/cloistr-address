package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/metrics"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/nwc"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/outbound"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/storage"
)

// LNURLPConfigResponse represents the LNURL-pay initial response
type LNURLPConfigResponse struct {
	Tag            string `json:"tag"`
	Callback       string `json:"callback"`
	MinSendable    int64  `json:"minSendable"`    // millisatoshis
	MaxSendable    int64  `json:"maxSendable"`    // millisatoshis
	Metadata       string `json:"metadata"`       // JSON array of [type, content]
	CommentAllowed int    `json:"commentAllowed"` // max comment length
	AllowsNostr    bool   `json:"allowsNostr"`    // NIP-57 zap support
	NostrPubkey    string `json:"nostrPubkey,omitempty"`
}

// LNURLPCallbackResponse represents the invoice response
type LNURLPCallbackResponse struct {
	PR            string         `json:"pr"`                      // BOLT11 invoice
	Routes        []interface{}  `json:"routes"`                  // routing hints
	SuccessAction *SuccessAction `json:"successAction,omitempty"` // optional success action
}

// SuccessAction represents post-payment action
type SuccessAction struct {
	Tag     string `json:"tag"`
	Message string `json:"message,omitempty"`
	URL     string `json:"url,omitempty"`
}

// LNURLErrorResponse represents an error response
type LNURLErrorResponse struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// handleLNURLPConfig handles the initial LNURL-pay request
// GET /.well-known/lnurlp/:username
func (h *Handler) handleLNURLPConfig(c *gin.Context) {
	username := c.Param("username")
	ctx := c.Request.Context()

	// Look up the address
	addr, err := h.store.GetAddressByUsername(ctx, username, h.cfg.Domain)
	if err != nil {
		slog.Error("failed to get address for LNURLP", "username", username, "error", err)
		metrics.LNURLRequests.WithLabelValues("config", "error").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "Service error",
		})
		return
	}

	if addr == nil {
		metrics.LNURLRequests.WithLabelValues("config", "not_found").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "User not found",
		})
		return
	}

	// Get Lightning configuration
	lnConfig, err := h.store.GetLightningConfig(ctx, addr.ID)
	if err != nil {
		slog.Error("failed to get lightning config", "username", username, "error", err)
		metrics.LNURLRequests.WithLabelValues("config", "error").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "Service error",
		})
		return
	}

	// Check if Lightning is enabled
	if lnConfig == nil || !lnConfig.Enabled || lnConfig.Mode == "disabled" {
		metrics.LNURLRequests.WithLabelValues("config", "disabled").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "Lightning Address not configured for this user",
		})
		return
	}

	// Build callback URL
	scheme := "https"
	if c.Request.TLS == nil && strings.HasPrefix(c.Request.Host, "localhost") {
		scheme = "http"
	}
	callbackURL := fmt.Sprintf("%s://%s/.well-known/lnurlp/%s/callback",
		scheme, c.Request.Host, username)

	// Build metadata (required by LNURL spec)
	metadata := fmt.Sprintf("[[\"text/identifier\",\"%s@%s\"]]", username, h.cfg.Domain)

	response := LNURLPConfigResponse{
		Tag:            "payRequest",
		Callback:       callbackURL,
		MinSendable:    lnConfig.MinSendableMsats,
		MaxSendable:    lnConfig.MaxSendableMsats,
		Metadata:       metadata,
		CommentAllowed: lnConfig.CommentAllowed,
		AllowsNostr:    lnConfig.AllowsNostr,
		NostrPubkey:    addr.Pubkey,
	}

	metrics.LNURLRequests.WithLabelValues("config", "success").Inc()
	c.JSON(http.StatusOK, response)
}

// handleLNURLPCallback handles invoice generation requests
// GET /.well-known/lnurlp/:username/callback?amount=1000&comment=test
func (h *Handler) handleLNURLPCallback(c *gin.Context) {
	username := c.Param("username")
	ctx := c.Request.Context()

	// Parse amount (required, in millisatoshis)
	amountStr := c.Query("amount")
	if amountStr == "" {
		metrics.LNURLRequests.WithLabelValues("callback", "bad_request").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "Missing amount parameter",
		})
		return
	}

	var amount int64
	if _, err := fmt.Sscanf(amountStr, "%d", &amount); err != nil {
		metrics.LNURLRequests.WithLabelValues("callback", "bad_request").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "Invalid amount",
		})
		return
	}

	comment := c.Query("comment")

	// Look up the address
	addr, err := h.store.GetAddressByUsername(ctx, username, h.cfg.Domain)
	if err != nil {
		slog.Error("failed to get address for LNURLP callback", "username", username, "error", err)
		metrics.LNURLRequests.WithLabelValues("callback", "error").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "Service error",
		})
		return
	}

	if addr == nil {
		metrics.LNURLRequests.WithLabelValues("callback", "not_found").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "User not found",
		})
		return
	}

	// Get Lightning configuration
	lnConfig, err := h.store.GetLightningConfig(ctx, addr.ID)
	if err != nil || lnConfig == nil || !lnConfig.Enabled {
		metrics.LNURLRequests.WithLabelValues("callback", "disabled").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "Lightning Address not configured",
		})
		return
	}

	// Validate amount
	if amount < lnConfig.MinSendableMsats || amount > lnConfig.MaxSendableMsats {
		metrics.LNURLRequests.WithLabelValues("callback", "bad_request").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: fmt.Sprintf("Amount must be between %d and %d millisatoshis",
				lnConfig.MinSendableMsats, lnConfig.MaxSendableMsats),
		})
		return
	}

	if lnConfig.Mode == "proxy" || lnConfig.Mode == "nwc" {
		done, ok := h.forwardings.take(fmt.Sprint(addr.ID), c.ClientIP())
		if !ok {
			slog.Warn("too many forwardings at once", "username", username)
			metrics.LNURLRequests.WithLabelValues("callback", "busy").Inc()
			c.JSON(http.StatusOK, LNURLErrorResponse{Status: "ERROR", Reason: tooManyForwardings})
			return
		}
		defer done()
	}

	// Handle based on mode
	switch lnConfig.Mode {
	case "proxy":
		h.handleProxyInvoice(c, lnConfig.ProxyAddress, amount, comment)
	case "nwc":
		h.handleNWCInvoice(c, ctx, lnConfig, amount, comment, username)
	case "hosted":
		h.handleHostedInvoice(c)
	default:
		metrics.LNURLRequests.WithLabelValues("callback", "disabled").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "Lightning Address not configured",
		})
	}
}

// lookups makes the requests to payment providers. They are hosts the user or
// the provider names: see package outbound.
var lookups = outbound.NewClient()

// What the payer reads when forwarding fails. Never the provider's own words:
// they would go out under our name.
const (
	providerUnreachable = "Failed to reach payment provider"
	providerUnreadable  = "Invalid response from payment provider"
	providerRefused     = "The payment provider did not accept this payment"
)

// handleProxyInvoice fetches an invoice from the user's configured Lightning Address
func (h *Handler) handleProxyInvoice(c *gin.Context, proxyAddress string, amount int64, comment string) {
	invoice, reason, err := h.forwardedInvoice(c.Request.Context(), proxyAddress, amount, comment)
	if err != nil {
		slog.Error("Lightning forwarding failed", "address", proxyAddress, "error", err)
		metrics.LNURLRequests.WithLabelValues("callback", "proxy_error").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{Status: "ERROR", Reason: reason})
		return
	}
	metrics.LNURLRequests.WithLabelValues("callback", "success").Inc()
	c.JSON(http.StatusOK, invoice)
}

// forwardedInvoice asks proxyAddress's provider for an invoice. On an error,
// reason is what to tell the payer.
func (h *Handler) forwardedInvoice(ctx context.Context, proxyAddress string, amount int64, comment string) (invoice *LNURLPCallbackResponse, reason string, err error) {
	if !isValidLightningAddress(proxyAddress) {
		return nil, "Invalid proxy configuration", errors.New("not a Lightning address")
	}
	username, domain, _ := strings.Cut(proxyAddress, "@")
	ctx = outbound.WithoutOwnHosts(ctx, h.cfg.Domain)

	// Step 1: the provider's settings for this address.
	configURL := url.URL{Scheme: "https", Host: domain, Path: "/.well-known/lnurlp/" + username}
	body, err := outbound.Get(ctx, lookups, configURL.String())
	if err != nil {
		return nil, providerUnreachable, fmt.Errorf("settings: %w", err)
	}
	var config LNURLPConfigResponse
	if err := json.Unmarshal(body, &config); err != nil {
		return nil, providerUnreadable, fmt.Errorf("settings: %w", err)
	}

	// Step 2: the invoice, from the callback the provider names.
	callbackURL, err := url.Parse(config.Callback)
	if err != nil || callbackURL.Scheme != "https" || callbackURL.Host == "" {
		return nil, providerUnreadable, errors.New("callback is not an https address")
	}
	q := callbackURL.Query()
	q.Set("amount", fmt.Sprintf("%d", amount))
	if comment != "" && config.CommentAllowed > 0 {
		// Truncate comment if needed
		if len(comment) > config.CommentAllowed {
			comment = comment[:config.CommentAllowed]
		}
		q.Set("comment", comment)
	}
	callbackURL.RawQuery = q.Encode()
	body, err = outbound.Get(ctx, lookups, callbackURL.String())
	if err != nil {
		return nil, "Failed to generate invoice", fmt.Errorf("invoice: %w", err)
	}

	var answer struct {
		LNURLPCallbackResponse
		Status string `json:"status"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, "Failed to generate invoice", fmt.Errorf("invoice: %w", err)
	}
	if strings.EqualFold(answer.Status, "ERROR") {
		return nil, providerRefused, errors.New("the provider answered with an error")
	}
	if got, ok := invoiceMsats(answer.PR); !ok || got != amount {
		return nil, "Failed to generate invoice", fmt.Errorf("no invoice for %d msat in the answer (amount read: %d, %v)", amount, got, ok)
	}
	return &answer.LNURLPCallbackResponse, "", nil
}

// walletTime is how long a payer waits for the wallet and its relay. It ends
// well before the gateway's 30 s and the server's WriteTimeout, so that the
// payer gets Me's own answer and the failure is recorded.
const walletTime = 12 * time.Second

// handleNWCInvoice generates an invoice using Nostr Wallet Connect
func (h *Handler) handleNWCInvoice(c *gin.Context, ctx context.Context, lnConfig *storage.AddressLightning, amount int64, comment string, username string) {
	// Check if NWC encryption is configured
	if h.nwcEncryptor == nil {
		slog.Error("NWC encryptor not configured")
		metrics.LNURLRequests.WithLabelValues("callback", "nwc_error").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "NWC not configured on server",
		})
		return
	}

	// Check if NWC connection details are available
	if lnConfig.NWCSecretEncrypted == "" || lnConfig.NWCRelayURL == "" || lnConfig.NWCWalletPubkey == "" {
		slog.Error("NWC connection details missing", "username", username)
		metrics.LNURLRequests.WithLabelValues("callback", "nwc_error").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "NWC not configured for this user",
		})
		return
	}

	// Decrypt the NWC secret
	nwcSecret, err := h.nwcEncryptor.Decrypt(lnConfig.NWCSecretEncrypted)
	if err != nil {
		slog.Error("failed to decrypt NWC secret", "username", username, "error", err)
		metrics.LNURLRequests.WithLabelValues("callback", "nwc_error").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "Failed to process NWC configuration",
		})
		return
	}

	// Create NWC client
	nwcConfig := nwc.ConnectionConfig{
		WalletPubkey: lnConfig.NWCWalletPubkey,
		RelayURL:     lnConfig.NWCRelayURL,
		Secret:       nwcSecret,
	}

	client, err := nwc.NewClient(nwcConfig)
	if err != nil {
		slog.Error("failed to create NWC client", "username", username, "error", err)
		metrics.LNURLRequests.WithLabelValues("callback", "nwc_error").Inc()
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "Failed to connect to wallet",
		})
		return
	}

	walletCtx, cancel := context.WithTimeout(ctx, walletTime) // ctx itself stays good for the database
	defer cancel()

	// Connect to relay
	if err := client.Connect(walletCtx); err != nil {
		slog.Error("failed to connect to NWC relay", "username", username, "relay", lnConfig.NWCRelayURL, "error", err)
		metrics.LNURLRequests.WithLabelValues("callback", "nwc_error").Inc()
		h.recordNWCError(ctx, lnConfig.AddressID, err)
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "Failed to connect to wallet relay",
		})
		return
	}
	defer client.Close()

	// Build description
	description := fmt.Sprintf("Payment to %s@%s", username, h.cfg.Domain)
	if comment != "" {
		description = fmt.Sprintf("%s: %s", description, comment)
	}

	// Request invoice
	invoiceResp, err := client.MakeInvoice(walletCtx, nwc.MakeInvoiceRequest{
		Amount:      amount,
		Description: description,
		Expiry:      3600, // 1 hour expiry
	})
	if err == nil {
		if got, ok := invoiceMsats(invoiceResp.Invoice); !ok || got != amount {
			err = fmt.Errorf("the wallet's invoice is not for %d msat (amount read: %d, %v)", amount, got, ok)
		}
	}
	if err != nil {
		slog.Error("NWC make_invoice failed", "username", username, "error", err)
		metrics.LNURLRequests.WithLabelValues("callback", "nwc_error").Inc()
		h.recordNWCError(ctx, lnConfig.AddressID, err)
		c.JSON(http.StatusOK, LNURLErrorResponse{
			Status: "ERROR",
			Reason: "Failed to generate invoice from wallet",
		})
		return
	}

	// Update success tracking (best-effort, same reasoning as the error path).
	if uerr := h.store.UpdateNWCSuccess(ctx, lnConfig.AddressID); uerr != nil {
		slog.Warn("failed to record NWC success", "address_id", lnConfig.AddressID, "error", uerr)
	}

	slog.Info("NWC invoice generated",
		"username", username,
		"amount_msat", amount,
		"payment_hash", safePrefix(invoiceResp.PaymentHash),
	)

	metrics.LNURLRequests.WithLabelValues("callback", "nwc_success").Inc()
	c.JSON(http.StatusOK, LNURLPCallbackResponse{
		PR:     invoiceResp.Invoice,
		Routes: []interface{}{},
	})
}

// recordNWCError notes a wallet's failure. Best-effort: the payer already gets
// an error, but a failure here means the wallet's health history is wrong,
// which is worth a log line.
func (h *Handler) recordNWCError(ctx context.Context, addressID int64, err error) {
	if uerr := h.store.UpdateNWCError(ctx, addressID, err.Error()); uerr != nil {
		slog.Warn("failed to record NWC error", "address_id", addressID, "error", uerr)
	}
}

// handleHostedInvoice handles hosted Lightning mode (stub for future implementation)
func (h *Handler) handleHostedInvoice(c *gin.Context) {
	metrics.LNURLRequests.WithLabelValues("callback", "hosted_not_ready").Inc()
	c.JSON(http.StatusOK, LNURLErrorResponse{
		Status: "ERROR",
		Reason: "Hosted Lightning wallets coming soon",
	})
}
