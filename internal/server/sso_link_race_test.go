package server

import (
	"context"
	"net/http"
	"testing"

	appauth "s2d/internal/auth"
	"s2d/internal/core"
)

func TestSSOLinkRejectsSessionRevokedDuringTokenExchange(t *testing.T) {
	for _, scenario := range []string{"session revoked", "password reset", "disabled then reenabled"} {
		t.Run(scenario, func(t *testing.T) {
			h := newSSOHarness(t)
			h.enable()
			ctx := context.Background()
			user, err := h.store.SessionUser(ctx, appauth.HashToken(h.admin.Value))
			if err != nil {
				t.Fatal(err)
			}
			before, err := h.store.AuthUserByID(ctx, user.ID)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "disabled then reenabled" {
				if _, err := h.store.CreateUser(ctx, "Recovery admin", "recovery@example.test", "recovery-hash", core.RoleAdmin); err != nil {
					t.Fatal(err)
				}
			}
			flow := h.authorize(ssoRequest(t, h.app, "POST", "/api/v1/account/sso/link", map[string]string{"password": ssoTestPassword}, h.admin), true)
			wantPassword := before.PasswordHash
			changed := false
			h.provider.beforeToken = func() {
				changed = true
				switch scenario {
				case "session revoked":
					if err := h.store.DeleteSession(ctx, appauth.HashToken(h.admin.Value)); err != nil {
						t.Fatal(err)
					}
				case "password reset":
					wantPassword = "replacement-password-hash"
					if err := h.store.ResetUserPassword(ctx, user.ID, wantPassword); err != nil {
						t.Fatal(err)
					}
				case "disabled then reenabled":
					for _, disabled := range []bool{true, false} {
						if _, err := h.store.UpdateUser(ctx, user.ID, user.Role, disabled); err != nil {
							t.Fatal(err)
						}
					}
				}
			}
			r := h.complete(flow, h.admin)
			assertSSOFailure(t, r, "/account", "denied")
			if !changed || h.provider.exchanges != 1 || h.provider.keys != 1 {
				t.Fatalf("race did not cross real token/signature validation: changed=%v exchanges=%d keys=%d", changed, h.provider.exchanges, h.provider.keys)
			}
			for _, cookie := range r.Result().Cookies() {
				if cookie.Name == sessionCookie && cookie.Value != "" {
					t.Fatal("revoked link issued a fresh browser session")
				}
			}
			if linked, err := h.store.HasSSOIdentity(ctx, user.ID); err != nil || linked {
				t.Fatalf("revoked session persisted a binding: linked=%v err=%v", linked, err)
			}
			after, err := h.store.AuthUserByID(ctx, user.ID)
			if err != nil || after.User != before.User || after.PasswordHash != wantPassword {
				t.Fatalf("rejected link changed account: %+v err=%v", after, err)
			}
			if sessions, err := h.store.ListSessions(ctx, user.ID, ""); err != nil || len(sessions) != 0 {
				t.Fatalf("revoked link created sessions: %+v err=%v", sessions, err)
			}
			audit, err := h.store.ListAudit(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, event := range audit {
				if event.Action == "user.sso_linked" {
					t.Fatal("rejected link recorded a successful binding")
				}
			}
			assertSSOStatus(t, ssoRequest(t, h.app, http.MethodGet, "/api/v1/me", nil, h.admin), http.StatusUnauthorized)
			assertSSOFailure(t, h.complete(flow, h.admin), "/account", "expired")
		})
	}
}
