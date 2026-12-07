package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"s2d/internal/core"
)

func TestIdentitySessionsAndLastAdminProtection(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	required, err := store.SetupRequired(ctx)
	if err != nil || !required {
		t.Fatalf("setup required = %v, err = %v", required, err)
	}
	admin, err := store.BootstrapAdmin(ctx, "Breakglass Admin", "ADMIN@EXAMPLE.COM", "hash")
	if err != nil {
		t.Fatal(err)
	}
	if admin.Email != "admin@example.com" || admin.Role != core.RoleAdmin {
		t.Fatalf("unexpected admin: %+v", admin)
	}
	if _, err := store.BootstrapAdmin(ctx, "Another Admin", "other@example.com", "hash"); !errors.Is(err, core.ErrSetupCompleted) {
		t.Fatalf("expected setup-completed error, got %v", err)
	}
	user, err := store.CreateUser(ctx, "Project User", "user@example.com", "hash", core.RoleUser)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateUser(ctx, "Duplicate", "USER@example.com", "hash", core.RoleUser); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	if _, err := store.UpdateUser(ctx, admin.ID, core.RoleUser, false); err == nil {
		t.Fatal("last active admin was demoted")
	}
	if _, err := store.UpdateUser(ctx, user.ID, core.RoleAdmin, false); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateUser(ctx, admin.ID, core.RoleUser, false); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateSession(ctx, "token-hash", user.ID, "browser", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got, err := store.SessionUser(ctx, "token-hash"); err != nil || got.ID != user.ID {
		t.Fatalf("session user = %+v, err = %v", got, err)
	}
	if err := store.CreateSession(ctx, "cli-token-hash", user.ID, "cli", time.Now().Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	sessions, err := store.ListSessions(ctx, user.ID, "token-hash")
	if err != nil || len(sessions) != 2 {
		t.Fatalf("sessions = %+v, err = %v", sessions, err)
	}
	sessionByKind := map[string]core.Session{}
	for _, session := range sessions {
		sessionByKind[session.Kind] = session
	}
	if !sessionByKind["browser"].Current || sessionByKind["cli"].Current {
		t.Fatalf("session current markers = %+v", sessions)
	}
	updated, err := store.UpdateAccount(ctx, user.ID, "Updated User", "UPDATED@example.com")
	if err != nil || updated.DisplayName != "Updated User" || updated.Email != "updated@example.com" {
		t.Fatalf("updated account = %+v, err = %v", updated, err)
	}
	if err := store.UpdatePassword(ctx, user.ID, "new-hash", "token-hash"); err != nil {
		t.Fatal(err)
	}
	authUser, err := store.AuthUserByID(ctx, user.ID)
	if err != nil || authUser.PasswordHash != "new-hash" {
		t.Fatalf("auth user = %+v, err = %v", authUser, err)
	}
	sessions, err = store.ListSessions(ctx, user.ID, "token-hash")
	if err != nil || len(sessions) != 1 || !sessions[0].Current {
		t.Fatalf("sessions after password update = %+v, err = %v", sessions, err)
	}
	if err := store.DeleteUserSession(ctx, user.ID, "missing"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing session error = %v", err)
	}
	if _, err := store.UpdateUser(ctx, user.ID, core.RoleAdmin, true); err == nil {
		t.Fatal("last active admin was disabled")
	}
}

func TestOrganizationsTeamsProjectsAndDeviceAuthorization(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	admin, _ := store.BootstrapAdmin(ctx, "Administrator", "admin@example.com", "hash")
	owner, _ := store.CreateUser(ctx, "Project Owner", "owner@example.com", "hash", core.RoleUser)
	teamMember, _ := store.CreateUser(ctx, "Team Member", "team@example.com", "hash", core.RoleUser)
	outsider, _ := store.CreateUser(ctx, "Outsider", "outsider@example.com", "hash", core.RoleUser)
	org, err := store.CreateOrganization(ctx, "Example Org")
	if err != nil {
		t.Fatal(err)
	}
	updatedOrg, err := store.UpdateOrganization(ctx, org.ID, "Example Workspace")
	if err != nil || updatedOrg.Name != "Example Workspace" || updatedOrg.Slug != "example-workspace" {
		t.Fatalf("updated organization = %+v, err = %v", updatedOrg, err)
	}
	if err := store.AddOrganizationMember(ctx, org.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	team, err := store.CreateTeam(ctx, org.ID, "Platform")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AddTeamMember(ctx, team.ID, teamMember.ID); err != nil {
		t.Fatal(err)
	}
	teamMembers, err := store.ListTeamMembers(ctx, team.ID)
	if err != nil || len(teamMembers) != 1 || teamMembers[0].ID != teamMember.ID {
		t.Fatalf("team members = %+v, err = %v", teamMembers, err)
	}
	for _, check := range []struct {
		name     string
		userID   string
		admin    bool
		expected int
	}{
		{name: "admin", userID: admin.ID, admin: true, expected: 1},
		{name: "direct member", userID: owner.ID, expected: 1},
		{name: "team member", userID: teamMember.ID, expected: 1},
		{name: "outsider", userID: outsider.ID, expected: 0},
	} {
		t.Run("organizations visible to "+check.name, func(t *testing.T) {
			organizations, err := store.ListOrganizations(ctx, check.userID, check.admin)
			if err != nil || len(organizations) != check.expected {
				t.Fatalf("organizations = %+v, err = %v", organizations, err)
			}
		})
	}
	visibleTeams, err := store.ListTeams(ctx, teamMember.ID, false)
	if err != nil || len(visibleTeams) != 1 || visibleTeams[0].ID != team.ID {
		t.Fatalf("team member teams = %+v, err = %v", visibleTeams, err)
	}
	visibleTeams, err = store.ListTeams(ctx, owner.ID, false)
	if err != nil || len(visibleTeams) != 0 {
		t.Fatalf("direct member teams = %+v, err = %v", visibleTeams, err)
	}
	effectiveMembers, err := store.ListOrganizationMembers(ctx, org.ID)
	if err != nil || len(effectiveMembers) != 2 {
		t.Fatalf("effective members = %+v, err = %v", effectiveMembers, err)
	}
	memberships, err := store.ListOrganizationMemberships(ctx, org.ID)
	if err != nil || len(memberships) != 2 {
		t.Fatalf("organization memberships = %+v, err = %v", memberships, err)
	}
	membershipByUser := map[string]core.OrganizationMembership{}
	for _, membership := range memberships {
		membershipByUser[membership.User.ID] = membership
	}
	if !membershipByUser[owner.ID].Direct || len(membershipByUser[owner.ID].Teams) != 0 {
		t.Fatalf("direct membership = %+v", membershipByUser[owner.ID])
	}
	if membershipByUser[teamMember.ID].Direct || len(membershipByUser[teamMember.ID].Teams) != 1 || membershipByUser[teamMember.ID].Teams[0].ID != team.ID {
		t.Fatalf("team membership = %+v", membershipByUser[teamMember.ID])
	}
	organizationTeams, err := store.ListOrganizationTeams(ctx, org.ID)
	if err != nil || len(organizationTeams) != 1 || organizationTeams[0].ID != team.ID {
		t.Fatalf("organization teams = %+v, err = %v", organizationTeams, err)
	}
	directMembers, err := store.ListDirectOrganizationMembers(ctx, org.ID)
	if err != nil || len(directMembers) != 1 || directMembers[0].ID != owner.ID {
		t.Fatalf("direct members = %+v, err = %v", directMembers, err)
	}
	if _, err := store.CreateProject(ctx, outsider.ID, org.ID, false, "Denied", ""); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("outsider project creation error = %v", err)
	}
	project, err := store.CreateProject(ctx, owner.ID, org.ID, false, "Control Plane", "Core service")
	if err != nil {
		t.Fatal(err)
	}
	if project.OrganizationID != org.ID {
		t.Fatalf("project organization = %q", project.OrganizationID)
	}
	if projects, err := store.ListOrganizationProjects(ctx, org.ID, teamMember.ID, false); err != nil || len(projects) != 0 {
		t.Fatalf("unshared organization projects = %+v, err = %v", projects, err)
	}
	if projects, err := store.ListOrganizationProjects(ctx, org.ID, admin.ID, true); err != nil || len(projects) != 1 || projects[0].ID != project.ID {
		t.Fatalf("admin organization projects = %+v, err = %v", projects, err)
	}
	if err := store.UpdateProject(ctx, project.ID, "Control Plane Updated", "Updated service"); err != nil {
		t.Fatal(err)
	}
	project, err = store.ProjectForUser(ctx, project.ID, owner.ID, false)
	if err != nil || project.Name != "Control Plane Updated" || project.Slug != "control-plane-updated" || project.Description != "Updated service" {
		t.Fatalf("updated project = %+v, err = %v", project, err)
	}
	if _, err := store.ProjectForUser(ctx, project.ID, teamMember.ID, false); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("unshared project should not be visible, got %v", err)
	}
	if err := store.SetProjectMember(ctx, project.ID, outsider.ID, core.ProjectViewer); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("outsider project grant error = %v", err)
	}
	if err := store.SetProjectMember(ctx, project.ID, teamMember.ID, core.ProjectEditor); err != nil {
		t.Fatal(err)
	}
	item, err := store.CreateWorkItem(ctx, project.ID, owner.ID, "Ship planner", "First vertical slice", core.WorkItemReady, core.WorkItemHigh, teamMember.ID)
	if err != nil || item.Number != 1 || item.AssigneeID != teamMember.ID || item.CreatorID != owner.ID {
		t.Fatalf("created work item = %+v, err = %v", item, err)
	}
	if _, err := store.CreateWorkItem(ctx, project.ID, owner.ID, "Invalid assignment", "", core.WorkItemBacklog, core.WorkItemMedium, outsider.ID); !errors.Is(err, core.ErrInvalidAssignee) {
		t.Fatalf("invalid assignee error = %v", err)
	}
	item, err = store.UpdateWorkItem(ctx, project.ID, item.ID, owner.ID, "Ship project planner", "Board and list views", core.WorkItemInProgress, core.WorkItemUrgent, "")
	if err != nil || item.Status != core.WorkItemInProgress || item.Priority != core.WorkItemUrgent || item.AssigneeID != "" {
		t.Fatalf("updated work item = %+v, err = %v", item, err)
	}
	activity, err := store.ListWorkItemActivity(ctx, project.ID, item.ID)
	if err != nil || len(activity) != 2 {
		t.Fatalf("work item activity = %+v, err = %v", activity, err)
	}
	var updateDetail string
	for _, event := range activity {
		if event.Action == "updated" {
			updateDetail = event.Detail
			if event.Actor.ID != owner.ID {
				t.Fatalf("activity actor = %+v", event.Actor)
			}
		}
	}
	if !strings.Contains(updateDetail, "Changed status") || !strings.Contains(updateDetail, "Cleared the assignee") {
		t.Fatalf("update activity detail = %q", updateDetail)
	}
	second, err := store.CreateWorkItem(ctx, project.ID, owner.ID, "Document planner", "", core.WorkItemBacklog, core.WorkItemLow, "")
	if err != nil || second.Number != 2 {
		t.Fatalf("second work item = %+v, err = %v", second, err)
	}
	items, err := store.ListWorkItems(ctx, project.ID)
	if err != nil || len(items) != 2 || items[0].Number != 2 || items[1].Number != 1 {
		t.Fatalf("work items = %+v, err = %v", items, err)
	}
	second, err = store.UpdateWorkItem(ctx, project.ID, second.ID, owner.ID, second.Title, second.Description, second.Status, second.Priority, teamMember.ID)
	if err != nil || second.AssigneeID != teamMember.ID {
		t.Fatalf("assigned second work item = %+v, err = %v", second, err)
	}
	if _, err := store.UpdateUser(ctx, teamMember.ID, core.RoleUser, true); err != nil {
		t.Fatal(err)
	}
	items, err = store.ListWorkItems(ctx, project.ID)
	if err != nil || items[0].AssigneeID != "" {
		t.Fatalf("disabled user's assignment survived: %+v, err = %v", items, err)
	}
	if _, err := store.UpdateUser(ctx, teamMember.ID, core.RoleUser, false); err != nil {
		t.Fatal(err)
	}
	second, err = store.UpdateWorkItem(ctx, project.ID, second.ID, owner.ID, second.Title, second.Description, second.Status, second.Priority, teamMember.ID)
	if err != nil {
		t.Fatal(err)
	}
	if projects, err := store.ListOrganizationProjects(ctx, org.ID, teamMember.ID, false); err != nil || len(projects) != 1 || projects[0].CurrentRole != core.ProjectEditor {
		t.Fatalf("shared organization projects = %+v, err = %v", projects, err)
	}
	visible, err := store.ProjectForUser(ctx, project.ID, teamMember.ID, false)
	if err != nil || visible.CurrentRole != core.ProjectEditor {
		t.Fatalf("shared project = %+v, err = %v", visible, err)
	}
	members, err := store.ListProjectMembers(ctx, project.ID)
	if err != nil || len(members) != 2 {
		t.Fatalf("members = %+v, err = %v", members, err)
	}
	if err := store.RemoveProjectMember(ctx, project.ID, owner.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("owner access was removable: %v", err)
	}
	if err := store.RemoveTeamMember(ctx, team.ID, teamMember.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ProjectForUser(ctx, project.ID, teamMember.ID, false); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("project access survived final organization membership removal: %v", err)
	}
	items, err = store.ListWorkItems(ctx, project.ID)
	if err != nil || items[0].AssigneeID != "" {
		t.Fatalf("removed team member's assignment survived: %+v, err = %v", items, err)
	}
	if err := store.AddOrganizationMember(ctx, org.ID, outsider.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SetProjectMember(ctx, project.ID, outsider.ID, core.ProjectViewer); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateWorkItem(ctx, project.ID, second.ID, owner.ID, second.Title, second.Description, second.Status, second.Priority, outsider.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveProjectMember(ctx, project.ID, outsider.ID); err != nil {
		t.Fatal(err)
	}
	items, err = store.ListWorkItems(ctx, project.ID)
	if err != nil || items[0].AssigneeID != "" {
		t.Fatalf("removed project member's assignment survived: %+v, err = %v", items, err)
	}
	if err := store.RemoveOrganizationMember(ctx, org.ID, outsider.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveTeamMember(ctx, team.ID, teamMember.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("expected missing team membership, got %v", err)
	}
	if err := store.RemoveOrganizationMember(ctx, org.ID, owner.ID); !errors.Is(err, core.ErrOwnerMembershipRequired) {
		t.Fatalf("project owner organization membership was removable: %v", err)
	}
	if organizations, err := store.ListOrganizations(ctx, owner.ID, false); err != nil || len(organizations) != 1 {
		t.Fatalf("owner membership was not rolled back: %+v, %v", organizations, err)
	}
	if _, err := store.CreateProject(ctx, admin.ID, org.ID, true, "Admin Project", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateUser(ctx, outsider.ID, core.RoleAdmin, false); err != nil {
		t.Fatal(err)
	}
	if _, err := store.UpdateUser(ctx, admin.ID, core.RoleUser, false); err != nil {
		t.Fatal(err)
	}
	adminOrganizations, err := store.ListOrganizations(ctx, admin.ID, false)
	if err != nil || len(adminOrganizations) != 1 || adminOrganizations[0].ID != org.ID {
		t.Fatalf("demoted project owner organizations = %+v, err = %v", adminOrganizations, err)
	}

	expires := time.Now().Add(time.Minute)
	if err := store.CreateDeviceAuthorization(ctx, "device-hash", "ABCD-2345", "CLI", expires); err != nil {
		t.Fatal(err)
	}
	pending, err := store.ConsumeDeviceAuthorization(ctx, "device-hash")
	if err != nil || pending.Approved || pending.Granted {
		t.Fatalf("pending authorization = %+v, err = %v", pending, err)
	}
	if err := store.ApproveDeviceAuthorization(ctx, "ABCD-2345", owner.ID); err != nil {
		t.Fatal(err)
	}
	granted, err := store.ConsumeDeviceAuthorization(ctx, "device-hash")
	if err != nil || !granted.Granted || granted.UserID != owner.ID {
		t.Fatalf("granted authorization = %+v, err = %v", granted, err)
	}
	again, err := store.ConsumeDeviceAuthorization(ctx, "device-hash")
	if err != nil || again.Granted {
		t.Fatalf("device code was granted twice: %+v, err = %v", again, err)
	}
}

func TestLegacyOrganizationlessProjectsAreMigrated(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`
		CREATE TABLE users (
			id TEXT PRIMARY KEY, email TEXT NOT NULL UNIQUE, display_name TEXT NOT NULL,
			password_hash TEXT NOT NULL, role TEXT NOT NULL, disabled INTEGER NOT NULL DEFAULT 0,
			created_at INTEGER NOT NULL
		);
		CREATE TABLE projects (
			id TEXT PRIMARY KEY, organization_id TEXT, name TEXT NOT NULL, slug TEXT NOT NULL,
			description TEXT NOT NULL DEFAULT '', owner_id TEXT NOT NULL, created_at INTEGER NOT NULL,
			UNIQUE (owner_id, slug)
		);
		INSERT INTO users (id, email, display_name, password_hash, role, created_at)
		VALUES ('legacy-owner', 'legacy@example.com', 'Legacy Owner', 'hash', 'user', 100);
		INSERT INTO projects (id, organization_id, name, slug, description, owner_id, created_at)
		VALUES ('legacy-project', NULL, 'Legacy Project', 'legacy-project', '', 'legacy-owner', 100);
	`)
	if closeErr := db.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}

	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	var organizationID string
	if err := store.db.QueryRow(`SELECT organization_id FROM projects WHERE id = 'legacy-project'`).Scan(&organizationID); err != nil || organizationID == "" {
		t.Fatalf("migrated organization = %q, err = %v", organizationID, err)
	}
	organizations, err := store.ListOrganizations(context.Background(), "legacy-owner", false)
	if err != nil || len(organizations) != 1 || organizations[0].ID != organizationID {
		t.Fatalf("migrated organizations = %+v, err = %v", organizations, err)
	}
	if _, err := store.db.Exec(`INSERT INTO projects (id, organization_id, name, slug, description, owner_id, created_at)
		VALUES ('invalid-project', NULL, 'Invalid Project', 'invalid-project', '', 'legacy-owner', 101)`); err == nil {
		t.Fatal("legacy schema accepted a new organization-less project")
	}
}

func TestProjectTeamAccessAndAssignmentCleanup(t *testing.T) {
	store := testStore(t)
	ctx := context.Background()
	owner, _ := store.BootstrapAdmin(ctx, "Owner", "owner@example.com", "hash")
	member, _ := store.CreateUser(ctx, "Team Member", "member@example.com", "hash", core.RoleUser)
	organization, _ := store.CreateOrganization(ctx, "Engineering")
	otherOrganization, _ := store.CreateOrganization(ctx, "Operations")
	if err := store.AddOrganizationMember(ctx, organization.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.AddOrganizationMember(ctx, organization.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	team, _ := store.CreateTeam(ctx, organization.ID, "Platform")
	otherTeam, _ := store.CreateTeam(ctx, otherOrganization.ID, "Outside")
	if err := store.AddTeamMember(ctx, team.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	project, err := store.CreateProject(ctx, owner.ID, organization.ID, true, "Control Plane", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetProjectTeam(ctx, project.ID, "missing", core.ProjectViewer); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing team error = %v", err)
	}
	if err := store.SetProjectTeam(ctx, project.ID, otherTeam.ID, core.ProjectViewer); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("cross-organization team error = %v", err)
	}
	if err := store.SetProjectTeam(ctx, project.ID, team.ID, core.ProjectViewer); err != nil {
		t.Fatal(err)
	}
	if err := store.SetProjectTeam(ctx, project.ID, team.ID, core.ProjectEditor); err != nil {
		t.Fatal(err)
	}
	grants, err := store.ListProjectTeams(ctx, project.ID)
	if err != nil || len(grants) != 1 || grants[0].Team.ID != team.ID || grants[0].ProjectRole != core.ProjectEditor {
		t.Fatalf("team grants = %+v, err = %v", grants, err)
	}
	visible, err := store.ProjectForUser(ctx, project.ID, member.ID, false)
	if err != nil || visible.CurrentRole != core.ProjectEditor {
		t.Fatalf("team project = %+v, err = %v", visible, err)
	}
	projects, err := store.ListProjects(ctx, member.ID, false)
	if err != nil || len(projects) != 1 || projects[0].CurrentRole != core.ProjectEditor {
		t.Fatalf("team projects = %+v, err = %v", projects, err)
	}
	projects, err = store.ListOrganizationProjects(ctx, organization.ID, member.ID, false)
	if err != nil || len(projects) != 1 {
		t.Fatalf("organization team projects = %+v, err = %v", projects, err)
	}
	members, err := store.ListProjectMembers(ctx, project.ID)
	if err != nil || len(members) != 2 {
		t.Fatalf("effective project members = %+v, err = %v", members, err)
	}
	direct, err := store.ListDirectProjectMembers(ctx, project.ID)
	if err != nil || len(direct) != 1 || direct[0].User.ID != owner.ID {
		t.Fatalf("direct project members = %+v, err = %v", direct, err)
	}
	item, err := store.CreateWorkItem(ctx, project.ID, owner.ID, "Team-owned work", "", core.WorkItemReady, core.WorkItemHigh, member.ID)
	if err != nil || item.AssigneeID != member.ID {
		t.Fatalf("team assignment = %+v, err = %v", item, err)
	}
	if err := store.SetProjectMember(ctx, project.ID, member.ID, core.ProjectViewer); err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveProjectTeam(ctx, project.ID, team.ID); err != nil {
		t.Fatal(err)
	}
	visible, err = store.ProjectForUser(ctx, project.ID, member.ID, false)
	if err != nil || visible.CurrentRole != core.ProjectViewer {
		t.Fatalf("direct fallback project = %+v, err = %v", visible, err)
	}
	items, _ := store.ListWorkItems(ctx, project.ID)
	if items[0].AssigneeID != member.ID {
		t.Fatalf("assignment cleared despite direct fallback: %+v", items[0])
	}
	if err := store.SetProjectTeam(ctx, project.ID, team.ID, core.ProjectEditor); err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveProjectMember(ctx, project.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	visible, err = store.ProjectForUser(ctx, project.ID, member.ID, false)
	if err != nil || visible.CurrentRole != core.ProjectEditor {
		t.Fatalf("team fallback project = %+v, err = %v", visible, err)
	}
	if err := store.RemoveProjectTeam(ctx, project.ID, team.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ProjectForUser(ctx, project.ID, member.ID, false); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("team access survived grant removal: %v", err)
	}
	items, _ = store.ListWorkItems(ctx, project.ID)
	if items[0].AssigneeID != "" {
		t.Fatalf("assignment survived final access removal: %+v", items[0])
	}
	if err := store.RemoveProjectTeam(ctx, project.ID, team.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing team grant error = %v", err)
	}
	if err := store.SetProjectTeam(ctx, project.ID, team.ID, core.ProjectEditor); err != nil {
		t.Fatal(err)
	}
	item, err = store.UpdateWorkItem(ctx, project.ID, item.ID, owner.ID, item.Title, item.Description, item.Status, item.Priority, member.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.RemoveTeamMember(ctx, team.ID, member.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ProjectForUser(ctx, project.ID, member.ID, false); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("team access survived membership removal: %v", err)
	}
	items, _ = store.ListWorkItems(ctx, project.ID)
	if items[0].AssigneeID != "" {
		t.Fatalf("assignment survived team membership removal: %+v", items[0])
	}
}

func testStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return store
}
