package appserver

// This opt-in integration test crosses the real Snaplink JWT boundary and
// reads the two owner-scoped client-instance projections that a client must
// join before using an instance filter.  The projections are mounted only on
// this test mux; no production authority or enrollment path is enabled.

import (
	"encoding/json"
	"forgeos/forge-core/internal/authn"
	placementclient "forgeos/forge-core/internal/deviceplacement/client"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"
)

func TestSnaplinkAuthenticatedClientInstanceSessionResourceConvergenceE2EWhenConfigured(t *testing.T) {
	if os.Getenv("FORGE_CLIENT_INSTANCE_SESSION_RESOURCE_CONVERGENCE_E2E") != "1" {
		t.Skip("set FORGE_CLIENT_INSTANCE_SESSION_RESOURCE_CONVERGENCE_E2E=1 for paired client-instance E2E")
	}

	issuer, ssoClient, token, authenticator := newSnaplinkConvergenceIdentity(t)
	owner := placementowner.Owner{
		Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant,
	}
	sessionSource, resourceSource := newPairedConvergenceSources(t, owner)
	testRoutes := http.NewServeMux()
	testRoutes.Handle(clientInstanceSessionViewCandidatePath,
		newClientInstanceSessionViewCandidateRoutes(&clientInstanceSessionViewCandidateConfig{
			Enabled: true, Source: sessionSource,
		}))
	testRoutes.Handle(clientInstanceResourceViewCandidatePath,
		newClientInstanceResourceViewCandidateRoutes(&clientInstanceResourceViewCandidateConfig{
			Enabled: true, Source: resourceSource,
		}))
	server := httptest.NewServer(authenticator.Handler(testRoutes))
	t.Cleanup(server.Close)
	gotSession := readSnaplinkClientInstanceSessionView(t, server.Client(), server.URL, token)
	gotResource := readSnaplinkClientInstanceResourceView(t, server.Client(), server.URL, token)
	assertSessionResourceConvergence(t, owner, gotSession, gotResource, sessionSource, resourceSource)
	assertSessionResourceScopeBoundary(t, ssoClient, issuer, server, sessionSource, resourceSource)
	assertSessionResourceProductionClosed(t, authenticator, token)
}

