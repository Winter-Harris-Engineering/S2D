package server

import (
	"net/url"
	"strconv"

	"s2d/internal/core"
)

// issueURL is the web app's page for an issue. It starts with the server's
// public URL rather than the request's host, so links stay right behind a
// reverse proxy.
func (s *Server) issueURL(projectID string, number int64) string {
	return s.publicURL + "/projects/" + url.PathEscape(projectID) + "/issues/" + strconv.FormatInt(number, 10)
}

func (s *Server) linkIssue(projectID string, item core.WorkItem) core.WorkItem {
	item.URL = s.issueURL(projectID, item.Number)
	return item
}

func (s *Server) linkIssues(projectID string, items []core.WorkItem) []core.WorkItem {
	for index := range items {
		items[index] = s.linkIssue(projectID, items[index])
	}
	return items
}

// linkComment points at the comment's anchor on its issue's page; opening it
// scrolls to the comment and focuses it.
func (s *Server) linkComment(projectID string, comment core.WorkItemComment) core.WorkItemComment {
	comment.URL = s.issueURL(projectID, comment.IssueNumber) + "#comment-" + comment.ID
	return comment
}
