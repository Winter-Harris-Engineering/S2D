package core

import (
	"reflect"
	"testing"
	"time"
)

func TestWorkItemPatchApply(t *testing.T) {
	due := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	item := WorkItem{Title: "Title", Description: "Description", AcceptanceNotes: "Notes", Status: WorkItemReady, Priority: WorkItemHigh,
		AssigneeID: "user", MilestoneID: "milestone", DueAt: &due, Labels: []ProjectLabel{{ID: "a"}, {ID: "b"}}}
	unchanged := WorkItemChanges{Title: "Title", Description: "Description", AcceptanceNotes: "Notes", Status: WorkItemReady, Priority: WorkItemHigh,
		AssigneeID: "user", MilestoneID: "milestone", DueAt: &due, LabelIDs: []string{"a", "b"}}
	if got := (WorkItemPatch{IfVersion: 3}).Apply(item); !reflect.DeepEqual(got, unchanged) {
		t.Fatalf("empty patch = %+v", got)
	}

	title, empty, status, priority := "New", "", WorkItemDone, WorkItemLow
	later := due.Add(24 * time.Hour)
	labels := []string{}
	got := WorkItemPatch{Title: &title, Description: &empty, AcceptanceNotes: &empty, Status: &status, Priority: &priority,
		AssigneeID: &empty, MilestoneID: &empty, DueAt: &later, LabelIDs: &labels}.Apply(item)
	want := WorkItemChanges{Title: "New", Status: WorkItemDone, Priority: WorkItemLow, DueAt: &later, LabelIDs: []string{}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("full patch = %+v, want %+v", got, want)
	}
	if got := (WorkItemPatch{ClearDueAt: true}).Apply(item); got.DueAt != nil || got.Title != "Title" {
		t.Fatalf("clearing the due date = %+v", got)
	}
	if item.Title != "Title" || len(item.Labels) != 2 {
		t.Fatal("Apply changed the issue it read")
	}
}