func newSnaplinkConvergenceIdentity(t *testing.T) (string, *http.Client, string, *authn.Authenticator) {
	t.Helper()
	issuer, ssoClient, _, token, closeSnaplink := startSnaplinkForgeTestIssuer(t)
	t.Cleanup(closeSnaplink)
	authenticator, err := authn.New(authn.Config{
		Issuer: issuer, Audience: snaplinkForgeTestAudience,
		JWKSURL:          issuer + "/.well-known/jwks.json",
		ExpectedTenantID: snaplinkForgeTestTenant, ExpectedSubjectID: snaplinkForgeTestUser,
		JWKSHTTPClient: ssoClient, JWKSRefreshInterval: 24 * time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(authenticator.Close)
	return issuer, ssoClient, token, authenticator
}

func newPairedConvergenceSources(t *testing.T, owner placementowner.Owner) (*fixtureClientInstanceSessionViewSource, *fixtureClientInstanceResourceViewSource) {
	t.Helper()
	instances := pairedConvergenceInstances()
	sessionView, err := placementclient.ObserveClientInstanceSessionView(
		placementclient.ClientInstanceSessionViewRequest{Owner: owner, Instances: instances},
	)
	if err != nil {
		t.Fatalf("observe paired session view: %v", err)
	}
	resourceView := fixtureClientInstanceResourceView(owner)
	resourceView.Instances = append([]placementclient.ClientInstanceSessionViewInstance(nil), sessionView.Instances...)
	if err := resourceView.Validate(); err != nil {
		t.Fatalf("validate paired resource view: %v", err)
	}
	return &fixtureClientInstanceSessionViewSource{value: sessionView}, &fixtureClientInstanceResourceViewSource{value: resourceView}
}

func pairedConvergenceInstances() []placementclient.ClientInstanceSessionViewInstance {
	return []placementclient.ClientInstanceSessionViewInstance{
		{InstanceID: "client-cli", ClientKind: placementclient.ClientKindCLI, SessionIDs: []string{"conversation-a", "conversation-b"}, ObservedAtMS: 200_500, Status: "active"},
		{InstanceID: "client-tui", ClientKind: placementclient.ClientKindTUI, SessionIDs: []string{"conversation-b"}, ObservedAtMS: 200_500, Status: "active"},
		{InstanceID: "client-web", ClientKind: placementclient.ClientKindWeb, SessionIDs: []string{"conversation-a"}, ObservedAtMS: 200_500, Status: "idle"},
		{InstanceID: "client-app", ClientKind: placementclient.ClientKindApp, SessionIDs: []string{"conversation-a"}, ObservedAtMS: 200_500, Status: "active"},
		{InstanceID: "client-mobile", ClientKind: placementclient.ClientKindMobile, SessionIDs: []string{"conversation-b"}, ObservedAtMS: 200_500, Status: "idle"},
	}
}

func assertSessionResourceConvergence(t *testing.T, owner placementowner.Owner, gotSession placementclient.ClientInstanceSessionViewObservation, gotResource placementclient.ClientInstanceResourceViewObservation, sessionSource *fixtureClientInstanceSessionViewSource, resourceSource *fixtureClientInstanceResourceViewSource) {
	t.Helper()
	if gotSession.Owner != owner || gotResource.Owner != owner ||
		sessionSource.calls != 1 || resourceSource.calls != 1 ||
		sessionSource.owner.Issuer != owner.Issuer || sessionSource.owner.Subject != owner.Subject || sessionSource.owner.TenantID != owner.TenantID ||
		resourceSource.owner.Issuer != owner.Issuer || resourceSource.owner.Subject != owner.Subject || resourceSource.owner.TenantID != owner.TenantID ||
		len(gotSession.Instances) != 5 || len(gotResource.Instances) != 5 ||
		gotSession.Authority != (placementclient.ClientInstanceSessionViewAuthority{}) ||
		gotResource.Authority != (placementclient.ClientInstanceResourceViewAuthority{}) {
		t.Fatalf("paired owner/source/authority projection session=%#v resource=%#v session_source=%#v resource_source=%#v", gotSession, gotResource, sessionSource, resourceSource)
	}
	wantInstanceIDs := []string{"client-app", "client-cli", "client-mobile", "client-tui", "client-web"}
	for index, wantID := range wantInstanceIDs {
		if gotSession.Instances[index].InstanceID != wantID || gotResource.Instances[index].InstanceID != wantID {
			t.Fatalf("paired instance order drifted at index %d: session=%#v resource=%#v", index, gotSession.Instances, gotResource.Instances)
		}
	}
	if string(marshalConvergenceJSON(t, gotSession.Instances)) != string(marshalConvergenceJSON(t, gotResource.Instances)) {
		t.Fatalf("paired instance rows drifted: session=%#v resource=%#v", gotSession.Instances, gotResource.Instances)
	}
	if len(gotResource.Devices) != 1 || gotResource.Devices[0].DeviceID != "device-a" ||
		gotResource.Devices[0].RunnerInstanceID != "runner-a" || !gotResource.ReadOnly {
		t.Fatalf("paired resource devices=%#v", gotResource.Devices)
	}

}

func assertSessionResourceScopeBoundary(t *testing.T, ssoClient *http.Client, issuer string, server *httptest.Server, sessionSource *fixtureClientInstanceSessionViewSource, resourceSource *fixtureClientInstanceResourceViewSource) {
	t.Helper()
	client := server.Client()
	// Conversation read access is intentionally insufficient for the resource
	// projection.  The same owner may still read the session metadata, while
	// the device observation route must fail at its separate device scope gate.
	underScopedToken := snaplinkForgeLoginWithPolicy(
		t, ssoClient, issuer, "forge-console",
		[]string{"openid", "profile", "forge:conversations:read"},
		[]string{snaplinkForgeTestAudience},
	)
	underScopedSession := snaplinkConversationRequest(t, client, server.URL, underScopedToken,
		http.MethodGet, clientInstanceSessionViewCandidatePath, "", "")
	if underScopedSession.StatusCode != http.StatusOK {
		t.Fatalf("under-scoped session view status=%d body=%q", underScopedSession.StatusCode, readConversationClientBody(t, underScopedSession))
	}
	_ = underScopedSession.Body.Close()
	underScopedResource := snaplinkConversationRequest(t, client, server.URL, underScopedToken,
		http.MethodGet, clientInstanceResourceViewCandidatePath, "", "")
	if underScopedResource.StatusCode != http.StatusForbidden {
		t.Fatalf("under-scoped resource view status=%d body=%q, want 403", underScopedResource.StatusCode, readConversationClientBody(t, underScopedResource))
	}
	_ = underScopedResource.Body.Close()
	if sessionSource.calls != 2 || resourceSource.calls != 1 {
		t.Fatalf("under-scoped projection source calls session=%d resource=%d; resource source must not run", sessionSource.calls, resourceSource.calls)
	}

}

func assertSessionResourceProductionClosed(t *testing.T, authenticator *authn.Authenticator, token string) {
	t.Helper()
	// The ordinary production constructor remains closed even for the
	// full-scope token.  The pair above is mounted only on the test mux.
	production := httptest.NewServer(authenticator.Handler(newAuthenticatedSessionRoutes(nil, nil)))
	t.Cleanup(production.Close)
	for _, path := range []string{clientInstanceSessionViewCandidatePath, clientInstanceResourceViewCandidatePath} {
		response := snaplinkConversationRequest(t, production.Client(), production.URL, token,
			http.MethodGet, path, "", "")
		body := readConversationClientBody(t, response)
		if response.StatusCode != http.StatusNotFound || body != string(notFoundBody) {
			t.Fatalf("default production client-instance path=%s status=%d body=%q, want closed 404", path, response.StatusCode, body)
		}
	}
}

func marshalConvergenceJSON(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}
