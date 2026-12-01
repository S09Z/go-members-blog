// Package domain defines the Member entity and its tier rules.
package domain

import "time"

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
	ID              string // canonical UUID text; domain stays standard-library only
	Email           string
	Name            string
	EmailVerifiedAt *time.Time
	PasswordHash    string
	Tier            Tier
	CreatedAt       time.Time
}

// IsVerified reports whether the member has proven ownership of their email.
func (m *Member) IsVerified() bool { return m != nil && m.EmailVerifiedAt != nil }

// IsPaid reports whether the member has the paid tier. It is safe to call on a
// nil *Member (an anonymous visitor), which is never paid.
func (m *Member) IsPaid() bool { return m != nil && m.Tier == TierPaid }
