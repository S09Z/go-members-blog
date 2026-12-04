# ASVS tracker

Target: OWASP ASVS 5.0 — **Level 2** for Authentication, Session Management and
OAuth; **Level 1** for Authorization (access control) and input validation.
Chapter names are listed as the author recalls them for ASVS 5.0; verify
numbering against the official document before citing requirement IDs. Each
requirement actually addressed gets its own row below with a status and the
test that covers it (or why it is not applicable).

Status: `todo` · `partial` · `done` · `n/a`

| Chapter | Level | Plan | Status | Evidence / notes |
|---|---|---|---|---|
| Encoding and sanitization (output encoding, XSS) | L1 | 1 | partial | templ escapes by default; goldmark without `WithUnsafe` (`TestLoad_EscapesRawHTML`). `templ.Raw` only on renderer output |
| Validation: email and password input on sign-up, sign-in and reset | L1 | 2 | done | `TestSignUp_Validation`, `TestSignUp_ValidationErrorsShowFieldErrors`, `TestValidatePassword_Length`; plain `net/http` form parsing, no validator library |
| Validation: request body size limit on auth forms | L1 | 2 | done | `TestSignIn_OversizeBodyRejected`, `TestLimitFormBody_CapsBody`, `TestLimitFormBody_RejectsDeclaredOversize` |
| Validation: remaining plans (billing, newsletter, content forms) | L1 | 3–5 | todo | |
| Web frontend security (CSP, headers, CSRF) | L1 | 1 | partial | `TestSecurityHeaders_*`, `TestCrossOrigin_*`; HSTS from Caddy/Vercel (unverified here) |
| Authentication: passwords hashed with argon2id, stored parameters bounded on verify | L2 | 2 | done | `TestArgon2_RoundTrip`, `TestArgon2_VerifyRejectsOutOfBoundsParams` |
| Authentication: password policy (length, breached-password check, fail open if HIBP is down) | L2 | 2 | done | `TestValidatePassword_Length`, `TestBreachChecker_MatchesSuffix`, `TestBreachChecker_FailsOpen`, `TestConfirmReset_PasswordRules` |
| Authentication: same response for unknown email and wrong password, and for duplicate sign-up and reset requests | L2 | 2 | done | `TestSignIn_UnknownEmailAndWrongPasswordSameError`, `TestSignUp_ResponseSameForDuplicateEmail`, `TestResetRequest_SameResponseWhateverHappens`. Constant response time is a 1 s floor (`TestPad_WaitsForFloor`); sign-in timing is not asserted |
| Authentication: single-use, expiring verification and reset tokens | L2 | 2 | done | `TestTokenUse_SingleUseAndExpiry`; end to end, reuse of a reset link is rejected: `TestAuthFlow_SignUpVerifySignInResetSignOut` |
| Authentication: opening a verification link does not use the token; only a rate-limited POST confirms | L2 | 2 | done | `TestVerify_GetShowsConfirmFormWithoutConsuming`, `TestVerify_PostConsumesToken`, `TestAuthFlow_SignUpVerifySignInResetSignOut`. Someone who confirms an account they did not create still activates it (the page warns) |
| Authentication: rate limits on sign-in, sign-up, reset, resend | L2 | 2 | done | `TestRateLimited_NoServiceCall`, `TestRules_Values` |
| Authentication: full flow (sign-up, verify, sign-in, reset, sign-out) | L2 | 2 | done | `TestAuthFlow_SignUpVerifySignInResetSignOut` (real router and database, fake mail and HIBP). Requirement numbering not verified against the official ASVS 5.0 text |
| Session management: session and refresh tokens stored as hashes only | L2 | 2, 3 | done | `TestSessionRepo_StoresHashOnly`, `TestRefreshRepo_StoresHashOnly` |
| Session management: cookie flags (`HttpOnly`, `Secure`, `SameSite=Lax`) on the `session` (15 min) and `refresh` (30 days) cookies, cleared with the same attributes | L2 | 2, 3 | done | `TestSignIn_SetsHardenedCookie`, `TestCallback_SetsSessionCookie`, `TestSessionMiddleware_RenewsExpiredSession`, `TestSignOut_DeletesSessionAndClearsCookie`, `TestSession_InvalidCookieIsCleared`, `TestSessionMiddleware_FailedRenewalClearsBothCookies` |
| Session management: new session and refresh token, in a new family, on every sign-in | L2 | 2, 3 | done | `TestSignIn_RotatesSessionToken`, `TestSignIn_StoresANewFamilyInOneTransaction`, `TestFinishSignIn_CreatesSessionForLinkedMember` |
| Session management: 15-minute session that use never extends; the middleware renews it from the refresh token (no refresh endpoint), never for static files or the health check | L2 | 2, 3 | partial | `TestSession_ExpiresAfter15Minutes`, `TestSessionMiddleware_RenewsExpiredSession`, `TestSessionRenewal_ThroughRouter`, `TestStatic_NeverRenews`, `TestMigrations_RefreshTokensCapsExistingSessions`. Each refresh token lasts 30 days from its issue; **nothing caps the total lifetime** of a sign-in, and expired rows are not cleaned up |
| Session management: refresh token rotates on use; reuse more than 10 s after first use revokes the family | L2 | 2, 3 | done | `TestRefresh_RotatesToken`, `TestRefresh_ReuseRevokesFamily`, `TestRefresh_ParallelUseWithinGrace`, `TestRefresh_GraceBoundary`, `TestRefresh_ConcurrentRenewalsMakeOneRefreshToken`, `TestRefresh_RevocationSurvivesTheError`. Accepted risk: a stolen token replayed within the 10 s obtains one 15-minute session |
| Session management: sign-out revokes the whole sign-in (family) server-side, also when the session has expired | L2 | 2, 3 | done | `TestSignOut`, `TestSignOut_RevokesFamily`, `TestSignOut_AfterSessionExpiryRevokesFamily`, `TestRefresh_RenewalRacingRevocationLeavesNoRows`, `TestAuthFlow_SignUpVerifySignInResetSignOut` |
| Session management: password reset revokes all sessions and refresh tokens, including any that a renewal or a sign-in with the old password is creating at the same moment | L2 | 2, 3 | done | `TestResetPassword_RevokesOtherSessions`, `TestResetPassword_RevokesRefreshTokens`, `TestRefresh_RenewalRacingRevocationLeavesNoRows`, `TestSignIn_PasswordChangedMeanwhileCreatesNothing`, `TestSignIn_ResetCommittedAfterVerificationLeavesNothing`, `TestSignIn_WaitsForResetInProgress`, `TestAuthFlow_SignUpVerifySignInResetSignOut`. A provider (GitHub, Google) sign-in does not depend on the password and is not serialised with the reset: one running at that moment may stay signed in |
| Session management: protected page redirects anonymous visitors | L2 | 2 | done | `TestAccount_RedirectsAnonymousToSignIn`, `TestAuthFlow_SignUpVerifySignInResetSignOut` |
| Authorization (access control) | L1 | 1, 4 | partial | `Post.CanBeReadBy`, `TestPostPage_*` gating; paid tier from webhooks in Plan 4 |
| Self-contained tokens | — | — | n/a | no JWTs; opaque session tokens |
| OAuth and OIDC | L2 | 3 | todo | state + PKCE, exact redirect URI, verified email linking |
| Cryptography: tokens from `crypto/rand`, only SHA-256 hashes stored | L1 | 2 | done | `TestNewToken_HashMatches`, `TestTokenRepo_StoresHashOnly`, `TestSessionRepo_StoresHashOnly` |
| Cryptography: constant-time comparison of password hashes | L1 | 2 | partial | `subtle.ConstantTimeCompare` in `internal/infrastructure/hasher/argon2.go`; no test asserts the timing property (behaviour covered by `TestArgon2_RoundTrip`) |
| Secure communication | L1 | 1 | partial | HTTPS at Caddy/Vercel; `Secure` cookies from Plan 2 |
| Configuration | L1 | 1 | partial | env-only secrets, `.env` git-ignored, gitleaks in CI, govulncheck |
| Data protection (PDPA) | L1 | 5 | todo | consent record, delete account, privacy page |
| Secure coding and architecture | L1 | 1 | partial | depguard layer rules, golangci-lint with gosec |
| Logging and error handling | L1 | 1 | partial | no query strings in logs (`TestLogger_OmitsQueryString`), no stack/internal text in pages (`TestRecover_HidesStack`, `TestRender_UnknownErrorIs500WithoutDetails`) |
