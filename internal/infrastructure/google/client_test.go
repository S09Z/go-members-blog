package google

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/s09z/go-members-blog/internal/auth/usecase"
	"github.com/s09z/go-members-blog/internal/infrastructure/oauth"
	googlefake "github.com/s09z/go-members-blog/test/fakes/google"
)

const testVerifier = "test-verifier"

var testNow = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

type fixedClock struct{ t time.Time }

func (c fixedClock) Now() time.Time { return c.t }

func newTestClient() *Client {
	return NewClient("client-id", "client-secret", "https://blog.example", fixedClock{testNow})
}

// testKey returns one 2048-bit key per test run.
var testKey = sync.OnceValue(func() *rsa.PrivateKey { return generateKey(2048) })

func generateKey(bits int) *rsa.PrivateKey {
	key, err := rsa.GenerateKey(rand.Reader, bits)
	if err != nil {
		panic(err)
	}
	return key
}

func serve(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestNewClient_Defaults(t *testing.T) {
	c := NewClient("id", "secret", "https://blog.example/", fixedClock{testNow})
	got := []string{c.AuthBaseURL, c.TokenBaseURL, c.CertsBaseURL, c.redirectURI}
	want := []string{
		"https://accounts.google.com", "https://oauth2.googleapis.com", "https://www.googleapis.com",
		"https://blog.example/auth/google/callback",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("URLs = %q, want %q", got, want)
	}
	if c.http.Timeout != 10*time.Second {
		t.Fatalf("timeout = %v, want 10s", c.http.Timeout)
	}
}

func TestBegin_AuthorizeURL(t *testing.T) {
	c := newTestClient()
	authorizeURL, state, verifier, err := c.Begin()
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	u, err := url.Parse(authorizeURL)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got := u.Scheme + "://" + u.Host + u.Path; got != "https://accounts.google.com/o/oauth2/v2/auth" {
		t.Fatalf("authorize endpoint = %q", got)
	}
	query := u.Query()
	nonce := query.Get("nonce")
	want := url.Values{
		"response_type":         {"code"},
		"client_id":             {"client-id"},
		"redirect_uri":          {"https://blog.example/auth/google/callback"},
		"scope":                 {"openid email"},
		"state":                 {state},
		"nonce":                 {nonce},
		"code_challenge":        {oauth.Challenge(verifier)},
		"code_challenge_method": {"S256"},
	}
	if !reflect.DeepEqual(query, want) {
		t.Fatalf("query = %v, want %v", query, want)
	}
	if len(state) < 43 || len(verifier) < 43 || state == verifier {
		t.Fatalf("state and verifier are not two random tokens")
	}
	// The nonce is a fresh hash of the verifier: it must not repeat the
	// challenge or give away the verifier.
	if raw, err := base64.RawURLEncoding.DecodeString(nonce); err != nil || len(raw) != sha256.Size {
		t.Fatalf("nonce %q is not a base64url SHA-256", nonce)
	}
	if nonce == oauth.Challenge(verifier) || nonce == verifier || nonce == state {
		t.Fatalf("nonce %q repeats another value", nonce)
	}

	second, _, _, err := c.Begin()
	if err != nil {
		t.Fatalf("second Begin: %v", err)
	}
	if u2, _ := url.Parse(second); u2.Query().Get("nonce") == nonce {
		t.Fatal("two attempts share a nonce")
	}
}

func TestExchange_SendsForm(t *testing.T) {
	c := newTestClient()
	c.TokenBaseURL = serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/token" || r.URL.RawQuery != "" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		if got := r.Header.Get("Content-Type"); got != "application/x-www-form-urlencoded" {
			t.Errorf("Content-Type = %q", got)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		want := url.Values{
			"grant_type": {"authorization_code"}, "code": {"the-code"},
			"client_id": {"client-id"}, "client_secret": {"client-secret"},
			"redirect_uri": {"https://blog.example/auth/google/callback"}, "code_verifier": {"the-verifier"},
		}
		if !reflect.DeepEqual(r.PostForm, want) {
			t.Errorf("form = %v, want %v", r.PostForm, want)
		}
		_, _ = io.WriteString(w, `{"access_token":"at","id_token":"the-id-token","token_type":"Bearer"}`)
	}))

	got, err := c.Exchange(context.Background(), "the-code", "the-verifier")
	if err != nil || got != "the-id-token" {
		t.Fatalf("got %q, %v; want the ID token", got, err)
	}
}

