// Package nwc implements NIP-47 Nostr Wallet Connect client
package nwc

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

	"github.com/nbd-wtf/go-nostr"
	"github.com/nbd-wtf/go-nostr/nip04"
	"github.com/nbd-wtf/go-nostr/nip44"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/outbound"
)

// NWC event kinds (NIP-47)
const (
	KindNWCRequest  = 23194
	KindNWCResponse = 23195
	KindNWCInfo     = 13194
)

// Common errors
var (
	ErrInvalidURI   = errors.New("invalid NWC connection URI")
	ErrTimeout      = errors.New("NWC request timeout")
	ErrNoResponse   = errors.New("no response from wallet")
	ErrWalletError  = errors.New("wallet returned error")
	ErrEncryption   = errors.New("encryption/decryption failed")
	ErrNotConnected = errors.New("not connected to relay")
	ErrBadResponse  = errors.New("unreadable response from wallet")
)

// ConnectionConfig holds parsed NWC connection details
type ConnectionConfig struct {
	WalletPubkey string
	RelayURL     string
	Secret       string // 32-byte hex secret for signing/encryption
}

// Client is a NIP-47 Nostr Wallet Connect client
type Client struct {
	config       ConnectionConfig
	clientPubkey string
	clientSecret string
	relay        *nostr.Relay
	http         *http.Client // opens the WebSocket
	useNIP44     bool         // Whether to use NIP-44 (true) or NIP-04 (false) encryption
}

// MakeInvoiceRequest represents a make_invoice request
type MakeInvoiceRequest struct {
	Amount      int64  `json:"amount"`                // Amount in millisatoshis
	Description string `json:"description,omitempty"` // Invoice description
	Expiry      int64  `json:"expiry,omitempty"`      // Invoice expiry in seconds
}

// MakeInvoiceResponse represents a make_invoice response
type MakeInvoiceResponse struct {
	Invoice     string `json:"invoice"`      // BOLT-11 invoice string
	PaymentHash string `json:"payment_hash"` // Payment hash
}

// NWCRequest is the NIP-47 request payload structure
type NWCRequest struct {
	Method string      `json:"method"`
	Params interface{} `json:"params"`
}

// NWCResponse is the NIP-47 response payload structure
type NWCResponse struct {
	ResultType string          `json:"result_type"`
	Error      *NWCError       `json:"error,omitempty"`
	Result     json.RawMessage `json:"result,omitempty"`
}

// NWCError represents an error from the wallet
type NWCError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// ParseConnectionURI parses a nostr+walletconnect:// URI
func ParseConnectionURI(uri string) (*ConnectionConfig, error) {
	// Format: nostr+walletconnect://<wallet_pubkey>?relay=<relay_url>&secret=<secret>
	if !strings.HasPrefix(uri, "nostr+walletconnect://") {
		return nil, fmt.Errorf("%w: must start with nostr+walletconnect://", ErrInvalidURI)
	}

	// Remove the scheme
	withoutScheme := strings.TrimPrefix(uri, "nostr+walletconnect://")

	// Split pubkey from query params
	parts := strings.SplitN(withoutScheme, "?", 2)
	if len(parts) != 2 {
		return nil, fmt.Errorf("%w: missing query parameters", ErrInvalidURI)
	}

	walletPubkey := parts[0]
	if len(walletPubkey) != 64 {
		return nil, fmt.Errorf("%w: invalid wallet pubkey length", ErrInvalidURI)
	}

	// Parse query parameters
	params, err := url.ParseQuery(parts[1])
	if err != nil {
		return nil, fmt.Errorf("%w: invalid query parameters: %v", ErrInvalidURI, err)
	}

	relayURL := params.Get("relay")
	if relayURL == "" {
		return nil, fmt.Errorf("%w: missing relay parameter", ErrInvalidURI)
	}
	if !strings.HasPrefix(nostr.NormalizeURL(relayURL), "wss://") {
		return nil, fmt.Errorf("%w: the relay must start with wss://", ErrInvalidURI)
	}

	secret := params.Get("secret")
	if secret == "" {
		return nil, fmt.Errorf("%w: missing secret parameter", ErrInvalidURI)
	}
	if len(secret) != 64 {
		return nil, fmt.Errorf("%w: invalid secret length", ErrInvalidURI)
	}

	return &ConnectionConfig{
		WalletPubkey: walletPubkey,
		RelayURL:     relayURL,
		Secret:       secret,
	}, nil
}

// The wallet's relay is a host the user names: see package outbound.
var relayHTTP = outbound.NewWebSocketClient()

