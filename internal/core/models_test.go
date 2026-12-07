package core

import "testing"

func TestDomainEnumValidation(t *testing.T) {
	for _, role := range []Role{RoleAdmin, RoleUser} {
		if !role.Valid() {
			t.Fatalf("expected %q to be valid", role)
		}
	}
	if Role("owner").Valid() {
		t.Fatal("unexpected valid role")
	}
	for _, role := range []ProjectRole{ProjectEditor, ProjectViewer} {
		if !role.ValidGrant() {
			t.Fatalf("expected %q to be grantable", role)
		}
	}
	if ProjectOwner.ValidGrant() {
		t.Fatal("owners must not be grantable")
	}
	for _, status := range []WorkItemStatus{WorkItemBacklog, WorkItemReady, WorkItemInProgress, WorkItemDone} {
		if !status.Valid() {
			t.Fatalf("expected %q to be valid", status)
		}
	}
	if WorkItemStatus("invalid").Valid() {
		t.Fatal("unexpected valid status")
	}
	for _, priority := range []WorkItemPriority{WorkItemLow, WorkItemMedium, WorkItemHigh, WorkItemUrgent} {
		if !priority.Valid() {
			t.Fatalf("expected %q to be valid", priority)
		}
	}
	if WorkItemPriority("invalid").Valid() {
		t.Fatal("unexpected valid priority")
	}
}
