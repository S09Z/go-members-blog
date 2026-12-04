package usecase

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	authdomain "github.com/s09z/go-members-blog/internal/auth/domain"
	member "github.com/s09z/go-members-blog/internal/member/domain"
)

type txKey struct{}

// fakeTx runs fn and marks the context so fakes can record whether a write
// happened inside the transaction.
type fakeTx struct {
	calls, rollbacks int
	commitErr        error // fails a transaction whose fn succeeded
}

func (f *fakeTx) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	f.calls++
	err := fn(context.WithValue(ctx, txKey{}, true))
	if err == nil {
		err = f.commitErr
	}
	if err != nil {
		f.rollbacks++ // a real transaction would discard every write
	}
	return err
}

func inTx(ctx context.Context) bool { v, _ := ctx.Value(txKey{}).(bool); return v }

type fakeClock struct{ t time.Time }

func (c *fakeClock) Now() time.Time { return c.t }

// fakeHasher is reversible on purpose: "h:"+password. Verify calls are counted.
type fakeHasher struct {
	verifies int
	// onVerify stands for what other requests committed while this one was
	// checking the password.
	onVerify func()
}

func (*fakeHasher) Hash(p string) (string, error) { return "h:" + p, nil }
func (h *fakeHasher) Verify(p, enc string) (bool, error) {
	h.verifies++
	if h.onVerify != nil {
		h.onVerify()
	}
	return enc == "h:"+p, nil
}

type fakeBreach struct {
	breached map[string]bool
	err      error
}

func (b *fakeBreach) IsBreached(_ context.Context, p string) (bool, error) {
	return b.breached[p], b.err
}

type fakeMailer struct {
	sent []Message
	err  error
}

func (m *fakeMailer) Send(_ context.Context, msg Message) error {
	if m.err != nil {
		return m.err
	}
	m.sent = append(m.sent, msg)
	return nil
}

// lastToken extracts token=... from the last mail body.
func (m *fakeMailer) lastToken(t *testing.T) string {
	t.Helper()
	if len(m.sent) == 0 {
		t.Fatal("no mail sent")
	}
	body := m.sent[len(m.sent)-1].TextBody
	_, rest, ok := strings.Cut(body, "token=")
	if !ok {
		t.Fatalf("no token in mail: %q", body)
	}
	return strings.Fields(rest)[0]
}

type fakeMembers struct {
	byID map[string]member.Member
	ops  []string
	// onLock stands for what other requests committed while this one waited
	// for the member's lock.
	onLock func()
}

func newFakeMembers() *fakeMembers { return &fakeMembers{byID: map[string]member.Member{}} }

func (f *fakeMembers) Lock(ctx context.Context, _ uuid.UUID) error {
	f.ops = append(f.ops, opName("Lock", ctx))
	if f.onLock != nil {
		f.onLock()
	}
	return nil
}
func (f *fakeMembers) Create(_ context.Context, m member.Member) error {
	for _, e := range f.byID {
		if strings.EqualFold(e.Email, m.Email) {
			return member.ErrEmailTaken
		}
	}
	f.byID[m.ID] = m
	return nil
}
func (f *fakeMembers) ByEmail(_ context.Context, email string) (member.Member, error) {
	for _, e := range f.byID {
		if strings.EqualFold(e.Email, email) {
			return e, nil
		}
	}
	return member.Member{}, member.ErrMemberNotFound
}
func (f *fakeMembers) ByID(_ context.Context, id uuid.UUID) (member.Member, error) {
	m, ok := f.byID[id.String()]
	if !ok {
		return member.Member{}, member.ErrMemberNotFound
	}
	return m, nil
}
func (f *fakeMembers) MarkVerified(ctx context.Context, id uuid.UUID, at time.Time) error {
	m := f.byID[id.String()]
	m.EmailVerifiedAt = &at
	f.byID[id.String()] = m
	f.ops = append(f.ops, opName("MarkVerified", ctx))
	return nil
}
func (f *fakeMembers) SetPasswordHash(ctx context.Context, id uuid.UUID, hash string) error {
	m := f.byID[id.String()]
	m.PasswordHash = hash
	f.byID[id.String()] = m
	f.ops = append(f.ops, opName("SetPasswordHash", ctx))
	return nil
}

func opName(n string, ctx context.Context) string {
	if inTx(ctx) {
		return n + "(tx)"
	}
	return n
}

