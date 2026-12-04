package integration

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	authusecase "github.com/s09z/go-members-blog/internal/auth/usecase"
	"github.com/s09z/go-members-blog/internal/delivery/http/middleware"
	"github.com/s09z/go-members-blog/internal/infrastructure/mail"
)

// stepClock is a clock the test moves by hand.
type stepClock struct {
	mu sync.Mutex
	t  time.Time
}

func newStepClock() *stepClock {
	return &stepClock{t: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
}

func (c *stepClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *stepClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// quickHasher skips argon2 so that a password reset reaches its transaction
// while a renewal is still running.
type quickHasher struct {
	// afterVerify runs between a password check and what follows it.
	afterVerify func()
}

func (*quickHasher) Hash(p string) (string, error) { return "h:" + p, nil }

func (h *quickHasher) Verify(p, enc string) (bool, error) {
	if h.afterVerify != nil {
		h.afterVerify()
	}
	return enc == "h:"+p, nil
}

const (
	memberEmail    = "reader@example.com"
	memberPassword = "correct horse battery staple"
	newPassword    = "another long passphrase 42"
)

// refreshEnv is the application with one signed-up member.
type refreshEnv struct {
	app
	clock  *stepClock
	mailer *mail.Fake
	hasher *quickHasher
	member string
}

func newRefreshEnv(t *testing.T) refreshEnv {
	t.Helper()
	clk, mailer, hasher := newStepClock(), &mail.Fake{}, &quickHasher{}
	e := refreshEnv{app: newApp(t, mailer, clk, hasher), clock: clk, mailer: mailer, hasher: hasher}
	if err := e.auth.SignUp(context.Background(), memberEmail, memberPassword); err != nil {
		t.Fatalf("sign up: %v", err)
	}
	err := e.pool.QueryRow(context.Background(), `SELECT id::text FROM members`).Scan(&e.member)
	if err != nil {
		t.Fatalf("select member: %v", err)
	}
	return e
}

func (e refreshEnv) signIn(t *testing.T) authusecase.Tokens {
	t.Helper()
	tok, err := e.auth.CreateSessionFor(context.Background(), e.member)
	if err != nil {
		t.Fatalf("sign in: %v", err)
	}
	return tok
}

func (e refreshEnv) refresh(t *testing.T, raw string) authusecase.Renewal {
	t.Helper()
	r, err := e.auth.Refresh(context.Background(), raw)
	if err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	return r
}

func (e refreshEnv) family(t *testing.T, rawRefresh string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	err := e.pool.QueryRow(context.Background(), `SELECT family_id FROM refresh_tokens WHERE token_hash = $1`,
		authdomain.HashToken(rawRefresh)).Scan(&id)
	if err != nil {
		t.Fatalf("select family: %v", err)
	}
	return id
}

// rows counts what the database holds for a family.
func (e refreshEnv) rows(t *testing.T, family uuid.UUID) (sessions, refresh int) {
	t.Helper()
	err := e.pool.QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM sessions WHERE family_id = $1),
		(SELECT count(*) FROM refresh_tokens WHERE family_id = $1)`, family).Scan(&sessions, &refresh)
	if err != nil {
		t.Fatalf("count rows: %v", err)
	}
	return sessions, refresh
}

func (e refreshEnv) wantRows(t *testing.T, family uuid.UUID, sessions, refresh int) {
	t.Helper()
	if s, r := e.rows(t, family); s != sessions || r != refresh {
		t.Fatalf("family has %d sessions and %d refresh tokens, want %d and %d", s, r, sessions, refresh)
	}
}

// Sign-out arrives after the session expired: the middleware renews during the
// very request that signs out, and nothing may survive it.
func TestSignOut_AfterSessionExpiryRevokesFamily(t *testing.T) {
	for _, tt := range []struct {
		name        string
		sendSession bool // false: the browser already dropped the cookie
		rotatedBy   time.Duration
	}{
		{name: "browser dropped the session cookie"},
		{name: "browser sent the expired session", sendSession: true},
		{name: "another request rotated moments before", rotatedBy: time.Second},
	} {
		t.Run(tt.name, func(t *testing.T) {
			e := newRefreshEnv(t)
			rec := do(e.router, http.MethodPost, "/signin", "",
				url.Values{"email": {memberEmail}, "password": {memberPassword}})
			wantRedirect(t, "sign in", rec, "/")
			session := setCookie(t, rec, middleware.SessionCookie)
			refresh := setCookie(t, rec, middleware.RefreshCookie)
			family := e.family(t, refresh)
			other := e.signIn(t)
			e.clock.advance(16 * time.Minute)
			if tt.rotatedBy > 0 {
				e.refresh(t, refresh)
				e.clock.advance(tt.rotatedBy)
			}
			if !tt.sendSession {
				session = ""
			}

			rec = withCookies(e.router, http.MethodPost, "/signout", session, refresh)

			wantRedirect(t, "sign out", rec, "/signin")
			wantCookiesCleared(t, "sign out", rec)
			e.wantRows(t, family, 0, 0)
			// The middleware did renew, and what it handed out is already dead.
			issued := 0
			for _, c := range rec.Result().Cookies() {
				if c.Value == "" {
					continue
				}
				issued++
				session, refresh := c.Value, ""
				if c.Name == middleware.RefreshCookie {
					session, refresh = "", c.Value
				}
				got := withCookies(e.router, http.MethodGet, "/account", session, refresh)
				wantRedirect(t, "token issued during sign-out", got, "/signin")
			}
			if issued == 0 {
				t.Fatal("the middleware issued nothing: the renewal path was not exercised")
			}
			// Another sign-in of the same member is untouched.
			e.wantRows(t, e.family(t, other.Refresh), 1, 1)
		})
	}
}

func TestSessionRenewal_ThroughRouter(t *testing.T) {
	e := newRefreshEnv(t)
	tok := e.signIn(t)
	e.clock.advance(16 * time.Minute)

	rec := withCookies(e.router, http.MethodGet, "/account", tok.Session, tok.Refresh)

	wantStatus(t, "account with an expired session", rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), memberEmail) {
		t.Fatal("account page does not show the member")
	}
	session := setCookie(t, rec, middleware.SessionCookie)
	if setCookie(t, rec, middleware.RefreshCookie) == tok.Refresh || session == tok.Session {
		t.Fatal("the tokens did not rotate")
	}
	rec = withCookies(e.router, http.MethodGet, "/account", session, "")
	wantStatus(t, "account with the new session", rec, http.StatusOK)
}

func TestRefresh_RevocationSurvivesTheError(t *testing.T) {
	e := newRefreshEnv(t)
	tok, other := e.signIn(t), e.signIn(t)
	family := e.family(t, tok.Refresh)
	e.refresh(t, e.refresh(t, tok.Refresh).Tokens.Refresh) // the successor was used
	e.clock.advance(11 * time.Second)

	_, err := e.auth.Refresh(context.Background(), tok.Refresh)

	if !errors.Is(err, authdomain.ErrSessionNotFound) {
		t.Fatalf("err = %v, want ErrSessionNotFound", err)
	}
	e.wantRows(t, family, 0, 0)
	e.wantRows(t, e.family(t, other.Refresh), 1, 1)
}

// together runs the functions as close to simultaneously as it can.
func together(fns ...func()) {
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, fn := range fns {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			fn()
		}()
	}
	close(start)
	wg.Wait()
}

func TestRefresh_ConcurrentRenewalsMakeOneRefreshToken(t *testing.T) {
	e := newRefreshEnv(t)
	const requests = 8
	for round := range 10 {
		tok := e.signIn(t)
		family := e.family(t, tok.Refresh)
		renewals := make([]authusecase.Renewal, requests)
		errs := make([]error, requests)
		fns := make([]func(), requests)
		for i := range fns {
			fns[i] = func() { renewals[i], errs[i] = e.auth.Refresh(context.Background(), tok.Refresh) }
		}

		together(fns...)

		rotations := 0
		for i, r := range renewals {
			if errs[i] != nil || r.Tokens.Session == "" || r.Member.ID != e.member {
				t.Fatalf("round %d request %d: session %t, %v; want all to stay signed in",
					round, i, r.Tokens.Session != "", errs[i])
			}
			if r.Tokens.Refresh != "" {
				rotations++
			}
		}
		if rotations != 1 {
			t.Fatalf("round %d: %d new refresh tokens, want exactly 1", round, rotations)
		}
		// The sign-in's pair, one successor and one session per request.
		e.wantRows(t, family, 1+requests, 2)
	}
}

// Parallel requests carry the same old token after its successor was lost: one
// recovers, and the rest must not supersede what it issued.
func TestRefresh_ConcurrentRecoveriesLeaveOneLiveToken(t *testing.T) {
	e := newRefreshEnv(t)
	const requests = 8
	for round := range 10 {
		tok := e.signIn(t)
		family := e.family(t, tok.Refresh)
		e.refresh(t, tok.Refresh) // the answer never reaches the browser
		e.clock.advance(11 * time.Second)
		renewals := make([]authusecase.Renewal, requests)
		errs := make([]error, requests)
		fns := make([]func(), requests)
		for i := range fns {
			fns[i] = func() { renewals[i], errs[i] = e.auth.Refresh(context.Background(), tok.Refresh) }
		}

		together(fns...)

		var issued []string
		for i, r := range renewals {
			if errs[i] != nil || r.Tokens.Session == "" || r.Member.ID != e.member {
				t.Fatalf("round %d request %d: session %t, %v; want all to stay signed in",
					round, i, r.Tokens.Session != "", errs[i])
			}
			if r.Tokens.Refresh != "" {
				issued = append(issued, r.Tokens.Refresh)
			}
		}
		if len(issued) != 1 {
			t.Fatalf("round %d: %d new refresh tokens, want exactly 1", round, len(issued))
		}
		// The sign-in's session, the lost one and one per request; the first,
		// the lost and the recovered refresh token.
		e.wantRows(t, family, 2+requests, 3)
		if live := e.liveRefresh(t, family); live != 1 {
			t.Fatalf("round %d: %d live refresh tokens, want 1", round, live)
		}
		e.refresh(t, issued[0])
	}
}

// liveRefresh counts the refresh tokens of a family that are neither used nor
// superseded.
func (e refreshEnv) liveRefresh(t *testing.T, family uuid.UUID) int {
	t.Helper()
	var n int
	err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM refresh_tokens
		WHERE family_id = $1 AND used_at IS NULL AND superseded_at IS NULL`, family).Scan(&n)
	if err != nil {
		t.Fatalf("count live refresh tokens: %v", err)
	}
	return n
}

