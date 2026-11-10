//go:build linux && !android

package appserver

// This opt-in integration test crosses the real Snaplink JWT boundary with
// the Runtime TUI. The TUI must consume the owner-bound inventory and
// client-instance projections before posting the planning-only Runner
// execution-intent candidate. The candidate mux is test-only; production
// Runner execution remains closed.

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/authn"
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

func TestSnaplinkAuthenticatedClientInstanceRunnerExecutionIntentTUIConvergenceE2EWhenConfigured(t *testing.T) {
	if os.Getenv("FORGE_CLIENT_INSTANCE_RUNNER_EXECUTION_INTENT_TUI_E2E") != "1" {
		t.Skip("set FORGE_CLIENT_INSTANCE_RUNNER_EXECUTION_INTENT_TUI_E2E=1 for Runtime TUI execution-intent convergence E2E")
	}
	configuredExecutable := os.Getenv("FORGE_RUNTIME_BIN")
	if configuredExecutable == "" {
		t.Skip("set FORGE_RUNTIME_BIN for Runtime TUI execution-intent convergence E2E")
	}
	executable, err := exec.LookPath(configuredExecutable)
	if err != nil {
		t.Fatalf("FORGE_RUNTIME_BIN must name a built forge-runtime executable available to the test: %v", err)
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		t.Fatalf("resolve forge-runtime executable path: %v", err)
	}

	issuer, _, token, authenticator := newSnaplinkConvergenceIdentity(t)

	owner := placementowner.Owner{
		Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant,
	}
	sessionSource, resourceSource, inventorySource := newRunnerTUIProjectionSources(t, owner)
	backend := runnerTUIConversationBackend("TUI execution-intent fixture")
	request := runnerExecutionIntentPreviewRequest(owner, "conversation-001", "run-001")
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	inputPath := filepath.Join(t.TempDir(), "runner-execution-intent-tui-request.json")
	if err := os.WriteFile(inputPath, body, 0o600); err != nil {
		t.Fatal(err)
	}

	intentPath := "/api/v1/conversations/conversation-001/runs/run-001/runner-execution-intent/preview"
	server, requestOrder := newRunnerTUIConvergenceServer(t, authenticator, backend, sessionSource, resourceSource, inventorySource, intentPath, newRunnerExecutionIntentPreviewRoutes())
	assertExecutionIntentTUIVisible(t, executable, server.URL, token, inputPath, intentPath, requestOrder)
	assertExecutionIntentTUIHidden(t, executable, server.URL, token, inputPath, intentPath, requestOrder)
	if sessionSource.calls != 2 || resourceSource.calls != 3 || inventorySource.calls != 3 {
		t.Fatalf("TUI did not re-read owner projections for visible and hidden runs: session=%d resource=%d inventory=%d", sessionSource.calls, resourceSource.calls, inventorySource.calls)
	}
	assertExecutionIntentTUIProductionClosed(t, authenticator, token, intentPath, body)
}

func assertExecutionIntentTUIVisible(t *testing.T, executable, apiURL, token, inputPath, intentPath string, order *[]string) {
	t.Helper()
	visibleStart := len(*order)
	visibleOutput := runForgeRuntimeClientInstanceExecutionIntentTUI(
		t, executable, apiURL, token, inputPath, "client-tui-001",
	)
	for _, want := range []string{
		"remote Runner execution intent preview",
		"conversation=conversation-001",
		"execution_authorized=false",
	} {
		if !strings.Contains(visibleOutput, want) {
			t.Fatalf("visible TUI output omitted %q: %q", want, visibleOutput)
		}
	}
	visibleRequests := (*order)[visibleStart:]
	wantVisible := []string{
		http.MethodGet + " " + conversationCollectionPath,
		http.MethodGet + " " + deviceInventoryReadCandidateV2Path,
		http.MethodGet + " " + clientInstanceSessionViewCandidatePath,
		http.MethodGet + " " + clientInstanceResourceViewCandidatePath,
		http.MethodGet + " " + deviceInventoryReadCandidateV2Path,
		http.MethodGet + " " + clientInstanceResourceViewCandidatePath,
		http.MethodPost + " " + intentPath,
	}
	assertExecutionIntentTUIRequestSuffix(t, visibleRequests, wantVisible)

}

func assertExecutionIntentTUIHidden(t *testing.T, executable, apiURL, token, inputPath, intentPath string, order *[]string) {
	t.Helper()
	// The Web projection hides the selected Conversation. The real TUI must
	// stop locally after the same authenticated reads and emit no candidate
	// POST. This also exercises the selected-session check after filtering.
	hiddenStart := len(*order)
	hiddenOutput := runForgeRuntimeClientInstanceExecutionIntentTUI(
		t, executable, apiURL, token, inputPath, "client-web-001",
	)
	if !strings.Contains(hiddenOutput, "requires the selected session to match conversation conversation-001") &&
		!strings.Contains(hiddenOutput, "no Runner execution-intent request was sent") {
		t.Fatalf("hidden TUI projection did not fail closed: %q", hiddenOutput)
	}
	hiddenRequests := (*order)[hiddenStart:]
	for _, request := range hiddenRequests {
		if request == http.MethodPost+" "+intentPath {
			t.Fatalf("hidden TUI projection escaped before-POST guard: %#v", hiddenRequests)
		}
	}
}

func assertExecutionIntentTUIProductionClosed(t *testing.T, authenticator *authn.Authenticator, token, intentPath string, body []byte) {
	t.Helper()
	// The ordinary production constructor remains closed for this candidate.
	production := authenticator.Handler(newAuthenticatedSessionRoutes(nil, nil))
	productionRequest := httptest.NewRequest(http.MethodPost, intentPath, strings.NewReader(string(body)))
	productionRequest.Header.Set("Authorization", "Bearer "+token)
	productionRequest.Header.Set("Content-Type", "application/json")
	productionResponse := httptest.NewRecorder()
	production.ServeHTTP(productionResponse, productionRequest)
	if productionResponse.Code != http.StatusNotFound || productionResponse.Body.String() != string(notFoundBody) {
		t.Fatalf("default production TUI execution-intent status=%d body=%q", productionResponse.Code, productionResponse.Body.String())
	}
}

func runForgeRuntimeClientInstanceExecutionIntentTUI(
	t *testing.T, executable, apiURL, accessToken, inputPath, instanceID string,
) string {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Fatalf("client-instance execution-intent TUI E2E requires script: %v", err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, ptyScript,
		"-q", "-e", "-f", "/dev/null", "--", executable, "remote", "tui")
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(apiURL, accessToken, home)
	command.Stdin = strings.NewReader(
		"inventory read-v2\n" +
			"client-instances show-converged\n" +
			"instance " + instanceID + "\n" +
			"runner-execution-intent-remote-preview --input " + inputPath + "\n" +
			"quit\n",
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("authenticated client-instance execution-intent TUI failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatal("authenticated client-instance execution-intent TUI output exceeded the size limit")
	}
	return stdoutBuffer.String()
}

func assertExecutionIntentTUIRequestSuffix(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("execution-intent TUI request sequence length=%d want=%d: got=%#v want=%#v", len(got), len(want), got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("execution-intent TUI request[%d]=%q want=%q; full=%#v", index, got[index], want[index], got)
		}
	}
}
