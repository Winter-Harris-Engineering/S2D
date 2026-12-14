package server

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

type pageMetadata struct {
	Limit      int    `json:"limit"`
	Total      int    `json:"total"`
	NextCursor string `json:"nextCursor,omitempty"`
}

func writePage[T any](w http.ResponseWriter, r *http.Request, key string, values []T, searchable func(T) string) bool {
	// Measure the search as sent: lowercasing can lengthen some letters.
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if tooLong(w, "q", query, searchLimit) {
		return false
	}
	query = strings.ToLower(query)
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			writeProblem(w, http.StatusBadRequest, "limit must be between 1 and 100")
			return false
		}
		limit = parsed
	}
	offset, err := decodeCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "cursor is invalid")
		return false
	}
	filtered := make([]T, 0, len(values))
	for _, value := range values {
		if query == "" || strings.Contains(strings.ToLower(searchable(value)), query) {
			filtered = append(filtered, value)
		}
	}
	if offset > len(filtered) {
		writeProblem(w, http.StatusBadRequest, "cursor is invalid")
		return false
	}
	end := min(offset+limit, len(filtered))
	page := pageMetadata{Limit: limit, Total: len(filtered)}
	if end < len(filtered) {
		page.NextCursor = encodeCursor(end)
	}
	writeJSON(w, http.StatusOK, map[string]any{key: nonNil(filtered[offset:end]), "page": page})
	return true
}

func encodeCursor(offset int) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.Itoa(offset)))
}

func decodeCursor(value string) (int, error) {
	if value == "" {
		return 0, nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return 0, err
	}
	offset, err := strconv.Atoi(string(decoded))
	if err != nil || offset < 0 || fmt.Sprintf("%d", offset) != string(decoded) {
		return 0, fmt.Errorf("invalid cursor")
	}
	return offset, nil
}