// A recovery that fails at its last write leaves everything as it was.
func TestRefresh_FailedRecoveryChangesNothing(t *testing.T) {
	e := newRefreshEnv(t)
	ctx := context.Background()
	tok := e.signIn(t)
	family := e.family(t, tok.Refresh)
	lost := e.refresh(t, tok.Refresh)
	e.clock.advance(11 * time.Second)
	snapshot := func() string {
		t.Helper()
		var s string
		err := e.pool.QueryRow(ctx, `SELECT
			(SELECT string_agg(r::text, ';' ORDER BY r.token_hash) FROM refresh_tokens r) || '|' ||
			(SELECT string_agg(s::text, ';' ORDER BY s.token_hash) FROM sessions s)`).Scan(&s)
		if err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		return s
	}
	before := snapshot()
	_, err := e.pool.Exec(ctx, `
		CREATE FUNCTION refuse_successor() RETURNS trigger LANGUAGE plpgsql AS
			$$ BEGIN RAISE EXCEPTION 'refused'; END $$;
		CREATE TRIGGER refuse_successor BEFORE UPDATE OF successor_hash ON refresh_tokens
			FOR EACH ROW EXECUTE FUNCTION refuse_successor()`)
	if err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	_, err = e.auth.Refresh(ctx, tok.Refresh)

	if err == nil || errors.Is(err, authdomain.ErrSessionNotFound) || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("err = %v, want the failure", err)
	}
	if after := snapshot(); after != before {
		t.Fatal("the failed recovery left changes behind")
	}
	if _, err := e.pool.Exec(ctx, `DROP TRIGGER refuse_successor ON refresh_tokens`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	e.refresh(t, lost.Tokens.Refresh) // the lost token is still usable
	e.wantRows(t, family, 3, 3)
}

