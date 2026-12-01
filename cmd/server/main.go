// Command server is the blog's HTTP server. Full wiring arrives in Plan 1 Task 6.
package main

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/s09z/go-member-blog-app/internal/infrastructure/config"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	// Never log DatabaseURL: it contains credentials.
	logger.Info("config loaded", "env", cfg.Env, "port", cfg.Port, "base_url", cfg.BaseURL, "trust_proxy_headers", cfg.TrustProxyHeaders)
	return nil
}
