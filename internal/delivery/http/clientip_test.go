package delivery

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func request(remote, xff string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.RemoteAddr = remote
	if xff != "" {
		r.Header.Set("X-Forwarded-For", xff)
	}
	return r
}

func TestClientIP_UsesFirstForwardedWhenTrusted(t *testing.T) {
	got := ClientIP(request("10.0.0.1:4000", "203.0.113.7, 10.0.0.1"), true)
	if got != "203.0.113.7" {
		t.Fatalf("ClientIP = %q, want 203.0.113.7", got)
	}
}

func TestClientIP_IgnoresHeaderWhenUntrusted(t *testing.T) {
	got := ClientIP(request("198.51.100.2:5555", "1.2.3.4"), false)
	if got != "198.51.100.2" {
		t.Fatalf("ClientIP = %q, want 198.51.100.2", got)
	}
}

func TestClientIP_FallsBackWhenHeaderEmpty(t *testing.T) {
	got := ClientIP(request("198.51.100.2:5555", ""), true)
	if got != "198.51.100.2" {
		t.Fatalf("ClientIP = %q, want 198.51.100.2", got)
	}
}

func TestClientIP_FallsBackWhenFirstEntryBlank(t *testing.T) {
	got := ClientIP(request("198.51.100.2:5555", " , 1.2.3.4"), true)
	if got != "198.51.100.2" {
		t.Fatalf("ClientIP = %q, want 198.51.100.2", got)
	}
}
