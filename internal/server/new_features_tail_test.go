package server

import (
	"context"
	"net/http"
	"testing"

	"s2d/internal/core"
)

type organizationLookupFailureBackend struct{ featureErrorBackend }

func (organizationLookupFailureBackend) OrganizationForUser(context.Context, string, string, bool) (core.Organization, error) {
	return core.Organization{}, featureFailure
}

func TestFinalOperationAndCursorErrors(t *testing.T) {
	server := &Server{store: organizationLookupFailureBackend{}, logger: discardLogger()}
	recorder := callDirect(server.deleteOrganization, http.MethodDelete, "", map[string]string{"organizationID": "o"})
	if recorder.Code < 400 {
		t.Fatalf("delete organization lookup = %d, body = %s", recorder.Code, recorder.Body.String())
	}
	if _, err := decodeCursor("!"); err == nil {
		t.Fatal("malformed base64 cursor accepted")
	}
}
