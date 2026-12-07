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
