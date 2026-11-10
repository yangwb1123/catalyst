package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementpolicy "forgeos/forge-core/internal/deviceplacement/policy"
	"forgeos/forge-core/internal/executionleaseregistry"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func schedulerLeaseFreshLifecycleState(
	t *testing.T,
	owner deviceidentity.Owner,
	deviceID, instanceID string,
	sequence uint64,
	now int64,
) inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState {
	t.Helper()
	state := lifecycleRegistrySourceState(t, owner, deviceID, instanceID, sequence)
	observed := uint64(now - 1_000)
	expires := uint64(now + 59_000)
	state.Heartbeat.Instance.ServerObservedAtMS = observed
	state.Heartbeat.Instance.CapabilityLeaseExpiresAtMS = expires
	state.Inventory.Runner.ServerObservedAtMS = observed
	state.Inventory.Runner.CapabilityLeaseExpiresAtMS = expires
	return state
}

func schedulerLeasePolicy(
	state inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState,
) placementpolicy.PlacementPolicy {
	return placementpolicy.PlacementPolicy{
		DeviceID: state.Device.DeviceID, InstanceID: state.Heartbeat.Instance.InstanceID,
		Revision: state.Revision, Generation: state.Heartbeat.Instance.Generation,
		HeartbeatSequence:  state.Heartbeat.Instance.HeartbeatSequence,
		DataResidencyZones: []string{"us-west"}, TrustZone: "standard",
		SandboxLevels: []string{"container"}, ConcurrencyLimit: 4, ActiveConcurrency: 0,
	}
}

func assertSchedulerLeaseE2EReceipt(
	t *testing.T,
	value schedulerSelectionLeaseResponse,
	owner deviceidentity.Owner,
	request schedulerSelectionLeaseRequest,
	deviceID, instanceID string,
	replayed bool,
) {
	t.Helper()
	if value.SchemaVersion != executionleaseregistry.RegistrySchemaVersion ||
		value.EvaluationMode != executionleaseregistry.RegistryEvaluationMode ||
		value.Owner != (placementowner.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID}) ||
		value.ConversationID != request.ConversationID || value.RunID != request.RunID ||
		value.AttemptID != request.AttemptID || value.DeviceID != deviceID || value.InstanceID != instanceID ||
		value.Grant.AttemptID != request.AttemptID || value.Grant.TargetID != instanceID ||
		value.Replayed != replayed || !value.Authority.PlacementSelected ||
		!value.Authority.ReservationCreated || !value.Authority.LeaseIssued ||
		value.Authority.ExecutionAuthorized || value.Authority.DispatchPerformed || value.Authority.AuditPublished {
		t.Fatalf("scheduler lease receipt=%#v", value)
	}
	if err := value.Grant.Validate(); err != nil {
		t.Fatalf("scheduler lease grant invalid: %v", err)
	}
}

func assertSchedulerLeaseReleaseE2EReceipt(
	t *testing.T,
	value schedulerSelectionLeaseReleaseResponse,
	owner deviceidentity.Owner,
	request schedulerSelectionLeaseReleaseRequest,
	expectedDeviceID, expectedInstanceID string,
	replayed bool,
) {
	t.Helper()
	if value.SchemaVersion != executionleaseregistry.RegistrySchemaVersion ||
		value.EvaluationMode != executionleaseregistry.RegistryReleaseEvaluationMode ||
		value.Owner != (placementowner.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID}) ||
		value.ConversationID != request.ConversationID || value.RunID != request.RunID ||
		value.AttemptID != request.AttemptID || value.DeviceID != expectedDeviceID ||
		value.InstanceID != expectedInstanceID || value.Epoch != request.Epoch ||
		value.Replayed != replayed || value.ReleasedAtMS == 0 ||
		value.Authority != (schedulerSelectionLeaseAuthority{}) {
		t.Fatalf("scheduler lease release receipt=%#v request=%#v", value, request)
	}
}

