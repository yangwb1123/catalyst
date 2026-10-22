package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/authn"
	"forgeos/forge-core/internal/deviceplacement"
	runtimebridgemodel "forgeos/forge-core/internal/runtimebridge/model"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func assertSchedulerLeaseProjectionRequestOrder(t *testing.T, got []string, leasePath string) {
	t.Helper()
	want := []string{
		http.MethodGet + " " + clientInstanceSessionViewCandidatePath,
		http.MethodGet + " " + clientInstanceResourceViewCandidatePath,
		http.MethodPost + " " + leasePath,
	}
	if len(got) != len(want) {
		t.Fatalf("scheduler lease projection request order=%#v, want %#v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("scheduler lease projection request[%d]=%q, want %q (pair must precede lease POST)", index, got[index], want[index])
		}
	}
}

func assertSchedulerLeaseProjectionReadOnlyPair(t *testing.T, got []string) {
	t.Helper()
	want := []string{
		http.MethodGet + " " + clientInstanceSessionViewCandidatePath,
		http.MethodGet + " " + clientInstanceResourceViewCandidatePath,
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("hidden scheduler lease projection requests=%#v, want only pair reads %#v", got, want)
	}
}

func runForgeConsoleClientInstanceSchedulerLeaseProjectionE2EWithToken(
	t *testing.T,
	apiURL, token string,
	owner deviceplacement.Owner,
	request schedulerSelectionLeaseRequest,
	idempotencyKey, expectedDeviceID, expectedInstanceID, hiddenConversationID string,
) {
	t.Helper()
	consoleRoot, flutterExecutable := schedulerLeaseFlutterEnvironment(t, "client-instance scheduler lease projection E2E")
	inputJSON := schedulerLeaseProjectionFlutterInput(t, apiURL, token, owner, request,
		idempotencyKey, expectedDeviceID, expectedInstanceID, hiddenConversationID)
	temporaryDirectory := t.TempDir()
	inputPath := filepath.Join(temporaryDirectory, "client-instance-scheduler-lease-projection-input.json")
	if err := os.WriteFile(inputPath, inputJSON, 0o600); err != nil {
		t.Fatalf("write private Flutter client-instance scheduler lease input: %v", err)
	}
	flutterHome := filepath.Join(temporaryDirectory, "home")
	if err := os.Mkdir(flutterHome, 0o700); err != nil {
		t.Fatalf("create isolated Flutter home: %v", err)
	}
	runSchedulerLeaseProjectionFlutterCommand(t, flutterExecutable, consoleRoot, apiURL, inputPath, flutterHome)
}

func schedulerLeaseFlutterEnvironment(t *testing.T, label string) (string, string) {
	t.Helper()
	consoleRoot := os.Getenv("SNAPLINK_CONSOLE_ROOT")
	if consoleRoot == "" {
		workingDirectory, err := os.Getwd()
		if err != nil {
			t.Fatalf("resolve Console repository: %v", err)
		}
		repoRoot := filepath.Clean(filepath.Join(workingDirectory, "..", "..", ".."))
		consoleRoot = filepath.Join(filepath.Dir(repoRoot), "workspace", "demo", "snaplink-console")
	}
	if _, err := os.Stat(filepath.Join(consoleRoot, "pubspec.yaml")); err != nil {
		t.Fatalf("SNAPLINK_CONSOLE_ROOT must name the Flutter Console repository: %v", err)
	}
	flutterBinary := os.Getenv("FLUTTER_BIN")
	if flutterBinary == "" {
		flutterBinary = "flutter"
	}
	flutterExecutable, err := exec.LookPath(flutterBinary)
	if err != nil {
		t.Fatalf("Flutter is required for %s: %v", label, err)
	}
	return consoleRoot, flutterExecutable
}

func schedulerLeaseProjectionFlutterInput(
	t *testing.T,
	apiURL, token string,
	owner deviceplacement.Owner,
	request schedulerSelectionLeaseRequest,
	idempotencyKey, expectedDeviceID, expectedInstanceID, hiddenConversationID string,
) []byte {
	t.Helper()
	inputJSON, err := json.Marshal(struct {
		APIURL               string                         `json:"api_url"`
		AccessToken          string                         `json:"access_token"`
		Owner                deviceplacement.Owner          `json:"owner"`
		Request              schedulerSelectionLeaseRequest `json:"request"`
		IdempotencyKey       string                         `json:"idempotency_key"`
		ExpectedDeviceID     string                         `json:"expected_device_id"`
		ExpectedInstanceID   string                         `json:"expected_instance_id"`
		HiddenConversationID string                         `json:"hidden_conversation_id"`
	}{
		APIURL: apiURL, AccessToken: token, Owner: owner, Request: request,
		IdempotencyKey: idempotencyKey, ExpectedDeviceID: expectedDeviceID,
		ExpectedInstanceID: expectedInstanceID, HiddenConversationID: hiddenConversationID,
	})
	if err != nil {
		t.Fatalf("encode Flutter client-instance scheduler lease input: %v", err)
	}
	return inputJSON
}

