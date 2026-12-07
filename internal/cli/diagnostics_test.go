package cli

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestCLIDebugDiagnosticsPreserveOutputAndFilterInput(t *testing.T) {
	t.Setenv("S2D_CLI_DEBUG", "1")
	const id = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	var diagnostic, output bytes.Buffer
	fixture := testRunner(t, roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/ok":
			reply := response(200, `{"ready":true}`)
			reply.Header = http.Header{"X-Request-Id": []string{id}}
			return reply, nil
		case "/bad-header":
			reply := response(200, `{}`)
			reply.Header = http.Header{"X-Request-Id": []string{"header-secret"}}
			return reply, nil
		default:
			return nil, errors.New("transport-secret")
		}
	}))
	fixture.Err, fixture.Out = &diagnostic, &output
	ctx := context.Background()
	if err := fixture.Run(ctx, []string{"version", "--json"}); err != nil || !strings.HasPrefix(output.String(), `{"version":`) {
		t.Fatalf("version output %q, err=%v", output.String(), err)
	}
	_ = fixture.Run(ctx, []string{"help"})
	_ = fixture.Run(ctx, []string{"unknown-secret"})
	config := Config{Server: "https://server.test", Token: "token-secret"}
	for _, path := range []string{"/ok?value=query-secret", "/bad-header", "/network-secret"} {
		_, _ = fixture.requestStatus(ctx, config, "GET", path, nil, nil)
	}
	got := diagnostic.String()
	if strings.Contains(got, "secret") || !strings.Contains(got, `"request_id":"`+id+`"`) ||
		!strings.Contains(got, `"msg":"connection failed"`) || !strings.Contains(got, `"command":"version"`) {
		t.Fatalf("unexpected diagnostics: %s", got)
	}
	fixture.Err = nil
	if fixture.debugLogger() != nil {
		t.Fatal("logger created without a diagnostic writer")
	}
}
