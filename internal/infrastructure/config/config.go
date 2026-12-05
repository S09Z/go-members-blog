// Package config loads application settings from environment variables.
package config

import (
	"errors"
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

	MailDriver   string `env:"MAIL_DRIVER"` // smtp|resend; validated in Load
	MailFrom     string `env:"MAIL_FROM"`
	SMTPAddr     string `env:"SMTP_ADDR"`      // required when MailDriver=smtp
	ResendAPIKey string `env:"RESEND_API_KEY"` // required when MailDriver=resend; secret, never log

	GitHubClientID     string `env:"GITHUB_CLIENT_ID"`     // required unless APP_ENV=preview
	GitHubClientSecret string `env:"GITHUB_CLIENT_SECRET"` // required unless APP_ENV=preview; secret, never log

	GoogleClientID     string `env:"GOOGLE_CLIENT_ID"`     // required unless APP_ENV=preview
	GoogleClientSecret string `env:"GOOGLE_CLIENT_SECRET"` // required unless APP_ENV=preview; secret, never log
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
	if err := c.validateMail(); err != nil {
		return Config{}, fmt.Errorf("load config: %w", err)
	}
	if err := c.validateOAuth(); err != nil {
		return Config{}, fmt.Errorf("load config: %w", err)
	}
	return c, nil
}

// validateOAuth requires both providers' OAuth credentials everywhere except
// preview, where provider sign-in is disabled. Errors name the variable, never
// its value.
func (c Config) validateOAuth() error {
	if c.Env == "preview" {
		return nil
	}
	for _, v := range []struct{ name, value string }{
		{"GITHUB_CLIENT_ID", c.GitHubClientID},
		{"GITHUB_CLIENT_SECRET", c.GitHubClientSecret},
		{"GOOGLE_CLIENT_ID", c.GoogleClientID},
		{"GOOGLE_CLIENT_SECRET", c.GoogleClientSecret},
	} {
		if v.value == "" {
			return fmt.Errorf("%s is required unless APP_ENV=preview", v.name)
		}
	}
	return nil
}

func (c Config) validateMail() error {
	switch c.MailDriver {
	case "smtp":
		if c.SMTPAddr == "" {
			return errors.New("SMTP_ADDR is required when MAIL_DRIVER=smtp")
		}
	case "resend":
		if c.ResendAPIKey == "" {
			return errors.New("RESEND_API_KEY is required when MAIL_DRIVER=resend")
		}
	default:
		return fmt.Errorf("MAIL_DRIVER must be smtp or resend, got %q", c.MailDriver)
	}
	if c.MailFrom == "" {
		return errors.New("MAIL_FROM is required")
	}
	return nil
}

// IsProduction reports whether the app runs in the production environment.
func (c Config) IsProduction() bool { return c.Env == "production" }
