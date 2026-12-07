package cli

import (
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"
)

type commandFlags struct {
	*flag.FlagSet
	strings  map[string]*string
	bools    map[string]*bool
	integers map[string]*int64
}

func newCommandFlags(name string) *commandFlags {
	f := &commandFlags{FlagSet: flag.NewFlagSet(name, flag.ContinueOnError), strings: map[string]*string{}, bools: map[string]*bool{}, integers: map[string]*int64{}}
	// The entry point renders one error; flag package usage must not mix prose
	// into JSON stderr. Full help is available independently of authentication.
	f.SetOutput(io.Discard)
	spec := commandCatalog[name]
	for _, o := range append(append([]commandOption{}, spec.options...), jsonOption) {
		switch o.kind {
		case "bool":
			f.bools[o.name] = f.FlagSet.Bool(o.name, false, o.description)
		case "int":
			f.integers[o.name] = f.FlagSet.Int64(o.name, 0, o.description)
		default:
			f.strings[o.name] = f.FlagSet.String(o.name, o.initial, o.description)
		}
	}
	return f
}
func (f *commandFlags) String(name string) *string { return f.strings[name] }
func (f *commandFlags) Bool(name string) *bool     { return f.bools[name] }
func (f *commandFlags) Int64(name string) *int64   { return f.integers[name] }

// Interspersed options work for positional commands (server and api). Values
// belong to their flag even when they look like --help or --json. -- ends flags.
func (f *commandFlags) Parse(args []string) error {
	var options, positional []string
	for i := 0; i < len(args); i++ {
		value := args[i]
		if value == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(value, "-") || value == "-" {
			positional = append(positional, value)
			continue
		}
		options = append(options, value)
		name, _, equals := strings.Cut(strings.TrimLeft(value, "-"), "=")
		entry := f.Lookup(name)
		if entry != nil && !equals && f.bools[name] == nil {
			if i+1 == len(args) {
				return fmt.Errorf("flag needs an argument: -%s; run s2d %s --help", name, f.Name())
			}
			i++
			options = append(options, args[i])
		}
	}
	// A separator keeps positional text beginning with '-' literal.
	if err := f.FlagSet.Parse(append(append(options, "--"), positional...)); err != nil {
		return fmt.Errorf("%w; run s2d %s --help", err, f.Name())
	}
	return nil
}

func commandPath(args []string) (string, int) {
	if len(args) == 0 {
		return "", 0
	}
	key := args[0]
	if key == "--version" || key == "-V" {
		key = "version"
	}
	if spec, ok := commandCatalog[key]; ok && spec.output == "" && len(args) > 1 && !strings.HasPrefix(args[1], "-") {
		subcommand := args[1]
		if key == "api" {
			subcommand = strings.ToLower(subcommand)
		}
		return key + " " + subcommand, 2
	}
	return key, 1
}

// Inspect common switches without confusing field values with options. Parsing
// still rejects malformed/unknown flags before any command performs a write.
func commandModes(key string, args []string) (help, json bool) {
	spec := commandCatalog[key]
	options := append(append([]commandOption{}, spec.options...), jsonOption)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			break
		}
		if arg == "--help" || arg == "-h" {
			help = true
			continue
		}
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		name, value, equals := strings.Cut(strings.TrimLeft(arg, "-"), "=")
		if name == "json" {
			json = true
			if equals {
				parsed, err := strconv.ParseBool(value)
				if err == nil {
					json = parsed
				}
			}
			continue
		}
		for _, o := range options {
			if name == o.name && o.kind != "bool" && !equals {
				i++
				break
			}
		}
	}
	return
}

func flagWasSet(flags *flag.FlagSet, name string) bool {
	found := false
	flags.Visit(func(value *flag.Flag) {
		if value.Name == name {
			found = true
		}
	})
	return found
}