// NewClient creates a new NWC client from a connection config
func NewClient(config ConnectionConfig) (*Client, error) {
	// Use the secret as the private key for the client
	pubkey, err := nostr.GetPublicKey(config.Secret)
	if err != nil {
		return nil, fmt.Errorf("invalid secret: %w", err)
	}

	return &Client{
		config:       config,
		clientPubkey: pubkey,
		clientSecret: config.Secret,
		http:         relayHTTP,
		useNIP44:     true, // Default to NIP-44, will fallback to NIP-04 if needed
	}, nil
}

// NewClientFromURI creates a new NWC client from a connection URI
func NewClientFromURI(uri string) (*Client, error) {
	config, err := ParseConnectionURI(uri)
	if err != nil {
		return nil, err
	}
	return NewClient(*config)
}

// Connect establishes a connection to the relay
func (c *Client) Connect(ctx context.Context) error {
	relay, err := nostr.RelayConnect(ctx, c.config.RelayURL, nostr.WithHTTPClient(c.http))
	if err != nil {
		// Errors of the request itself come from package outbound. Of the rest,
		// all but the status quote the relay's headers.
		var request *url.Error
		if !errors.As(err, &request) && !strings.Contains(err.Error(), "expected handshake response status code") {
			return errors.New("the relay did not open a WebSocket")
		}
		return fmt.Errorf("failed to connect to relay: %w", err)
	}
	c.relay = relay
	return nil
}

// Close closes the relay connection
func (c *Client) Close() {
	if c.relay != nil {
		// Close() has no error to return to its caller, and a failed close on a
		// relay we are done with changes nothing.
		_ = c.relay.Close()
	}
}

// MakeInvoice requests the wallet to create a new invoice
func (c *Client) MakeInvoice(ctx context.Context, req MakeInvoiceRequest) (*MakeInvoiceResponse, error) {
	if c.relay == nil {
		return nil, ErrNotConnected
	}

	// Create the request payload
	nwcReq := NWCRequest{
		Method: "make_invoice",
		Params: req,
	}

	// Send request and wait for response
	response, err := c.sendRequest(ctx, nwcReq)
	if err != nil {
		return nil, err
	}

	// Parse the result
	var invoiceResp MakeInvoiceResponse
	if err := json.Unmarshal(response.Result, &invoiceResp); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	return &invoiceResp, nil
}

// sendRequest sends an NWC request and waits for the response
func (c *Client) sendRequest(ctx context.Context, req NWCRequest) (*NWCResponse, error) {
	// Marshal the request
	reqJSON, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// Encrypt the payload
	encrypted, err := c.encrypt(string(reqJSON))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrEncryption, err)
	}

	// Create the request event
	event := nostr.Event{
		Kind:      KindNWCRequest,
		Content:   encrypted,
		CreatedAt: nostr.Timestamp(time.Now().Unix()),
		Tags: nostr.Tags{
			{"p", c.config.WalletPubkey},
		},
	}

	// Sign the event
	if err := event.Sign(c.clientSecret); err != nil {
		return nil, fmt.Errorf("failed to sign event: %w", err)
	}

	// Subscribe to responses before sending
	respChan := make(chan *NWCResponse, 1)
	errChan := make(chan error, 1)

	// Create subscription for the response
	filters := []nostr.Filter{{
		Kinds:   []int{KindNWCResponse},
		Authors: []string{c.config.WalletPubkey},
		Tags:    nostr.TagMap{"e": []string{event.ID}},
	}}

	sub, err := c.relay.Subscribe(ctx, filters)
	if err != nil {
		return nil, fmt.Errorf("failed to subscribe: %w", err)
	}
	defer sub.Unsub()

	// Handle incoming events
	read := make(chan struct{})
	go func() {
		defer close(read)
		c.readResponses(sub.Events, respChan, errChan)
	}()

	// Publish the request. The wallet's answer is what counts: it may come
	// before the relay's OK, or without one.
	published := make(chan error, 1)
	go func() { published <- c.relay.Publish(ctx, event) }()

	resp, err := awaitResponse(ctx, respChan, errChan, published, c.relay.IsConnected)
	if err != nil {
		resp, err = orLateResponse(respChan, err, func() {
			sub.Unsub() // ends the reader
			<-read
		})
	}
	if err != nil {
		return nil, err
	}
	if resp.Error != nil {
		return nil, fmt.Errorf("%w: %s", ErrWalletError, knownCode(resp.Error.Code))
	}
	return resp, nil
}

// orLateResponse is the response that came at the same moment as err, or was
// still being read then; without one it is err. endReader returns when no
// response can be added any more.
func orLateResponse(respChan <-chan *NWCResponse, err error, endReader func()) (*NWCResponse, error) {
	endReader()
	select {
	case resp := <-respChan:
		return resp, nil
	default:
		return nil, err
	}
}