type fakeOAuthAccounts struct {
	rows      map[string]uuid.UUID // key: provider + "/" + provider user id
	ops       []string
	lookupErr error
	createErr error
}

func newFakeOAuthAccounts() *fakeOAuthAccounts {
	return &fakeOAuthAccounts{rows: map[string]uuid.UUID{}}
}

func (f *fakeOAuthAccounts) MemberID(ctx context.Context, provider, userID string) (uuid.UUID, error) {
	f.ops = append(f.ops, opName("MemberID", ctx))
	if f.lookupErr != nil {
		return uuid.Nil, f.lookupErr
	}
	id, ok := f.rows[provider+"/"+userID]
	if !ok {
		return uuid.Nil, authdomain.ErrOAuthAccountNotFound
	}
	return id, nil
}

func (f *fakeOAuthAccounts) Create(ctx context.Context, id uuid.UUID, provider, userID string) error {
	f.ops = append(f.ops, opName("Create", ctx))
	if f.createErr != nil {
		return f.createErr
	}
	f.rows[provider+"/"+userID] = id
	return nil
}

type fakeSessions struct {
	rows      map[string]authdomain.Session // key: string(hash)
	ops       []string
	createErr error
}

func newFakeSessions() *fakeSessions { return &fakeSessions{rows: map[string]authdomain.Session{}} }

func (f *fakeSessions) Create(ctx context.Context, h []byte, id, family uuid.UUID, created, expires time.Time) error {
	f.ops = append(f.ops, opName("Create", ctx))
	if f.createErr != nil {
		return f.createErr
	}
	f.rows[string(h)] = authdomain.Session{
		TokenHash: h, MemberID: id.String(), FamilyID: family.String(), CreatedAt: created, ExpiresAt: expires,
	}
	return nil
}
func (f *fakeSessions) ByHash(_ context.Context, h []byte, now time.Time) (authdomain.Session, error) {
	s, ok := f.rows[string(h)]
	if !ok || !s.ExpiresAt.After(now) {
		return authdomain.Session{}, authdomain.ErrSessionNotFound
	}
	return s, nil
}
func (f *fakeSessions) DeleteFamily(ctx context.Context, id, family uuid.UUID) error {
	for k, s := range f.rows {
		if s.MemberID == id.String() && s.FamilyID == family.String() {
			delete(f.rows, k)
		}
	}
	f.ops = append(f.ops, opName("DeleteFamily", ctx))
	return nil
}
func (f *fakeSessions) Delete(_ context.Context, h []byte) error {
	delete(f.rows, string(h))
	return nil
}
func (f *fakeSessions) DeleteAllForMember(ctx context.Context, id uuid.UUID) error {
	for k, s := range f.rows {
		if s.MemberID == id.String() {
			delete(f.rows, k)
		}
	}
	f.ops = append(f.ops, opName("DeleteAllForMember", ctx))
	return nil
}

type fakeRefresh struct {
	rows      map[string]authdomain.RefreshToken // key: string(hash)
	ops       []string
	createErr error
	// supersedeErr and successorErr fail those writes; deleteErr fails
	// DeleteFamily.
	supersedeErr, successorErr, deleteErr error
}

func newFakeRefresh() *fakeRefresh { return &fakeRefresh{rows: map[string]authdomain.RefreshToken{}} }

func (f *fakeRefresh) Create(ctx context.Context, t authdomain.RefreshToken) error {
	f.ops = append(f.ops, opName("Create", ctx))
	if f.createErr != nil {
		return f.createErr
	}
	f.rows[string(t.TokenHash)] = t
	return nil
}
func (f *fakeRefresh) ByHash(_ context.Context, h []byte) (authdomain.RefreshToken, error) {
	t, ok := f.rows[string(h)]
	if !ok {
		return authdomain.RefreshToken{}, authdomain.ErrSessionNotFound
	}
	return t, nil
}

// MarkUsed mirrors the real repository: only an unused, unexpired token.
func (f *fakeRefresh) MarkUsed(ctx context.Context, h []byte, at time.Time) error {
	t, ok := f.rows[string(h)]
	if !ok || t.UsedAt != nil || !t.ExpiresAt.After(at) {
		return authdomain.ErrSessionNotFound
	}
	t.UsedAt = &at
	f.rows[string(h)] = t
	f.ops = append(f.ops, opName("MarkUsed", ctx))
	return nil
}

