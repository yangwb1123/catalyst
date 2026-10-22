package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/devicefabricgate"
	"forgeos/forge-core/internal/deviceidentity"
	"forgeos/forge-core/internal/deviceinventory"
	"forgeos/forge-core/internal/deviceplacement"
	"forgeos/forge-core/internal/runtimebridge"
	runtimebridgemodel "forgeos/forge-core/internal/runtimebridge/model"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestRunAcceptedExecuteSchedulerLeaseClaimsAcrossClients crosses the real
// Snaplink JWT and Forge Run boundaries. One client claims a fenced lease,
// independent Console clients replay the exact idempotent receipt, and the
// Runtime CLI/TUI can consume the same route when the real binary is enabled.
// The Core, Console, and Runtime CLI clients deliberately reuse one
// idempotency key so a semantically identical request encoded by different
// clients proves an exact fenced replay. The TUI then uses a fresh key to
// claim the next eligible target.
func TestRunAcceptedExecuteSchedulerLeaseClaimsAcrossClients(t *testing.T) {
	if os.Getenv("FORGE_RUNTIME_BIN") == "" {
		t.Skip("scheduler lease E2E requires a configured Forge Runtime binary for durable Run binding")
	}
	issuer, ssoClient, _, token, closeSnaplink := startSnaplinkForgeTestIssuer(t)
	t.Cleanup(closeSnaplink)

	root := privateTestParent(t)
	stateDir := filepath.Join(root, "app-state-scheduler-lease-e2e")
	runtimeStateDir := filepath.Join(root, "runtime-state-scheduler-lease-e2e")
	if err := os.Mkdir(runtimeStateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	runtimeExecutable := filepath.Join(root, "forge-runtime-scheduler-lease-e2e")
	configuredRuntime := os.Getenv("FORGE_RUNTIME_BIN")
	if configuredRuntime != "" {
		runtimeExecutable = configuredRuntime
		initializeRuntimeHubForIntegration(t, runtimeExecutable, runtimeStateDir)
	} else if err := os.WriteFile(runtimeExecutable, []byte("test runtime"), 0o700); err != nil {
		t.Fatal(err)
	}

	owner := deviceidentity.Owner{
		Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant,
	}
	conversationID := "conversation-lease-e2e"
	runID := "run-lease-e2e"
	if configuredRuntime != "" {
		projectPath, projectID, _ := seedRuntimeConversationScopes(t, runtimeExecutable, runtimeStateDir)
		if err := os.WriteFile(filepath.Join(projectPath, "README.md"), []byte("deterministic scheduler lease fixture\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		bridgeStateDir := filepath.Join(root, "bridge-state-scheduler-lease-e2e")
		if err := os.Mkdir(bridgeStateDir, 0o700); err != nil {
			t.Fatal(err)
		}
		bridge, err := runtimebridge.New(runtimebridge.Config{
			Executable: runtimeExecutable, AppServerStateDir: bridgeStateDir,
			RuntimeStateDir: runtimeStateDir, Timeout: 5 * time.Second,
		})
		if err != nil {
			t.Fatal(err)
		}
		conversation, err := bridge.CreateOwnedConversation(
			context.Background(),
			runtimebridgemodel.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
			runtimebridgemodel.ConversationScope{Kind: "project", ID: projectID},
			"Scheduler lease E2E", "scheduler-lease-e2e-create",
		)
		if err != nil {
			t.Fatalf("create Runtime conversation for scheduler lease Gate E2E: %v", err)
		}
		conversationID = conversation.ID
		prompt, _, replayed, err := bridge.AppendOwnedPrompt(
			context.Background(),
			runtimebridgemodel.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
			conversationID, "reserve a target for this scheduler lease preview", "scheduler-lease-e2e-prompt", 1,
		)
		if err != nil || replayed || prompt.ID == "" {
			t.Fatalf("append Runtime Prompt for scheduler lease E2E: prompt=%#v replayed=%v err=%v", prompt, replayed, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		command := exec.CommandContext(ctx, runtimeExecutable,
			"--state-dir", runtimeStateDir, "--json", "--idempotency-key", "scheduler-lease-e2e-start",
			"-C", projectPath, "run", "start", conversationID, prompt.ID, "--read", "README.md")
		command.Env = []string{}
		output, err := command.CombinedOutput()
		cancel()
		if err != nil || len(output) == 0 {
			t.Fatalf("seed deterministic scheduler lease Run: %v: %s", err, output)
		}
		page, err := bridge.OwnedConversationRuns(
			context.Background(),
			runtimebridgemodel.Owner{Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID},
			conversationID, nil, 25,
		)
		if err != nil || len(page.Runs) != 1 || page.Runs[0].PromptID != prompt.ID {
			t.Fatalf("read seeded scheduler lease Run page=%#v err=%v", page, err)
		}
		runID = page.Runs[0].RunID
	}
	now := time.Now().UnixMilli()
	first := schedulerLeaseFreshLifecycleState(t, owner, "device-a", "runner-a", 1, now)
	second := schedulerLeaseFreshLifecycleState(t, owner, "device-b", "runner-b", 1, now)
	registryPath := writeLifecycleRegistrySourceFile(t, owner, []deviceinventory.PersistedEnrollmentHeartbeatLifecycleState{second, first})
	policyPath := writePlacementPolicySourceFile(t, owner, []deviceplacement.PlacementPolicy{
		schedulerLeasePolicy(first),
		schedulerLeasePolicy(second),
	})
	clientInstancePath := writeClientInstanceSessionViewSourceFile(t, owner)
	leasePath := filepath.Join(filepath.Dir(registryPath), "leases.json")
	activation := acceptedInventoryActivation()
	activation.Mode = devicefabricgate.ModeExecute
	activation.P4 = devicefabricgate.Decision{
		Status: "accepted", AcceptanceID: "p4-scheduler-lease-e2e-001", AcceptedAtUnixMS: 1,
	}
	activation.Evidence.RunnerIsolation = true
	activation.Evidence.LeaseFencing = true
	activation.Evidence.CancellationAndUncertainWork = true
	activation.Evidence.VaultArtifactAuthorization = true
	activation.Evidence.AuditOutbox = true
	config := Config{
		ListenAddress:                        "127.0.0.1:0",
		StateDir:                             stateDir,
		Build:                                BuildInfo{Version: "test"},
		RuntimeExecutable:                    runtimeExecutable,
		RuntimeStateDir:                      runtimeStateDir,
		SnaplinkIssuer:                       issuer,
		SnaplinkAudience:                     snaplinkForgeTestAudience,
		SnaplinkJWKSURL:                      issuer + "/.well-known/jwks.json",
		ExpectedTenantID:                     snaplinkForgeTestTenant,
		ExpectedSubjectID:                    snaplinkForgeTestUser,
		JWKSHTTPClient:                       ssoClient,
		JWKSRefreshInterval:                  24 * time.Hour,
		DeviceFabricActivation:               ptrDeviceFabricRequest(activation),
		DeviceInventoryLifecycleRegistryFile: registryPath,
		DeviceClientInstanceSessionViewFile:  clientInstancePath,
		DeviceExecutionLeaseRegistryFile:     leasePath,
		DeviceExecutionPolicyRegistryFile:    policyPath,
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	readyChannel := make(chan Ready, 1)
	result := make(chan error, 1)
	go func() {
		result <- Run(ctx, config, func(ready Ready) error {
			readyChannel <- ready
			return nil
		})
	}()
	var ready Ready
	select {
	case ready = <-readyChannel:
	case err := <-result:
		t.Fatalf("scheduler lease E2E server failed before readiness: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("scheduler lease E2E server did not announce readiness")
	}
	t.Cleanup(func() {
		cancel()
		if err := waitResult(t, result); err != nil {
			t.Error(err)
		}
	})

	requirements := deviceplacement.Requirements{
		OS: "linux", Architecture: "amd64", MinCPUCores: 1,
		MinMemoryBytes: 1, MinStorageBytes: 1, Runtime: "oci",
		GPU: deviceplacement.GPURequirement{}, DataResidencyZones: []string{"us-west"},
		MinimumTrustZone: "standard", SandboxFloor: "container", ConcurrencySlots: 1,
	}
	leaseRequest := schedulerSelectionLeaseRequest{
		ConversationID: conversationID, RunID: runID, AttemptID: "attempt-lease-e2e",
		Requirements: requirements, TTLMS: 30_000,
	}
	previewRequest := schedulerSelectionPreviewRequest{
		ConversationID: conversationID, RunID: runID, AttemptID: leaseRequest.AttemptID,
		Requirements: requirements,
	}
	body, err := json.Marshal(leaseRequest)
	if err != nil {
		t.Fatal(err)
	}
	previewBody, err := json.Marshal(previewRequest)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	previewReq, err := http.NewRequest(
		http.MethodPost, ready.Listen+schedulerSelectionPreviewPath, strings.NewReader(string(previewBody)),
	)
	if err != nil {
		t.Fatal(err)
	}
	previewReq.Header.Set("Authorization", "Bearer "+token)
	previewReq.Header.Set("Content-Type", "application/json")
	previewResponse, err := client.Do(previewReq)
	if err != nil {
		t.Fatal(err)
	}
	previewPayload, err := io.ReadAll(previewResponse.Body)
	_ = previewResponse.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if previewResponse.StatusCode != http.StatusOK {
		t.Fatalf("policy-complete scheduler preview status=%d body=%q", previewResponse.StatusCode, previewPayload)
	}
	var preview deviceplacement.SchedulerSelectionPreviewObservation
	if err := json.Unmarshal(previewPayload, &preview); err != nil {
		t.Fatalf("decode policy-complete scheduler preview: %v body=%q", err, previewPayload)
	}
	if err := preview.Validate(); err != nil || !preview.SelectionAvailable ||
		preview.SelectedDeviceID == nil || *preview.SelectedDeviceID != "device-a" ||
		preview.SelectedInstanceID == nil || *preview.SelectedInstanceID != "runner-a" ||
		preview.SelectionReason != "first_sorted_eligible_candidate" ||
		preview.Authority != (deviceplacement.SchedulerSelectionPreviewAuthority{}) {
		t.Fatalf("policy-complete scheduler preview=%#v err=%v", preview, err)
	}
	policyPreviewExpectation := schedulerSelectionPreviewExpectation{
		SelectionAvailable: true,
		SelectionReason:    "first_sorted_eligible_candidate",
		DeviceID:           "device-a",
		InstanceID:         "runner-a",
	}
	if configuredRuntime != "" {
		runtimeOwner := runtimebridgemodel.Owner{
			Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant,
		}
		runForgeRuntimeSchedulerSelectionRemoteCLIWithRequest(
			t, configuredRuntime, ready.Listen, token, runtimeOwner, previewRequest,
			policyPreviewExpectation,
		)
		runForgeRuntimeSchedulerSelectionRemoteTUIWithRequest(
			t, configuredRuntime, ready.Listen, token, runtimeOwner, previewRequest,
			policyPreviewExpectation,
		)
	}
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		runForgeConsoleSchedulerSelectionPreviewE2EWithToken(
			t, ready.Listen, token,
			runtimebridgemodel.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
			requirements, conversationID, runID, policyPreviewExpectation,
		)
		if configuredRuntime != "" {
			runForgeConsoleSchedulerSelectionPreviewGateE2EWithToken(
				t, ready.Listen, token,
				runtimebridgemodel.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
				requirements, conversationID, runID,
				policyPreviewExpectation,
			)
		}
	}
	request := func(idempotencyKey string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequest(http.MethodPost, ready.Listen+schedulerSelectionLeasePath, strings.NewReader(string(body)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", idempotencyKey)
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		payload, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, payload
	}

	const idempotencyKey = "scheduler-lease-e2e-key-00000001"
	status, payload := request(idempotencyKey)
	if status != http.StatusOK {
		t.Fatalf("production scheduler lease claim status=%d body=%q", status, payload)
	}
	var firstLease schedulerSelectionLeaseResponse
	if err := json.Unmarshal(payload, &firstLease); err != nil {
		t.Fatalf("decode production scheduler lease: %v body=%q", err, payload)
	}
	assertSchedulerLeaseE2EReceipt(t, firstLease, owner, leaseRequest, "device-a", "runner-a", false)

	status, payload = request(idempotencyKey)
	if status != http.StatusOK {
		t.Fatalf("production scheduler lease replay status=%d body=%q", status, payload)
	}
	var replay schedulerSelectionLeaseResponse
	if err := json.Unmarshal(payload, &replay); err != nil {
		t.Fatalf("decode production scheduler lease replay: %v", err)
	}
	assertSchedulerLeaseE2EReceipt(t, replay, owner, leaseRequest, "device-a", "runner-a", true)
	if replay.Grant != firstLease.Grant {
		t.Fatalf("scheduler lease replay changed grant: first=%#v replay=%#v", firstLease.Grant, replay.Grant)
	}

	var runtimeRenewal schedulerSelectionLeaseResponse
	if configuredRuntime != "" {
		runForgeRuntimeSchedulerLeaseRemoteCLI(t, configuredRuntime, ready.Listen, token, body, owner, idempotencyKey, "device-a", "runner-a", true)
		runtimeRenewal = runForgeRuntimeSchedulerLeaseRenewalRemoteCLI(t, configuredRuntime, ready.Listen, token, firstLease, owner)
		runForgeRuntimeSchedulerLeaseRemoteTUI(t, configuredRuntime, ready.Listen, token, body, owner, "device-b", "runner-b")
	}
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		runForgeConsoleSchedulerSelectionLeaseE2EWithToken(t, ready.Listen, token, owner, leaseRequest, idempotencyKey, "device-a", "runner-a")
		if configuredRuntime != "" {
			runForgeConsoleSchedulerSelectionLeaseGateE2EWithToken(t, ready.Listen, token, owner, leaseRequest, idempotencyKey, "device-a", "runner-a")
			if runtimeRenewal.Grant.Epoch == 0 {
				t.Fatalf("runtime scheduler lease renewal did not produce a valid grant")
			}
			// Exercise one fresh cross-client renewal through Core, then let the
			// Console API clients replay that exact receipt. The Gate receives the
			// resulting proof and performs the final fenced release.
			consoleRenewalRequest := schedulerSelectionLeaseRenewalRequest{
				ConversationID: runtimeRenewal.ConversationID, RunID: runtimeRenewal.RunID,
				AttemptID: runtimeRenewal.AttemptID, TargetID: runtimeRenewal.Grant.TargetID,
				Epoch: runtimeRenewal.Grant.Epoch, FencingToken: runtimeRenewal.Grant.FencingToken,
				TTLMS: 30_000,
			}
			consoleRenewal := postSchedulerSelectionLeaseRenewal(
				t, ready.Listen, token, consoleRenewalRequest, "scheduler-lease-console-renew-key-00001",
			)
			runForgeConsoleSchedulerSelectionLeaseRenewalE2EWithToken(
				t, ready.Listen, token, owner, consoleRenewalRequest,
				"scheduler-lease-console-renew-key-00001", consoleRenewal,
			)
			consoleReleaseRequest := schedulerSelectionLeaseReleaseRequest{
				ConversationID: consoleRenewal.ConversationID, RunID: consoleRenewal.RunID,
				AttemptID: consoleRenewal.AttemptID, TargetID: consoleRenewal.Grant.TargetID,
				Epoch: consoleRenewal.Grant.Epoch, FencingToken: consoleRenewal.Grant.FencingToken,
			}
			runForgeConsoleSchedulerSelectionLeaseReleaseGateE2EWithToken(
				t, ready.Listen, token, consoleReleaseRequest,
				"scheduler-lease-console-release-key-00001", consoleRenewal,
			)
		}
	}
}

// TestSnaplinkAuthenticatedClientInstanceSchedulerLeaseProjectionE2EWhenConfigured
// crosses a real Snaplink JWT with the Runtime CLI/TUI and shared Flutter
// Web/App/Mobile instance-aware lease lifecycle. The Console path composes the
// session/resource and inventory/resource readers before claim. All candidate
// handlers are deliberately mounted on a test mux: the ordinary production
// constructor below must continue to return 404, and a hidden client instance
// must be rejected before the lease POST is observed by the candidate route.
