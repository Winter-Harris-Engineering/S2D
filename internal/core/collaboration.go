package core

import "time"

type WorkItemChanges struct {
	Title           string
	Description     string
	AcceptanceNotes string
	Status          WorkItemStatus
	Priority        WorkItemPriority
	AssigneeID      string
	MilestoneID     string
	DueAt           *time.Time
	LabelIDs        []string
}

// WorkItemPatch changes only the fields it sets; nil fields keep their current
// values. An empty string clears an optional text or reference, ClearDueAt
// removes the due date, and an empty LabelIDs removes every label.
type WorkItemPatch struct {
	Title           *string
	Description     *string
	AcceptanceNotes *string
	Status          *WorkItemStatus
	Priority        *WorkItemPriority
	AssigneeID      *string
	MilestoneID     *string
	DueAt           *time.Time
	ClearDueAt      bool
	LabelIDs        *[]string
	// IfVersion, when positive, applies the patch only if the issue is still
	// at that version.
	IfVersion int64
}

// Apply returns the issue's fields with the patch applied.
func (patch WorkItemPatch) Apply(item WorkItem) WorkItemChanges {
	changes := WorkItemChanges{Title: item.Title, Description: item.Description, AcceptanceNotes: item.AcceptanceNotes,
		Status: item.Status, Priority: item.Priority, AssigneeID: item.AssigneeID, MilestoneID: item.MilestoneID,
		DueAt: item.DueAt, LabelIDs: make([]string, len(item.Labels))}
	for index, label := range item.Labels {
		changes.LabelIDs[index] = label.ID
	}
	setString(&changes.Title, patch.Title)
	setString(&changes.Description, patch.Description)
	setString(&changes.AcceptanceNotes, patch.AcceptanceNotes)
	setString(&changes.AssigneeID, patch.AssigneeID)
	setString(&changes.MilestoneID, patch.MilestoneID)
	if patch.Status != nil {
		changes.Status = *patch.Status
	}
	if patch.Priority != nil {
		changes.Priority = *patch.Priority
	}
	if patch.DueAt != nil || patch.ClearDueAt {
		changes.DueAt = patch.DueAt
	}
	if patch.LabelIDs != nil {
		changes.LabelIDs = *patch.LabelIDs
	}
	return changes
}

func setString(field *string, value *string) {
	if value != nil {
		*field = *value
	}
}

// IssueMilestone names an issue's milestone in issue responses.
type IssueMilestone struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Closed bool   `json:"closed"`
}

// IssueAssignee names an issue's assignee with the user fields that project
// readers already see on comments and activity.
type IssueAssignee struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Email       string `json:"email"`
}

type ProjectLabel struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	CreatedAt time.Time `json:"createdAt"`
}

type ProjectMilestone struct {
	ID          string     `json:"id"`
	ProjectID   string     `json:"projectId"`
	Title       string     `json:"title"`
	Description string     `json:"description"`
	DueAt       *time.Time `json:"dueAt,omitempty"`
	Closed      bool       `json:"closed"`
	OpenCount   int        `json:"openCount"`
	DoneCount   int        `json:"doneCount"`
	CreatedAt   time.Time  `json:"createdAt"`
}

type WorkItemComment struct {
	ID         string    `json:"id"`
	WorkItemID string    `json:"workItemId"`
	Author     User      `json:"author"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"createdAt"`
	// IssueNumber is the commented issue's project-local number, from which
	// the server builds URL.
	IssueNumber int64 `json:"-"`
	// URL opens the issue in the web app and scrolls to this comment.
	URL string `json:"url,omitempty"`
}

type AuditEvent struct {
	ID         string    `json:"id"`
	Actor      *User     `json:"actor,omitempty"`
	Action     string    `json:"action"`
	TargetType string    `json:"targetType"`
	TargetID   string    `json:"targetId"`
	TargetName string    `json:"targetName"`
	Detail     string    `json:"detail"`
	CreatedAt  time.Time `json:"createdAt"`
}
