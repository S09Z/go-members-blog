// Package domain defines posts and the rule for who may read them.
package domain

import (
	"fmt"
	"time"

	memberdomain "github.com/s09z/go-member-blog-app/internal/member/domain"
)

// Access says who may read a post in full.
type Access string

// The only valid access values.
const (
	AccessPublic  Access = "public"
	AccessMembers Access = "members"
	AccessPaid    Access = "paid"
)

// ParseAccess converts front-matter text to an Access. Matching is exact: an
// unknown or differently-cased value is an error, never a default.
func ParseAccess(s string) (Access, error) {
	switch a := Access(s); a {
	case AccessPublic, AccessMembers, AccessPaid:
		return a, nil
	default:
		return "", fmt.Errorf("unknown access %q (want public, members or paid)", s)
	}
}

// Post is one blog article. HTML is already sanitised by the renderer.
type Post struct {
	Slug    string
	Title   string
	Excerpt string // plain text teaser; the only part gated viewers see
	HTML    string
	Date    time.Time
	Access  Access
}

// CanBeReadBy reports whether viewer may read the full post. A nil viewer is
// anonymous. An unknown Access value fails closed.
func (p Post) CanBeReadBy(viewer *memberdomain.Member) bool {
	switch p.Access {
	case AccessPublic:
		return true
	case AccessMembers:
		return viewer != nil
	case AccessPaid:
		return viewer.IsPaid()
	default:
		return false
	}
}