// prepareReset requests a password reset and returns the step that confirms it.
func (e refreshEnv) prepareReset(t *testing.T) func(context.Context) error {
	t.Helper()
	if err := e.auth.RequestReset(context.Background(), memberEmail); err != nil {
		t.Fatalf("request reset: %v", err)
	}
	link, err := url.Parse(lastLink(t, e.mailer, memberEmail, "Reset your password"))
	if err != nil {
		t.Fatalf("parse reset link: %v", err)
	}
	token := link.Query().Get("token")
	return func(ctx context.Context) error { return e.auth.ConfirmReset(ctx, token, newPassword) }
}

// wantNoSignIn checks that a sign-in was refused and nothing is signed in.
func (e refreshEnv) wantNoSignIn(t *testing.T, tok authusecase.Tokens, err error) {
	t.Helper()
	if !errors.Is(err, authdomain.ErrInvalidCredentials) || tok != (authusecase.Tokens{}) {
		t.Errorf("sign-in: got tokens: %t, err = %v; want ErrInvalidCredentials", tok != (authusecase.Tokens{}), err)
	}
	var sessions, refresh int
	err = e.pool.QueryRow(context.Background(),
		`SELECT (SELECT count(*) FROM sessions), (SELECT count(*) FROM refresh_tokens)`).Scan(&sessions, &refresh)
	if err != nil || sessions != 0 || refresh != 0 {
		t.Errorf("%d sessions and %d refresh tokens survived the reset, %v", sessions, refresh, err)
	}
}

