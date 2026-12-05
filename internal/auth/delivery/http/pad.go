package authhttp

import (
	"context"
	"time"
)

// MinResponseTime is the least time a sign-up or reset-request response takes,
// whichever branch ran. Without it the response time would reveal whether an
// address is registered (a registered address does extra database and mail work).
const MinResponseTime = time.Second

// Clock reports the current time.
type Clock interface {
	Now() time.Time
}

// pad waits until floor has passed since start, or ctx ends. The wait is
// context-aware so a client that disconnects does not hold a goroutine.
func pad(ctx context.Context, clk Clock, start time.Time, floor time.Duration) {
	remaining := floor - clk.Now().Sub(start)
	if remaining <= 0 {
		return
	}
	t := time.NewTimer(remaining)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}
