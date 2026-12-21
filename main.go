package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"boot.dev/linko/internal/build"
	"boot.dev/linko/internal/store"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)

	httpPort := flag.Int("port", 8899, "port to listen on")
	dataDir := flag.String("data", "./data", "directory to store data")
	flag.Parse()

	status := run(ctx, cancel, *httpPort, *dataDir)
	cancel()
	os.Exit(status)
}

func run(ctx context.Context, cancel context.CancelFunc, httpPort int, dataDir string) int {
	closeTraces, err := initTracing(context.Background())
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "Failed to initialize traces")
	}
	defer func() {
		err := closeTraces(context.Background())
		if err != nil {
			_, _ = fmt.Fprintln(os.Stderr, "Failed to close traces")
		}
	}()

	logger, fileCloseFunc, err := initializeLogger()
	defer func() {
		closeErr := fileCloseFunc()
		if closeErr != nil {
			_, _ = fmt.Fprintln(os.Stderr, closeErr)
		}
	}()
	if err != nil {
		logger.Error("Failed to initialize logger",
			"error", err,
		)
	}

	logger = logger.With(
		slog.String("git_sha", build.GitSHA),
		slog.String("build_time", build.BuildTime),
	)

	env := os.Getenv("ENV")
	hostname, _ := os.Hostname()
	logger = logger.With(
		slog.String("env", env),
		slog.String("hostname", hostname),
	)

	st, err := store.New(dataDir, logger)
	if err != nil {
		logger.Error("failed to create store",
			"error", err,
		)
		return 1
	}

	s := newServer(*st, httpPort, cancel, logger)
	var serverErr error
	go func() {
		serverErr = s.start()
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	logger.Debug("Linko is shutting down")
	if err := s.shutdown(shutdownCtx); err != nil {
		logger.Error("failed to shutdown server",
			"error", err,
		)
		return 1
	}
	if serverErr != nil {
		logger.Error("server error",
			"error", serverErr,
		)
		return 1
	}
	return 0
}
