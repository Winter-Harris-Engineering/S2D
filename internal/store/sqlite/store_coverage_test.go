package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"s2d/internal/core"
)

func TestStoreAdditionalHappyAndDomainPaths(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	now := time.Date(2026, 9, 17, 12, 0, 0, 0, time.UTC)
	store.now = func() time.Time { return now }
	admin, err := store.BootstrapAdmin(ctx, " Admin ", " ADMIN@example.com ", "hash")
	if err != nil {
		t.Fatal(err)
	}
	user, err := store.CreateUser(ctx, " User ", " USER@example.com ", "hash", core.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	users, err := store.ListUsers(ctx)
	if err != nil || len(users) != 2 {
		t.Fatalf("users=%+v err=%v", users, err)
	}
	byEmail, err := store.UserByEmail(ctx, " USER@EXAMPLE.COM ")
	if err != nil || byEmail.User.ID != user.ID || byEmail.PasswordHash != "hash" {
		t.Fatalf("byEmail=%+v err=%v", byEmail, err)
	}
	for name, call := range map[string]func() error{
		"email":    func() error { _, err := store.UserByEmail(ctx, "missing@example.com"); return err },
		"id":       func() error { _, err := store.UserByID(ctx, "missing"); return err },
		"auth id":  func() error { _, err := store.AuthUserByID(ctx, "missing"); return err },
		"account":  func() error { _, err := store.UpdateAccount(ctx, "missing", "x", "x@example.com"); return err },
		"password": func() error { return store.UpdatePassword(ctx, "missing", "hash", "session") },
		"session":  func() error { return store.DeleteUserSession(ctx, user.ID, "missing") },
	} {
		if err := call(); !errors.Is(err, core.ErrNotFound) {
			t.Errorf("%s missing error=%v", name, err)
		}
	}
	if _, err := store.UpdateAccount(ctx, user.ID, "Conflict", admin.Email); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("account conflict=%v", err)
	}

	if err := store.CreateSession(ctx, "first", user.ID, "browser", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateSession(ctx, "second", user.ID, "cli", now.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteSession(ctx, "first"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteOtherSessions(ctx, user.ID, "second"); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteUserSession(ctx, user.ID, "second"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SessionUser(ctx, "missing"); !errors.Is(err, core.ErrUnauthorized) {
		t.Fatalf("missing session=%v", err)
	}

	organization, err := store.CreateOrganization(ctx, "Engineering")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateOrganization(ctx, "Engineering"); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("duplicate organization=%v", err)
	}
	if _, err := store.UpdateOrganization(ctx, "missing", "Missing"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing organization update=%v", err)
	}
	if err := store.AddOrganizationMember(ctx, organization.ID, user.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.AddOrganizationMember(ctx, organization.ID, "missing"); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("invalid organization member=%v", err)
	}
	for _, check := range []struct {
		userID string
		admin  bool
	}{
		{user.ID, false}, {admin.ID, true},
	} {
		got, err := store.OrganizationForUser(ctx, organization.ID, check.userID, check.admin)
		if err != nil || got.ID != organization.ID {
			t.Fatalf("organization=%+v err=%v", got, err)
		}
	}
	if _, err := store.OrganizationForUser(ctx, organization.ID, admin.ID, false); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("hidden organization=%v", err)
	}

	team, err := store.CreateTeam(ctx, organization.ID, "Platform")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateTeam(ctx, organization.ID, "Platform"); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("duplicate team=%v", err)
	}
	teams, err := store.ListTeams(ctx, admin.ID, true)
	if err != nil || len(teams) != 1 {
		t.Fatalf("teams=%+v err=%v", teams, err)
	}
	if err := store.AddTeamMember(ctx, team.ID, "missing"); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("invalid team member=%v", err)
	}

	project, err := store.CreateProject(ctx, user.ID, organization.ID, false, "Planner", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateProject(ctx, user.ID, organization.ID, false, "Planner", ""); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("duplicate project=%v", err)
	}
	if got, err := store.ProjectForUser(ctx, project.ID, admin.ID, true); err != nil || got.ID != project.ID {
		t.Fatalf("admin project=%+v err=%v", got, err)
	}
	if err := store.UpdateProject(ctx, "missing", "Missing", ""); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing project update=%v", err)
	}
	if _, err := store.ListWorkItemActivity(ctx, project.ID, "missing"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing activity=%v", err)
	}

	if err := store.ApproveDeviceAuthorization(ctx, "missing", user.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing approval=%v", err)
	}
	if _, err := store.ConsumeDeviceAuthorization(ctx, "missing"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing device code=%v", err)
	}
	if err := store.CreateDeviceAuthorization(ctx, "expired-hash", "EXPD-1234", "CLI", now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateDeviceAuthorization(ctx, "other-hash", "EXPD-1234", "CLI", now.Add(time.Minute)); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("duplicate device code=%v", err)
	}
	expired, err := store.ConsumeDeviceAuthorization(ctx, "expired-hash")
	if err != nil || expired.Granted || expired.Consumed {
		t.Fatalf("expired=%+v err=%v", expired, err)
	}

	previous := core.WorkItem{Title: "Old", Description: "Old", Status: core.WorkItemBacklog, Priority: core.WorkItemLow}
	current := core.WorkItem{Title: "New", Description: "New", Status: core.WorkItemDone, Priority: core.WorkItemUrgent, AssigneeID: user.ID}
	detail := describeWorkItemChange(previous, current)
	for _, fragment := range []string{"title", "description", "status", "priority", "Assigned"} {
		if !strings.Contains(detail, fragment) {
			t.Errorf("detail %q lacks %q", detail, fragment)
		}
	}
	previous.AssigneeID = admin.ID
	current.AssigneeID = user.ID
	if !strings.Contains(describeWorkItemChange(previous, current), "Changed the assignee") {
		t.Fatal("assignee change missing")
	}
	if classify(nil) != nil || !errors.Is(classify(errors.New("FOREIGN KEY constraint failed")), core.ErrConflict) || classify(errors.New("other")).Error() != "other" {
		t.Fatal("classify variants failed")
	}
	if boolInt(false) != 0 || boolInt(true) != 1 {
		t.Fatal("boolInt failed")
	}
}