func TestExchange_ErrorsDoNotEchoSecretsOrBody(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{"error JSON", http.StatusOK, `{"error":"leaky-marker","error_description":"leaky-marker"}`},
		{"error alongside token", http.StatusOK, `{"error":"leaky-marker","id_token":"leaky-marker"}`},
		{"non-200", http.StatusBadRequest, `{"error":"leaky-marker","id_token":"leaky-marker"}`},
		{"not JSON", http.StatusOK, `leaky-marker`},
		{"no ID token", http.StatusOK, `{"access_token":"leaky-marker"}`},
		{"over the cap", http.StatusOK, `{"scope":"` + strings.Repeat("a", maxResponseBytes) + `","id_token":"leaky-marker"}`},
		{"redirect is not followed", http.StatusTemporaryRedirect, `leaky-marker`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			c := newTestClient()
			c.TokenBaseURL = serve(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				w.Header().Set("Location", "/elsewhere")
				w.WriteHeader(tt.status)
				_, _ = io.WriteString(w, tt.body)
			}))

			got, err := c.Exchange(context.Background(), "code-value", "verifier-value")
			if err == nil || got != "" {
				t.Fatalf("got %q, %v; want an error and no token", got, err)
			}
			if calls != 1 {
				t.Errorf("server got %d requests, want 1", calls)
			}
			// "invalid character 'l'" would be the JSON decoder quoting the body.
			for _, s := range []string{"leaky-marker", "invalid character", "client-secret", "code-value", "verifier-value"} {
				if strings.Contains(err.Error(), s) {
					t.Errorf("error %q contains %q", err, s)
				}
			}
		})
	}
}

// idTokenParts is everything a test may change about an ID token.
type idTokenParts struct {
	header, claims map[string]any
	key            *rsa.PrivateKey
}

// validParts describes an ID token that passes every check.
func validParts() idTokenParts {
	return idTokenParts{
		header: map[string]any{"alg": "RS256", "kid": googlefake.KeyID, "typ": "JWT"},
		claims: map[string]any{
			"iss": "https://accounts.google.com", "aud": "client-id", "sub": "110169484474386276334",
			"exp": testNow.Add(time.Hour).Unix(), "nonce": nonceFor(testVerifier),
			"email": "reader@example.com", "email_verified": true, "hd": "example.com",
		},
		key: testKey(),
	}
}

func sign(t *testing.T, p idTokenParts) string {
	t.Helper()
	token, err := googlefake.Sign(p.key, p.header, p.claims)
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	return token
}

// certsClient returns a Client that trusts the given public key.
func certsClient(t *testing.T, key *rsa.PrivateKey) *Client {
	t.Helper()
	c := newTestClient()
	c.CertsBaseURL = serve(t, (&googlefake.Server{Key: key}).Handler())
	return c
}

