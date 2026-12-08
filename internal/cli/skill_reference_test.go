package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The published agent skill indexes every command and option, so agents never
// need to guess at a flag. A new command or flag must be added to its index.
func TestSkillReferenceIndexesEveryCommandAndOption(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "skills", "s2d-project-management", "references", "commands.md"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	for key, spec := range commandCatalog {
		if spec.output == "" {
			continue // A command group; its subcommands have their own rows.
		}
		row := ""
		for _, line := range lines {
			if strings.HasPrefix(line, "| `s2d "+key+"`") || strings.HasPrefix(line, "| `s2d "+key+" ") {
				row = line
				break
			}
		}
		if row == "" {
			t.Errorf("the skill command index has no row for s2d %s", key)
			continue
		}
		for _, option := range spec.options {
			if !strings.Contains(row, "`--"+option.name) {
				t.Errorf("the skill command index row for s2d %s omits --%s", key, option.name)
			}
		}
	}
}
