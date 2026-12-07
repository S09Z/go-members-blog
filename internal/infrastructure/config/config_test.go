package config_test

import (
	"strings"
	"testing"

	"github.com/s09z/go-members-blog/internal/infrastructure/config"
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

func setMail(t *testing.T) {
	t.Helper()
	t.Setenv("MAIL_DRIVER", "smtp")
	t.Setenv("MAIL_FROM", "blog@example.com")
	t.Setenv("SMTP_ADDR", "localhost:1025")
}

func TestLoad_Defaults(t *testing.T) {
	setMail(t)
	t.Setenv("APP_ENV", "development")
	t.Setenv("BASE_URL", "https://blog.localhost")
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("GITHUB_CLIENT_ID", "id")
	t.Setenv("GITHUB_CLIENT_SECRET", "secret")
	t.Setenv("GOOGLE_CLIENT_ID", "id")
	t.Setenv("GOOGLE_CLIENT_SECRET", "secret")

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

func TestLoad_RequiresAppEnv(t *testing.T) {
	t.Setenv("APP_ENV", "")
	t.Setenv("BASE_URL", "https://blog.localhost")
	t.Setenv("DATABASE_URL", "postgres://x")

	_, err := config.Load()
	if err == nil || !strings.Contains(err.Error(), "APP_ENV") {
		t.Fatalf("a missing APP_ENV must be an error naming APP_ENV, got: %v", err)
	}
}

func TestLoad_RejectsUnknownAppEnv(t *testing.T) {
	for _, bad := range []string{"prod", "Production", "staging", "dev"} {
		t.Setenv("APP_ENV", bad)
		t.Setenv("BASE_URL", "https://blog.localhost")
		t.Setenv("DATABASE_URL", "postgres://x")
		if _, err := config.Load(); err == nil {
			t.Errorf("APP_ENV=%q must be rejected (development, preview or production only)", bad)
		}
	}
}

func baseEnv(t *testing.T) {
	t.Helper()
	t.Setenv("APP_ENV", "development")
	t.Setenv("BASE_URL", "https://blog.localhost")
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("MAIL_DRIVER", "")
	t.Setenv("MAIL_FROM", "")
	t.Setenv("SMTP_ADDR", "")
	t.Setenv("RESEND_API_KEY", "")
	t.Setenv("GITHUB_CLIENT_ID", "id")
	t.Setenv("GITHUB_CLIENT_SECRET", "secret")
	t.Setenv("GOOGLE_CLIENT_ID", "id")
	t.Setenv("GOOGLE_CLIENT_SECRET", "secret")
}

func TestConfig_MailDriverRequired(t *testing.T) {
	baseEnv(t)
	t.Setenv("MAIL_FROM", "blog@example.com")
	_, err := config.Load()
	if err == nil || !strings.Contains(err.Error(), "MAIL_DRIVER") {
		t.Fatalf("empty MAIL_DRIVER must error naming it, got: %v", err)
	}
}

func TestConfig_MailValidation(t *testing.T) {
	tests := []struct {
		name    string
		env     map[string]string
		wantErr string // empty = ok
	}{
		{"smtp ok", map[string]string{"MAIL_DRIVER": "smtp", "MAIL_FROM": "a@b.c", "SMTP_ADDR": "localhost:1025"}, ""},
		{"resend ok", map[string]string{"MAIL_DRIVER": "resend", "MAIL_FROM": "a@b.c", "RESEND_API_KEY": "k"}, ""},
		{"unknown driver", map[string]string{"MAIL_DRIVER": "sendgrid", "MAIL_FROM": "a@b.c"}, "MAIL_DRIVER"},
		{"from missing", map[string]string{"MAIL_DRIVER": "smtp", "SMTP_ADDR": "localhost:1025"}, "MAIL_FROM"},
		{"smtp addr missing", map[string]string{"MAIL_DRIVER": "smtp", "MAIL_FROM": "a@b.c"}, "SMTP_ADDR"},
		{"resend key missing", map[string]string{"MAIL_DRIVER": "resend", "MAIL_FROM": "a@b.c"}, "RESEND_API_KEY"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			baseEnv(t)
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			cfg, err := config.Load()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Load: %v", err)
				}
				if cfg.MailDriver != tt.env["MAIL_DRIVER"] || cfg.MailFrom != "a@b.c" {
					t.Errorf("cfg = %+v", cfg)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("want error naming %s, got %v", tt.wantErr, err)
			}
		})
	}
}

