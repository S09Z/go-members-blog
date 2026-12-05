package integration

import (
	"bytes"
	"context"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	authhttp "github.com/s09z/go-members-blog/internal/auth/delivery/http"
	authpg "github.com/s09z/go-members-blog/internal/auth/repository/postgres"
	authusecase "github.com/s09z/go-members-blog/internal/auth/usecase"
	delivery "github.com/s09z/go-members-blog/internal/delivery/http"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
	"github.com/s09z/go-members-blog/internal/infrastructure/github"
	"github.com/s09z/go-members-blog/internal/infrastructure/google"
	"github.com/s09z/go-members-blog/internal/infrastructure/hasher"
	"github.com/s09z/go-members-blog/internal/infrastructure/mail"
	"github.com/s09z/go-members-blog/internal/infrastructure/oauth"
	"github.com/s09z/go-members-blog/internal/infrastructure/ratelimit"
	memberpg "github.com/s09z/go-members-blog/internal/member/repository/postgres"
	githubfake "github.com/s09z/go-members-blog/test/fakes/github"
	googlefake "github.com/s09z/go-members-blog/test/fakes/google"
)

const (
	githubSecret = "github-client-secret-value"
	githubToken  = "gho_flow_access_token"
)

// oauthApp is the wired application with both providers pointed at fakes.
type oauthApp struct {
	app
	clk    fixedClock
	mailer *mail.Fake
	logs   *bytes.Buffer
	github *githubfake.Server
	google *googlefake.Server
}

func newOAuthApp(t *testing.T) oauthApp {
	t.Helper()
	// A fixed clock keeps every request in one rate-limit window.
	a := oauthApp{
		clk: fixedClock{time.Now()}, mailer: &mail.Fake{}, logs: &bytes.Buffer{},
		github: &githubfake.Server{Token: githubToken}, google: &googlefake.Server{},
	}
	githubSrv := httptest.NewServer(a.github.Handler())
	t.Cleanup(githubSrv.Close)
	googleSrv := httptest.NewServer(a.google.Handler())
	t.Cleanup(googleSrv.Close)

	githubClient := github.NewClient("github-client-id", githubSecret, baseURL)
	githubClient.BaseURL, githubClient.APIBaseURL = githubSrv.URL, githubSrv.URL
	googleClient := google.NewClient("google-client-id", "google-client-secret", baseURL, a.clk)
	googleClient.TokenBaseURL, googleClient.CertsBaseURL = googleSrv.URL, googleSrv.URL

	provider := func(name string, client interface {
		authhttp.ProviderStarter
		authusecase.OAuthProvider
	}) func(wiring) delivery.Module {
		return func(w wiring) delivery.Module {
			service := authusecase.NewOAuthService(client, memberpg.NewMemberRepo(w.tx),
				authpg.NewOAuthAccountRepo(w.tx), w.tx, a.clk, w.auth)
			return authhttp.NewProviderHandler(name, authhttp.ProviderDeps{
				Provider: client, Service: service, Previous: w.auth, Errors: w.errs,
				Limiter: ratelimit.NewPostgres(w.tx, a.clk),
			})
		}
	}
	a.app = newAppWith(t, a.mailer, a.clk, hasher.Argon2id{}, a.logs,
		provider(authusecase.ProviderGitHub, githubClient), provider(authusecase.ProviderGoogle, googleClient))
	return a
}

// browser keeps cookies between requests the way a browser does, honouring
// their path, expiry and Secure attributes.
type browser struct {
	t   *testing.T
	h   http.Handler
	jar *cookiejar.Jar
	ip  string
}

func newBrowser(t *testing.T, h http.Handler, ip string) *browser {
	t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("new cookie jar: %v", err)
	}
	return &browser{t: t, h: h, jar: jar, ip: ip}
}

func (b *browser) get(path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, baseURL+path, nil)
	req.RemoteAddr = b.ip + ":1234"
	for _, c := range b.jar.Cookies(req.URL) {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	b.h.ServeHTTP(rec, req)
	b.jar.SetCookies(req.URL, rec.Result().Cookies())
	return rec
}