// SetSuccessor mirrors the real repository: only a used, not superseded token.
func (f *fakeRefresh) SetSuccessor(ctx context.Context, h, successor []byte, at time.Time) error {
	if f.successorErr != nil {
		return f.successorErr
	}
	t, ok := f.rows[string(h)]
	if !ok || t.UsedAt == nil || t.SupersededAt != nil {
		return authdomain.ErrSessionNotFound
	}
	t.SuccessorHash, t.UsedAt = successor, &at
	f.rows[string(h)] = t
	f.ops = append(f.ops, opName("SetSuccessor", ctx))
	return nil
}

// Supersede mirrors the real repository: only an unused, not superseded token.
func (f *fakeRefresh) Supersede(ctx context.Context, h []byte, at time.Time) error {
	if f.supersedeErr != nil {
		return f.supersedeErr
	}
	t, ok := f.rows[string(h)]
	if !ok || t.UsedAt != nil || t.SupersededAt != nil {
		return authdomain.ErrSessionNotFound
	}
	t.SupersededAt = &at
	f.rows[string(h)] = t
	f.ops = append(f.ops, opName("Supersede", ctx))
	return nil
}
func (f *fakeRefresh) DeleteFamily(ctx context.Context, family uuid.UUID) error {
	if f.deleteErr != nil {
		return f.deleteErr
	}
	for k, t := range f.rows {
		if t.FamilyID == family.String() {
			delete(f.rows, k)
		}
	}
	f.ops = append(f.ops, opName("DeleteFamily", ctx))
	return nil
}
func (f *fakeRefresh) DeleteAllForMember(ctx context.Context, id uuid.UUID) error {
	for k, t := range f.rows {
		if t.MemberID == id.String() {
			delete(f.rows, k)
		}
	}
	f.ops = append(f.ops, opName("DeleteAllForMember", ctx))
	return nil
}

type fakeTokens struct {
	rows []*authdomain.EmailToken
	ops  []string
}

func (f *fakeTokens) Create(_ context.Context, t authdomain.EmailToken) error {
	f.rows = append(f.rows, &t)
	return nil
}

// ByHash mirrors the real repository: used, expired, wrong-purpose and
// unknown tokens are all ErrTokenInvalid.
func (f *fakeTokens) ByHash(_ context.Context, h []byte, p authdomain.Purpose, now time.Time) (authdomain.EmailToken, error) {
	for _, r := range f.rows {
		if bytes.Equal(r.TokenHash, h) && r.Purpose == p && r.UsedAt == nil && r.ExpiresAt.After(now) {
			return *r, nil
		}
	}
	return authdomain.EmailToken{}, authdomain.ErrTokenInvalid
}
func (f *fakeTokens) MarkUsed(ctx context.Context, h []byte, at time.Time) error {
	for _, r := range f.rows {
		if bytes.Equal(r.TokenHash, h) && r.UsedAt == nil {
			r.UsedAt = &at
			f.ops = append(f.ops, opName("MarkUsed", ctx))
			return nil
		}
	}
	return authdomain.ErrTokenUsed
}
func (f *fakeTokens) DeleteForMember(_ context.Context, id uuid.UUID, p authdomain.Purpose) error {
	kept := f.rows[:0]
	for _, r := range f.rows {
		if r.MemberID != id.String() || r.Purpose != p {
			kept = append(kept, r)
		}
	}
	f.rows = kept
	return nil
}

// env bundles a Service with its fakes.
type env struct {
	svc      *Service
	members  *fakeMembers
	sessions *fakeSessions
	refresh  *fakeRefresh
	tokens   *fakeTokens
	hasher   *fakeHasher
	breach   *fakeBreach
	mailer   *fakeMailer
	clock    *fakeClock
	tx       *fakeTx
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{
		members: newFakeMembers(), sessions: newFakeSessions(), refresh: newFakeRefresh(), tokens: &fakeTokens{},
		hasher: &fakeHasher{}, breach: &fakeBreach{breached: map[string]bool{}},
		mailer: &fakeMailer{}, clock: &fakeClock{t: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)},
		tx: &fakeTx{},
	}
	svc, err := NewService(e.members, e.sessions, e.refresh, e.tokens, e.hasher, e.breach, e.mailer, e.clock, e.tx, "https://blog.test/")
	if err != nil {
		t.Fatal(err)
	}
	e.svc = svc
	e.hasher.verifies = 0 // ignore the dummy hash made at construction
	return e
}

var errBoom = errors.New("boom")

const goodPassword = "correct horse battery"
