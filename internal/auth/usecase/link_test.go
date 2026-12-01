package usecase

import (
	"context"
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

// linkMembers is fakeMembers that logs every call LinkGitHub may make, and
// whether it ran inside the transaction.
type linkMembers struct {
	*fakeMembers
	calls      []string
	byEmailErr error
}

func (f *linkMembers) Create(ctx context.Context, m member.Member) error {
	f.calls = append(f.calls, opName("Create", ctx))
	return f.fakeMembers.Create(ctx, m)
}

func (f *linkMembers) ByEmail(ctx context.Context, email string) (member.Member, error) {
	f.calls = append(f.calls, opName("ByEmail", ctx))
	if f.byEmailErr != nil {
		return member.Member{}, f.byEmailErr
	}
	return f.fakeMembers.ByEmail(ctx, email)
}

func (f *linkMembers) ByID(ctx context.Context, id uuid.UUID) (member.Member, error) {
	f.calls = append(f.calls, opName("ByID", ctx))
	return f.fakeMembers.ByID(ctx, id)
}

func (f *linkMembers) MarkVerified(ctx context.Context, id uuid.UUID, at time.Time) error {
	f.calls = append(f.calls, opName("MarkVerified", ctx))
	return f.fakeMembers.MarkVerified(ctx, id, at)
}

func (f *linkMembers) SetPasswordHash(ctx context.Context, id uuid.UUID, hash string) error {
	f.calls = append(f.calls, opName("SetPasswordHash", ctx))
	return f.fakeMembers.SetPasswordHash(ctx, id, hash)
}

type linkEnv struct {
	svc      *GitHubService
	members  *linkMembers
	accounts *fakeOAuthAccounts
	tx       *fakeTx
	clock    *fakeClock
}

func newLinkEnv() *linkEnv {
	e := &linkEnv{
		members:  &linkMembers{fakeMembers: newFakeMembers()},
		accounts: newFakeOAuthAccounts(),
		tx:       &fakeTx{},
		clock:    &fakeClock{t: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)},
	}
	e.svc = NewGitHubService(nil, e.members, e.accounts, e.tx, e.clock, nil)
	return e
}

// seed stores a password member, verified or not.
func (e *linkEnv) seed(email string, verified bool) member.Member {
	m := member.Member{ID: uuid.NewString(), Email: email, PasswordHash: "h:" + goodPassword, Tier: member.TierFree}
	if verified {
		at := e.clock.t.Add(-time.Hour)
		m.EmailVerifiedAt = &at
	}
	e.members.byID[m.ID] = m
	return m
}

// assertCalls checks the exact repository calls, all inside one transaction.
func (e *linkEnv) assertCalls(t *testing.T, accounts, members string) {
	t.Helper()
	if e.tx.calls != 1 {
		t.Errorf("transactions = %d, want 1", e.tx.calls)
	}
	if got := strings.Join(e.accounts.ops, ","); got != accounts {
		t.Errorf("account calls = %q, want %q", got, accounts)
	}
	if got := strings.Join(e.members.calls, ","); got != members {
		t.Errorf("member calls = %q, want %q", got, members)
	}
}

// assertUnchanged checks that the stored members and account links are as before.
func (e *linkEnv) assertUnchanged(t *testing.T, members map[string]member.Member, accounts map[string]uuid.UUID) {
	t.Helper()
	// Member holds a pointer; every fake write replaces it, so == sees changes.
	if !maps.Equal(e.members.byID, members) {
		t.Errorf("members changed: %+v, want %+v", e.members.byID, members)
	}
	if !maps.Equal(e.accounts.rows, accounts) {
		t.Errorf("account links changed: %v, want %v", e.accounts.rows, accounts)
	}
}

func verifiedProfile(email string) GitHubProfile {
	return GitHubProfile{ProviderUserID: "12345", PrimaryVerifiedEmail: email, PrimaryVerified: true}
}

func TestLink_IgnoresUnverifiedEmail(t *testing.T) {
	const email = "reader@example.com"
	tests := []struct {
		name    string
		profile GitHubProfile
	}{
		{"unverified, matches a member", GitHubProfile{ProviderUserID: "12345", PrimaryVerifiedEmail: email}},
		{"unverified, matches nobody", GitHubProfile{ProviderUserID: "12345", PrimaryVerifiedEmail: "new@example.com"}},
		{"marked verified but empty", GitHubProfile{ProviderUserID: "12345", PrimaryVerified: true}},
		{"no email at all", GitHubProfile{ProviderUserID: "12345"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newLinkEnv()
			e.seed(email, true)
			before := maps.Clone(e.members.byID)

			got, err := e.svc.LinkGitHub(context.Background(), tt.profile)
			if !errors.Is(err, authdomain.ErrOAuthNoVerifiedEmail) || got != (member.Member{}) {
				t.Fatalf("got %+v, %v; want no member and ErrOAuthNoVerifiedEmail", got, err)
			}
			e.assertCalls(t, "MemberID(tx)", "")
			e.assertUnchanged(t, before, map[string]uuid.UUID{})
		})
	}
}

func TestLink_VerifiedEmailLinksExistingMember(t *testing.T) {
	e := newLinkEnv()
	existing := e.seed("reader@example.com", true)
	before := maps.Clone(e.members.byID)

	got, err := e.svc.LinkGitHub(context.Background(), verifiedProfile(" Reader@Example.COM "))
	if err != nil {
		t.Fatalf("LinkGitHub: %v", err)
	}
	if got != existing {
		t.Fatalf("got %+v, want the existing member %+v", got, existing)
	}
	e.assertCalls(t, "MemberID(tx),Create(tx)", "ByEmail(tx)")
	e.assertUnchanged(t, before, map[string]uuid.UUID{"github/12345": uuid.MustParse(existing.ID)})
}

