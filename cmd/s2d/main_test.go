package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
)

type fakeRunner struct{ err error }

func (runner fakeRunner) Run(context.Context, []string) error { return runner.err }

func TestRunAndMain(t *testing.T) {
	originalNew, originalExit, originalArgs := newCLI, exit, os.Args
	t.Cleanup(func() { newCLI, exit, os.Args = originalNew, originalExit, originalArgs })
	var stderr bytes.Buffer
	if code := run(context.Background(), []string{"help"}, &stderr); code != 0 {
		t.Fatalf("real runner code=%d", code)
	}
	newCLI = func() commandRunner { return fakeRunner{} }
	if code := run(context.Background(), []string{"help"}, &stderr); code != 0 {
		t.Fatalf("success code=%d", code)
	}
	newCLI = func() commandRunner { return fakeRunner{err: errors.New("failed")} }
	if code := run(context.Background(), nil, &stderr); code != 1 || !bytes.Contains(stderr.Bytes(), []byte("Error: failed")) {
		t.Fatalf("failure code=%d stderr=%q", code, stderr.String())
	}
	exited := -1
	exit = func(code int) { exited = code }
	os.Args = []string{"s2d", "help"}
	main()
	if exited != 1 {
		t.Fatalf("main exit=%d", exited)
	}
}
