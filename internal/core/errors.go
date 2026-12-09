package core

import "errors"

var (
	ErrNotFound                = errors.New("not found")
	ErrConflict                = errors.New("conflict")
	ErrUnauthorized            = errors.New("unauthorized")
	ErrForbidden               = errors.New("forbidden")
	ErrInvalidAssignee         = errors.New("assignee must be an active project member")
	ErrSetupCompleted          = errors.New("initial setup has already been completed")
	ErrOwnerMembershipRequired = errors.New("project owners must remain organization members")
	ErrResourceNotEmpty        = errors.New("resource is not empty")
	ErrDeleteSelf              = errors.New("you cannot delete the account you are signed in with")
	ErrLastActiveAdmin         = errors.New("at least one active administrator is required")
	ErrUserOwnsProjects        = errors.New("transfer this user's projects to another owner before deleting the account")
	// ErrVersionConflict reports a conditional update of an issue that changed
	// after the client read it. Nothing is written.
	ErrVersionConflict = errors.New("the issue changed after it was read")
)
