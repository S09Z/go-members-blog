// Command server is the blog's HTTP server and the composition root: it is the
// only place that builds adapters, use cases and handlers and wires them up.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/s09z/go-members-blog/content"
	authhttp "github.com/s09z/go-members-blog/internal/auth/delivery/http"
	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	authpg "github.com/s09z/go-members-blog/internal/auth/repository/postgres"
	authusecase "github.com/s09z/go-members-blog/internal/auth/usecase"
	delivery "github.com/s09z/go-members-blog/internal/delivery/http"
	"github.com/s09z/go-members-blog/internal/delivery/http/httperr"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
	"github.com/s09z/go-members-blog/internal/infrastructure/clock"
	"github.com/s09z/go-members-blog/internal/infrastructure/config"
	"github.com/s09z/go-members-blog/internal/infrastructure/db"
	"github.com/s09z/go-members-blog/internal/infrastructure/github"
	"github.com/s09z/go-members-blog/internal/infrastructure/google"
	"github.com/s09z/go-members-blog/internal/infrastructure/hasher"
	"github.com/s09z/go-members-blog/internal/infrastructure/hibp"
	"github.com/s09z/go-members-blog/internal/infrastructure/mail"
	"github.com/s09z/go-members-blog/internal/infrastructure/ratelimit"
	memberhttp "github.com/s09z/go-members-blog/internal/member/delivery/http"
	memberpg "github.com/s09z/go-members-blog/internal/member/repository/postgres"
	posthttp "github.com/s09z/go-members-blog/internal/post/delivery/http"
	postdomain "github.com/s09z/go-members-blog/internal/post/domain"
	"github.com/s09z/go-members-blog/internal/post/repository/embedfs"
	postusecase "github.com/s09z/go-members-blog/internal/post/usecase"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, stdout io.Writer) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(stdout, nil))
	// Never log DatabaseURL: it contains credentials.
	logger.Info("starting", "env", cfg.Env, "port", cfg.Port, "base_url", cfg.BaseURL, "trust_proxy_headers", cfg.TrustProxyHeaders)

	pool, err := db.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	// Migrations run from CI before a deploy; only local development applies them here.
	if cfg.Env == "development" {
		if err := db.Migrate(ctx, pool); err != nil {
			return err
		}
	}

	handler, err := newHandler(cfg, pool, logger)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()

	select {
	case err := <-serveErr:
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
		logger.Info("shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("shutdown: %w", err)
		}
		return nil
	}
}

// oauthClient is what a sign-in provider's adapter offers: the handler starts
// an attempt with it, and the use case finishes one.
type oauthClient interface {
	authhttp.ProviderStarter
	authusecase.OAuthProvider
}

// newHandler wires every feature into one http.Handler. Later plans add their
// repositories, use cases and modules here.
func newHandler(cfg config.Config, pool *pgxpool.Pool, logger *slog.Logger) (http.Handler, error) {
	posts, err := embedfs.New(content.Posts)
	if err != nil {
		return nil, fmt.Errorf("load posts: %w", err)
	}
	postService := postusecase.NewService(posts)

	errs := httperr.New(logger, errorMappings()...)

	var mailer authusecase.Mailer
	switch cfg.MailDriver {
	case "smtp":
		mailer = mail.SMTP{Addr: cfg.SMTPAddr, From: cfg.MailFrom, Log: logger}
	default: // config.Load only allows smtp or resend
		mailer = mail.Resend{APIKey: cfg.ResendAPIKey, From: cfg.MailFrom, Log: logger}
	}
	tx := db.NewTxManager(pool)
	clk := clock.System{}
	members := memberpg.NewMemberRepo(tx)
	authService, err := authusecase.NewService(
		members, authpg.NewSessionRepo(tx), authpg.NewRefreshRepo(tx), authpg.NewTokenRepo(tx),
		hasher.Argon2id{}, hibp.New(hibp.DefaultBaseURL), mailer, clk, tx, cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("build auth service: %w", err)
	}
	// Provider sign-in is off on Preview: preview URLs change per PR and a
	// callback URL must be registered exactly.
	providerSignIn := cfg.Env != "preview"
	authHandler := authhttp.New(authhttp.Deps{
		Service: authService, Errors: errs, Logger: logger,
		Limiter: ratelimit.NewPostgres(tx, clk), Clock: clk, TrustProxy: cfg.TrustProxyHeaders,
		ProviderSignIn: providerSignIn,
	})

	accountHandler := memberhttp.New(memberhttp.Deps{
		Service: authService, Errors: errs, Logger: logger,
		Limiter: ratelimit.NewPostgres(tx, clk), TrustProxy: cfg.TrustProxyHeaders,
	})

	health := func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := pool.Ping(ctx); err != nil {
			logger.Error("health check failed", "error", err)
			http.Error(w, "database unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}

	modules := []delivery.Module{posthttp.New(postService, errs), authHandler, accountHandler}
	if providerSignIn { // unmounted routes answer 404
		accounts := authpg.NewOAuthAccountRepo(tx)
		signIn := func(name string, client oauthClient) delivery.Module {
			service := authusecase.NewOAuthService(client, members, accounts, tx, clk, authService)
			return authhttp.NewProviderHandler(name, authhttp.ProviderDeps{
				Provider: client, Service: service, Previous: authService, Errors: errs,
				Limiter: ratelimit.NewPostgres(tx, clk), TrustProxy: cfg.TrustProxyHeaders,
			})
		}
		modules = append(modules,
			signIn(authusecase.ProviderGitHub,
				github.NewClient(cfg.GitHubClientID, cfg.GitHubClientSecret, cfg.BaseURL)),
			signIn(authusecase.ProviderGoogle,
				google.NewClient(cfg.GoogleClientID, cfg.GoogleClientSecret, cfg.BaseURL, clk)),
		)
	}

	return delivery.NewRouter(delivery.RouterDeps{
		Logger:  logger,
		Errors:  errs,
		Modules: modules,
		Health:  health,
		Session: middleware.Session(authService),
	}), nil
}

// errorMappings ties domain errors to the status, and any special text, of the
// page they produce.
func errorMappings() []httperr.Mapping {
	return []httperr.Mapping{
		{Err: postdomain.ErrNotFound, Status: http.StatusNotFound},
		{Err: authdomain.ErrTokenInvalid, Status: http.StatusBadRequest},
		{Err: authdomain.ErrTokenUsed, Status: http.StatusBadRequest},
		{Err: authdomain.ErrTokenExpired, Status: http.StatusBadRequest},
		{
			Err: authdomain.ErrOAuthCallback, Status: http.StatusBadRequest,
			Message: "That sign-in attempt could not be completed. Please start again.",
		},
		{
			Err: authdomain.ErrOAuthNoVerifiedEmail, Status: http.StatusForbidden,
			Message: "Your account with that provider has no verified email. Verify it there, then try again.",
		},
		{
			Err: authdomain.ErrOAuthEmailUnverified, Status: http.StatusForbidden,
			Message: "An account with this email exists, but its email is not verified. " +
				"Sign in with its password (reset the password if you did not set it), " +
				"send a new verification email from your account page and confirm it, then try again.",
		},
	}
}
