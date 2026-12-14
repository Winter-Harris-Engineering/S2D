package server

import (
	"fmt"
	"net/http"
)

// Text limits count bytes of UTF-8, as len does, not characters: an accented
// letter takes 2 bytes, many symbols 3, and an emoji 4. The messages say bytes
// so that they match what is counted. docs/api.md lists every limit.
const (
	titleLimit       = 200   // issue titles
	issueTextLimit   = 10000 // issue descriptions and acceptance notes
	commentLimit     = 5000  // comments
	descriptionLimit = 2000  // project and milestone descriptions
	nameLimit        = 100   // names, milestone titles, and display names
	searchLimit      = 200   // the q search parameter
	clientNameLimit  = 100   // the client name a CLI sends when it logs in
)

// tooLong writes a 400 naming the field and its limit in bytes, and reports
// whether it did, when text is longer than limit.
func tooLong(w http.ResponseWriter, field, text string, limit int) bool {
	if len(text) <= limit {
		return false
	}
	writeProblem(w, http.StatusBadRequest, fmt.Sprintf("%s must not exceed %d bytes", field, limit))
	return true
}
