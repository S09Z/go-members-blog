package google

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/s09z/go-members-blog/internal/auth/usecase"
)

const (
	minModulusBits = 2048
	// expiryLeeway forgives a small clock difference with Google.
	expiryLeeway = time.Minute
)

// Profile verifies an ID token (OpenID Connect Core 3.1.3.7) and returns the
// account it vouches for. verifier is the PKCE verifier of the same attempt,
// from which the expected nonce follows. No claim is used unless the signature
// and every claim check passed. The email is reported only when Google says it
// is verified and is authoritative for it: a Gmail address, or a Workspace one.
//
// Errors are fixed texts: they never quote the token or a claim.
func (c *Client) Profile(ctx context.Context, idToken, verifier string) (usecase.ProviderProfile, error) {
	payload, err := c.verifySignature(ctx, idToken)
	if err != nil {
		return usecase.ProviderProfile{}, fmt.Errorf("verify google id token: %w", err)
	}
	profile, err := c.checkClaims(payload, nonceFor(verifier))
	if err != nil {
		return usecase.ProviderProfile{}, fmt.Errorf("verify google id token: %w", err)
	}
	return profile, nil
}

// verifySignature returns the payload of a token carrying a valid RS256
// signature by one of Google's current keys.
func (c *Client) verifySignature(ctx context.Context, idToken string) ([]byte, error) {
	parts := strings.Split(idToken, ".")
	if len(parts) != 3 {
		return nil, errors.New("not three segments")
	}
	var decoded [3][]byte
	for i, part := range parts {
		b, err := base64.RawURLEncoding.DecodeString(part)
		if err != nil {
			return nil, errors.New("segment is not base64url")
		}
		decoded[i] = b
	}
	header, payload, signature := decoded[0], decoded[1], decoded[2]

	// A map matches member names exactly; a struct would ignore their case.
	var h map[string]any
	if err := json.Unmarshal(header, &h); err != nil {
		return nil, errors.New("header is not a JSON object")
	}
	// Only RS256: the token must not choose "none" or a symmetric algorithm.
	if h["alg"] != "RS256" {
		return nil, errors.New("algorithm is not RS256")
	}
	kid, ok := h["kid"].(string)
	if !ok || kid == "" {
		return nil, errors.New("no key id")
	}
	key, err := c.signingKey(ctx, kid)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature); err != nil {
		return nil, errors.New("bad signature")
	}
	return payload, nil
}

// signingKey fetches Google's key set and returns the RSA key named kid. Keys
// are fetched for every sign-in, so a rotated key works at once.
func (c *Client) signingKey(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.CertsBaseURL+"/oauth2/v3/certs", nil)
	if err != nil {
		return nil, fmt.Errorf("build google keys request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	var set struct {
		Keys []struct {
			KeyType string `json:"kty"`
			KeyID   string `json:"kid"`
			N       string `json:"n"`
			E       string `json:"e"`
		} `json:"keys"`
	}
	if err := c.doJSON(req, &set); err != nil {
		return nil, fmt.Errorf("request google keys: %w", err)
	}
	for _, k := range set.Keys {
		if k.KeyID == kid && k.KeyType == "RSA" {
			return publicKey(k.N, k.E)
		}
	}
	return nil, errors.New("no RSA key with the token's key id")
}

// publicKey builds an RSA public key from the base64url modulus and exponent of
// a JWK, refusing short moduli.
func publicKey(n, e string) (*rsa.PublicKey, error) {
	modulus, err := base64.RawURLEncoding.DecodeString(n)
	if err != nil {
		return nil, errors.New("key modulus is not base64url")
	}
	exponent, err := base64.RawURLEncoding.DecodeString(e)
	if err != nil {
		return nil, errors.New("key exponent is not base64url")
	}
	key := &rsa.PublicKey{N: new(big.Int).SetBytes(modulus)}
	if key.N.BitLen() < minModulusBits {
		return nil, errors.New("key is shorter than 2048 bits")
	}
	// Checked before converting, which would silently cut a huge value short.
	exp := new(big.Int).SetBytes(exponent)
	if !exp.IsInt64() || exp.Int64() < 2 || exp.Int64() > math.MaxInt32 {
		return nil, errors.New("key exponent is out of range")
	}
	key.E = int(exp.Int64())
	return key, nil
}

// checkClaims applies the claim rules to a payload whose signature is verified.
func (c *Client) checkClaims(payload []byte, wantNonce string) (usecase.ProviderProfile, error) {
	var none usecase.ProviderProfile
	// A map matches claim names exactly and keeps each value's JSON type; a
	// claim of the wrong type fails the comparison or type assertion below.
	var claims map[string]any
	if err := json.Unmarshal(payload, &claims); err != nil {
		return none, errors.New("payload is not a JSON object")
	}
	if iss := claims["iss"]; iss != "https://accounts.google.com" && iss != "accounts.google.com" {
		return none, errors.New("wrong issuer")
	}
	if claims["aud"] != c.clientID {
		return none, errors.New("wrong audience")
	}
	if azp, present := claims["azp"]; present && azp != c.clientID {
		return none, errors.New("wrong authorized party")
	}
	exp, ok := claims["exp"].(float64) // seconds since the Unix epoch
	if !ok || float64(c.clock.Now().Add(-expiryLeeway).Unix()) >= exp {
		return none, errors.New("expired or without expiry")
	}
	sub, ok := claims["sub"].(string)
	if !ok || sub == "" {
		return none, errors.New("no subject")
	}
	got, ok := claims["nonce"].(string)
	if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(wantNonce)) != 1 {
		return none, errors.New("wrong nonce")
	}

	profile := usecase.ProviderProfile{Provider: usecase.ProviderGoogle, ProviderUserID: sub}
	// Only the JSON boolean true counts, not "true" or 1.
	if email, ok := claims["email"].(string); ok && email != "" && claims["email_verified"] == true && authoritative(email, claims["hd"]) {
		profile.Email, profile.EmailVerified = email, true
	}
	return profile, nil
}

// authoritative reports whether Google runs the mailbox: gmail.com, or a
// Workspace domain, named by the hd claim. For any other address email_verified
// only says it was checked once, and it may have changed hands since.
func authoritative(email string, hd any) bool {
	if domain, ok := hd.(string); ok && domain != "" {
		return true
	}
	return strings.HasSuffix(strings.ToLower(email), "@gmail.com")
}