func TestProfile_AcceptsValidIDToken(t *testing.T) {
	tests := []struct {
		name   string
		change func(claims map[string]any)
	}{
		{"https issuer", func(map[string]any) {}},
		{"bare issuer", func(c map[string]any) { c["iss"] = "accounts.google.com" }},
		{"matching azp", func(c map[string]any) { c["azp"] = "client-id" }},
		{"expired within the leeway", func(c map[string]any) { c["exp"] = testNow.Add(-59 * time.Second).Unix() }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validParts()
			tt.change(p.claims)

			got, err := certsClient(t, p.key).Profile(context.Background(), sign(t, p), testVerifier)
			if err != nil {
				t.Fatalf("Profile: %v", err)
			}
			want := usecase.ProviderProfile{
				Provider: "google", ProviderUserID: "110169484474386276334",
				Email: "reader@example.com", EmailVerified: true,
			}
			if got != want {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}

// The nonce sent to Google is the one expected back for the same verifier.
func TestProfile_AcceptsNonceFromBegin(t *testing.T) {
	c := certsClient(t, testKey())
	authorizeURL, _, verifier, err := c.Begin()
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	u, err := url.Parse(authorizeURL)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	p := validParts()
	p.claims["nonce"] = u.Query().Get("nonce")
	token := sign(t, p)

	if _, err := c.Profile(context.Background(), token, verifier); err != nil {
		t.Fatalf("Profile with the attempt's verifier: %v", err)
	}
	if _, err := c.Profile(context.Background(), token, testVerifier); err == nil {
		t.Fatal("another attempt's verifier accepted the token")
	}
}

func TestProfile_EmailVerifiedOnlyAsJSONTrue(t *testing.T) {
	tests := []struct {
		name  string
		value any // nil removes the claim
	}{
		{"false", false},
		{"string true", "true"},
		{"number", 1},
		{"object", map[string]any{"value": true}},
		{"missing", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validParts()
			p.claims["email_verified"] = tt.value
			if tt.value == nil {
				delete(p.claims, "email_verified")
			}

			got, err := certsClient(t, p.key).Profile(context.Background(), sign(t, p), testVerifier)
			if err != nil {
				t.Fatalf("Profile: %v", err)
			}
			// An already linked account still signs in, by its id alone.
			want := usecase.ProviderProfile{Provider: "google", ProviderUserID: "110169484474386276334"}
			if got != want {
				t.Fatalf("got %+v, want no email and unverified %+v", got, want)
			}
		})
	}
}

// assertRejected checks that the token yields an error that quotes neither it
// nor its claims, and no profile.
func assertRejected(t *testing.T, c *Client, token string) {
	t.Helper()
	got, err := c.Profile(context.Background(), token, testVerifier)
	if err == nil || got != (usecase.ProviderProfile{}) {
		t.Fatalf("got %+v, %v; want an error and an empty profile", got, err)
	}
	secrets := []string{"reader@example.com", "110169484474386276334", testVerifier, nonceFor(testVerifier), "leaky-marker"}
	for _, s := range append(secrets, strings.Split(token, ".")...) {
		if len(s) > 8 && strings.Contains(err.Error(), s) {
			t.Errorf("error %q contains %q", err, s)
		}
	}
}

// Each change breaks exactly one rule; the token is otherwise valid and
// correctly signed, so only that rule's check can reject it.
func TestProfile_RejectsBadIDToken(t *testing.T) {
	header := func(k string, v any) func(*idTokenParts) {
		return func(p *idTokenParts) { p.header[k] = v }
	}
	claim := func(k string, v any) func(*idTokenParts) {
		return func(p *idTokenParts) { p.claims[k] = v }
	}
	without := func(k string) func(*idTokenParts) {
		return func(p *idTokenParts) { delete(p.claims, k) }
	}
	tests := []struct {
		name   string
		change func(*idTokenParts)
	}{
		{"alg none", header("alg", "none")},
		{"alg HS256", header("alg", "HS256")},
		{"alg RS384", header("alg", "RS384")},
		{"alg lower case", header("alg", "rs256")},
		{"alg not a string", header("alg", []string{"RS256"})},
		{"alg missing", func(p *idTokenParts) { delete(p.header, "alg") }},
		{"unknown kid", header("kid", "leaky-marker")},
		{"kid missing", func(p *idTokenParts) { delete(p.header, "kid") }},
		{"signed by another key", func(p *idTokenParts) { p.key = generateKey(2048) }},

		{"wrong iss", claim("iss", "https://leaky-marker.example")},
		{"iss with a suffix", claim("iss", "https://accounts.google.com.leaky-marker.example")},
		{"iss missing", without("iss")},
		{"wrong aud", claim("aud", "leaky-marker")},
		{"aud list", claim("aud", []string{"client-id"})},
		{"aud missing", without("aud")},
		{"wrong azp", claim("azp", "leaky-marker")},
		{"empty azp", claim("azp", "")},
		{"azp not a string", claim("azp", []string{"client-id"})},
		{"expired", claim("exp", testNow.Add(-61*time.Second).Unix())},
		{"expired by exactly the leeway", claim("exp", testNow.Add(-time.Minute).Unix())},
		{"exp not a number", claim("exp", "9999999999")},
		{"exp missing", without("exp")},
		{"empty sub", claim("sub", "")},
		{"sub not a string", claim("sub", 12345)},
		{"sub missing", without("sub")},
		{"sub under another case", func(p *idTokenParts) { delete(p.claims, "sub"); p.claims["SUB"] = "1" }},
		{"wrong nonce", claim("nonce", "leaky-marker")},
		{"nonce of another verifier", claim("nonce", nonceFor("other-verifier"))},
		{"empty nonce", claim("nonce", "")},
		{"nonce not a string", claim("nonce", 1)},
		{"nonce missing", without("nonce")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := certsClient(t, testKey())
			p := validParts()
			p.header, p.claims = maps.Clone(p.header), maps.Clone(p.claims)
			tt.change(&p)
			assertRejected(t, c, sign(t, p))
		})
	}
}

func TestProfile_RejectsMalformedOrForgedToken(t *testing.T) {
	p := validParts()
	good := sign(t, p)
	parts := strings.Split(good, ".")
	other := validParts()
	other.claims["sub"] = "999999999999999999999"
	otherPayload := strings.Split(sign(t, other), ".")[1]

	unsigned := func(header map[string]any) string {
		s, err := googlefake.SigningInput(header, p.claims)
		if err != nil {
			t.Fatalf("signing input: %v", err)
		}
		return s
	}
	// The classic confusion attack: an HMAC keyed with the public key.
	hs256 := unsigned(map[string]any{"alg": "HS256", "kid": googlefake.KeyID})
	mac := hmac.New(sha256.New, x509.MarshalPKCS1PublicKey(&p.key.PublicKey))
	mac.Write([]byte(hs256))
	b64 := base64.RawURLEncoding.EncodeToString

	tests := []struct{ name, token string }{
		{"empty", ""},
		{"two segments", parts[0] + "." + parts[1]},
		{"four segments", good + "." + parts[2]},
		{"unsigned with alg none", unsigned(map[string]any{"alg": "none", "kid": googlefake.KeyID}) + "."},
		{"HS256 with the public key", hs256 + "." + b64(mac.Sum(nil))},
		{"empty signature", parts[0] + "." + parts[1] + "."},
		{"payload swapped", parts[0] + "." + otherPayload + "." + parts[2]},
		{"header not base64url", "!!!." + parts[1] + "." + parts[2]},
		{"header not JSON", b64([]byte("leaky-marker")) + "." + parts[1] + "." + parts[2]},
		{"payload not base64url", parts[0] + ".!!!." + parts[2]},
		{"signature not base64url", parts[0] + "." + parts[1] + ".!!!"},
		{"signature padded", good + "=="},
	}
	c := certsClient(t, p.key)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { assertRejected(t, c, tt.token) })
	}
}

