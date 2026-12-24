// Command adsb-explorer serves a web UI for locally received aircraft.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"adsb-explorer/internal/auth"
	"adsb-explorer/internal/config"
	"adsb-explorer/internal/decoder"
	"adsb-explorer/internal/feed"
	"adsb-explorer/internal/history"
	"adsb-explorer/internal/lookup"
	"adsb-explorer/internal/server"
	"adsb-explorer/web"
)

// shutdownTimeout leaves room for the history flush within Docker's 10s.
const shutdownTimeout = 5 * time.Second

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "error", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", config.DefaultPath, "path to the JSON config file")
	reset := flag.Bool("reset-password", false, "generate a new admin password and exit")
	flag.Parse()
	if flag.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", flag.Arg(0))
	}

	explicit := false
	flag.Visit(func(f *flag.Flag) { explicit = explicit || f.Name == "config" })
	cfg, err := config.Load(*configPath, explicit)
	if err != nil {
		return err
	}

	if *reset {
		path, err := auth.ResetPassword(cfg.DataDir, auth.Options{})
		if err != nil {
			return fmt.Errorf("reset password: %w", err)
		}
		slog.Info("generated new admin password; restart the service to apply it", "file", path)
		return nil
	}

	authService, err := auth.New(cfg.DataDir, auth.Options{})
	if err != nil {
		return fmt.Errorf("set up auth: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	monitor := decoder.NewMonitor(decoder.Systemctl{}, decoder.Options{})
	monitor.Refresh(ctx)
	aircraftFeed := feed.New(feed.FileSource{Path: cfg.AircraftJSON}, feed.Options{
		Location:     cfg.Location,
		DecoderState: monitor.State,
	})
	options := server.Options{
		Auth:           authService,
		Feed:           aircraftFeed,
		Web:            web.FS,
		Decoder:        monitor,
		AllowedOrigins: cfg.AllowedOrigins,
	}

	lookups := lookup.Options{}
	if cfg.Lookups {
		lookups.Provider = lookup.NewClient("", nil)
	}
	// A broken database must not stop live data.
	flushHistory := func() {}
	store, err := history.Open(ctx, filepath.Join(cfg.DataDir, history.FileName), history.Options{
		Location:    cfg.Location,
		HistoryDays: cfg.HistoryDays,
		StatsDays:   cfg.StatsDays,
	})
	if err != nil {
		slog.Error("history disabled", "error", err)
	} else {
		options.History = store
		lookups.Cache = store
		// Before serving and polling, so the first snapshot already has them.
		trails, err := store.RecentTrails(ctx, time.Now().Add(-feed.TrailMaxAge))
		if err != nil {
			slog.Error("live trails not restored", "error", err)
		}
		aircraftFeed.RestoreTrails(trails)
		updates, unsubscribe := aircraftFeed.Subscribe()
		recordCtx, stopRecording := context.WithCancel(ctx)
		recorded := make(chan struct{})
		go func() {
			defer close(recorded)
			store.Run(recordCtx, updates)
		}()
		// Stopping flushes first: the rest of a shutdown must not cost data if
		// the service manager runs out of patience.
		flushHistory = func() {
			stopRecording()
			<-recorded
			start := time.Now()
			if err := store.Flush(context.Background()); err != nil {
				slog.Error("flush history", "error", err)
				return
			}
			// While paused nothing is written; Close reports what is lost.
			if store.Recording() {
				slog.Info("history flushed", "took", time.Since(start).Round(time.Millisecond))
			}
		}
		defer func() {
			stopRecording()
			<-recorded
			unsubscribe()
			if err := store.Close(); err != nil {
				slog.Error("close history", "error", err)
			}
		}()
	}
	options.Lookup = lookup.NewService(lookups)

	handler, err := server.New(options)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	httpServer := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	go monitor.Run(ctx)
	go aircraftFeed.Run(ctx)
	serveErr := make(chan error, 1)
	go func() { serveErr <- httpServer.Serve(listener) }()
	slog.Info("listening", "address", listener.Addr().String())

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	slog.Info("shutting down")
	flushHistory()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	// Closing WebSockets waits for the clients, so bound it as well.
	socketsClosed := make(chan struct{})
	go func() {
		defer close(socketsClosed)
		handler.Close()
	}()
	err = httpServer.Shutdown(shutdownCtx)
	select {
	case <-socketsClosed:
	case <-shutdownCtx.Done():
	}
	if serr := <-serveErr; !errors.Is(serr, http.ErrServerClosed) {
		err = errors.Join(err, serr)
	}
	return err
}
