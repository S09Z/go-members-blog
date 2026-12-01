// Package domain defines the Member entity and its tier rules.
package domain

// Tier is a member's subscription level.
type Tier string

// Tiers a member can have. Paid access is granted only by verified billing
// events (Plan 4), never by the browser.
const (
	TierFree Tier = "free"
	TierPaid Tier = "paid"
)

// Member is a signed-in person.
type Member struct {
	ID            int64
	Email         string
	Name          string
	EmailVerified bool
	Tier          Tier
}

// IsPaid reports whether the member has the paid tier. It is safe to call on a
// nil *Member (an anonymous visitor), which is never paid.
func (m *Member) IsPaid() bool { return m != nil && m.Tier == TierPaid }