// A correctly signed payload that is not a claims object is rejected too.
func TestProfile_RejectsSignedNonObjectPayload(t *testing.T) {
	p := validParts()
	p.claims = nil // encodes as JSON null
	assertRejected(t, certsClient(t, p.key), sign(t, p))
}

// jwksClient returns a Client whose JWKS request gets this answer.
func jwksClient(t *testing.T, status int, body string) *Client {
	t.Helper()
	c := newTestClient()
	c.CertsBaseURL = serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/oauth2/v3/certs" || r.URL.RawQuery != "" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		w.Header().Set("Location", "/elsewhere")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	return c
}

func jwks(t *testing.T, keys ...map[string]string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"keys": keys})
	if err != nil {
		t.Fatalf("encode jwks: %v", err)
	}
	return string(b)
}

func TestProfile_RejectsUnusableKey(t *testing.T) {
	p := validParts()
	with := func(k, v string) map[string]string {
		key := googlefake.JWK(googlefake.KeyID, &p.key.PublicKey)
		key[k] = v
		return key
	}
	tests := []struct {
		name string
		key  map[string]string
	}{
		{"not an RSA key", with("kty", "EC")},
		{"no modulus", with("n", "")},
		{"modulus not base64url", with("n", "!!!")},
		{"no exponent", with("e", "")},
		{"exponent not base64url", with("e", "!!!")},
		// 2^64 + 65537 would pass as 65537 if it were truncated.
		{"oversized exponent", with("e", base64.RawURLEncoding.EncodeToString([]byte{1, 0, 0, 0, 0, 0, 1, 0, 1}))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertRejected(t, jwksClient(t, http.StatusOK, jwks(t, tt.key)), sign(t, p))
		})
	}
}

