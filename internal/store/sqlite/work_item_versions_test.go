package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"s2d/internal/core"
)

type versionFixture struct {
	store              *Store
	owner, member      core.User
	project            core.Project
	label, otherLabel  core.ProjectLabel
	milestone, release core.ProjectMilestone
}

func newVersionFixture(t *testing.T) versionFixture {
	t.Helper()
	ctx := context.Background()
	store := testStore(t)
	owner, err := store.BootstrapAdmin(ctx, "Owner", "owner@example.com", "hash")
	if err != nil {
		t.Fatal(err)
	}
	member, _ := store.CreateUser(ctx, "Member Person", "member@example.com", "hash", core.RoleUser)
	organization, _ := store.CreateOrganization(ctx, "Engineering")
	for _, user := range []core.User{owner, member} {
		if err := store.AddOrganizationMember(ctx, organization.ID, user.ID); err != nil {
			t.Fatal(err)
		}
	}
	project, err := store.CreateProject(ctx, owner.ID, organization.ID, false, "Delivery", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetProjectMember(ctx, project.ID, member.ID, core.ProjectEditor); err != nil {
		t.Fatal(err)
	}
	label, _ := store.CreateProjectLabel(ctx, project.ID, "Backend", "#3366cc")
	otherLabel, _ := store.CreateProjectLabel(ctx, project.ID, "Docs", "#7950f2")
	milestone, _ := store.CreateProjectMilestone(ctx, project.ID, "Beta", "", nil)
	release, _ := store.CreateProjectMilestone(ctx, project.ID, "Release", "", nil)
	return versionFixture{store, owner, member, project, label, otherLabel, milestone, release}
}

func (fixture versionFixture) create(t *testing.T) core.WorkItem {
	t.Helper()
	due := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	item, err := fixture.store.CreateWorkItemDetailed(context.Background(), fixture.project.ID, fixture.owner.ID, core.WorkItemChanges{
		Title: "Ship it", Description: "Original description", AcceptanceNotes: "Tests pass", Status: core.WorkItemReady,
		Priority: core.WorkItemHigh, AssigneeID: fixture.member.ID, MilestoneID: fixture.milestone.ID, DueAt: &due, LabelIDs: []string{fixture.label.ID}})
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func (fixture versionFixture) patch(t *testing.T, itemID string, patch core.WorkItemPatch) core.WorkItem {
	t.Helper()
	item, err := fixture.store.UpdateWorkItemDetailed(context.Background(), fixture.project.ID, itemID, fixture.owner.ID, patch)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func (fixture versionFixture) read(t *testing.T, itemID string) core.WorkItem {
	t.Helper()
	item, err := detailedWorkItemByID(context.Background(), fixture.store.db, fixture.project.ID, itemID)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

func activityCount(t *testing.T, fixture versionFixture, itemID string) int {
	t.Helper()
	activity, err := fixture.store.ListWorkItemActivity(context.Background(), fixture.project.ID, itemID)
	if err != nil {
		t.Fatal(err)
	}
	return len(activity)
}

func TestIssueResponsesNameMilestoneAndAssignee(t *testing.T) {
	fixture := newVersionFixture(t)
	item := fixture.create(t)
	if item.Version != 1 {
		t.Fatalf("a new issue has version %d, want 1", item.Version)
	}
	if item.Milestone == nil || *item.Milestone != (core.IssueMilestone{ID: fixture.milestone.ID, Title: "Beta"}) {
		t.Fatalf("milestone summary = %+v", item.Milestone)
	}
	if item.Assignee == nil || *item.Assignee != (core.IssueAssignee{ID: fixture.member.ID, DisplayName: "Member Person", Email: "member@example.com"}) {
		t.Fatalf("assignee summary = %+v", item.Assignee)
	}
	ctx := context.Background()
	if _, err := fixture.store.UpdateProjectMilestone(ctx, fixture.project.ID, fixture.milestone.ID, "Beta", "", nil, true); err != nil {
		t.Fatal(err)
	}
	listed, err := fixture.store.ListWorkItemsDetailed(ctx, fixture.project.ID)
	if err != nil || len(listed) != 1 || !listed[0].Milestone.Closed {
		t.Fatalf("listed = %+v, err = %v", listed, err)
	}
	byNumber, err := fixture.store.WorkItemByNumber(ctx, fixture.project.ID, item.Number)
	if err != nil || byNumber.Milestone.Title != "Beta" || byNumber.Assignee.Email != "member@example.com" {
		t.Fatalf("by number = %+v, err = %v", byNumber, err)
	}
	empty := ""
	cleared := fixture.patch(t, item.ID, core.WorkItemPatch{MilestoneID: &empty, AssigneeID: &empty})
	if cleared.Milestone != nil || cleared.Assignee != nil || cleared.MilestoneID != "" || cleared.AssigneeID != "" {
		t.Fatalf("cleared summaries = %+v", cleared)
	}
}

func TestIssuePatchesChangeOnlyTheFieldsTheySet(t *testing.T) {
	fixture := newVersionFixture(t)
	item := fixture.create(t)
	done := core.WorkItemDone
	updated := fixture.patch(t, item.ID, core.WorkItemPatch{Status: &done})
	if updated.Status != core.WorkItemDone || updated.Version != 2 {
		t.Fatalf("status patch = %+v", updated)
	}
	if updated.Title != item.Title || updated.Description != item.Description || updated.AcceptanceNotes != item.AcceptanceNotes ||
		updated.Priority != item.Priority || updated.AssigneeID != item.AssigneeID || updated.MilestoneID != item.MilestoneID ||
		!sameTime(updated.DueAt, item.DueAt) || labelSignature(updated.Labels) != labelSignature(item.Labels) {
		t.Fatalf("a status-only patch changed other fields:\nbefore %+v\nafter  %+v", item, updated)
	}

	// A patch that matches the stored issue changes nothing, not even the version.
	if same := fixture.patch(t, item.ID, core.WorkItemPatch{Status: &done}); same.Version != 2 || !same.UpdatedAt.Equal(updated.UpdatedAt) {
		t.Fatalf("an unchanged patch = %+v", same)
	}
	if same := fixture.patch(t, item.ID, core.WorkItemPatch{}); same.Version != 2 {
		t.Fatalf("an empty patch = %+v", same)
	}
	if count := activityCount(t, fixture, item.ID); count != 2 {
		t.Fatalf("activity entries = %d, want creation and one update", count)
	}

	// Each field can change alone, and each change raises the version by one.
	title, description, notes, priority := "Ship it safely", "  New description  ", "", core.WorkItemUrgent
	labels := []string{fixture.otherLabel.ID, fixture.label.ID, fixture.otherLabel.ID}
	due := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	for index, patch := range []core.WorkItemPatch{
		{Title: &title}, {Description: &description}, {AcceptanceNotes: &notes}, {Priority: &priority},
		{MilestoneID: &fixture.release.ID}, {LabelIDs: &labels}, {DueAt: &due}, {ClearDueAt: true},
	} {
		next := fixture.patch(t, item.ID, patch)
		if next.Version != int64(3+index) {
			t.Fatalf("patch %d left version %d, want %d", index, next.Version, 3+index)
		}
	}
	final := fixture.read(t, item.ID)
	if final.Title != title || final.Description != "New description" || final.AcceptanceNotes != "" || final.Priority != priority ||
		final.MilestoneID != fixture.release.ID || len(final.Labels) != 2 || final.DueAt != nil || final.AssigneeID != fixture.member.ID {
		t.Fatalf("final issue = %+v", final)
	}
	noLabels := []string{}
	if cleared := fixture.patch(t, item.ID, core.WorkItemPatch{LabelIDs: &noLabels}); len(cleared.Labels) != 0 || cleared.Version != final.Version+1 {
		t.Fatalf("label clear = %+v", cleared)
	}
}

func TestIssuePatchesValidateOnlyTheReferencesTheySet(t *testing.T) {
	fixture := newVersionFixture(t)
	item := fixture.create(t)
	ctx := context.Background()
	outsider, _ := fixture.store.CreateUser(ctx, "Outsider", "outsider@example.com", "hash", core.RoleUser)
	missing := "missing"
	for name, patch := range map[string]core.WorkItemPatch{
		"assignee":  {AssigneeID: &outsider.ID},
		"milestone": {MilestoneID: &missing},
		"label":     {LabelIDs: &[]string{missing}},
	} {
		_, err := fixture.store.UpdateWorkItemDetailed(ctx, fixture.project.ID, item.ID, fixture.owner.ID, patch)
		if name == "assignee" && !errors.Is(err, core.ErrInvalidAssignee) || name != "assignee" && !errors.Is(err, core.ErrConflict) {
			t.Fatalf("%s error = %v", name, err)
		}
	}
	// An assignment that is no longer valid does not block an unrelated change.
	if _, err := fixture.store.db.Exec(`UPDATE work_items SET assignee_id = ? WHERE id = ?`, outsider.ID, item.ID); err != nil {
		t.Fatal(err)
	}
	title := "Unrelated change"
	if updated := fixture.patch(t, item.ID, core.WorkItemPatch{Title: &title}); updated.AssigneeID != outsider.ID || updated.Title != title {
		t.Fatalf("unrelated change = %+v", updated)
	}
}

func TestConditionalIssueUpdates(t *testing.T) {
	fixture := newVersionFixture(t)
	item := fixture.create(t)
	ctx := context.Background()
	title := "Read at version 1"
	updated := fixture.patch(t, item.ID, core.WorkItemPatch{Title: &title, IfVersion: 1})
	if updated.Version != 2 {
		t.Fatalf("conditional update = %+v", updated)
	}
	stale := "Stale rewrite"
	current, err := fixture.store.UpdateWorkItemDetailed(ctx, fixture.project.ID, item.ID, fixture.owner.ID, core.WorkItemPatch{Title: &stale, IfVersion: 1})
	if !errors.Is(err, core.ErrVersionConflict) || current.Version != 2 || current.Title != title || current.ID != item.ID {
		t.Fatalf("stale update = %+v, err = %v", current, err)
	}
	if fixture.read(t, item.ID).Title != title || activityCount(t, fixture, item.ID) != 2 {
		t.Fatal("a stale conditional update changed the issue or wrote activity")
	}
	if _, err := fixture.store.UpdateWorkItemDetailed(ctx, fixture.project.ID, "missing", fixture.owner.ID, core.WorkItemPatch{IfVersion: 1}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("missing conditional update = %v", err)
	}
}

func TestConcurrentIssueUpdates(t *testing.T) {
	fixture := newVersionFixture(t)
	item := fixture.create(t)
	ctx := context.Background()

	// Writers that all read version 1: exactly one succeeds.
	const writers = 8
	var wait sync.WaitGroup
	results := make(chan error, writers)
	for writer := range writers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			description := "Rewritten by writer " + string(rune('A'+writer))
			_, err := fixture.store.UpdateWorkItemDetailed(ctx, fixture.project.ID, item.ID, fixture.owner.ID, core.WorkItemPatch{Description: &description, IfVersion: 1})
			results <- err
		}()
	}
	wait.Wait()
	close(results)
	succeeded, conflicted := 0, 0
	for err := range results {
		switch {
		case err == nil:
			succeeded++
		case errors.Is(err, core.ErrVersionConflict):
			conflicted++
		default:
			t.Fatal(err)
		}
	}
	if succeeded != 1 || conflicted != writers-1 || fixture.read(t, item.ID).Version != 2 {
		t.Fatalf("succeeded = %d, conflicted = %d", succeeded, conflicted)
	}

	// Unconditional writers that each change a different field all keep their change.
	before := fixture.read(t, item.ID)
	title, notes, status, priority := "Concurrent title", "Concurrent notes", core.WorkItemInProgress, core.WorkItemLow
	labels, empty := []string{fixture.otherLabel.ID}, ""
	patches := []core.WorkItemPatch{{Title: &title}, {AcceptanceNotes: &notes}, {Status: &status}, {Priority: &priority}, {LabelIDs: &labels}, {AssigneeID: &empty}}
	for _, patch := range patches {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if _, err := fixture.store.UpdateWorkItemDetailed(ctx, fixture.project.ID, item.ID, fixture.member.ID, patch); err != nil {
				t.Error(err)
			}
		}()
	}
	wait.Wait()
	after := fixture.read(t, item.ID)
	if after.Title != title || after.AcceptanceNotes != notes || after.Status != status || after.Priority != priority ||
		labelSignature(after.Labels) != fixture.otherLabel.ID || after.AssigneeID != "" || after.Description != before.Description ||
		after.Version != before.Version+int64(len(patches)) {
		t.Fatalf("concurrent field updates lost a change: %+v", after)
	}
}

func TestIndirectIssueChangesRaiseTheVersion(t *testing.T) {
	fixture := newVersionFixture(t)
	item := fixture.create(t)
	untouched, err := fixture.store.CreateWorkItemDetailed(context.Background(), fixture.project.ID, fixture.owner.ID, core.WorkItemChanges{Title: "Untouched", Status: core.WorkItemBacklog, Priority: core.WorkItemLow})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := fixture.store.DeleteProjectLabel(ctx, fixture.project.ID, fixture.label.ID); err != nil {
		t.Fatal(err)
	}
	if got := fixture.read(t, item.ID); got.Version != 2 || len(got.Labels) != 0 {
		t.Fatalf("after label deletion = %+v", got)
	}
	if err := fixture.store.DeleteProjectMilestone(ctx, fixture.project.ID, fixture.milestone.ID); err != nil {
		t.Fatal(err)
	}
	if got := fixture.read(t, item.ID); got.Version != 3 || got.MilestoneID != "" {
		t.Fatalf("after milestone deletion = %+v", got)
	}
	if err := fixture.store.RemoveProjectMember(ctx, fixture.project.ID, fixture.member.ID); err != nil {
		t.Fatal(err)
	}
	if got := fixture.read(t, item.ID); got.Version != 4 || got.AssigneeID != "" {
		t.Fatalf("after the assignee lost access = %+v", got)
	}
	if got := fixture.read(t, untouched.ID); got.Version != 1 {
		t.Fatalf("an unrelated issue changed version: %+v", got)
	}
}

func TestMigration13GivesExistingIssuesVersionOne(t *testing.T) {
	path := filepath.Join(t.TempDir(), "s2d.db")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	fixture := versionFixture{store: store}
	ctx := context.Background()
	owner, _ := store.BootstrapAdmin(ctx, "Owner", "owner@example.com", "hash")
	organization, _ := store.CreateOrganization(ctx, "Engineering")
	project, _ := store.CreateProject(ctx, owner.ID, organization.ID, true, "Delivery", "")
	label, _ := store.CreateProjectLabel(ctx, project.ID, "Backend", "#3366cc")
	milestone, _ := store.CreateProjectMilestone(ctx, project.ID, "Beta", "", nil)
	fixture.project, fixture.owner = project, owner
	var ids []string
	for _, title := range []string{"First", "Second"} {
		item, err := store.CreateWorkItemDetailed(ctx, project.ID, owner.ID, core.WorkItemChanges{Title: title, Status: core.WorkItemReady, Priority: core.WorkItemMedium, MilestoneID: milestone.ID, LabelIDs: []string{label.ID}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, item.ID)
	}
	// Return the database to schema 12, as a 0.1.2 installation left it.
	if _, err := store.db.Exec(`DROP TRIGGER project_label_deleted_issue_versions; DROP TRIGGER project_milestone_deleted_issue_versions;
		ALTER TABLE work_items DROP COLUMN version; DELETE FROM schema_migrations WHERE version = 13`); err != nil {
		t.Fatal(err)
	}
	tables := []string{"work_items", "work_item_labels", "work_item_activity", "project_labels", "project_milestones"}
	before := snapshotSQLiteTables(t, store.db, tables)
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	fixture.store = upgraded
	assertSSOCount(t, upgraded, "SELECT MAX(version) FROM schema_migrations", 13)
	after := snapshotSQLiteTables(t, upgraded.db, tables)
	for index, row := range before["work_items"] {
		if got := after["work_items"][index]; len(got) != len(row)+1 || got[len(row)] != int64(1) || !strings.EqualFold(got[0].(string), row[0].(string)) {
			t.Fatalf("migrated issue = %#v, want %#v and version 1", got, row)
		}
	}
	for _, table := range tables[1:] {
		if len(after[table]) != len(before[table]) {
			t.Fatalf("migration 13 changed %s", table)
		}
	}
	// The migrated schema counts changes, including indirect ones.
	title := "First, revised"
	if item := fixture.patch(t, ids[0], core.WorkItemPatch{Title: &title, IfVersion: 1}); item.Version != 2 {
		t.Fatalf("first update after migration = %+v", item)
	}
	if err := upgraded.DeleteProjectLabel(ctx, project.ID, label.ID); err != nil {
		t.Fatal(err)
	}
	if err := upgraded.DeleteProjectMilestone(ctx, project.ID, milestone.ID); err != nil {
		t.Fatal(err)
	}
	if first, second := fixture.read(t, ids[0]), fixture.read(t, ids[1]); first.Version != 4 || second.Version != 3 {
		t.Fatalf("versions after deleting a label and a milestone = %d and %d", first.Version, second.Version)
	}
	if err := upgraded.Verify(ctx); err != nil {
		t.Fatal(err)
	}
}
