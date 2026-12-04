package authhttp

import (
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"testing"
	"time"
)

// elapsedClock reports the start of a request on the first reading, and a time
// elapsed later on every other one.
type elapsedClock struct {
	elapsed time.Duration
	reads   int
}

func (c *elapsedClock) Now() time.Time {
	c.reads++
	if c.reads == 1 {
		return time.Unix(0, 0)
	}
	return time.Unix(0, 0).Add(c.elapsed)
}

// The handlers keep the floors New gave them. The clock claims that all but a
// moment of the expected floor has passed, so the test sleeps only that moment.
func TestResponseFloors(t *testing.T) {
	const moment = 60 * time.Millisecond
	tests := []struct {
		name, path string
		spent      int // earlier requests for the same email
		floor      time.Duration
		calls      int
	}{
		{"reset request: 3s", "/reset", 0, 3 * time.Second, 1},
		{"reset request over the account limit: 3s", "/reset", 3, 3 * time.Second, 3},
		{"sign-up: 1s", "/signup", 0, time.Second, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clk := &elapsedClock{}
			svc := &fakeService{}
			mux := http.NewServeMux()
			New(Deps{
				Service: svc, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
				Limiter: &countingLimiter{calls: map[string]int{}}, Clock: clk,
			}).Register(mux)
			e := env{svc: svc, mux: mux}
			v := url.Values{"email": {"v@example.com"}, "password": {"a long enough password"}}
			for range tt.spent {
				clk.reads, clk.elapsed = 0, time.Hour // no waiting
				e.post(tt.path, v)
			}
			clk.reads, clk.elapsed = 0, tt.floor-moment

			began := time.Now()
			rec := e.post(tt.path, v)
			took := time.Since(began)

			if rec.Code != http.StatusOK || len(svc.calls) != tt.calls {
				t.Fatalf("status %d calls %v", rec.Code, svc.calls)
			}
			// A longer floor than expected would sleep far past the moment.
			if took < moment-5*time.Millisecond || took > moment+500*time.Millisecond {
				t.Fatalf("answered after %v, want about %v", took, moment)
			}
		})
	}
}
