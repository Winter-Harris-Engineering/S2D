package sqlite

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"s2d/internal/core"
)

func githubConfigFixture() core.GitHubConfiguration {
	return core.GitHubConfiguration{Enabled: true, Mode: "public", ClientID: "Iv1.test", Secret: []byte{1, 2, 3}, Revision: "github-revision"}
}

func TestGitHubConfigurationFlowAndIdentity(t *testing.T) {
	ctx := context.Background()
	store := ssoTestStore(t)
	admin, err := store.BootstrapAdmin(ctx, "Local Admin", "admin@example.test", "password-hash")
	if err != nil {
		t.Fatal(err)
	}
	defaultConfig, err := store.GitHubConfiguration(ctx)
	if err != nil || defaultConfig.Mode != "public" || defaultConfig.Enabled {
		t.Fatalf("default GitHub config: %+v %v", defaultConfig, err)
	}
	cfg := githubConfigFixture()
	if err = store.SaveGitHubConfiguration(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := store.GitHubConfiguration(ctx)
	if err != nil || !reflect.DeepEqual(got, cfg) {
		t.Fatalf("saved config: %+v %v", got, err)
	}
	flow := core.SSOFlow{StateHash: "github-state", Verifier: "verifier", ReturnTo: "/projects", Revision: cfg.Revision, ExpiresAt: store.now().Add(time.Minute)}
	if err := store.CreateGitHubFlow(ctx, flow); err != nil {
		t.Fatal(err)
	}
	consumed, err := store.ConsumeGitHubFlow(ctx, flow.StateHash)
	if err != nil || consumed.Verifier != flow.Verifier || consumed.ReturnTo != flow.ReturnTo || consumed.Revision != flow.Revision {
		t.Fatalf("consumed flow: %+v %v", consumed, err)
	}
	if _, err := store.ConsumeGitHubFlow(ctx, flow.StateHash); !errors.Is(err, core.ErrUnauthorized) {
		t.Fatalf("replayed flow: %v", err)
	}
	flow.StateHash = "expired"
	flow.ExpiresAt = store.now()
	if err := store.CreateGitHubFlow(ctx, flow); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ConsumeGitHubFlow(ctx, flow.StateHash); !errors.Is(err, core.ErrUnauthorized) {
		t.Fatalf("expired flow: %v", err)
	}
	identity := core.SSOIdentity{Issuer: "https://github.com", Subject: "42", Name: " Octo Cat ", Email: " OCTO@example.test "}
	user, err := store.ResolveGitHubIdentity(ctx, identity, "", cfg.Revision, "")
	if err != nil || user.Role != core.RoleUser || user.DisplayName != "Octo Cat" || user.Email != "octo@example.test" {
		t.Fatalf("JIT GitHub user: %+v %v", user, err)
	}
	if linked, err := store.HasGitHubIdentity(ctx, user.ID); err != nil || !linked {
		t.Fatalf("GitHub identity: %v %v", linked, err)
	}
	if linked, err := store.HasSSOIdentity(ctx, user.ID); err != nil || linked {
		t.Fatalf("GitHub identity linked to Microsoft: %v %v", linked, err)
	}
	identity.Name, identity.Email = "Changed Name", "changed@example.test"
	returning, err := store.ResolveGitHubIdentity(ctx, identity, "", cfg.Revision, "")
	if err != nil || returning.ID != user.ID || returning.Email != "changed@example.test" {
		t.Fatalf("stable numeric account ID: %+v %v", returning, err)
	}
	if err := store.CreateSession(ctx, "browser-token", admin.ID, "browser", store.now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	newIdentity := core.SSOIdentity{Issuer: "https://github.example.test", Subject: "42", Name: "Admin GitHub", Email: "admin@example.test"}
	if _, err := store.ResolveGitHubIdentity(ctx, newIdentity, admin.ID, cfg.Revision, "missing-session"); !errors.Is(err, core.ErrUnauthorized) {
		t.Fatalf("missing initiating session: %v", err)
	}
	linkedAdmin, err := store.ResolveGitHubIdentity(ctx, newIdentity, admin.ID, cfg.Revision, "browser-token")
	if err != nil || linkedAdmin.ID != admin.ID || linkedAdmin.Role != core.RoleAdmin {
		t.Fatalf("explicit link: %+v %v", linkedAdmin, err)
	}
	if linked, err := store.HasGitHubIdentity(ctx, admin.ID); err != nil || !linked {
		t.Fatalf("admin GitHub link: %v %v", linked, err)
	}
	if _, err := store.ResolveGitHubIdentity(ctx, newIdentity, user.ID, cfg.Revision, "browser-token"); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("identity takeover: %v", err)
	}
	if _, err := store.ResolveGitHubIdentity(ctx, identity, "", "old-revision", ""); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("old configuration: %v", err)
	}
	flow.StateHash, flow.ExpiresAt = "pending-when-disabled", store.now().Add(time.Minute)
	if err := store.CreateGitHubFlow(ctx, flow); err != nil {
		t.Fatal(err)
	}
	cfg.Enabled = false
	cfg.Revision = "new-revision"
	if err := store.SaveGitHubConfiguration(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	assertSSOCount(t, store, "SELECT COUNT(*) FROM github_flows", 0)
	if _, err := store.ResolveGitHubIdentity(ctx, identity, "", cfg.Revision, ""); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("disabled provider: %v", err)
	}
	flow.LinkUserID, flow.StateHash = user.ID, "deleted-user-pending-flow"
	if err := store.CreateGitHubFlow(ctx, flow); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteUser(ctx, user.ID, admin.ID); err != nil {
		t.Fatal(err)
	}
	assertSSOCount(t, store, "SELECT COUNT(*) FROM github_identities WHERE user_id = ?", 0, user.ID)
	assertSSOCount(t, store, "SELECT COUNT(*) FROM github_flows WHERE link_user_id = ?", 0, user.ID)
}