func TestConfig_GitHubValidation(t *testing.T) {
	const secret = "s3cr3t-value"
	tests := []struct {
		name    string
		env     map[string]string
		wantErr string // empty = ok
	}{
		{"development ok", map[string]string{"APP_ENV": "development", "GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": secret}, ""},
		{"development none", map[string]string{"APP_ENV": "development", "GITHUB_CLIENT_ID": "", "GITHUB_CLIENT_SECRET": ""}, "GITHUB_CLIENT_ID"},
		{"development no secret", map[string]string{"APP_ENV": "development", "GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": ""}, "GITHUB_CLIENT_SECRET"},
		{"production ok", map[string]string{"APP_ENV": "production", "GITHUB_CLIENT_ID": "id", "GITHUB_CLIENT_SECRET": secret}, ""},
		{"production none", map[string]string{"APP_ENV": "production", "GITHUB_CLIENT_ID": "", "GITHUB_CLIENT_SECRET": ""}, "GITHUB_CLIENT_ID"},
		{"production no id", map[string]string{"APP_ENV": "production", "GITHUB_CLIENT_ID": "", "GITHUB_CLIENT_SECRET": secret}, "GITHUB_CLIENT_ID"},
		{"preview none ok", map[string]string{"APP_ENV": "preview", "GITHUB_CLIENT_ID": "", "GITHUB_CLIENT_SECRET": ""}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			baseEnv(t)
			t.Setenv("MAIL_DRIVER", "smtp")
			t.Setenv("MAIL_FROM", "a@b.c")
			t.Setenv("SMTP_ADDR", "localhost:1025")
			for k, v := range tt.env {
				t.Setenv(k, v)
			}
			cfg, err := config.Load()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Load: %v", err)
				}
				if cfg.GitHubClientID != tt.env["GITHUB_CLIENT_ID"] || cfg.GitHubClientSecret != tt.env["GITHUB_CLIENT_SECRET"] {
					t.Errorf("github fields not loaded: %+v", cfg)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("want error naming %s, got %v", tt.wantErr, err)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error leaks the secret value: %v", err)
			}
		})
	}
}

func TestConfig_GoogleValidation(t *testing.T) {
	const secret = "s3cr3t-value"
	tests := []struct {
		name    string
		appEnv  string
		id      string
		secret  string
		wantErr string // empty = ok
	}{
		{"development ok", "development", "id", secret, ""},
		{"development none", "development", "", "", "GOOGLE_CLIENT_ID"},
		{"development no secret", "development", "id", "", "GOOGLE_CLIENT_SECRET"},
		{"production ok", "production", "id", secret, ""},
		{"production none", "production", "", "", "GOOGLE_CLIENT_ID"},
		{"production no id", "production", "", secret, "GOOGLE_CLIENT_ID"},
		{"preview none ok", "preview", "", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			baseEnv(t)
			setMail(t)
			t.Setenv("APP_ENV", tt.appEnv)
			t.Setenv("GOOGLE_CLIENT_ID", tt.id)
			t.Setenv("GOOGLE_CLIENT_SECRET", tt.secret)

			cfg, err := config.Load()
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("Load: %v", err)
				}
				if cfg.GoogleClientID != tt.id || cfg.GoogleClientSecret != tt.secret {
					t.Errorf("google fields not loaded")
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr+" is required unless APP_ENV=preview") {
				t.Fatalf("want error naming %s, got %v", tt.wantErr, err)
			}
			if strings.Contains(err.Error(), secret) {
				t.Errorf("error leaks the secret value: %v", err)
			}
		})
	}
}
