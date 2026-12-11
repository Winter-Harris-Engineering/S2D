package core

import "time"

type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

func (r Role) Valid() bool { return r == RoleAdmin || r == RoleUser }

type User struct {
	ID          string    `json:"id"`
	Email       string    `json:"email"`
	DisplayName string    `json:"displayName"`
	Role        Role      `json:"role"`
	Disabled    bool      `json:"disabled"`
	CreatedAt   time.Time `json:"createdAt"`
}

type Session struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Current   bool      `json:"current"`
	ExpiresAt time.Time `json:"expiresAt"`
	CreatedAt time.Time `json:"createdAt"`
}

type Organization struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Slug      string    `json:"slug"`
	CreatedAt time.Time `json:"createdAt"`
}

type Team struct {
	ID             string    `json:"id"`
	OrganizationID string    `json:"organizationId"`
	Name           string    `json:"name"`
	Slug           string    `json:"slug"`
	CreatedAt      time.Time `json:"createdAt"`
}

type OrganizationMembership struct {
	User   User   `json:"user"`
	Direct bool   `json:"direct"`
	Teams  []Team `json:"teams"`
}

type ProjectRole string

const (
	ProjectOwner  ProjectRole = "owner"
	ProjectEditor ProjectRole = "editor"
	ProjectViewer ProjectRole = "viewer"
)

func (r ProjectRole) ValidGrant() bool { return r == ProjectEditor || r == ProjectViewer }

type Project struct {
	ID             string      `json:"id"`
	OrganizationID string      `json:"organizationId"`
	Name           string      `json:"name"`
	Slug           string      `json:"slug"`
	Description    string      `json:"description"`
	OwnerID        string      `json:"ownerId"`
	CurrentRole    ProjectRole `json:"currentRole,omitempty"`
	CreatedAt      time.Time   `json:"createdAt"`
}

type ProjectMember struct {
	User        User        `json:"user"`
	ProjectRole ProjectRole `json:"role"`
	CreatedAt   time.Time   `json:"createdAt"`
}

type ProjectTeamAccess struct {
	Team        Team        `json:"team"`
	ProjectRole ProjectRole `json:"role"`
	CreatedAt   time.Time   `json:"createdAt"`
}

type WorkItemStatus string

const (
	WorkItemBacklog    WorkItemStatus = "backlog"
	WorkItemReady      WorkItemStatus = "ready"
	WorkItemInProgress WorkItemStatus = "in_progress"
	WorkItemDone       WorkItemStatus = "done"
)

func (status WorkItemStatus) Valid() bool {
	return status == WorkItemBacklog || status == WorkItemReady || status == WorkItemInProgress || status == WorkItemDone
}

type WorkItemPriority string

const (
	WorkItemLow    WorkItemPriority = "low"
	WorkItemMedium WorkItemPriority = "medium"
	WorkItemHigh   WorkItemPriority = "high"
	WorkItemUrgent WorkItemPriority = "urgent"
)

func (priority WorkItemPriority) Valid() bool {
	return priority == WorkItemLow || priority == WorkItemMedium || priority == WorkItemHigh || priority == WorkItemUrgent
}

type WorkItem struct {
	ID              string           `json:"id"`
	ProjectID       string           `json:"projectId"`
	Number          int64            `json:"number"`
	Title           string           `json:"title"`
	Description     string           `json:"description"`
	AcceptanceNotes string           `json:"acceptanceNotes"`
	Status          WorkItemStatus   `json:"status"`
	Priority        WorkItemPriority `json:"priority"`
	AssigneeID      string           `json:"assigneeId,omitempty"`
	Assignee        *IssueAssignee   `json:"assignee,omitempty"`
	MilestoneID     string           `json:"milestoneId,omitempty"`
	Milestone       *IssueMilestone  `json:"milestone,omitempty"`
	DueAt           *time.Time       `json:"dueAt,omitempty"`
	Labels          []ProjectLabel   `json:"labels"`
	CreatorID       string           `json:"creatorId"`
	CreatedAt       time.Time        `json:"createdAt"`
	UpdatedAt       time.Time        `json:"updatedAt"`
	// Version starts at 1 and rises by one with every change to the issue's
	// fields or labels. A conditional update names the version it read.
	Version int64 `json:"version"`
	// URL opens the issue in the web app. The server fills it in from its
	// public URL when it responds.
	URL string `json:"url,omitempty"`
}

type WorkItemActivity struct {
	ID         string    `json:"id"`
	WorkItemID string    `json:"workItemId"`
	Actor      User      `json:"actor"`
	Action     string    `json:"action"`
	Detail     string    `json:"detail"`
	CreatedAt  time.Time `json:"createdAt"`
}
