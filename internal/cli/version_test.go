package cli

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"s2d/internal/core"
)

func TestVersionCommand(t *testing.T) {
	runner := New()
	output := &bytes.Buffer{}
	runner.Out = output
	for _, command := range []string{"version", "--version", "-V"} {
		output.Reset()
		if err := runner.Run(context.Background(), []string{command}); err != nil {
			t.Fatal(err)
		}
		if output.String() != fmt.Sprintf("s2d v%s\n", core.Version) {
			t.Fatalf("version output = %q", output.String())
		}
	}
	if err := runner.Run(context.Background(), []string{"version", "extra"}); err == nil || !strings.Contains(err.Error(), "usage") {
		t.Fatalf("invalid version args: %v", err)
	}
}