func runSchedulerLeaseProjectionFlutterCommand(t *testing.T, flutterExecutable, consoleRoot, apiURL, inputPath, flutterHome string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, flutterExecutable,
		"test", "--no-pub",
		"--dart-define=FORGE_CONVERSATIONS_API_ORIGIN="+apiURL,
		"test/forge_client_instance_scheduler_lease_projection_e2e_test.dart")
	command.Dir = consoleRoot
	command.Env = append(
		forgeConsoleTestEnvironment(inputPath, flutterHome),
		"FORGE_CLIENT_INSTANCE_SCHEDULER_LEASE_PROJECTION_E2E_INPUT="+inputPath,
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("Flutter client-instance scheduler lease projection E2E failed: stdout=%q stderr=%q err=%v",
			stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatal("Flutter client-instance scheduler lease projection output exceeded the size limit")
	}
}

func assertConsoleClientInstanceSchedulerLeaseProjectionRequests(t *testing.T, got []string) {
	t.Helper()
	leaseRequest := http.MethodPost + " " + schedulerSelectionLeasePath
	segmentStart := 0
	leaseCount := 0
	for index, request := range got {
		if request != leaseRequest {
			continue
		}
		leaseCount++
		segment := got[segmentStart:index]
		for _, required := range []string{
			http.MethodGet + " " + clientInstanceSessionViewCandidatePath,
			http.MethodGet + " " + clientInstanceResourceViewCandidatePath,
			http.MethodGet + " " + deviceInventoryReadCandidateV2Path,
		} {
			if countSchedulerLeaseProjectionRequest(segment, required) == 0 {
				t.Fatalf("Console scheduler lease claim %d omitted prerequisite %q before POST: %#v", leaseCount, required, segment)
			}
		}
		segmentStart = index + 1
	}
	if leaseCount != 3 {
		t.Fatalf("Console Web/App/Mobile scheduler lease POST count=%d, want 3; requests=%#v", leaseCount, got)
	}
	hiddenTail := got[segmentStart:]
	if countSchedulerLeaseProjectionRequest(hiddenTail, http.MethodGet+" "+clientInstanceSessionViewCandidatePath) == 0 ||
		countSchedulerLeaseProjectionRequest(hiddenTail, http.MethodGet+" "+clientInstanceResourceViewCandidatePath) == 0 ||
		countSchedulerLeaseProjectionRequest(hiddenTail, leaseRequest) != 0 {
		t.Fatalf("hidden Console instance did not stop after the read-only pair: %#v", hiddenTail)
	}
}

func countSchedulerLeaseProjectionRequest(requests []string, want string) int {
	count := 0
	for _, request := range requests {
		if request == want {
			count++
		}
	}
	return count
}

func (projection *schedulerLeaseProjectionE2E) assertConsoleReplay(t *testing.T, claimRequest schedulerSelectionLeaseRequest) {
	t.Helper()
	// The shared Flutter Sessions Gate serves Web, desktop App, and Mobile. Give
	// each selected instance the same visible Conversation for this bounded
	// replay, then require both independently composed observation pairs before
	// the existing fenced lease can be replayed. The source image is restored
	// before the CLI/TUI hidden-instance assertions below.
	consoleSessionView := schedulerLeaseProjectionConsoleSessionView(t, projection.owner)
	consoleResourceView := projection.resourceSource.value
	consoleResourceView.Instances = append([]deviceplacement.ClientInstanceSessionViewInstance(nil), consoleSessionView.Instances...)
	if err := consoleResourceView.Validate(); err != nil {
		t.Fatalf("validate Console scheduler lease resource view: %v", err)
	}
	originalSessionView := projection.sessionSource.value
	originalResourceView := projection.resourceSource.value
	projection.sessionSource.value = consoleSessionView
	projection.resourceSource.value = consoleResourceView
	consoleStart := len(projection.requestOrder)
	backend := projection.backend
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("Console scheduler lease projection requests: %#v backend list=%d detail=%d prompts=%d runs=%d timeline=%d",
				projection.requestOrder[consoleStart:], backend.listCalls, backend.detailCalls, backend.promptCalls, backend.runCalls, backend.timelineCalls)
		}
	})
	runForgeConsoleClientInstanceSchedulerLeaseProjectionE2EWithToken(
		t, projection.apiURL, projection.token, projection.owner, claimRequest,
		"scheduler-lease-instance-claim-00001", "device-a", "runner-a",
		"conversation-lease-instance-b",
	)
	assertConsoleClientInstanceSchedulerLeaseProjectionRequests(t, projection.requestOrder[consoleStart:])
	projection.sessionSource.value = originalSessionView
	projection.resourceSource.value = originalResourceView
}