func runForgeRuntimeSchedulerLeaseRemoteCLI(
	t *testing.T,
	executable, apiURL, accessToken string,
	body []byte,
	owner deviceidentity.Owner,
	idempotencyKey string,
	expectedDeviceID, expectedInstanceID string,
	expectedReplayed bool,
) {
	t.Helper()
	inputPath := filepath.Join(t.TempDir(), "scheduler-selection-lease-request.json")
	if err := os.WriteFile(inputPath, body, 0o600); err != nil {
		t.Fatalf("write scheduler lease request for Runtime CLI: %v", err)
	}
	output, stderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, accessToken, t.TempDir(),
		"--json", "--idempotency-key", idempotencyKey,
		"remote", "placement", "scheduler-lease", "--input", inputPath,
	)
	if err != nil {
		t.Fatalf("authenticated scheduler lease Rust CLI failed: stderr=%q stdout=%q err=%v", stderr, output, err)
	}
	var decoded schedulerSelectionLeaseResponse
	if err := json.Unmarshal([]byte(output), &decoded); err != nil {
		t.Fatalf("decode authenticated scheduler lease Rust CLI: %v stdout=%q", err, output)
	}
	request := schedulerSelectionLeaseRequest{}
	if err := json.Unmarshal(body, &request); err != nil {
		t.Fatal(err)
	}
	assertSchedulerLeaseE2EReceipt(t, decoded, owner, request, expectedDeviceID, expectedInstanceID, expectedReplayed)
}

func runForgeRuntimeSchedulerLeaseRemoteTUI(
	t *testing.T,
	executable, apiURL, accessToken string,
	body []byte,
	owner deviceidentity.Owner,
	expectedDeviceID, expectedInstanceID string,
) {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Fatalf("scheduler lease TUI E2E requires script: %v", err)
	}
	inputPath := filepath.Join(t.TempDir(), "scheduler-selection-lease-request.json")
	if err := os.WriteFile(inputPath, body, 0o600); err != nil {
		t.Fatalf("write scheduler lease request for Runtime TUI: %v", err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, ptyScript,
		"-q", "-e", "-f", "/dev/null", "--", executable, "remote", "tui")
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(apiURL, accessToken, home)
	command.Stdin = strings.NewReader("scheduler-selection-lease --input " + inputPath + "\nquit\n")
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("authenticated scheduler lease Rust TUI failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("authenticated scheduler lease Rust TUI output exceeded the size limit")
	}
	output := stdoutBuffer.String()
	for _, want := range []string{
		"scheduler lease [forge.execution-lease-registry/v1]",
		"target=" + expectedDeviceID + "/" + expectedInstanceID,
		"lease_issued=true",
		"fencing token withheld",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("authenticated scheduler lease Rust TUI output omitted %q: %q", want, output)
		}
	}
	if strings.Contains(output, "fence-") || strings.Contains(output, "token-") {
		t.Fatalf("authenticated scheduler lease Rust TUI leaked fencing material: %q", output)
	}
	_ = owner // The human TUI intentionally omits owner validation details.
}

// runForgeRuntimeSchedulerLeaseRemoteTUIWithClientInstance drives the
// authenticated interactive TUI through its owner-scoped session/resource
// pair.  The caller decides whether the selected instance should be allowed
// to post the lease; hidden-instance cases still return the human rejection
// text so the request-order assertion can prove that no POST escaped.
func assertSchedulerLeaseClientInstanceTUIReceipt(
	t *testing.T, output, instanceID, expectedDeviceID, expectedInstanceID string,
) {
	t.Helper()
	for _, want := range []string{
		"Client-instance filter set to \"" + instanceID + "\"",
		"scheduler lease [forge.execution-lease-registry/v1]",
		"target=" + expectedDeviceID + "/" + expectedInstanceID,
		"lease_issued=true",
		"fencing token withheld",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("client-instance scheduler lease Rust TUI output omitted %q: %q", want, output)
		}
	}
	if strings.Contains(output, "fence-") || strings.Contains(output, "token-") {
		t.Fatalf("client-instance scheduler lease Rust TUI leaked fencing material: %q", output)
	}
}