// awaitResponse waits for the wallet's response, or for what ends the wait. If
// both are there, select takes either: see orLateResponse.
func awaitResponse(ctx context.Context, respChan <-chan *NWCResponse, errChan, published <-chan error, connected func() bool) (*NWCResponse, error) {
	timeout := time.After(30 * time.Second)
	for {
		select {
		case resp := <-respChan:
			return resp, nil
		case err := <-errChan:
			return nil, err
		case err := <-published:
			if err == nil || errors.Is(err, nostr.ErrNoOK) && connected() {
				continue // the wallet can still answer
			}
			if reason, refused := strings.CutPrefix(err.Error(), "msg: "); refused { // go-nostr's mark for the relay's own words
				return nil, fmt.Errorf("the relay refused the request: %s", knownReason(reason))
			}
			// Not sent again, also if it may have arrived (ErrNoOK): the answer
			// would come on the connection that is gone. The payer's next try
			// makes a new invoice, and one that nobody was shown just expires.
			return nil, fmt.Errorf("failed to publish request: %w", err)
		case <-timeout:
			return nil, ErrTimeout
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// knownCode is code if NIP-47 defines it. Wallet and relay are strangers, and
// what they write can name a person: none of it goes into an error, and so
// into the log, but the words the protocol defines.
func knownCode(code string) string {
	switch code {
	case "RATE_LIMITED", "NOT_IMPLEMENTED", "INSUFFICIENT_BALANCE", "QUOTA_EXCEEDED", "RESTRICTED", "UNAUTHORIZED",
		"INTERNAL", "UNSUPPORTED_ENCRYPTION", "OTHER", "PAYMENT_FAILED", "NOT_FOUND":
		return code
	}
	return "unknown code"
}

// knownReason is the prefix of a relay's refusal if NIP-01 or NIP-42 defines it.
func knownReason(reason string) string {
	switch prefix, _, _ := strings.Cut(reason, ":"); prefix {
	case "duplicate", "pow", "blocked", "rate-limited", "invalid", "restricted", "mute", "error", "auth-required":
		return prefix
	}
	return "no known reason"
}

// readResponses sends the first readable response to respChan. It runs in its
// own goroutine on content the wallet chose, where a panic would end the whole
// process, so a panic is reported on errChan instead. Both channels need room
// for one value.
func (c *Client) readResponses(events <-chan *nostr.Event, respChan chan<- *NWCResponse, errChan chan<- error) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("panic reading wallet response", "panic", p)
			errChan <- ErrBadResponse
		}
	}()
	for ev := range events {
		resp, err := c.handleResponse(ev)
		if err != nil {
			slog.Debug("failed to handle response", "error", err)
			continue
		}
		respChan <- resp
		return
	}
}

// handleResponse decrypts and parses a response event
func (c *Client) handleResponse(event *nostr.Event) (*NWCResponse, error) {
	// A wallet may answer a NIP-44 request in NIP-04. Read the reply either
	// way, without changing how the client encrypts: that is shared by every
	// request on the client, and one reply is not a reason to downgrade them.
	decrypted, err := c.decrypt(event.Content, c.useNIP44)
	if err != nil && c.useNIP44 {
		decrypted, err = c.decrypt(event.Content, false)
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrEncryption, err)
	}

	// Parse the response
	var resp NWCResponse
	if err := json.Unmarshal([]byte(decrypted), &resp); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	return &resp, nil
}

// encrypt encrypts content for the wallet using NIP-44 or NIP-04
func (c *Client) encrypt(content string) (string, error) {
	if c.useNIP44 {
		// NIP-44 encryption
		conversationKey, err := nip44.GenerateConversationKey(c.config.WalletPubkey, c.clientSecret)
		if err != nil {
			return "", err
		}
		return nip44.Encrypt(content, conversationKey)
	}

	// NIP-04 encryption (fallback) - compute shared secret first
	sharedSecret, err := nip04.ComputeSharedSecret(c.config.WalletPubkey, c.clientSecret)
	if err != nil {
		return "", err
	}
	return nip04.Encrypt(content, sharedSecret)
}

// decrypt decrypts content from the wallet using NIP-44 or NIP-04
func (c *Client) decrypt(content string, useNIP44 bool) (string, error) {
	if useNIP44 {
		// NIP-44 decryption
		conversationKey, err := nip44.GenerateConversationKey(c.config.WalletPubkey, c.clientSecret)
		if err != nil {
			return "", err
		}
		return decryptNIP44(content, conversationKey)
	}

	// NIP-04 decryption (fallback) - compute shared secret first
	sharedSecret, err := nip04.ComputeSharedSecret(c.config.WalletPubkey, c.clientSecret)
	if err != nil {
		return "", err
	}
	return decryptNIP04(content, sharedSecret)
}

// SetEncryptionMode sets whether to use NIP-44 (true) or NIP-04 (false)
func (c *Client) SetEncryptionMode(useNIP44 bool) {
	c.useNIP44 = useNIP44
}

// GetConfig returns the connection configuration
func (c *Client) GetConfig() ConnectionConfig {
	return c.config
}
