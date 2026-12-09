package cli

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Limits match what the server accepts for each field, in bytes.
const (
	issueTextLimit   = 10000   // issue descriptions and acceptance notes
	descriptionLimit = 2000    // project and milestone descriptions
	commentLimit     = 5000    // issue comments
	apiBodyLimit     = 1 << 20 // the server's request body limit
)

// textSource pairs a file flag with the inline flag it stands in for.
type textSource struct {
	inline, file string
	limit        int
	// clearable fields are cleared with an empty inline value, never an empty file.
	clearable bool
}

// readTextFiles reads each file flag that was given and sets its inline flag to
// the text, so commands treat both alike. Every check runs before any request.
func (runner *Runner) readTextFiles(flags *commandFlags, sources ...textSource) error {
	stdin := ""
	for _, source := range sources {
		if !flagWasSet(flags.FlagSet, source.file) {
			continue
		}
		if flagWasSet(flags.FlagSet, source.inline) {
			return fmt.Errorf("--%s and --%s cannot be used together", source.inline, source.file)
		}
		if *flags.String(source.file) == "-" {
			if stdin != "" {
				return fmt.Errorf("--%s and --%s both read standard input; only one flag can use -", stdin, source.file)
			}
			stdin = source.file
		}
	}
	for _, source := range sources {
		if !flagWasSet(flags.FlagSet, source.file) {
			continue
		}
		text, err := runner.readText(source, *flags.String(source.file))
		if err != nil {
			return err
		}
		_ = flags.Set(source.inline, text)
	}
	return nil
}

// readText reads UTF-8 text from a file, or standard input for -. It removes a
// UTF-8 byte-order mark and converts CRLF line endings to LF, so text from
// Windows editors and Windows PowerShell matches text typed in the web app.
func (runner *Runner) readText(source textSource, path string) (string, error) {
	name := "--" + source.file
	input := runner.In
	if input == nil {
		input = strings.NewReader("")
	}
	if path != "-" {
		file, err := os.Open(path)
		if err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		defer file.Close()
		input = file
	}
	// A byte-order mark and CRLF line endings shrink when normalized, so read
	// enough for a text at the limit with every line ending in CRLF.
	bound := 2*source.limit + 3
	data, err := io.ReadAll(io.LimitReader(input, int64(bound)+1))
	if err != nil {
		return "", fmt.Errorf("%s: %w", name, err)
	}
	switch {
	case len(data) > bound:
		return "", fmt.Errorf("%s is more than %s bytes; the limit is %s", name, groupDigits(bound), groupDigits(source.limit))
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}) || bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		return "", fmt.Errorf("%s is UTF-16 text; save it as UTF-8, such as with Out-File -Encoding utf8 in Windows PowerShell", name)
	case bytes.IndexByte(data, 0) >= 0:
		return "", fmt.Errorf("%s contains a NUL byte; save it as UTF-8 text", name)
	case !utf8.Valid(data):
		return "", fmt.Errorf("%s is not UTF-8 text; save it as UTF-8", name)
	}
	text := strings.ReplaceAll(strings.TrimPrefix(string(data), "\uFEFF"), "\r\n", "\n")
	if strings.TrimSpace(text) == "" {
		if source.clearable {
			return "", fmt.Errorf("%s is empty; to clear the field, pass --%s \"\" instead", name, source.inline)
		}
		return "", fmt.Errorf("%s is empty", name)
	}
	if len(text) > source.limit {
		return "", fmt.Errorf("%s is %s bytes; the limit is %s", name, groupDigits(len(text)), groupDigits(source.limit))
	}
	return text, nil
}

// groupDigits writes 10412 as 10,412.
func groupDigits(value int) string {
	digits := strconv.Itoa(value)
	for index := len(digits) - 3; index > 0; index -= 3 {
		digits = digits[:index] + "," + digits[index:]
	}
	return digits
}
