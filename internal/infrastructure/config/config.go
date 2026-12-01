// Package config loads application settings from environment variables.
package config

import (
	"fmt"

	"github.com/caarlos0/env/v11"
)

// Config holds every setting the server needs. Secrets are read here but must
// never be logged; use LogValue-style helpers when printing.
type Config struct {
	Env               string `env:"APP_ENV,required,notEmpty"` // development|preview|production; no default so a missing value cannot silently mean "development"
	Port              string `env:"PORT" envDefault:"8080"`
	BaseURL           string `env:"BASE_URL,required,notEmpty"` // https://blog.localhost
	DatabaseURL       string `env:"DATABASE_URL,required,notEmpty"`
	TrustProxyHeaders bool   `env:"TRUST_PROXY_HEADERS" envDefault:"false"`
}

// Load reads the configuration from the process environment.
func Load() (Config, error) {
	var c Config
	if err := env.Parse(&c); err != nil {
		return Config{}, fmt.Errorf("load config: %w", err)
	}
	switch c.Env {
	case "development", "preview", "production":
	default:
		return Config{}, fmt.Errorf("load config: APP_ENV must be development, preview or production, got %q", c.Env)
	}
	return c, nil
}

// IsProduction reports whether the app runs in the production environment.
func (c Config) IsProduction() bool { return c.Env == "production" }
