package appserver

// This opt-in test crosses the real Snaplink JWT boundary, the explicitly
// mounted client-instance/session-view candidate, Rust CLI/TUI readers, and
// the Flutter API reader. The candidate is mounted only on a test mux;
// production route wiring remains closed and is asserted as 404.

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/authn"
	placementclient "forgeos/forge-core/internal/deviceplacement/client"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSnaplinkAuthenticatedClientInstanceSessionViewE2EWhenConfigured(t *testing.T) {
	if os.Getenv("FORGE_CLIENT_INSTANCE_SESSION_E2E") != "1" {
		t.Skip("set FORGE_CLIENT_INSTANCE_SESSION_E2E=1 for client-instance/session-view E2E")
	}

	issuer, token, authenticator := newSnaplinkObservationE2EAuthenticator(t)

	owner := placementowner.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant}
	server := newClientInstanceSessionViewE2EServer(t, authenticator.Handler, owner)

	body := readClientInstanceSessionViewE2E(t, server, token)

	inputPath := filepath.Join(t.TempDir(), "client-instance-session-view.json")
	if err := os.WriteFile(inputPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if executable := os.Getenv("FORGE_RUNTIME_BIN"); executable != "" {
		runForgeRuntimeClientInstanceSessionViewCLI(t, executable, inputPath)
		runForgeRuntimeClientInstanceSessionViewTUI(t, executable, server.URL, token, inputPath)
		runForgeRuntimeClientInstanceSessionViewRemoteCLI(t, executable, server.URL, token)
		runForgeRuntimeClientInstanceSessionViewRemoteTUI(t, executable, server.URL, token)
	}
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		runForgeConsoleClientInstanceSessionViewE2EWithToken(t, server.URL, token, issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant)
	}

	production := authenticator.Handler(newConversationRoutes(nil))
	request, err := http.NewRequest(http.MethodGet, server.URL+clientInstanceSessionViewCandidatePath, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	productionResponse := httptest.NewRecorder()
	production.ServeHTTP(productionResponse, request)
	if productionResponse.Code != http.StatusNotFound {
		t.Fatalf("production session view route status=%d body=%q", productionResponse.Code, productionResponse.Body.String())
	}
}

func newSnaplinkObservationE2EAuthenticator(t *testing.T) (string, string, *authn.Authenticator) {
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
	return issuer, token, authenticator
}

func newClientInstanceSessionViewE2EServer(
	t *testing.T, authenticate func(http.Handler) http.Handler, owner placementowner.Owner,
) *httptest.Server {
	t.Helper()
	instances := []placementclient.ClientInstanceSessionViewInstance{
		{InstanceID: "client-mobile", ClientKind: placementclient.ClientKindMobile, SessionIDs: []string{"conversation-a"}, ObservedAtMS: 200_500, Status: "offline"},
		{InstanceID: "client-app", ClientKind: placementclient.ClientKindApp, SessionIDs: []string{"conversation-a"}, ObservedAtMS: 200_500, Status: "idle"},
		{InstanceID: "client-web", ClientKind: placementclient.ClientKindWeb, SessionIDs: []string{"conversation-a", "conversation-b"}, ObservedAtMS: 200_500, Status: "active"},
		{InstanceID: "client-tui", ClientKind: placementclient.ClientKindTUI, SessionIDs: []string{"conversation-b"}, ObservedAtMS: 200_500, Status: "active"},
		{InstanceID: "client-cli", ClientKind: placementclient.ClientKindCLI, SessionIDs: []string{"conversation-a", "conversation-b"}, ObservedAtMS: 200_500, Status: "active"},
	}
	view, err := placementclient.ObserveClientInstanceSessionView(placementclient.ClientInstanceSessionViewRequest{
		Owner: owner, Instances: instances,
	})
	if err != nil {
		t.Fatal(err)
	}
	testRoutes := http.NewServeMux()
	testRoutes.Handle(clientInstanceSessionViewCandidatePath,
		newClientInstanceSessionViewCandidateRoutes(&clientInstanceSessionViewCandidateConfig{
			Enabled: true,
			Source:  staticClientInstanceSessionViewSource{value: view},
		}))
	testRoutes.Handle("/", http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/api/v1/conversations" && request.Method == http.MethodGet {
			writer.Header().Set("Content-Type", "application/json")
			_, _ = writer.Write([]byte(`{"conversations":[],"next_after_id":null,"has_more":false}`))
			return
		}
		newConversationRoutes(nil).ServeHTTP(writer, request)
	}))
	server := httptest.NewServer(authenticate(testRoutes))
	t.Cleanup(server.Close)
	return server
}

func readClientInstanceSessionViewE2E(t *testing.T, server *httptest.Server, token string) string {
	t.Helper()
	response := snaplinkConversationRequest(t, server.Client(), server.URL, token,
		http.MethodGet, clientInstanceSessionViewCandidatePath, "", "")
	if response.StatusCode != http.StatusOK {
		t.Fatalf("session view candidate status=%d body=%q", response.StatusCode, readConversationClientBody(t, response))
	}
	body := readConversationClientBody(t, response)
	var expected placementclient.ClientInstanceSessionViewObservation
	if err := json.Unmarshal([]byte(body), &expected); err != nil {
		t.Fatalf("decode session view candidate: %v body=%q", err, body)
	}
	if err := expected.Validate(); err != nil {
		t.Fatalf("validate session view candidate: %v", err)
	}
	if expected.Owner.Subject != snaplinkForgeTestUser || len(expected.Instances) != 5 ||
		expected.Instances[0].InstanceID != "client-app" || expected.Instances[4].InstanceID != "client-web" ||
		expected.Authority != (placementclient.ClientInstanceSessionViewAuthority{}) {
		t.Fatalf("session view candidate=%#v", expected)
	}
	return body
}

