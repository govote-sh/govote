package main

import (
	"context"
	"errors"
	"flag"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"charm.land/log/v2"
	ssh "charm.land/ssh"
	"charm.land/wish/v2"
	"charm.land/wish/v2/bubbletea"
	"charm.land/wish/v2/logging"
	"github.com/govote-sh/govote/internal/secrets"
	"github.com/govote-sh/govote/internal/tui"
	gossh "golang.org/x/crypto/ssh"
)

const (
	host = "0.0.0.0"
	port = "23234"
)

// withSecureKex drops x/crypto's insecure default KEX (diffie-hellman-group14-sha1).
func withSecureKex() ssh.Option {
	return func(s *ssh.Server) error {
		s.ServerConfigCallback = func(ssh.Context) *gossh.ServerConfig {
			cfg := &gossh.ServerConfig{}
			cfg.KeyExchanges = gossh.SupportedAlgorithms().KeyExchanges
			return cfg
		}
		return nil
	}
}

func main() {
	// Configure log level from environment variable, default to INFO
	logLevel := log.InfoLevel
	if levelStr := os.Getenv("LOG_LEVEL"); levelStr != "" {
		if parsedLevel, err := log.ParseLevel(levelStr); err == nil {
			logLevel = parsedLevel
		} else {
			log.Warn("Invalid LOG_LEVEL, using INFO", "value", levelStr, "error", err)
		}
	}
	log.SetLevel(logLevel)
	log.SetReportTimestamp(true)
	log.SetTimeFormat("2006-01-02 15:04:05")

	err := secrets.SetupSecrets()
	if err != nil {
		log.Fatal("Failed to initialize secrets", "error", err)
	}

	flagHostKeyPath := flag.String("keypath", ".ssh/govote", "Path to the SSH host key")
	flag.Parse()
	hostKeyPath := *flagHostKeyPath

	srv, err := wish.NewServer(
		wish.WithAddress(net.JoinHostPort(host, port)),
		wish.WithHostKeyPath(hostKeyPath),
		wish.WithMiddleware(
			bubbletea.Middleware(tui.TeaHandler),
			logging.Middleware(),
		),
		wish.WithIdleTimeout(8*time.Minute),
		wish.WithMaxTimeout(60*time.Minute),
		withSecureKex(),
	)
	if err != nil {
		log.Fatal("Failed to create SSH server", "error", err, "host", host, "port", port)
	}

	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGINT, syscall.SIGTERM)
	log.Info("Starting SSH server", "host", host, "port", port)
	go func() {
		if err = srv.ListenAndServe(); err != nil && !errors.Is(err, ssh.ErrServerClosed) {
			log.Error("SSH server failed", "error", err, "host", host, "port", port)
			done <- nil
		}
	}()

	// BUG: Timeout is not working
	<-done
	log.Info("Stopping SSH server")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer func() { cancel() }()
	if err := srv.Shutdown(ctx); err != nil && !errors.Is(err, ssh.ErrServerClosed) {
		log.Error("Failed to shutdown SSH server gracefully", "error", err)
	}
}