func schedulerLeaseProjectionConsoleSessionView(t *testing.T, owner deviceplacement.Owner) deviceplacement.ClientInstanceSessionViewObservation {
	t.Helper()
	consoleSessionView, err := deviceplacement.ObserveClientInstanceSessionView(
		deviceplacement.ClientInstanceSessionViewRequest{
			Owner: owner,
			Instances: []deviceplacement.ClientInstanceSessionViewInstance{
				{InstanceID: "client-cli-001", ClientKind: deviceplacement.ClientKindCLI, SessionIDs: []string{"conversation-lease-instance-a"}, ObservedAtMS: 200_500, Status: "active"},
				{InstanceID: "client-tui-001", ClientKind: deviceplacement.ClientKindTUI, SessionIDs: []string{"conversation-lease-instance-a"}, ObservedAtMS: 200_500, Status: "active"},
				{InstanceID: "client-web-001", ClientKind: deviceplacement.ClientKindWeb, SessionIDs: []string{"conversation-lease-instance-a"}, ObservedAtMS: 200_500, Status: "idle"},
				{InstanceID: "client-app-001", ClientKind: deviceplacement.ClientKindApp, SessionIDs: []string{"conversation-lease-instance-a"}, ObservedAtMS: 200_500, Status: "active"},
				{InstanceID: "client-mobile-001", ClientKind: deviceplacement.ClientKindMobile, SessionIDs: []string{"conversation-lease-instance-a"}, ObservedAtMS: 200_500, Status: "idle"},
			},
		},
	)
	if err != nil {
		t.Fatalf("observe Console scheduler lease session view: %v", err)
	}
	return consoleSessionView
}

func (projection *schedulerLeaseProjectionE2E) assertHiddenClaim(t *testing.T, claimInput string) {
	t.Helper()
	// The Web instance does not declare the claimed Conversation. The CLI
	// must read both pair members, then fail locally without contacting lease.
	hiddenClaimStart := len(projection.requestOrder)
	_, hiddenClaimStderr, hiddenClaimErr := runForgeRuntimeCLI(
		t, projection.executable, projection.apiURL, projection.token, t.TempDir(),
		"--json", "--idempotency-key", "scheduler-lease-instance-hidden-00001",
		"remote", "placement", "scheduler-lease", "--input", claimInput, "--instance", "client-web-001",
	)
	if hiddenClaimErr == nil || !strings.Contains(hiddenClaimStderr, "no scheduler lease request was sent") {
		t.Fatalf("hidden instance scheduler lease claim escaped pair guard: stderr=%q err=%v", hiddenClaimStderr, hiddenClaimErr)
	}
	assertSchedulerLeaseProjectionReadOnlyPair(t, projection.requestOrder[hiddenClaimStart:])
}

func (projection *schedulerLeaseProjectionE2E) assertHiddenRenewal(t *testing.T, renewalInput string) {
	t.Helper()
	hiddenRenewalStart := len(projection.requestOrder)
	_, hiddenRenewalStderr, hiddenRenewalErr := runForgeRuntimeCLI(
		t, projection.executable, projection.apiURL, projection.token, t.TempDir(),
		"--json", "--idempotency-key", "scheduler-lease-instance-hidden-renew-00001",
		"remote", "placement", "scheduler-lease-renew", "--input", renewalInput, "--instance", "client-web-001",
	)
	if hiddenRenewalErr == nil || !strings.Contains(hiddenRenewalStderr, "no scheduler lease renewal request was sent") {
		t.Fatalf("hidden instance scheduler lease renewal escaped pair guard: stderr=%q err=%v", hiddenRenewalStderr, hiddenRenewalErr)
	}
	assertSchedulerLeaseProjectionReadOnlyPair(t, projection.requestOrder[hiddenRenewalStart:])
}

func (projection *schedulerLeaseProjectionE2E) assertHiddenRelease(t *testing.T, releaseInput string) {
	t.Helper()
	hiddenReleaseStart := len(projection.requestOrder)
	_, hiddenReleaseStderr, hiddenReleaseErr := runForgeRuntimeCLI(
		t, projection.executable, projection.apiURL, projection.token, t.TempDir(),
		"--json", "--idempotency-key", "scheduler-lease-instance-hidden-release-00001",
		"remote", "placement", "scheduler-lease-release", "--input", releaseInput, "--instance", "client-web-001",
	)
	if hiddenReleaseErr == nil || !strings.Contains(hiddenReleaseStderr, "no scheduler lease release request was sent") {
		t.Fatalf("hidden instance scheduler lease release escaped pair guard: stderr=%v err=%v", hiddenReleaseStderr, hiddenReleaseErr)
	}
	assertSchedulerLeaseProjectionReadOnlyPair(t, projection.requestOrder[hiddenReleaseStart:])
}

