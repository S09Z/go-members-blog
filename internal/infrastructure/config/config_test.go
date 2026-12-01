package config_test

import (
	"strings"
	"testing"

	"github.com/s09z/go-member-blog-app/internal/infrastructure/config"
)

func TestLoad_RequiresBaseURLAndDatabaseURL(t *testing.T) {
	t.Setenv("BASE_URL", "")
	t.Setenv("DATABASE_URL", "")

	_, err := config.Load()
	if err == nil {
		t.Fatal("expected an error when required variables are missing")
	}
	if !strings.Contains(err.Error(), "BASE_URL") {
		t.Fatalf("error should mention BASE_URL, got: %v", err)
	}
}

func TestLoad_Defaults(t *testing.T) {
	t.Setenv("BASE_URL", "https://blog.localhost")
	t.Setenv("DATABASE_URL", "postgres://x")

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Port != "8080" {
		t.Errorf("Port = %q, want 8080", cfg.Port)
	}
	if cfg.Env != "development" {
		t.Errorf("Env = %q, want development", cfg.Env)
	}
	if cfg.TrustProxyHeaders {
		t.Error("TrustProxyHeaders should default to false")
	}
}

func TestIsProduction(t *testing.T) {
	if !(config.Config{Env: "production"}).IsProduction() {
		t.Error("production should be production")
	}
	if (config.Config{Env: "preview"}).IsProduction() {
		t.Error("preview should not be production")
	}
}