// The reset commits after the old password was checked and before the sign-in
// stores anything.
func TestSignIn_ResetCommittedAfterVerificationLeavesNothing(t *testing.T) {
	e := newRefreshEnv(t)
	ctx := context.Background()
	reset := e.prepareReset(t)
	resets := 0
	e.hasher.afterVerify = func() {
		resets++
		if err := reset(ctx); err != nil {
			t.Errorf("reset: %v", err)
		}
	}

	tok, err := e.auth.SignIn(ctx, memberEmail, memberPassword)

	if resets != 1 {
		t.Fatalf("resets = %d, want 1 during the sign-in", resets)
	}
	e.wantNoSignIn(t, tok, err)
	e.hasher.afterVerify = nil
	if _, err := e.auth.SignIn(ctx, memberEmail, newPassword); err != nil {
		t.Fatalf("sign in with the new password: %v", err)
	}
}

// The reset has deleted the member's tokens but not yet committed, so the old
// password still reads as right. The sign-in must wait for it. A trigger holds
// the reset at that point until the test lets go of an advisory lock.
func TestSignIn_WaitsForResetInProgress(t *testing.T) {
	e := newRefreshEnv(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	reset := e.prepareReset(t)

	// Advisory locks are shared by the whole database, so the key is random.
	id := uuid.New()
	key := int64(binary.BigEndian.Uint64(id[:8])) //nolint:gosec // any 64 bits make a key
	_, err := e.pool.Exec(ctx, fmt.Sprintf(`
		CREATE FUNCTION hold_reset() RETURNS trigger LANGUAGE plpgsql AS
			$$ BEGIN PERFORM pg_advisory_xact_lock(%d); RETURN NULL; END $$;
		CREATE TRIGGER hold_reset AFTER DELETE ON refresh_tokens
			FOR EACH STATEMENT EXECUTE FUNCTION hold_reset()`, key))
	if err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	holder, err := e.pool.Acquire(ctx)
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	defer holder.Release()
	var holderPID int
	err = holder.QueryRow(ctx, `SELECT pg_backend_pid() FROM pg_advisory_lock($1)`, key).Scan(&holderPID)
	if err != nil {
		t.Fatalf("take advisory lock: %v", err)
	}
	var once sync.Once
	release := func() {
		once.Do(func() {
			if _, err := holder.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, key); err != nil {
				t.Errorf("release advisory lock: %v", err)
			}
		})
	}
	defer release()

	// blockedBy waits until some backend waits for pid, and returns that
	// backend. It returns 0 when done is closed first.
	blockedBy := func(pid int, done <-chan struct{}) int {
		t.Helper()
		for {
			var waiting int
			err := holder.QueryRow(ctx, `SELECT COALESCE(
				(SELECT pid FROM pg_stat_activity WHERE $1 = ANY(pg_blocking_pids(pid)) LIMIT 1), 0)`, pid).Scan(&waiting)
			if err != nil {
				t.Fatalf("look for a waiting backend: %v", err)
			}
			if waiting != 0 {
				return waiting
			}
			select {
			case <-done:
				return 0
			case <-time.After(5 * time.Millisecond):
			}
		}
	}

	var resetErr, signInErr error
	var tok authusecase.Tokens
	resetDone, signInDone := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(resetDone)
		resetErr = reset(ctx)
	}()
	resetPID := blockedBy(holderPID, resetDone)
	if resetPID == 0 {
		t.Fatalf("the reset finished without being held: %v", resetErr)
	}
	go func() {
		defer close(signInDone)
		tok, signInErr = e.auth.SignIn(ctx, memberEmail, memberPassword)
	}()
	waited := blockedBy(resetPID, signInDone) != 0
	release()
	<-resetDone
	<-signInDone

	if resetErr != nil {
		t.Fatalf("reset: %v", resetErr)
	}
	if !waited {
		t.Error("the sign-in did not wait for the reset")
	}
	e.wantNoSignIn(t, tok, signInErr)
}

