package hibp_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/s09z/go-members-blog/internal/infrastructure/hibp"
)

// SHA-1("password") = 5BAA61E4C9B93F3F0682250B6CF8331B7EE68FD8.
const (
	prefix = "5BAA6"
	suffix = "1E4C9B93F3F0682250B6CF8331B7EE68FD8"
)

func serve(t *testing.T, body string, gotPath, gotPadding *string) *hibp.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gotPath != nil {
			*gotPath = r.URL.Path
		}
		if gotPadding != nil {
			*gotPadding = r.Header.Get("Add-Padding")
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return hibp.New(srv.URL + "/range/")
}

func TestBreachChecker_MatchesSuffix(t *testing.T) {
	var path, padding string
	c := serve(t, "0018A45C4D1DEF81644B54AB7F969B88D65:1\r\n"+strings.ToLower(suffix)+":3861493\r\n", &path, &padding)

	breached, err := c.IsBreached(context.Background(), "password")
	if err != nil || !breached {
		t.Fatalf("IsBreached = %v, %v; want true, nil", breached, err)
	}
	if path != "/range/"+prefix {
		t.Errorf("request path = %q; want only the 5-char prefix", path)
	}
	if padding != "true" {
		t.Errorf("Add-Padding = %q; want true", padding)
	}
}

func TestBreachChecker_NoMatch(t *testing.T) {
	c := serve(t, "0018A45C4D1DEF81644B54AB7F969B88D65:1\r\n00D4F6E8FA6EECAD2A3AA415EEC418D38EC:2\r\n", nil, nil)
	breached, err := c.IsBreached(context.Background(), "password")
	if err != nil || breached {
		t.Fatalf("IsBreached = %v, %v; want false, nil", breached, err)
	}
}

func TestBreachChecker_IgnoresPaddingEntries(t *testing.T) {
	// Padded entries have count 0 and must not count as a match.
	c := serve(t, suffix+":0\r\n", nil, nil)
	breached, err := c.IsBreached(context.Background(), "password")
	if err != nil || breached {
		t.Fatalf("IsBreached = %v, %v; want false, nil", breached, err)
	}
}

func TestBreachChecker_FailsOpen(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(3 * time.Second):
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(srv.Close)
	c := hibp.New(srv.URL + "/range/")

	start := time.Now()
	breached, err := c.IsBreached(context.Background(), "password")
	if err == nil || breached {
		t.Fatalf("IsBreached = %v, %v; want false, error", breached, err)
	}
	if time.Since(start) > 2800*time.Millisecond {
		t.Errorf("took %v; timeout should be about 2s", time.Since(start))
	}
}

func TestBreachChecker_NonOKStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	breached, err := hibp.New(srv.URL+"/range/").IsBreached(context.Background(), "password")
	if err == nil || breached {
		t.Fatalf("IsBreached = %v, %v; want false, error", breached, err)
	}
}
