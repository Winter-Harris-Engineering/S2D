package cli

import (
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"
)

func (runner *Runner) usage() error {
	var b strings.Builder
	b.WriteString("s2d CLI\n\nUsage: s2d <command> [options]\n\nCommands:\n")
	for _, key := range sortedCommands("") {
		fmt.Fprintf(&b, "  %-16s %s\n", key, commandCatalog[key].summary)
	}
	b.WriteString("\nHelp: s2d <command> --help or s2d help <command>\nHuman output is the default. Every action accepts --json; api commands always emit JSON.\nJSON stdout contains one result; failures exit 1 and write JSON to stderr.\nIn JSON login mode, authorization progress is JSON Lines on stderr.\nOptions may follow positional arguments; use -- to end option parsing.\nBoolean options default to false; use =true or =false for explicit values. Help never reads configuration or contacts a server.\n\nConfiguration: S2D_CONFIG overrides the per-user s2d/config.json path.\nProject commands need --project <name-or-slug-or-id> or an optional selection from s2d projects use. No default is chosen automatically. Use projects current to inspect it or projects clear to remove it.\n\nExamples:\n  s2d server s2d.example.com\n  s2d login\n  s2d issues list --project s2d --json\n")
	_, err := fmt.Fprint(runner.Out, b.String())
	return err
}

func sortedCommands(parent string) []string {
	var keys []string
	for key := range commandCatalog {
		prefix, _, nested := strings.Cut(key, " ")
		if parent == "" && !nested || parent != "" && nested && prefix == parent {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

// showHelp never reads CLI configuration or contacts the server.
func (runner *Runner) showHelp(args []string) error {
	if len(args) == 0 {
		return runner.usage()
	}
	key := strings.Join(args, " ")
	if key == "--version" || key == "-V" {
		key = "version"
	}
	spec, ok := commandCatalog[key]
	if !ok {
		return fmt.Errorf("unknown command %q; run s2d help", key)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Usage: s2d %s\n\n%s\n", spec.usage, spec.summary)
	if spec.output == "" {
		b.WriteString("\nCommands:\n")
		for _, child := range sortedCommands(key) {
			fmt.Fprintf(&b, "  %-24s %s\n", child, commandCatalog[child].summary)
		}
		fmt.Fprintf(&b, "\nRun s2d %s <command> --help for flags and examples.\n", key)
	} else {
		b.WriteString("\nOptions:\n")
		writeOptions(&b, newCommandFlags(key))
		fmt.Fprintf(&b, "\nJSON output:\n  %s\n", spec.output)
	}
	if spec.notes != "" {
		fmt.Fprintf(&b, "\n%s\n", spec.notes)
	}
	if len(spec.examples) > 0 {
		b.WriteString("\nExamples:\n")
		for _, example := range spec.examples {
			fmt.Fprintf(&b, "  %s\n", example)
		}
	}
	_, err := fmt.Fprint(runner.Out, b.String())
	return err
}

// optionIndent indents each option's description under its name.
const optionIndent = "        "

// writeOptions lists the flags a command accepts, in the order the flag
// package sorts them, with two dashes as everywhere else, the kind of value
// each takes, and any default. The flag package's own listing uses one dash.
func writeOptions(w io.Writer, flags *commandFlags) {
	flags.VisitAll(func(option *flag.Flag) {
		kind, description := flag.UnquoteUsage(option)
		if kind == "string" && option.DefValue != "" {
			description += fmt.Sprintf(" (default %q)", option.DefValue)
		}
		fmt.Fprintf(w, "  %s\n%s%s\n", strings.TrimSpace("--"+option.Name+" "+kind), optionIndent, description)
	})
	fmt.Fprintf(w, "  -h, --help\n%sShow this help without logging in or contacting a server\n", optionIndent)
}