func TestProfile_RejectsSmallKey(t *testing.T) {
	p := validParts()
	p.key = generateKey(1024) // correctly signed and published, only too short
	assertRejected(t, certsClient(t, p.key), sign(t, p))
}

// A token that names no key must not match a published key that has no id.
func TestProfile_RequiresKeyID(t *testing.T) {
	for _, kid := range []any{"", nil} {
		p := validParts()
		p.header = map[string]any{"alg": "RS256", "kid": kid}
		if kid == nil {
			delete(p.header, "kid")
		}
		body := jwks(t, googlefake.JWK("", &p.key.PublicKey))
		assertRejected(t, jwksClient(t, http.StatusOK, body), sign(t, p))
	}
}

func TestProfile_PicksKeyByID(t *testing.T) {
	p := validParts()
	body := jwks(t,
		googlefake.JWK("old-key", &generateKey(2048).PublicKey),
		googlefake.JWK(googlefake.KeyID, &p.key.PublicKey))
	if _, err := jwksClient(t, http.StatusOK, body).Profile(context.Background(), sign(t, p), testVerifier); err != nil {
		t.Fatalf("Profile: %v", err)
	}
}

func TestProfile_JWKSErrors(t *testing.T) {
	p := validParts()
	valid := jwks(t, googlefake.JWK(googlefake.KeyID, &p.key.PublicKey))
	tests := []struct {
		name   string
		status int
		body   string
	}{
		{"non-200", http.StatusInternalServerError, valid},
		{"redirect is not followed", http.StatusTemporaryRedirect, valid},
		{"not JSON", http.StatusOK, `leaky-marker`},
		{"no keys", http.StatusOK, `{"keys":[]}`},
		{"over the cap", http.StatusOK, `{"pad":"` + strings.Repeat("a", maxResponseBytes) + `",` + valid[1:]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertRejected(t, jwksClient(t, tt.status, tt.body), sign(t, p))
		})
	}
}

func TestProfile_FetchesJWKSEverySignIn(t *testing.T) {
	p := validParts()
	fake := (&googlefake.Server{Key: p.key}).Handler()
	calls := 0
	c := newTestClient()
	c.CertsBaseURL = serve(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		fake.ServeHTTP(w, r)
	}))
	for range 2 {
		if _, err := c.Profile(context.Background(), sign(t, p), testVerifier); err != nil {
			t.Fatalf("Profile: %v", err)
		}
	}
	if calls != 2 {
		t.Fatalf("JWKS requests = %d, want 2", calls)
	}
}

// Google is authoritative for an address only if it is a Gmail one or belongs to
// a Workspace domain (hd); another verified address may since have changed hands.
func TestProfile_EmailOnlyWhenGoogleIsAuthoritative(t *testing.T) {
	tests := []struct {
		name, email string
		hd          any // nil leaves the claim out
		trusted     bool
	}{
		{"gmail", "reader@gmail.com", nil, true},
		{"gmail in capitals", "Reader@GMail.COM", nil, true},
		{"workspace", "reader@example.com", "example.com", true},
		{"other domain", "reader@example.com", nil, false},
		{"empty hd", "reader@example.com", "", false},
		{"hd of the wrong type", "reader@example.com", true, false},
		{"gmail lookalike", "reader@gmail.com.example.com", nil, false},
		{"gmail suffix without the at sign", "reader@notgmail.com", nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := validParts()
			p.claims["email"] = tt.email
			delete(p.claims, "hd")
			if tt.hd != nil {
				p.claims["hd"] = tt.hd
			}

			got, err := certsClient(t, p.key).Profile(context.Background(), sign(t, p), testVerifier)
			if err != nil {
				t.Fatalf("Profile: %v", err)
			}
			want := usecase.ProviderProfile{Provider: "google", ProviderUserID: "110169484474386276334"}
			if tt.trusted {
				want.Email, want.EmailVerified = tt.email, true
			}
			if got != want {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		})
	}
}