func TestClosedStoreOperationsReturnErrors(t *testing.T) {
	store := testStore(t)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	deadline := time.Now().Add(time.Hour)
	calls := map[string]func() error{
		"setup":                  func() error { _, err := store.SetupRequired(ctx); return err },
		"bootstrap":              func() error { _, err := store.BootstrapAdmin(ctx, "a", "a@b.c", "h"); return err },
		"create user":            func() error { _, err := store.CreateUser(ctx, "a", "a@b.c", "h", core.RoleUser); return err },
		"list users":             func() error { _, err := store.ListUsers(ctx); return err },
		"user email":             func() error { _, err := store.UserByEmail(ctx, "a@b.c"); return err },
		"user id":                func() error { _, err := store.UserByID(ctx, "x"); return err },
		"auth user":              func() error { _, err := store.AuthUserByID(ctx, "x"); return err },
		"account":                func() error { _, err := store.UpdateAccount(ctx, "x", "x", "x@y.z"); return err },
		"password":               func() error { return store.UpdatePassword(ctx, "x", "h", "s") },
		"update user":            func() error { _, err := store.UpdateUser(ctx, "x", core.RoleUser, false); return err },
		"create session":         func() error { return store.CreateSession(ctx, "x", "u", "cli", deadline) },
		"session user":           func() error { _, err := store.SessionUser(ctx, "x"); return err },
		"delete session":         func() error { return store.DeleteSession(ctx, "x") },
		"list sessions":          func() error { _, err := store.ListSessions(ctx, "u", "x"); return err },
		"delete user session":    func() error { return store.DeleteUserSession(ctx, "u", "x") },
		"delete others":          func() error { return store.DeleteOtherSessions(ctx, "u", "x") },
		"create org":             func() error { _, err := store.CreateOrganization(ctx, "x"); return err },
		"update org":             func() error { _, err := store.UpdateOrganization(ctx, "o", "x"); return err },
		"list orgs":              func() error { _, err := store.ListOrganizations(ctx, "u", false); return err },
		"get org":                func() error { _, err := store.OrganizationForUser(ctx, "o", "u", false); return err },
		"add org member":         func() error { return store.AddOrganizationMember(ctx, "o", "u") },
		"direct org members":     func() error { _, err := store.ListDirectOrganizationMembers(ctx, "o"); return err },
		"org members":            func() error { _, err := store.ListOrganizationMembers(ctx, "o"); return err },
		"org memberships":        func() error { _, err := store.ListOrganizationMemberships(ctx, "o"); return err },
		"remove org member":      func() error { return store.RemoveOrganizationMember(ctx, "o", "u") },
		"create team":            func() error { _, err := store.CreateTeam(ctx, "o", "x"); return err },
		"list teams":             func() error { _, err := store.ListTeams(ctx, "u", false); return err },
		"org teams":              func() error { _, err := store.ListOrganizationTeams(ctx, "o"); return err },
		"add team member":        func() error { return store.AddTeamMember(ctx, "t", "u") },
		"team members":           func() error { _, err := store.ListTeamMembers(ctx, "t"); return err },
		"remove team member":     func() error { return store.RemoveTeamMember(ctx, "t", "u") },
		"create project":         func() error { _, err := store.CreateProject(ctx, "u", "o", false, "x", ""); return err },
		"list projects":          func() error { _, err := store.ListProjects(ctx, "u", false); return err },
		"org projects":           func() error { _, err := store.ListOrganizationProjects(ctx, "o", "u", false); return err },
		"get project":            func() error { _, err := store.ProjectForUser(ctx, "p", "u", false); return err },
		"project members":        func() error { _, err := store.ListProjectMembers(ctx, "p"); return err },
		"direct project members": func() error { _, err := store.ListDirectProjectMembers(ctx, "p"); return err },
		"project teams":          func() error { _, err := store.ListProjectTeams(ctx, "p"); return err },
		"set project team":       func() error { return store.SetProjectTeam(ctx, "p", "t", core.ProjectViewer) },
		"remove project team":    func() error { return store.RemoveProjectTeam(ctx, "p", "t") },
		"set project member":     func() error { return store.SetProjectMember(ctx, "p", "u", core.ProjectViewer) },
		"update project":         func() error { return store.UpdateProject(ctx, "p", "x", "") },
		"list work":              func() error { _, err := store.ListWorkItems(ctx, "p"); return err },
		"create work": func() error {
			_, err := store.CreateWorkItem(ctx, "p", "u", "x", "", core.WorkItemBacklog, core.WorkItemLow, "")
			return err
		},
		"update work": func() error {
			_, err := store.UpdateWorkItem(ctx, "p", "i", "u", "x", "", core.WorkItemBacklog, core.WorkItemLow, "")
			return err
		},
		"work activity":         func() error { _, err := store.ListWorkItemActivity(ctx, "p", "i"); return err },
		"remove project member": func() error { return store.RemoveProjectMember(ctx, "p", "u") },
		"create device":         func() error { return store.CreateDeviceAuthorization(ctx, "h", "C", "cli", deadline) },
		"approve device":        func() error { return store.ApproveDeviceAuthorization(ctx, "C", "u") },
		"consume device":        func() error { _, err := store.ConsumeDeviceAuthorization(ctx, "h"); return err },
	}
	for name, call := range calls {
		if err := call(); err == nil {
			t.Errorf("%s unexpectedly succeeded", name)
		}
	}
}

func TestOpenRejectsInvalidPathsAndMigrationConflicts(t *testing.T) {
	if _, err := Open("  "); err == nil {
		t.Fatal("empty path accepted")
	}
	if _, err := Open(t.TempDir()); err == nil {
		t.Fatal("directory path accepted")
	}
	path := filepath.Join(t.TempDir(), "bad.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(`DROP TABLE users; CREATE TABLE users (wrong TEXT)`); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "migrate") {
		t.Fatalf("migration conflict error=%v", err)
	}
}