// A renewal that overlaps a revocation must not leave a row behind it.
func TestRefresh_RenewalRacingRevocationLeavesNoRows(t *testing.T) {
	revocations := []struct {
		name string
		// prepare returns the revocation to race against the renewal of the
		// live token; used is an earlier one whose successor was used too.
		prepare func(t *testing.T, e refreshEnv, used, live string) func() error
	}{
		{"reuse", func(_ *testing.T, e refreshEnv, used, _ string) func() error {
			return func() error {
				_, err := e.auth.Refresh(context.Background(), used)
				if errors.Is(err, authdomain.ErrSessionNotFound) {
					return nil
				}
				return errors.Join(errors.New("reuse was not rejected"), err)
			}
		}},
		{"sign-out", func(_ *testing.T, e refreshEnv, _, live string) func() error {
			return func() error { return e.auth.SignOut(context.Background(), "", live) }
		}},
		{"sign-out with a used token", func(_ *testing.T, e refreshEnv, used, _ string) func() error {
			return func() error { return e.auth.SignOut(context.Background(), "", used) }
		}},
		{"password reset", func(t *testing.T, e refreshEnv, _, _ string) func() error {
			reset := e.prepareReset(t)
			return func() error { return reset(context.Background()) }
		}},
	}
	for _, rv := range revocations {
		t.Run(rv.name, func(t *testing.T) {
			e := newRefreshEnv(t)
			for round := range 40 {
				first := e.signIn(t)
				family := e.family(t, first.Refresh)
				// first's successor has been used, so presenting first again is theft.
				live := e.refresh(t, e.refresh(t, first.Refresh).Tokens.Refresh).Tokens.Refresh
				e.clock.advance(11 * time.Second)
				revoke := rv.prepare(t, e, first.Refresh, live)

				var renewErr, revokeErr error
				together(
					func() { _, renewErr = e.auth.Refresh(context.Background(), live) },
					func() { revokeErr = revoke() },
				)

				if renewErr != nil && !errors.Is(renewErr, authdomain.ErrSessionNotFound) {
					t.Fatalf("round %d: renewal: %v", round, renewErr)
				}
				if revokeErr != nil {
					t.Fatalf("round %d: revocation: %v", round, revokeErr)
				}
				if s, r := e.rows(t, family); s != 0 || r != 0 {
					t.Fatalf("round %d: %d sessions and %d refresh tokens survived the revocation", round, s, r)
				}
			}
		})
	}
}

// Signing in again from a browser that is already signed in ends the old
// sign-in: its refresh token no longer renews.
func TestSignInAgain_RevokesPreviousSignIn(t *testing.T) {
	e := newRefreshEnv(t)
	old := e.signIn(t)

	req := httptest.NewRequest(http.MethodPost, "/signin", strings.NewReader(
		url.Values{"email": {memberEmail}, "password": {memberPassword}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: middleware.SessionCookie, Value: old.Session})
	req.AddCookie(&http.Cookie{Name: middleware.RefreshCookie, Value: old.Refresh})
	rec := httptest.NewRecorder()
	e.router.ServeHTTP(rec, req)
	wantRedirect(t, "sign in again", rec, "/")
	newSession := setCookie(t, rec, middleware.SessionCookie)
	newRefresh := setCookie(t, rec, middleware.RefreshCookie)

	wantRedirect(t, "old session", withCookies(e.router, http.MethodGet, "/account", old.Session, ""), "/signin")
	stale := withCookies(e.router, http.MethodGet, "/account", "", old.Refresh)
	wantRedirect(t, "old refresh token", stale, "/signin")
	wantCookiesCleared(t, "old refresh token", stale)
	wantStatus(t, "new session", withCookies(e.router, http.MethodGet, "/account", newSession, ""), http.StatusOK)
	wantStatus(t, "new refresh token", withCookies(e.router, http.MethodGet, "/account", "", newRefresh), http.StatusOK)
}