func runForgeRuntimeClientInstanceSessionViewCLI(t *testing.T, executable, inputPath string) {
	t.Helper()
	output, stderr, err := runForgeRuntimeCLI(t, executable, "https://127.0.0.1:1", "offline", t.TempDir(),
		"--json", "device", "client-session-view-preview", "--input", inputPath)
	if err != nil {
		t.Fatalf("client-instance/session-view Rust CLI failed: stderr=%q stdout=%q err=%v", stderr, output, err)
	}
	var decoded placementclient.ClientInstanceSessionViewObservation
	if err := json.Unmarshal([]byte(output), &decoded); err != nil {
		t.Fatalf("decode Rust CLI session view: %v stdout=%q", err, output)
	}
	if err := decoded.Validate(); err != nil || len(decoded.Instances) != 5 ||
		decoded.Instances[0].InstanceID != "client-app" || decoded.Instances[4].InstanceID != "client-web" {
		t.Fatalf("Rust CLI session view=%#v err=%v", decoded, err)
	}
}

func runForgeRuntimeClientInstanceSessionViewRemoteCLI(t *testing.T, executable, apiURL, accessToken string) {
	t.Helper()
	output, stderr, err := runForgeRuntimeCLI(t, executable, apiURL, accessToken, t.TempDir(),
		"--json", "remote", "client-instances", "session-view")
	if err != nil {
		t.Fatalf("authenticated client-instance/session-view Rust CLI failed: stderr=%q stdout=%q err=%v", stderr, output, err)
	}
	var decoded placementclient.ClientInstanceSessionViewObservation
	if err := json.Unmarshal([]byte(output), &decoded); err != nil {
		t.Fatalf("decode authenticated Rust CLI session view: %v stdout=%q", err, output)
	}
	if err := decoded.Validate(); err != nil || len(decoded.Instances) != 5 ||
		!strings.HasPrefix(decoded.Instances[0].InstanceID, "client-app") ||
		!strings.HasPrefix(decoded.Instances[4].InstanceID, "client-web") {
		t.Fatalf("authenticated Rust CLI session view=%#v err=%v", decoded, err)
	}
}

func runForgeRuntimeClientInstanceSessionViewTUI(t *testing.T, executable, apiURL, accessToken, inputPath string) {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Fatalf("client-instance/session-view TUI E2E requires script: %v", err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, ptyScript,
		"-q", "-e", "-f", "/dev/null", "--", executable, "remote", "tui")
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(apiURL, accessToken, home)
	command.Stdin = strings.NewReader("client-session-view-preview --input " + inputPath + "\nquit\n")
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("client-instance/session-view Rust TUI failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("client-instance/session-view Rust TUI output exceeded the size limit")
	}
	output := stdoutBuffer.String()
	for _, want := range []string{
		"offline client-instance/session-view [forge.client-instance-session-view/v1]",
		"instance client-app:", "instance client-cli:", "instance client-mobile:",
		"instance client-tui:", "instance client-web:",
		"authority: owner_authenticated=false",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("client-instance/session-view TUI output omitted %q: %q", want, output)
		}
	}
}

func runForgeRuntimeClientInstanceSessionViewRemoteTUI(t *testing.T, executable, apiURL, accessToken string) {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Fatalf("authenticated client-instance/session-view TUI E2E requires script: %v", err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, ptyScript,
		"-q", "-e", "-f", "/dev/null", "--", executable, "remote", "tui")
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(apiURL, accessToken, home)
	command.Stdin = strings.NewReader("client-instances session-view\nquit\n")
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("authenticated client-instance/session-view Rust TUI failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("authenticated client-instance/session-view Rust TUI output exceeded the size limit")
	}
	output := stdoutBuffer.String()
	for _, want := range []string{
		"remote client-instance/session-view [forge.client-instance-session-view/v1]",
		"instance client-app:", "instance client-cli:", "instance client-mobile:",
		"instance client-tui:", "instance client-web:",
		"authority: owner_authenticated=false",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("authenticated client-instance/session-view TUI output omitted %q: %q", want, output)
		}
	}
}

func runForgeConsoleClientInstanceSessionViewE2EWithToken(
	t *testing.T, apiURL, token, issuer, subject, tenant string,
) {
	t.Helper()
	consoleRoot, flutterExecutable := clientInstanceProjectionConsole(t, "Flutter is required for the client-instance/session-view E2E: %v")
	input := struct {
		APIURL      string `json:"api_url"`
		AccessToken string `json:"access_token"`
		Issuer      string `json:"issuer"`
		Subject     string `json:"subject"`
		Tenant      string `json:"tenant_id"`
	}{APIURL: apiURL, AccessToken: token, Issuer: issuer, Subject: subject, Tenant: tenant}
	inputJSON, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("encode Flutter session view input: %v", err)
	}
	inputPath, flutterHome := writeClientInstanceProjectionConsoleInput(t,
		"client-instance-session-view-e2e-input.json", inputJSON,
		"write private Flutter session view input: %v")
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, flutterExecutable,
		"test", "--no-pub", "test/forge_client_instance_session_view_api_e2e_test.dart")
	command.Dir = consoleRoot
	command.Env = append(
		forgeConsoleTestEnvironment(inputPath, flutterHome),
		"FORGE_CLIENT_INSTANCE_SESSION_VIEW_E2E_INPUT="+inputPath,
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("Flutter client-instance/session-view E2E failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("client-instance/session-view Flutter output exceeded the size limit")
	}
}
