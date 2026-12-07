package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"s2d/internal/auth"
	"s2d/internal/core"
)

type deleteUserFailureBackend struct{ storeBackend }

func (deleteUserFailureBackend) DeleteUser(context.Context, string, string) error {
	return errors.New("private database detail")
}

func TestDeleteUserHTTPAuthorizationRevocationAndFreshSSO(t *testing.T) {
	h := newSSOHarness(t)
	h.enable()
	ctx := context.Background()
	hash, err := auth.HashPassword(ssoTestPassword)
	if err != nil {
		t.Fatal(err)
	}
	user, err := h.store.CreateUser(ctx, "Old local user", "person@example.test", hash, core.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	login := func() *http.Cookie {
		r := ssoRequest(t, h.app, "POST", "/api/v1/auth/login", map[string]string{"email": user.Email, "password": ssoTestPassword})
		assertSSOStatus(t, r, 200)
		return ssoResponseCookie(t, r, sessionCookie)
	}
	cookie := login()
	endpoint := "/api/v1/admin/users/" + user.ID
	assertSSOStatus(t, ssoRequest(t, h.app, "DELETE", endpoint, nil), 401)
	assertSSOStatus(t, ssoRequest(t, h.app, "DELETE", endpoint, nil, cookie), 403)
	admin, err := h.store.SessionUser(ctx, auth.HashToken(h.admin.Value))
	if err != nil {
		t.Fatal(err)
	}
	assertSSOStatus(t, ssoRequest(t, h.app, "DELETE", "/api/v1/admin/users/"+admin.ID, nil, h.admin), 409)
	org, err := h.store.CreateOrganization(ctx, "Org")
	if err != nil {
		t.Fatal(err)
	}
	if err = h.store.AddOrganizationMember(ctx, org.ID, user.ID); err != nil {
		t.Fatal(err)
	}
	project, err := h.store.CreateProject(ctx, user.ID, org.ID, false, "Owned", "")
	if err != nil {
		t.Fatal(err)
	}
	r := ssoRequest(t, h.app, "DELETE", endpoint, nil, h.admin)
	assertSSOStatus(t, r, 409)
	if err = h.store.AddOrganizationMember(ctx, org.ID, admin.ID); err != nil {
		t.Fatal(err)
	}
	if err = h.store.TransferProjectOwner(ctx, project.ID, admin.ID); err != nil {
		t.Fatal(err)
	}
	broken := &Server{store: deleteUserFailureBackend{h.store}, logger: discardLogger()}
	r = httptest.NewRecorder()
	broken.deleteUser(r, directRequest("DELETE", "", admin, map[string]string{"userID": user.ID}))
	assertSSOStatus(t, r, 500)
	if strings.Contains(r.Body.String(), "private database detail") {
		t.Fatal("leaked database details")
	}
	assertSSOStatus(t, ssoRequest(t, h.app, "GET", "/api/v1/me", nil, cookie), 200)
	r = ssoRequest(t, h.app, "DELETE", endpoint, nil, h.admin)
	assertSSOStatus(t, r, 204)
	if r.Body.Len() != 0 {
		t.Fatal("204 has a body")
	}
	assertSSOStatus(t, ssoRequest(t, h.app, "GET", "/api/v1/me", nil, cookie), 401)
	assertSSOStatus(t, ssoRequest(t, h.app, "POST", "/api/v1/auth/login", map[string]string{"email": user.Email, "password": ssoTestPassword}), 401)
	assertSSOStatus(t, ssoRequest(t, h.app, "DELETE", endpoint, nil, h.admin), 404)
	r = h.complete(h.start("/projects"), nil)
	assertSSOStatus(t, r, 302)
	fresh, err := h.store.SessionUser(ctx, auth.HashToken(ssoResponseCookie(t, r, sessionCookie).Value))
	if err != nil {
		t.Fatal(err)
	}
	if fresh.ID == user.ID || fresh.Email != user.Email || fresh.Role != core.RoleUser {
		t.Fatalf("fresh identity: %+v", fresh)
	}
	if _, err = h.store.ProjectForUser(ctx, project.ID, fresh.ID, false); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("fresh user inherited access: %v", err)
	}
}

func TestDeletedAccountCannotCompleteInFlightSSOLink(t *testing.T) {
	h := newSSOHarness(t)
	h.enable()
	ctx := context.Background()
	actor, err := h.store.CreateUser(ctx, "Recovery", "recovery@test.com", "hash", core.RoleAdmin)
	if err != nil {
		t.Fatal(err)
	}
	target, err := h.store.SessionUser(ctx, auth.HashToken(h.admin.Value))
	if err != nil {
		t.Fatal(err)
	}
	flow := h.authorize(ssoRequest(t, h.app, "POST", "/api/v1/account/sso/link", map[string]string{"password": ssoTestPassword}, h.admin), true)
	h.provider.beforeToken = func() {
		if err := h.store.DeleteUser(ctx, target.ID, actor.ID); err != nil {
			t.Fatal(err)
		}
	}
	r := h.complete(flow, h.admin)
	assertSSOFailure(t, r, "/account", "denied")
	if h.provider.exchanges != 1 || h.provider.keys != 1 {
		t.Fatal("race did not exercise token verification")
	}
	if _, err = h.store.UserByID(ctx, target.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("account restored: %v", err)
	}
	if linked, err := h.store.HasSSOIdentity(ctx, target.ID); err != nil || linked {
		t.Fatalf("deleted account linked: %v", err)
	}
	assertSSOStatus(t, ssoRequest(t, h.app, "GET", "/api/v1/me", nil, h.admin), 401)
}
