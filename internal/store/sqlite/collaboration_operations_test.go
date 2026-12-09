package sqlite

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"s2d/internal/core"
)

func TestCollaborationAndOperationalLifecycle(t *testing.T) {
	ctx := context.Background()
	store := testStore(t)
	admin, err := store.BootstrapAdmin(ctx, "Administrator", "admin@example.com", "hash")
	if err != nil {
		t.Fatal(err)
	}
	owner, _ := store.CreateUser(ctx, "Original Owner", "owner@example.com", "hash", core.RoleUser)
	newOwner, _ := store.CreateUser(ctx, "New Owner", "new@example.com", "hash", core.RoleUser)
	outsider, _ := store.CreateUser(ctx, "Outsider", "out@example.com", "hash", core.RoleUser)
	organization, _ := store.CreateOrganization(ctx, "Engineering")
	for _, user := range []core.User{owner, newOwner} {
		if err := store.AddOrganizationMember(ctx, organization.ID, user.ID); err != nil {
			t.Fatal(err)
		}
	}
	team, _ := store.CreateTeam(ctx, organization.ID, "Platform")
	if err := store.AddTeamMember(ctx, team.ID, owner.ID); err != nil {
		t.Fatal(err)
	}
	project, err := store.CreateProject(ctx, owner.ID, organization.ID, false, "Delivery", "Plan releases")
	if err != nil {
		t.Fatal(err)
	}

	label, err := store.CreateProjectLabel(ctx, project.ID, " Feature ", "#3366CC")
	if err != nil || label.Name != "Feature" || label.Color != "#3366cc" {
		t.Fatalf("label = %+v, err = %v", label, err)
	}
	if _, err := store.CreateProjectLabel(ctx, project.ID, "Feature", "#000000"); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("duplicate label error = %v", err)
	}
	labels, err := store.ListProjectLabels(ctx, project.ID)
	if err != nil || len(labels) != 1 {
		t.Fatalf("labels = %+v, err = %v", labels, err)
	}
	due := time.Date(2026, 10, 1, 12, 0, 0, 0, time.UTC)
	milestone, err := store.CreateProjectMilestone(ctx, project.ID, " Version One ", " First release ", &due)
	if err != nil || milestone.Title != "Version One" || milestone.DueAt == nil {
		t.Fatalf("milestone = %+v, err = %v", milestone, err)
	}
	milestone, err = store.UpdateProjectMilestone(ctx, project.ID, milestone.ID, "Version 1", "Release", nil, true)
	if err != nil || !milestone.Closed || milestone.DueAt != nil {
		t.Fatalf("updated milestone = %+v, err = %v", milestone, err)
	}
	if _, err := store.UpdateProjectMilestone(ctx, project.ID, "missing", "Version", "", nil, false); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing milestone error = %v", err)
	}
	milestones, err := store.ListProjectMilestones(ctx, project.ID)
	if err != nil || len(milestones) != 1 {
		t.Fatalf("milestones = %+v, err = %v", milestones, err)
	}

	changes := core.WorkItemChanges{Title: " Ship collaboration ", Description: " Detailed issue ", AcceptanceNotes: " All workflows pass ", Status: core.WorkItemReady, Priority: core.WorkItemHigh, AssigneeID: owner.ID, MilestoneID: milestone.ID, DueAt: &due, LabelIDs: []string{label.ID, label.ID, ""}}
	item, err := store.CreateWorkItemDetailed(ctx, project.ID, owner.ID, changes)
	if err != nil || item.Number != 1 || len(item.Labels) != 1 || item.MilestoneID != milestone.ID || item.DueAt == nil {
		t.Fatalf("detailed item = %+v, err = %v", item, err)
	}
	invalid := changes
	invalid.MilestoneID = "missing"
	if _, err := store.CreateWorkItemDetailed(ctx, project.ID, owner.ID, invalid); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("invalid milestone error = %v", err)
	}
	invalid = changes
	invalid.MilestoneID = ""
	invalid.LabelIDs = []string{"missing"}
	if _, err := store.CreateWorkItemDetailed(ctx, project.ID, owner.ID, invalid); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("invalid label error = %v", err)
	}
	items, err := store.ListWorkItemsDetailed(ctx, project.ID)
	if err != nil || len(items) != 1 || len(items[0].Labels) != 1 {
		t.Fatalf("detailed items = %+v, err = %v", items, err)
	}
	changes.Title = "Ship collaboration safely"
	changes.AcceptanceNotes = "Reviewed"
	changes.Status = core.WorkItemInProgress
	changes.Priority = core.WorkItemUrgent
	changes.AssigneeID = ""
	changes.MilestoneID = ""
	changes.DueAt = nil
	changes.LabelIDs = nil
	item, err = store.UpdateWorkItemDetailed(ctx, project.ID, item.ID, newOwner.ID, fullPatch(changes))
	if err != nil || item.DueAt != nil || len(item.Labels) != 0 || item.MilestoneID != "" {
		t.Fatalf("updated detailed item = %+v, err = %v", item, err)
	}
	if _, err := store.UpdateWorkItemDetailed(ctx, project.ID, "missing", owner.ID, fullPatch(changes)); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing detailed item error = %v", err)
	}
	if _, err := store.UpdateWorkItemDetailed(ctx, project.ID, item.ID, owner.ID, fullPatch(changes)); err != nil {
		t.Fatal(err)
	}
	activity, _ := store.ListWorkItemActivity(ctx, project.ID, item.ID)
	if len(activity) != 2 || !strings.Contains(activity[0].Detail+activity[1].Detail, "acceptance notes") {
		t.Fatalf("activity = %+v", activity)
	}

	comment, err := store.CreateWorkItemComment(ctx, project.ID, item.ID, owner.ID, " Verified end to end ")
	if err != nil || comment.Body != "Verified end to end" || comment.Author.ID != owner.ID {
		t.Fatalf("comment = %+v, err = %v", comment, err)
	}
	comments, err := store.ListWorkItemComments(ctx, project.ID, item.ID)
	if err != nil || len(comments) != 1 {
		t.Fatalf("comments = %+v, err = %v", comments, err)
	}
	if err := store.DeleteWorkItemComment(ctx, project.ID, item.ID, comment.ID, outsider.ID, false); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("non-author delete error = %v", err)
	}
	if err := store.DeleteWorkItemComment(ctx, project.ID, item.ID, comment.ID, admin.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ListWorkItemComments(ctx, project.ID, "missing"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing comments error = %v", err)
	}
	if _, err := store.CreateWorkItemComment(ctx, project.ID, "missing", owner.ID, "body"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing item comment error = %v", err)
	}

	if err := store.RecordAudit(ctx, "", "system.started", "system", "", "s2d", "Started"); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordAudit(ctx, admin.ID, "project.updated", "project", project.ID, project.Name, "Updated"); err != nil {
		t.Fatal(err)
	}
	events, err := store.ListAudit(ctx)
	actors := 0
	for _, event := range events {
		if event.Actor != nil {
			actors++
		}
	}
	if err != nil || len(events) != 2 || actors != 1 {
		t.Fatalf("audit events = %+v, err = %v", events, err)
	}

	if err := store.CreateSession(ctx, "owner-session", owner.ID, "browser", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.ResetUserPassword(ctx, owner.ID, "new-hash"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SessionUser(ctx, "owner-session"); !errors.Is(err, core.ErrUnauthorized) {
		t.Fatalf("reset session error = %v", err)
	}
	if err := store.ResetUserPassword(ctx, "missing", "hash"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing reset error = %v", err)
	}

	if err := store.TransferProjectOwner(ctx, "missing", newOwner.ID); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing project transfer error = %v", err)
	}
	if err := store.TransferProjectOwner(ctx, project.ID, owner.ID); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("same owner transfer error = %v", err)
	}
	if err := store.TransferProjectOwner(ctx, project.ID, outsider.ID); !errors.Is(err, core.ErrForbidden) {
		t.Fatalf("outsider transfer error = %v", err)
	}
	if err := store.TransferProjectOwner(ctx, project.ID, newOwner.ID); err != nil {
		t.Fatal(err)
	}
	transferred, err := store.ProjectForUser(ctx, project.ID, newOwner.ID, false)
	if err != nil || transferred.OwnerID != newOwner.ID || transferred.CurrentRole != core.ProjectOwner {
		t.Fatalf("transferred project = %+v, err = %v", transferred, err)
	}
	if err := store.DeleteOrganization(ctx, organization.ID); !errors.Is(err, core.ErrResourceNotEmpty) {
		t.Fatalf("non-empty org error = %v", err)
	}
	if err := store.DeleteTeam(ctx, team.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteTeam(ctx, "missing"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing team error = %v", err)
	}
	if err := store.DeleteProject(ctx, project.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteProject(ctx, "missing"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing project error = %v", err)
	}
	if err := store.DeleteOrganization(ctx, organization.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteOrganization(ctx, "missing"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing organization error = %v", err)
	}
	if err := store.Ready(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestBackupAndRestoreLifecycle(t *testing.T) {
	ctx := context.Background()
	directory := t.TempDir()
	databasePath := filepath.Join(directory, "source.db")
	store, err := Open(databasePath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.BootstrapAdmin(ctx, "Administrator", "admin@example.com", "hash"); err != nil {
		t.Fatal(err)
	}
	backupPath := filepath.Join(directory, "backups", "s2d.db")
	if err := store.Backup(ctx, backupPath); err != nil {
		t.Fatal(err)
	}
	if err := store.Backup(ctx, backupPath); err == nil {
		t.Fatal("existing backup was overwritten")
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	restoredPath := filepath.Join(directory, "restored", "s2d.db")
	if err := Restore(backupPath, restoredPath); err != nil {
		t.Fatal(err)
	}
	restored, err := Open(restoredPath)
	if err != nil {
		t.Fatal(err)
	}
	required, err := restored.SetupRequired(ctx)
	if err != nil || required {
		t.Fatalf("restored setup required = %v, err = %v", required, err)
	}
	_ = restored.Close()
	if err := Restore(backupPath, restoredPath); err == nil {
		t.Fatal("existing restore destination was overwritten")
	}
	if err := Restore(filepath.Join(directory, "missing.db"), filepath.Join(directory, "missing-restored.db")); err == nil {
		t.Fatal("missing restore source was accepted")
	}
	invalidSource := filepath.Join(directory, "invalid.db")
	if err := os.WriteFile(invalidSource, []byte("not sqlite"), 0o600); err != nil {
		t.Fatal(err)
	}
	invalidDestination := filepath.Join(directory, "invalid-restored.db")
	if err := Restore(invalidSource, invalidDestination); err == nil {
		t.Fatal("invalid database restore was accepted")
	}
	if _, err := os.Stat(invalidDestination); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("invalid restored file was not removed: %v", err)
	}
}
