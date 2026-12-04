package authhttp

import (
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
)

func TestProviderLinks_OnSignInAndSignUpPages(t *testing.T) {
	// Every way these two forms are rendered: first visit and rejected post.
	pages := []struct {
		name   string
		render func(env) *httptest.ResponseRecorder
	}{
		{"sign-in", func(e env) *httptest.ResponseRecorder { return e.get("/signin") }},
		{"sign-in missing fields", func(e env) *httptest.ResponseRecorder { return e.post("/signin", url.Values{}) }},
		{"sign-in bad credentials", func(e env) *httptest.ResponseRecorder {
			e.svc.signInErr = authdomain.ErrInvalidCredentials
			return e.post("/signin", url.Values{"email": {"a@example.com"}, "password": {"wrong password"}})
		}},
		{"sign-up", func(e env) *httptest.ResponseRecorder { return e.get("/signup") }},
		{"sign-up missing fields", func(e env) *httptest.ResponseRecorder { return e.post("/signup", url.Values{}) }},
		{"sign-up weak password", func(e env) *httptest.ResponseRecorder {
			e.svc.signUpErr = authdomain.ErrWeakPassword
			return e.post("/signup", url.Values{"email": {"a@example.com"}, "password": {"short"}})
		}},
	}
	links := []string{
		`<a href="/auth/github" class="underline">Sign in with GitHub</a>`,
		`<a href="/auth/google" class="underline">Sign in with Google</a>`,
	}
	for _, enabled := range []bool{true, false} {
		for _, p := range pages {
			name := p.name + "/disabled"
			if enabled {
				name = p.name + "/enabled"
			}
			t.Run(name, func(t *testing.T) {
				e := newEnvWith(t, true, func(d *Deps) { d.ProviderSignIn = enabled })
				body := p.render(e).Body.String()
				if !strings.Contains(body, "<form") {
					t.Fatalf("page has no form: %s", body)
				}
				for _, link := range links {
					if got := strings.Contains(body, link); got != enabled {
						t.Errorf("contains %s = %v, want %v", link, got, enabled)
					}
				}
				if !enabled && strings.Contains(body, "/auth/") {
					t.Error("page points at a provider route that is not mounted")
				}
			})
		}
	}
}