// cookie returns what the browser would send to path under name, or "".
func (b *browser) cookie(path, name string) string {
	b.t.Helper()
	u, err := url.Parse(baseURL + path)
	if err != nil {
		b.t.Fatalf("parse url: %v", err)
	}
	for _, c := range b.jar.Cookies(u) {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

// attempt is one started sign-in, as the provider and the browser hold it.
type attempt struct {
	code, state, verifier string
}

func (at attempt) callback(provider string) string {
	return "/auth/" + provider + "/callback?" + url.Values{"code": {at.code}, "state": {at.state}}.Encode()
}

// start follows the start route and returns the attempt it began.
func (b *browser) start(provider, code string) (attempt, url.Values) {
	b.t.Helper()
	rec := b.get("/auth/" + provider)
	wantStatus(b.t, "start "+provider, rec, http.StatusFound)
	location, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		b.t.Fatalf("parse location: %v", err)
	}
	q := location.Query()
	state, verifier, _ := strings.Cut(b.cookie("/auth/"+provider+"/callback", "oauth_"+provider), ".")
	if state == "" || verifier == "" || q.Get("state") != state {
		b.t.Fatalf("start %s: the state cookie does not match the redirect", provider)
	}
	return attempt{code: code, state: state, verifier: verifier}, q
}

// startGitHub starts an attempt and has the fake GitHub accept its code for the
// account with this id and primary verified email.
func (a oauthApp) startGitHub(b *browser, code string, userID int64, email string) attempt {
	b.t.Helper()
	at, q := b.start(authusecase.ProviderGitHub, code)
	for key, want := range map[string]string{
		"scope":                 "read:user user:email",
		"redirect_uri":          baseURL + "/auth/github/callback",
		"code_challenge":        oauth.Challenge(at.verifier),
		"code_challenge_method": "S256",
	} {
		if got := q.Get(key); got != want {
			b.t.Fatalf("authorize %s = %q, want %q", key, got, want)
		}
	}
	a.github.Grant(code, at.verifier)
	a.github.UserID = userID
	a.github.Emails = []githubfake.Email{{Email: email, Primary: true, Verified: true}}
	return at
}

// rows is how much sign-in state the database holds.
type rows struct{ members, accounts, sessions, refresh int }

func (a oauthApp) rows(t *testing.T) rows {
	t.Helper()
	var r rows
	err := a.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM members),
		(SELECT count(*) FROM oauth_accounts), (SELECT count(*) FROM sessions),
		(SELECT count(*) FROM refresh_tokens)`).Scan(&r.members, &r.accounts, &r.sessions, &r.refresh)
	if err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return r
}

// linkedMember returns the member a GitHub account is linked to.
func (a oauthApp) linkedMember(t *testing.T, userID int64) (id, email string) {
	t.Helper()
	err := a.pool.QueryRow(context.Background(),
		`SELECT m.id::text, m.email FROM oauth_accounts o JOIN members m ON m.id = o.member_id
		WHERE o.provider = 'github' AND o.provider_user_id = $1`, strconv.FormatInt(userID, 10)).Scan(&id, &email)
	if err != nil {
		t.Fatalf("load linked member: %v", err)
	}
	return id, email
}

func (a oauthApp) memberID(t *testing.T, email string) string {
	t.Helper()
	var id string
	err := a.pool.QueryRow(context.Background(), `SELECT id::text FROM members WHERE email = $1`, email).Scan(&id)
	if err != nil {
		t.Fatalf("load member: %v", err)
	}
	return id
}

func wantSignedIn(t *testing.T, step string, b *browser, email string) {
	t.Helper()
	if b.cookie("/account", middleware.SessionCookie) == "" || b.cookie("/account", middleware.RefreshCookie) == "" {
		t.Fatalf("%s: the browser lacks a session or refresh cookie", step)
	}
	rec := b.get("/account")
	wantStatus(t, step+": account", rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), email) {
		t.Fatalf("%s: the account page does not show the member's email", step)
	}
}

// wantRefused sends a callback that must fail with status and leave neither a
// session in the browser nor a new row in the database.
func (a oauthApp) wantRefused(t *testing.T, step string, b *browser, path string, status int) {
	t.Helper()
	before := a.rows(t)
	rec := b.get(path)
	wantStatus(t, step, rec, status)
	for _, c := range rec.Result().Cookies() {
		if c.Name == middleware.SessionCookie || c.Name == middleware.RefreshCookie {
			t.Fatalf("%s: the response sets the %s cookie", step, c.Name)
		}
	}
	if after := a.rows(t); after != before {
		t.Fatalf("%s: rows changed from %+v to %+v", step, before, after)
	}
}

func TestGitHubFlow_SignInCreatesAndLinks(t *testing.T) {
	a := newOAuthApp(t)
	const ip = "198.51.100.1"
	var secrets []string // must reach neither the logs nor the database

	// A new verified email creates a member with a working session.
	first := newBrowser(t, a.router, ip)
	created := a.startGitHub(first, "code-create", 1001, "new@example.com")
	wantRedirect(t, "first sign-in", first.get(created.callback("github")), "/")
	if first.cookie("/auth/github/callback", "oauth_github") != "" {
		t.Fatal("the state cookie survived the callback")
	}
	wantSignedIn(t, "first sign-in", first, "new@example.com")
	newID, _ := a.linkedMember(t, 1001)
	if got := a.rows(t); got.members != 1 || got.accounts != 1 {
		t.Fatalf("after first sign-in: %+v, want 1 member and 1 account", got)
	}

	// Replaying the callback fails before the token endpoint: the browser no
	// longer holds the state cookie.
	requests := a.github.TokenRequests()
	a.wantRefused(t, "replayed callback", first, created.callback("github"), http.StatusBadRequest)

	// So does a wrong state, with the cookie present.
	second := newBrowser(t, a.router, ip)
	wrong := a.startGitHub(second, "code-wrong-state", 1001, "new@example.com")
	forged := attempt{code: wrong.code, state: "not-the-state"}
	a.wantRefused(t, "wrong state", second, forged.callback("github"), http.StatusBadRequest)
	if got := a.github.TokenRequests(); got != requests {
		t.Fatalf("refused callbacks made %d token requests", got-requests)
	}

	// Signing in again finds the same member, even after its email changed.
	again := a.startGitHub(second, "code-again", 1001, "renamed@example.com")
	wantRedirect(t, "second sign-in", second.get(again.callback("github")), "/")
	wantSignedIn(t, "second sign-in", second, "new@example.com")
	if id, _ := a.linkedMember(t, 1001); id != newID {
		t.Fatalf("second sign-in: member %s, want %s", id, newID)
	}
	if got := a.rows(t); got.members != 1 || got.accounts != 1 {
		t.Fatalf("after second sign-in: %+v, want 1 member and 1 account", got)
	}

	// A verified email that matches a verified password member links to it.
	signUp := func(email string) {
		t.Helper()
		wantStatus(t, "sign up", do(a.router, http.MethodPost, "/signup", "",
			url.Values{"email": {email}, "password": {"correct horse battery staple"}}), http.StatusOK)
	}
	signUp("member@example.com")
	verify, err := url.Parse(lastLink(t, a.mailer, "member@example.com", "Verify your email"))
	if err != nil {
		t.Fatalf("parse verification link: %v", err)
	}
	wantStatus(t, "confirm email", do(a.router, http.MethodPost, "/verify", "",
		url.Values{"token": {verify.Query().Get("token")}}), http.StatusOK)
	memberID := a.memberID(t, "member@example.com")
	third := newBrowser(t, a.router, ip)
	link := a.startGitHub(third, "code-link", 1002, "Member@Example.com")
	wantRedirect(t, "linking sign-in", third.get(link.callback("github")), "/")
	wantSignedIn(t, "linking sign-in", third, "member@example.com")
	if id, _ := a.linkedMember(t, 1002); id != memberID {
		t.Fatalf("linking sign-in: member %s, want %s", id, memberID)
	}
	if got := a.rows(t); got.members != 2 || got.accounts != 2 {
		t.Fatalf("after linking: %+v, want 2 members and 2 accounts", got)
	}

	// One that matches an unverified member is refused: no session, link or
	// new member.
	signUp("unverified@example.com")
	fourth := newBrowser(t, a.router, ip)
	refused := a.startGitHub(fourth, "code-unverified", 1003, "unverified@example.com")
	requests = a.github.TokenRequests()
	a.wantRefused(t, "unverified member", fourth, refused.callback("github"), http.StatusForbidden)
	if got := a.github.TokenRequests(); got != requests+1 {
		t.Fatalf("unverified member: %d token requests, want 1", got-requests)
	}
	wantRedirect(t, "account after refusal", fourth.get("/account"), "/signin")

	// Neither the provider's token nor anything secret of an attempt is logged
	// or stored.
	for _, at := range []attempt{created, wrong, again, link, refused} {
		secrets = append(secrets, at.code, at.state, at.verifier)
	}
	secrets = append(secrets, githubToken, githubSecret,
		first.cookie("/account", middleware.SessionCookie), first.cookie("/account", middleware.RefreshCookie))
	var stored string
	err = a.pool.QueryRow(context.Background(), `SELECT string_agg(r, ' ') FROM (
		SELECT row_to_json(t)::text AS r FROM members t
		UNION ALL SELECT row_to_json(t)::text FROM oauth_accounts t
		UNION ALL SELECT row_to_json(t)::text FROM sessions t
		UNION ALL SELECT row_to_json(t)::text FROM refresh_tokens t
		UNION ALL SELECT row_to_json(t)::text FROM rate_limits t) all_rows`).Scan(&stored)
	if err != nil {
		t.Fatalf("read stored rows: %v", err)
	}
	logs := a.logs.String()
	if !strings.Contains(logs, "/auth/github/callback") {
		t.Fatal("the callback requests were not logged, so the check below proves nothing")
	}
	for i, s := range secrets {
		if s == "" {
			t.Fatalf("secret %d is empty", i)
		}
		if strings.Contains(logs, s) {
			t.Errorf("secret %d is in the logs", i)
		}
		if strings.Contains(stored, s) {
			t.Errorf("secret %d is in the database", i)
		}
	}
}

func TestOAuthFlow_CallbacksShareOneRateLimit(t *testing.T) {
	a := newOAuthApp(t)
	noisy := newBrowser(t, a.router, "198.51.100.1")
	providers := []string{authusecase.ProviderGitHub, authusecase.ProviderGoogle}

	// Ten callbacks from one address, split between the providers.
	for i := range 10 {
		wantStatus(t, "callback "+strconv.Itoa(i+1),
			noisy.get("/auth/"+providers[i%2]+"/callback?state=s&code=c"), http.StatusBadRequest)
	}
	// The eleventh is refused on either provider, although state and cookie
	// match; the start routes still redirect.
	limited := a.startGitHub(noisy, "code-limited", 2000, "limited@example.com")
	googleAttempt, _ := noisy.start(authusecase.ProviderGoogle, "code-limited-google")
	for i, at := range []attempt{limited, googleAttempt} {
		rec := noisy.get(at.callback(providers[i]))
		wantStatus(t, "limited "+providers[i]+" callback", rec, http.StatusTooManyRequests)
		if got := rec.Header().Get("Retry-After"); got != "900" {
			t.Fatalf("Retry-After = %q, want 900", got)
		}
	}
	if gh, gg := a.github.TokenRequests(), a.google.TokenRequests(); gh != 0 || gg != 0 {
		t.Fatalf("limited callbacks made %d GitHub and %d Google token requests", gh, gg)
	}

	// Another address is unaffected.
	other := newBrowser(t, a.router, "198.51.100.2")
	at := a.startGitHub(other, "code-other", 2001, "other@example.com")
	wantRedirect(t, "sign-in from another address", other.get(at.callback("github")), "/")
	// The fake Google rejects this grant; what matters is that it was asked.
	g, _ := other.start(authusecase.ProviderGoogle, "code-other-google")
	other.get(g.callback("google"))
	if got := a.google.TokenRequests(); got != 1 {
		t.Fatalf("Google token requests from another address = %d, want 1", got)
	}
}
