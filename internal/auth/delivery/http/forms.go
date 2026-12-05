package authhttp

import (
	"errors"
	"net/http"
	"strings"

	authviews "github.com/s09z/go-members-blog/internal/auth/delivery/http/views"
	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

// Plain net/http form parsing plus explicit checks: the forms have two or
// three fields each, so a decoder and a validator library would add
// dependencies without removing code.

const (
	msgEmailRequired    = "Enter your email address."
	msgEmailInvalid     = "Enter a valid email address."
	msgPasswordRequired = "Enter your password."
	msgLengthPolicy     = "Use at least 12 characters (up to 128)."
	msgPasswordBreached = "That password appears in a data breach. Choose a different one."
	msgBadCredentials   = "Invalid email or password."
)

// credentials are the fields of the sign-in and sign-up forms. The password is
// read from the request and never copied into view data.
type credentials struct {
	email    string
	password string
}

func readCredentials(r *http.Request) credentials {
	return credentials{
		email:    strings.TrimSpace(r.PostFormValue("email")),
		password: r.PostFormValue("password"),
	}
}

// check reports a missing-field error per field, or an empty FormData.
func (c credentials) check() (authviews.FormData, bool) {
	f := authviews.FormData{Email: c.email}
	if c.email == "" {
		f.EmailError = msgEmailRequired
	}
	if c.password == "" {
		f.PasswordError = msgPasswordRequired
	}
	return f, f.EmailError == "" && f.PasswordError == ""
}

// passwordProblem maps the use case's password-policy errors to a field
// message. ok is false for any other error.
func passwordProblem(err error) (msg string, ok bool) {
	switch {
	case errors.Is(err, authdomain.ErrWeakPassword):
		return msgLengthPolicy, true
	case errors.Is(err, authdomain.ErrBreachedPassword):
		return msgPasswordBreached, true
	}
	return "", false
}

// signUpProblem maps sign-up input errors to the form's field errors.
func signUpProblem(c credentials, err error) (authviews.FormData, bool) {
	f := authviews.FormData{Email: c.email}
	if errors.Is(err, member.ErrInvalidEmail) {
		f.EmailError = msgEmailInvalid
		return f, true
	}
	if msg, ok := passwordProblem(err); ok {
		f.PasswordError = msg
		return f, true
	}
	return f, false
}
