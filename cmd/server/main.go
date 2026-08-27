package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/vance1852/urban-flood-control/internal/auth"
	"github.com/vance1852/urban-flood-control/internal/clock"
	"github.com/vance1852/urban-flood-control/internal/config"
	"github.com/vance1852/urban-flood-control/internal/httpapi"
	"github.com/vance1852/urban-flood-control/internal/service"
	"github.com/vance1852/urban-flood-control/internal/storage"
	"github.com/vance1852/urban-flood-control/internal/worker"
)

func main() {
	if err := run(); err != nil {
		slog.Error("urban flood control stopped", "error", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load configuration: %w", err)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	rootCtx, stopSignals := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignals()

	openCtx, cancelOpen := context.WithTimeout(rootCtx, 15*time.Second)
	store, err := storage.Open(openCtx, cfg.DatabasePath)
	cancelOpen()
	if err != nil {
		return err
	}
	defer store.Close()

	realClock := clock.Real{}
	application := service.New(store, realClock)
	bootstrapCtx, cancelBootstrap := context.WithTimeout(rootCtx, 15*time.Second)
	err = application.BootstrapCommander(bootstrapCtx, cfg.BootstrapAdmin, cfg.BootstrapPassword)
	cancelBootstrap()
	if err != nil {
		return fmt.Errorf("bootstrap commander: %w", err)
	}
	authService := auth.New(store, realClock, cfg.SessionTTL)

	workerCtx, cancelWorkers := context.WithCancel(rootCtx)
	defer cancelWorkers()
	workerErrors := make(chan error, 2)
	dispatcher := worker.NewLocalDispatcher()
	outboxWorker := worker.NewOutbox(store, realClock, dispatcher, logger, worker.OutboxConfig{
		Owner: fmt.Sprintf("%s-%d", runtime.GOARCH, os.Getpid()), Poll: cfg.WorkerPoll,
		Lease: cfg.WorkerLease, MaxAttempts: cfg.WorkerAttempts,
	})
	maintenanceWorker := worker.NewMaintenance(store, realClock, logger, time.Minute, 250)
	go func() { workerErrors <- outboxWorker.Run(workerCtx) }()
	go func() { workerErrors <- maintenanceWorker.Run(workerCtx) }()

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           httpapi.New(application, authService, store, logger),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	serverErrors := make(chan error, 1)
	go func() {
		logger.Info("urban flood control listening", "address", cfg.HTTPAddr, "database", cfg.DatabasePath)
		serverErrors <- server.ListenAndServe()
	}()

	select {
	case <-rootCtx.Done():
		logger.Info("shutdown signal received")
	case workerErr := <-workerErrors:
		if workerErr != nil {
			return fmt.Errorf("background worker stopped: %w", workerErr)
		}
		return errors.New("background worker stopped unexpectedly")
	case serverErr := <-serverErrors:
		if !errors.Is(serverErr, http.ErrServerClosed) {
			return fmt.Errorf("http server stopped: %w", serverErr)
		}
	}

	cancelWorkers()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancelShutdown()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful HTTP shutdown: %w", err)
	}
	for range 2 {
		select {
		case workerErr := <-workerErrors:
			if workerErr != nil {
				return fmt.Errorf("stop background worker: %w", workerErr)
			}
		case <-shutdownCtx.Done():
			return fmt.Errorf("background worker shutdown: %w", shutdownCtx.Err())
		}
	}
	return nil
}
