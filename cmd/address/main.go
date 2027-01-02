package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/api"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/auditwatch"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/btcpay"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/config"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/logs"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/metrics"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/outbound"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/storage"
)

func main() {
	// Setup structured logging
	logs.Setup()

	slog.Info("starting cloistr-me")

	// Load configuration
	cfg, err := config.Load()
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	// Refuse to start on a rule that cannot be read, rather than drop it.
	if err := outbound.SetDenied(cfg.DeniedAddrs); err != nil {
		slog.Error("SAFEFETCH_DENIED_ADDRS", "error", err)
		os.Exit(1)
	}
	if err := outbound.SetOwnRelays(cfg.OwnRelays); err != nil {
		slog.Error("SAFEFETCH_ALLOWED_HOSTS", "error", err)
		os.Exit(1)
	}

	// Initialize storage backend
	store, err := storage.New(cfg.Database)
	if err != nil {
		slog.Error("failed to initialize storage", "error", err)
		os.Exit(1)
	}
	// Closing the pool on the way out has nothing to report to: the process is
	// exiting either way.
	defer func() { _ = store.Close() }()

	// Initialize metrics
	metrics.Init()

	// Initialize HTTP API handler
	handler := api.NewHandler(cfg, store)

	// Return the credit of orders that never got an invoice (the process
	// stopped in between), once that invoice would have expired.
	go sweepAbandonedOrders(store)

	// Settle paid orders whose webhook never arrived, and return the credit
	// of expired ones, by asking BTCPay (card #618, operator-approved).
	if cfg.BTCPay.URL != "" {
		go reconcileOrders(handler)
	}

	// Used NIP-98 events are kept a few minutes; drop the expired ones.
	go func() {
		for ; ; time.Sleep(10 * time.Minute) {
			if n, err := store.PruneNIP98Events(context.Background()); err != nil {
				slog.Warn("prune used NIP-98 events failed", "error", err)
			} else if n > 0 {
				slog.Debug("pruned used NIP-98 events", "count", n)
			}
		}
	}()

	// Check the admin record, and note its newest entry in the log.
	go func() {
		w := auditwatch.New(store)
		for ; ; time.Sleep(time.Hour) {
			w.Check(context.Background())
		}
	}()

	// Create router
	router := handler.Router()

	// Create HTTP server
	server := &http.Server{
		Addr:        cfg.Server.Address,
		Handler:     router,
		ReadTimeout: 15 * time.Second,
		// Long enough for a purchase's BTCPay calls (create with its retry,
		// then the payment-methods lookup) and the handler's database steps;
		// inside the 30 s route, so a slow purchase gets Me's own answer.
		WriteTimeout: btcpay.PurchaseCallBudget + 2*time.Second,
		IdleTimeout:  60 * time.Second,
		// net/http's own complaints name the caller's address.
		ErrorLog: slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
	}

	// Start HTTP server in goroutine
	go func() {
		slog.Info("starting HTTP server", "listen", cfg.Server.Address)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			slog.Error("HTTP server error", "error", err)
			os.Exit(1)
		}
	}()

	// Wait for shutdown signal
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	slog.Info("shutting down...")

	// Graceful shutdown with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		slog.Error("server shutdown error", "error", err)
	}

	slog.Info("shutdown complete")
}

// abandonedOrderAge is how long an order may go without an invoice before its
// credit is returned: the invoice lifetime, plus a margin.
const abandonedOrderAge = btcpay.InvoiceExpirationMinutes*time.Minute + 15*time.Minute

// sweepAbandonedOrders runs ReturnAbandonedOrderCredits at start and every
// 10 minutes. The process exits without stopping it.
func sweepAbandonedOrders(store *storage.Storage) {
	sweep := func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		n, sats, err := store.ReturnAbandonedOrderCredits(ctx, abandonedOrderAge)
		if n > 0 {
			slog.Info("returned credit of orders with no invoice", "orders", n, "amount_sats", sats)
		}
		if err != nil {
			slog.Error("failed to return credit of orders with no invoice", "error", err)
		}
	}
	sweep()
	for range time.Tick(10 * time.Minute) {
		sweep()
	}
}

// Reconcile window: an order gets reconcileMinAge for its webhook to arrive
// first, and is asked about until reconcileMaxAge (a late payment after
// expiry still settles in that time).
const (
	reconcileEvery  = 5 * time.Minute
	reconcileMinAge = 10 * time.Minute
	reconcileMaxAge = 7 * 24 * time.Hour
)

// reconcileOrders runs ReconcileOrders at start and every reconcileEvery. A
// pass logs counts only. The process exits without stopping it.
func reconcileOrders(h *api.Handler) {
	pass := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		if _, err := h.ReconcileOrders(ctx, reconcileMinAge, reconcileMaxAge); err != nil {
			slog.Error("reconcile with BTCPay left orders for the next pass", "error", err)
		}
	}
	pass()
	for range time.Tick(reconcileEvery) {
		pass()
	}
}
