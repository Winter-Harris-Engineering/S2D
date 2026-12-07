package core

import (
	"strings"
	"unicode"
)

// Slugify creates the stable, human-readable identifier used for named
// resources. Slugs are derived data: callers provide names, never slugs.
func Slugify(value string) string {
	var result strings.Builder
	separator := false
	for _, character := range strings.TrimSpace(value) {
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			if separator && result.Len() > 0 {
				result.WriteByte('-')
			}
			result.WriteRune(unicode.ToLower(character))
			separator = false
			continue
		}
		separator = result.Len() > 0
	}
	return result.String()
}
