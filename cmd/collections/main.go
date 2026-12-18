package main

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/razzie-cloud/collections/internal/app"
	"github.com/razzie-cloud/collections/internal/config"
	"github.com/razzie-cloud/collections/internal/db"
	"github.com/razzie-cloud/collections/internal/gatewayidentity"
	"github.com/razzie-cloud/collections/internal/health"
	"github.com/razzie-cloud/collections/internal/healthcheck"
	"github.com/razzie-cloud/collections/internal/logging"
	"github.com/razzie-cloud/collections/internal/store"
)

func run() error {
	cfg, err := config.Load(os.Args[1:], os.Getenv)
	if err != nil {
		return logging.Wrap("config", err)
	}
	if err := logging.SetupLevel("collections", cfg.LogLevel); err != nil {
		return logging.Wrap("logging", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	startup, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	uri, err := cfg.DatabaseURI(startup)
	if err != nil {
		return logging.Wrap("database_discovery", err)
	}
	database, err := sql.Open("pgx", uri)
	if err != nil {
		return logging.Wrap("postgres_open", err)
	}
	defer database.Close()
	database.SetMaxOpenConns(20)
	database.SetMaxIdleConns(4)
	database.SetConnMaxLifetime(30 * time.Minute)
	if err = database.PingContext(startup); err != nil {
		return logging.Wrap("postgres_connect", err)
	}
	if err = db.Migrate(startup, database); err != nil {
		return logging.Wrap("migrate_postgres", err)
	}
	storage := store.New(database, store.Limits{MaxJoins: cfg.MaxJoins, MaxRows: cfg.MaxRows, MaxCollections: cfg.MaxCollections, MaxOwnerBytes: cfg.MaxOwnerBytes})
	identity, err := gatewayidentity.New(startup, cfg.AccessGatewayURL, cfg.Origin)
	if err != nil {
		return logging.Wrap("gateway_identity", err)
	}
	monitor := health.New(health.Check{Name: "postgres", Ping: database.PingContext})
	handler, err := app.New(cfg, storage, identity, monitor)
	if err != nil {
		return logging.Wrap("app_init", err)
	}
	stopHealth := monitor.Start(ctx)
	defer stopHealth()
	server := &http.Server{
		Addr: cfg.Address(), Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
		MaxHeaderBytes: 32 << 10, ErrorLog: logging.ServerLogger(),
	}
	// Bind both listeners before serving either. A private bind failure aborts
	// startup; no partially enabled process is left accepting browser requests.
	publicListener, err := net.Listen("tcp", cfg.Address())
	if err != nil {
		return logging.Wrap("serve", err)
	}
	defer publicListener.Close()
	var private *http.Server
	var privateListener net.Listener
	if cfg.IngestPort != "" {
		privateListener, err = net.Listen("tcp", net.JoinHostPort("", cfg.IngestPort))
		if err != nil {
			return logging.Wrap("ingest_bind", err)
		}
		defer privateListener.Close()
		private = &http.Server{Handler: app.IngestionHandler(storage, cfg.Clients), ReadHeaderTimeout: 2 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 8 * time.Second, IdleTimeout: 15 * time.Second, MaxHeaderBytes: 8 << 10, ErrorLog: logging.ServerLogger()}
	}
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if private != nil {
			if err := private.Shutdown(shutdown); err != nil {
				_ = private.Close()
			}
		}
		if err := server.Shutdown(shutdown); err != nil {
			slog.Warn("Graceful shutdown failed", "event", "server.shutdown_failed", "error_kind", logging.Kind(err))
			_ = server.Close()
		}
	}()
	slog.Info("Server listening", "event", "server.listening", "address", cfg.Address())
	serveErrors := make(chan error, 2)
	go func() { serveErrors <- server.Serve(publicListener) }()
	if private != nil {
		go func() { serveErrors <- private.Serve(privateListener) }()
	}
	err = <-serveErrors
	stop()
	// Shutdown closes the listener before draining requests. Keep database and
	// verifier dependencies alive until all requests finish.
	<-shutdownDone
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return logging.Wrap("serve", err)
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck.Run())
	}
	// Configuration validates LOG_LEVEL after command-line overrides are applied.
	// A provisional INFO logger keeps configuration failures structured.
	_ = logging.Setup("collections")
	if err := run(); err != nil {
		slog.Error("Service failed", append([]any{"event", "server.failed"}, logging.ErrorAttrs(err)...)...)
		os.Exit(1)
	}
}