func (projection *schedulerLeaseProjectionE2E) assertDependencyConvergence(t *testing.T) {
	t.Helper()
	requestOrder := projection.requestOrder
	sessionSource, resourceSource, backend := projection.sessionSource, projection.resourceSource, projection.backend
	owner := projection.owner
	expectedSessionReads := countSchedulerLeaseProjectionRequest(requestOrder, http.MethodGet+" "+clientInstanceSessionViewCandidatePath)
	expectedResourceReads := countSchedulerLeaseProjectionRequest(requestOrder, http.MethodGet+" "+clientInstanceResourceViewCandidatePath)
	expectedRunReads := countSchedulerLeaseProjectionRequest(requestOrder, http.MethodPost+" "+schedulerSelectionLeasePath) +
		countSchedulerLeaseProjectionRequest(requestOrder, http.MethodPost+" "+schedulerSelectionLeaseRenewalPath) +
		countSchedulerLeaseProjectionRunCollectionReads(requestOrder)
	if sessionSource.calls != expectedSessionReads || resourceSource.calls != expectedResourceReads || backend.runCalls != expectedRunReads ||
		sessionSource.calls < 12 || resourceSource.calls < 15 || backend.runCalls < 6 ||
		sessionSource.owner != (runtimebridgemodel.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID}) ||
		resourceSource.owner != (runtimebridgemodel.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID}) {
		t.Fatalf("instance-aware lease dependency convergence session=%d resource=%d backend_runs=%d session_source=%#v resource_source=%#v",
			sessionSource.calls, resourceSource.calls, backend.runCalls, sessionSource, resourceSource)
	}
}

func assertSchedulerLeaseProjectionProductionClosed(t *testing.T, authenticator *authn.Authenticator, token string, claimBody, renewalBody []byte, renewed schedulerSelectionLeaseResponse) {
	t.Helper()
	// The ordinary constructor is still closed even with the same real JWT.
	production := httptest.NewServer(authenticator.Handler(newAuthenticatedSessionRoutes(nil, nil)))
	t.Cleanup(production.Close)
	productionCases := []struct {
		path string
		body string
		key  string
	}{
		{path: schedulerSelectionLeasePath, body: string(claimBody), key: "production-lease-closed-00001"},
		{path: schedulerSelectionLeaseRenewalPath, body: string(renewalBody), key: "production-renew-closed-00001"},
		{path: schedulerSelectionLeaseReleasePath, body: string(mustJSON(t, schedulerSelectionLeaseReleaseRequest{
			ConversationID: renewed.ConversationID, RunID: renewed.RunID, AttemptID: renewed.AttemptID,
			TargetID: renewed.Grant.TargetID, Epoch: renewed.Grant.Epoch, FencingToken: renewed.Grant.FencingToken,
		})), key: "production-release-closed-00001"},
	}
	for _, candidate := range productionCases {
		response := snaplinkConversationRequest(t, production.Client(), production.URL, token,
			http.MethodPost, candidate.path, candidate.key, candidate.body)
		body := readConversationClientBody(t, response)
		if response.StatusCode != http.StatusNotFound || body != string(notFoundBody) {
			t.Fatalf("default production scheduler lease path=%s status=%d body=%q, want closed 404", candidate.path, response.StatusCode, body)
		}
	}
	for _, path := range []string{
		clientInstanceSessionViewCandidatePath,
		clientInstanceResourceViewCandidatePath,
		deviceInventoryReadCandidateV2Path,
	} {
		response := snaplinkConversationRequest(t, production.Client(), production.URL, token,
			http.MethodGet, path, "", "")
		body := readConversationClientBody(t, response)
		if response.StatusCode != http.StatusNotFound || body != string(notFoundBody) {
			t.Fatalf("default production scheduler lease dependency path=%s status=%d body=%q, want closed 404", path, response.StatusCode, body)
		}
	}
}

func countSchedulerLeaseProjectionRunCollectionReads(requests []string) int {
	count := 0
	for _, request := range requests {
		if strings.HasPrefix(request, http.MethodGet+" "+conversationCollectionPath+"/") &&
			strings.HasSuffix(request, "/runs") {
			count++
		}
	}
	return count
}