func runForgeRuntimeSchedulerLeaseRemoteTUIWithClientInstance(
	t *testing.T,
	executable, apiURL, accessToken, inputPath, instanceID, expectedDeviceID, expectedInstanceID string,
	expectReceipt bool,
) string {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Fatalf("client-instance scheduler lease TUI E2E requires script: %v", err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, ptyScript,
		"-q", "-e", "-f", "/dev/null", "--", executable, "remote", "tui")
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(apiURL, accessToken, home)
	command.Stdin = strings.NewReader(
		"client-instances session-view\n" +
			"client-instances resource-view\n" +
			"instance " + instanceID + "\n" +
			"scheduler-selection-lease --input " + inputPath + "\nquit\n",
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("client-instance scheduler lease Rust TUI failed: stdout=%q stderr=%q err=%v", stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("client-instance scheduler lease Rust TUI output exceeded the size limit")
	}
	output := stdoutBuffer.String()
	if expectReceipt {
		assertSchedulerLeaseClientInstanceTUIReceipt(t, output, instanceID, expectedDeviceID, expectedInstanceID)
	}
	return output
}

func runSchedulerLeaseRenewalCLIOnce(
	t *testing.T, executable, apiURL, accessToken, inputPath, key string,
) schedulerSelectionLeaseResponse {
	t.Helper()
	output, stderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, accessToken, t.TempDir(),
		"--json", "--idempotency-key", key,
		"remote", "placement", "scheduler-lease-renew", "--input", inputPath,
	)
	if err != nil {
		t.Fatalf("authenticated scheduler lease renewal Rust CLI failed: stderr=%q stdout=%q err=%v", stderr, output, err)
	}
	var decoded schedulerSelectionLeaseResponse
	if err := json.Unmarshal([]byte(output), &decoded); err != nil {
		t.Fatalf("decode authenticated scheduler lease renewal Rust CLI: %v stdout=%q", err, output)
	}
	return decoded
}

func runForgeRuntimeSchedulerLeaseRenewalRemoteCLI(
	t *testing.T,
	executable, apiURL, accessToken string,
	prior schedulerSelectionLeaseResponse,
	owner deviceidentity.Owner,
) schedulerSelectionLeaseResponse {
	t.Helper()
	renewal := schedulerSelectionLeaseRenewalRequest{
		ConversationID: prior.ConversationID, RunID: prior.RunID, AttemptID: prior.AttemptID,
		TargetID: prior.Grant.TargetID, Epoch: prior.Grant.Epoch,
		FencingToken: prior.Grant.FencingToken, TTLMS: 30_000,
	}
	body, err := json.Marshal(renewal)
	if err != nil {
		t.Fatal(err)
	}
	inputPath := filepath.Join(t.TempDir(), "scheduler-selection-lease-renewal-request.json")
	if err := os.WriteFile(inputPath, body, 0o600); err != nil {
		t.Fatalf("write scheduler lease renewal request for Runtime CLI: %v", err)
	}
	const key = "scheduler-lease-renew-e2e-key-00000001"
	first := runSchedulerLeaseRenewalCLIOnce(t, executable, apiURL, accessToken, inputPath, key)
	if first.Owner != prior.Owner || first.ConversationID != prior.ConversationID ||
		first.RunID != prior.RunID || first.AttemptID != prior.AttemptID ||
		first.DeviceID != prior.DeviceID || first.InstanceID != prior.InstanceID ||
		first.Replayed || first.Grant.Epoch != prior.Grant.Epoch+1 ||
		first.Grant.FencingToken == prior.Grant.FencingToken ||
		first.Authority.ExecutionAuthorized || first.Authority.DispatchPerformed || first.Authority.AuditPublished {
		t.Fatalf("renewal Rust CLI receipt=%#v prior=%#v owner=%#v", first, prior, owner)
	}
	replay := runSchedulerLeaseRenewalCLIOnce(t, executable, apiURL, accessToken, inputPath, key)
	if !replay.Replayed || replay.Grant != first.Grant {
		t.Fatalf("renewal Rust CLI replay=%#v first=%#v", replay, first)
	}
	return first
}