func TestLink_FindsByProviderUserIDFirst(t *testing.T) {
	tests := []struct {
		name    string
		profile GitHubProfile
	}{
		{"email changed to another member's", verifiedProfile("other@example.com")},
		{"email changed to an unverified member's", verifiedProfile("pending@example.com")},
		{"email changed to an unknown one", verifiedProfile("new@example.com")},
		{"email no longer verified", GitHubProfile{ProviderUserID: "12345"}},
		{"email malformed", verifiedProfile("not-an-email")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newLinkEnv()
			linked := e.seed("reader@example.com", true)
			e.seed("other@example.com", true)
			e.seed("pending@example.com", false)
			e.accounts.rows["github/12345"] = uuid.MustParse(linked.ID)
			before, accounts := maps.Clone(e.members.byID), maps.Clone(e.accounts.rows)

			got, err := e.svc.LinkGitHub(context.Background(), tt.profile)
			if err != nil {
				t.Fatalf("LinkGitHub: %v", err)
			}
			if got != linked {
				t.Fatalf("got %+v, want the linked member %+v", got, linked)
			}
			e.assertCalls(t, "MemberID(tx)", "ByID(tx)")
			e.assertUnchanged(t, before, accounts)
		})
	}
}

func TestLink_RejectsUnverifiedExistingMember(t *testing.T) {
	e := newLinkEnv()
	e.seed("reader@example.com", false) // anyone could have set this password
	before := maps.Clone(e.members.byID)

	got, err := e.svc.LinkGitHub(context.Background(), verifiedProfile("reader@example.com"))
	if !errors.Is(err, authdomain.ErrOAuthEmailUnverified) || got != (member.Member{}) {
		t.Fatalf("got %+v, %v; want no member and ErrOAuthEmailUnverified", got, err)
	}
	e.assertCalls(t, "MemberID(tx)", "ByEmail(tx)")
	e.assertUnchanged(t, before, map[string]uuid.UUID{})
}

func TestLink_CreatesNewMemberWhenNoMatch(t *testing.T) {
	e := newLinkEnv()

	got, err := e.svc.LinkGitHub(context.Background(), verifiedProfile(" New@Example.com "))
	if err != nil {
		t.Fatalf("LinkGitHub: %v", err)
	}
	id, err := uuid.Parse(got.ID)
	if err != nil {
		t.Fatalf("member id %q: %v", got.ID, err)
	}
	if got.Email != "new@example.com" || got.PasswordHash != "" || got.Tier != member.TierFree {
		t.Fatalf("got %+v, want a free, password-less member for new@example.com", got)
	}
	if got.EmailVerifiedAt == nil || !got.EmailVerifiedAt.Equal(e.clock.t) {
		t.Fatalf("EmailVerifiedAt = %v, want %v", got.EmailVerifiedAt, e.clock.t)
	}
	e.assertCalls(t, "MemberID(tx),Create(tx)", "ByEmail(tx),Create(tx),MarkVerified(tx)")
	stored, ok := e.members.byID[got.ID]
	if len(e.members.byID) != 1 || !ok || !stored.IsVerified() || stored.PasswordHash != "" {
		t.Fatalf("stored members = %+v", e.members.byID)
	}
	if !maps.Equal(e.accounts.rows, map[string]uuid.UUID{"github/12345": id}) {
		t.Fatalf("account links = %v", e.accounts.rows)
	}
}

func TestLink_RejectsEmptyProviderUserID(t *testing.T) {
	e := newLinkEnv()
	profile := verifiedProfile("reader@example.com")
	profile.ProviderUserID = ""

	got, err := e.svc.LinkGitHub(context.Background(), profile)
	if err == nil || got != (member.Member{}) {
		t.Fatalf("got %+v, %v; want no member and an error", got, err)
	}
	if e.tx.calls != 0 || len(e.accounts.ops) != 0 || len(e.members.calls) != 0 {
		t.Fatalf("tx=%d accounts=%v members=%v, want no calls", e.tx.calls, e.accounts.ops, e.members.calls)
	}
}

// Any failure must reach the caller, so the transaction rolls back and nobody is
// signed in.
func TestLink_FailsClosed(t *testing.T) {
	tests := []struct {
		name    string
		profile GitHubProfile
		setup   func(*linkEnv)
		wantErr error
		// wantMembers counts rows in the fake, which does not roll back.
		wantMembers int
	}{
		{
			"account lookup fails", verifiedProfile("new@example.com"),
			func(e *linkEnv) { e.accounts.lookupErr = errBoom }, errBoom, 0,
		},
		{
			"linked member is missing", verifiedProfile("new@example.com"),
			func(e *linkEnv) { e.accounts.rows["github/12345"] = uuid.New() }, member.ErrMemberNotFound, 0,
		},
		{
			"malformed provider email", verifiedProfile("not-an-email"),
			func(*linkEnv) {}, member.ErrInvalidEmail, 0,
		},
		{
			"email lookup fails", verifiedProfile("new@example.com"),
			func(e *linkEnv) { e.members.byEmailErr = errBoom }, errBoom, 0,
		},
		{
			"account insert fails", verifiedProfile("new@example.com"),
			func(e *linkEnv) { e.accounts.createErr = errBoom }, errBoom, 1,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := newLinkEnv()
			tt.setup(e)
			got, err := e.svc.LinkGitHub(context.Background(), tt.profile)
			if !errors.Is(err, tt.wantErr) || got != (member.Member{}) {
				t.Fatalf("got %+v, %v; want no member and %v", got, err, tt.wantErr)
			}
			if len(e.members.byID) != tt.wantMembers {
				t.Fatalf("members = %+v, want %d", e.members.byID, tt.wantMembers)
			}
		})
	}
}