func runForgeConsoleSchedulerSelectionLeaseE2EWithToken(
	t *testing.T,
	apiURL, token string,
	owner deviceidentity.Owner,
	request schedulerSelectionLeaseRequest,
	idempotencyKey, expectedDeviceID, expectedInstanceID string,
) {
	t.Helper()
	consoleRoot := forgeConsoleE2ERoot(t)
	flutterExecutable := forgeConsoleFlutterExecutable(t, "E2E")
	input := struct {
		APIURL                 string                         `json:"api_url"`
		AccessToken            string                         `json:"access_token"`
		Owner                  placementowner.Owner           `json:"owner"`
		ClientKinds            []string                       `json:"client_kinds"`
		IdempotencyKey         string                         `json:"idempotency_key"`
		Request                schedulerSelectionLeaseRequest `json:"request"`
		ExpectedConversationID string                         `json:"expected_conversation_id"`
		ExpectedRunID          string                         `json:"expected_run_id"`
		ExpectedAttemptID      string                         `json:"expected_attempt_id"`
		ExpectedDeviceID       string                         `json:"expected_device_id"`
		ExpectedInstanceID     string                         `json:"expected_instance_id"`
	}{
		APIURL: apiURL, AccessToken: token,
		Owner:       placementowner.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		ClientKinds: []string{"web", "app", "mobile"}, IdempotencyKey: idempotencyKey, Request: request,
		ExpectedConversationID: request.ConversationID, ExpectedRunID: request.RunID,
		ExpectedAttemptID: request.AttemptID, ExpectedDeviceID: expectedDeviceID, ExpectedInstanceID: expectedInstanceID,
	}
	inputPath, flutterHome := writeForgeConsoleE2EInput(
		t, input, "scheduler-selection-lease-e2e-input.json",
		"encode Flutter scheduler lease input: %v", "write private Flutter scheduler lease input: %v", "create isolated Flutter home: %v",
	)
	runForgeConsoleFlutterE2E(
		t, flutterExecutable, consoleRoot, inputPath, flutterHome,
		"FORGE_SCHEDULER_SELECTION_LEASE_E2E_INPUT="+inputPath,
		"Flutter scheduler lease E2E failed", "scheduler lease Flutter output exceeded the size limit",
		"test", "--no-pub", "test/forge_scheduler_selection_lease_api_e2e_test.dart",
	)
}

func runForgeConsoleSchedulerSelectionLeaseGateE2EWithToken(
	t *testing.T,
	apiURL, token string,
	owner deviceidentity.Owner,
	request schedulerSelectionLeaseRequest,
	idempotencyKey, expectedDeviceID, expectedInstanceID string,
) {
	t.Helper()
	consoleRoot := forgeConsoleE2ERoot(t)
	flutterExecutable := forgeConsoleFlutterExecutable(t, "Gate E2E")
	input := struct {
		APIURL         string                         `json:"api_url"`
		AccessToken    string                         `json:"access_token"`
		Owner          placementowner.Owner           `json:"owner"`
		ClientKinds    []string                       `json:"client_kinds"`
		IdempotencyKey string                         `json:"idempotency_key"`
		Request        schedulerSelectionLeaseRequest `json:"request"`
		ExpectedDevice string                         `json:"expected_device_id"`
		ExpectedRunner string                         `json:"expected_instance_id"`
	}{
		APIURL: apiURL, AccessToken: token,
		Owner:       placementowner.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
		ClientKinds: []string{"web", "app", "mobile"}, IdempotencyKey: idempotencyKey,
		Request: request, ExpectedDevice: expectedDeviceID, ExpectedRunner: expectedInstanceID,
	}
	inputPath, flutterHome := writeForgeConsoleE2EInput(
		t, input, "scheduler-selection-lease-gate-e2e-input.json",
		"encode Flutter scheduler lease Gate input: %v", "write private Flutter scheduler lease Gate input: %v", "create isolated Flutter home: %v",
	)
	runForgeConsoleFlutterE2E(
		t, flutterExecutable, consoleRoot, inputPath, flutterHome,
		"FORGE_SCHEDULER_SELECTION_LEASE_GATE_E2E_INPUT="+inputPath,
		"Flutter scheduler lease Gate E2E failed", "scheduler lease Gate Flutter output exceeded the size limit",
		"test", "--no-pub",
		"--dart-define=FORGE_CONVERSATIONS_API_ORIGIN="+apiURL,
		"test/forge_scheduler_selection_lease_gate_e2e_test.dart",
	)
}
