package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/authn"
	"forgeos/forge-core/internal/deviceidentity"
	"forgeos/forge-core/internal/deviceplacement"
	placementclient "forgeos/forge-core/internal/deviceplacement/client"
	placementinventory "forgeos/forge-core/internal/deviceplacement/inventory"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementpolicy "forgeos/forge-core/internal/deviceplacement/policy"
	runtimebridgemodel "forgeos/forge-core/internal/runtimebridge/model"
	"forgeos/forge-core/internal/runtimebridge/runmodel"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSnaplinkAuthenticatedClientInstanceSchedulerLeaseProjectionE2EWhenConfigured(t *testing.T) {
	if os.Getenv("FORGE_CLIENT_INSTANCE_SCHEDULER_LEASE_PROJECTION_E2E") != "1" {
		t.Skip("set FORGE_CLIENT_INSTANCE_SCHEDULER_LEASE_PROJECTION_E2E=1 for instance-aware scheduler lease E2E")
	}
	configuredExecutable := os.Getenv("FORGE_RUNTIME_BIN")
	if configuredExecutable == "" {
		t.Skip("set FORGE_RUNTIME_BIN for instance-aware scheduler lease E2E")
	}
	executable, err := exec.LookPath(configuredExecutable)
	if err != nil {
		t.Fatalf("FORGE_RUNTIME_BIN must name a built forge-runtime executable available to the test: %v", err)
	}
	executable, err = filepath.Abs(executable)
	if err != nil {
		t.Fatalf("resolve forge-runtime executable path: %v", err)
	}

	projection, authenticator := startSchedulerLeaseProjectionE2E(t, executable)
	requirements := deviceplacement.Requirements{
		OS: "linux", Architecture: "amd64", MinCPUCores: 1,
		MinMemoryBytes: 1, MinStorageBytes: 1, Runtime: "go",
		GPU: deviceplacement.GPURequirement{}, DataResidencyZones: []string{"us-west"},
		MinimumTrustZone: "untrusted", SandboxFloor: "process", ConcurrencySlots: 1,
	}
	claimRequest := schedulerSelectionLeaseRequest{
		ConversationID: "conversation-lease-instance-a", RunID: "run-lease-instance-a",
		AttemptID: "attempt-lease-instance", Requirements: requirements, TTLMS: 30_000,
	}
	claimBody, claimInput, claimed := projection.claim(t, claimRequest)
	projection.assertConsoleReplay(t, claimRequest)
	projection.assertHiddenClaim(t, claimInput)
	renewalBody, renewalInput, renewed := projection.renew(t, claimed)
	projection.assertHiddenRenewal(t, renewalInput)
	releaseInput := projection.release(t, renewed)
	projection.assertHiddenRelease(t, releaseInput)
	projection.assertTUI(t, requirements)
	projection.assertDependencyConvergence(t)
	assertSchedulerLeaseProjectionProductionClosed(t, authenticator, projection.token, claimBody, renewalBody, renewed)
}

type schedulerLeaseProjectionE2E struct {
	executable, apiURL, token string
	owner                     placementowner.Owner
	sessionSource             *fixtureClientInstanceSessionViewSource
	resourceSource            *fixtureClientInstanceResourceViewSource
	backend                   *fakeConversationBackend
	requestOrder              []string
}

func startSchedulerLeaseProjectionE2E(t *testing.T, executable string) (*schedulerLeaseProjectionE2E, *authn.Authenticator) {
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

	owner := placementowner.Owner{
		Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant,
	}
	sessionSource, resourceSource := schedulerLeaseProjectionSources(t, owner)
	inventorySource, policySource := schedulerLeaseProjectionPlacementSources(owner)
	projection := &schedulerLeaseProjectionE2E{
		executable: executable, token: token, owner: owner,
		sessionSource: sessionSource, resourceSource: resourceSource,
		backend: schedulerLeaseProjectionConversationBackend(),
	}
	projection.startServer(t, authenticator, inventorySource, policySource)
	return projection, authenticator
}

func schedulerLeaseProjectionSources(t *testing.T, owner placementowner.Owner) (*fixtureClientInstanceSessionViewSource, *fixtureClientInstanceResourceViewSource) {
	t.Helper()
	instances := []placementclient.ClientInstanceSessionViewInstance{
		{InstanceID: "client-cli-001", ClientKind: placementclient.ClientKindCLI, SessionIDs: []string{"conversation-lease-instance-a"}, ObservedAtMS: 200_500, Status: "active"},
		// Keep the TUI declaration on the same owner-scoped Conversation as
		// the CLI so the test can exercise a second authenticated client
		// against the released target without adding another backend fixture.
		{InstanceID: "client-tui-001", ClientKind: placementclient.ClientKindTUI, SessionIDs: []string{"conversation-lease-instance-a", "conversation-lease-instance-b"}, ObservedAtMS: 200_500, Status: "active"},
		{InstanceID: "client-web-001", ClientKind: placementclient.ClientKindWeb, SessionIDs: []string{"conversation-lease-instance-b"}, ObservedAtMS: 200_500, Status: "idle"},
		{InstanceID: "client-app-001", ClientKind: placementclient.ClientKindApp, SessionIDs: []string{"conversation-lease-instance-a"}, ObservedAtMS: 200_500, Status: "active"},
		{InstanceID: "client-mobile-001", ClientKind: placementclient.ClientKindMobile, SessionIDs: []string{"conversation-lease-instance-b"}, ObservedAtMS: 200_500, Status: "idle"},
	}
	sessionView, err := placementclient.ObserveClientInstanceSessionView(
		placementclient.ClientInstanceSessionViewRequest{Owner: owner, Instances: instances},
	)
	if err != nil {
		t.Fatalf("observe five-instance session view: %v", err)
	}
	resourceView := fixtureClientInstanceResourceView(owner)
	resourceView.Instances = append([]placementclient.ClientInstanceSessionViewInstance(nil), sessionView.Instances...)
	resourceView.Devices[0].ObservedAtMS = 250_000
	secondResource := resourceView.Devices[0]
	secondResource.DeviceID = "device-b"
	secondResource.RunnerInstanceID = "runner-b"
	secondResource.Revision = 2
	secondResource.Generation = 2
	secondResource.HeartbeatSequence = 2
	secondResource.ObservedAtMS = 250_000
	resourceView.Devices = append(resourceView.Devices, secondResource)
	if err := resourceView.Validate(); err != nil {
		t.Fatalf("validate five-instance resource view: %v", err)
	}
	sessionSource := &fixtureClientInstanceSessionViewSource{value: sessionView}
	resourceSource := &fixtureClientInstanceResourceViewSource{value: resourceView}
	return sessionSource, resourceSource
}

func schedulerLeaseProjectionPlacementSources(owner placementowner.Owner) (*fixtureDeviceInventoryReadV2Source, *fixtureSchedulerSelectionPolicySource) {
	// The lease candidate consumes the same owner-scoped resource image as the
	// paired client-instance projection.  The policy image supplies the
	// planning attributes intentionally absent from the read-only resource view.
	inventory := fixtureDeviceInventoryReadV2Value(owner)
	inventory.Devices[0].Device.ReservationState = "none"
	inventory.Devices[0].Device.SnapshotObservedAtMS = 250_000
	inventory.Devices[0].Device.LeaseExpiresAtMS = 600_000
	inventory.Devices[0].Device.GPUs = []placementinventory.GPUDeclarationV2{}
	secondInventory := inventory.Devices[0]
	secondInventory.InstanceID = "runner-b"
	secondInventory.Revision = 2
	secondInventory.Generation = 2
	secondInventory.HeartbeatSequence = 2
	secondInventory.Device.DeviceID = "device-b"
	secondInventory.Device.Runtimes = []string{"python"}
	inventory.Devices = append(inventory.Devices, secondInventory)
	inventorySource := &fixtureDeviceInventoryReadV2Source{value: inventory}
	policySource := &fixtureSchedulerSelectionPolicySource{value: placementpolicy.PlacementPolicyRegistry{
		SchemaVersion:  placementpolicy.PlacementPolicyRegistrySchemaVersion,
		EvaluationMode: placementpolicy.PlacementPolicyRegistryEvaluationMode,
		Owner:          owner,
		Policies: []placementpolicy.PlacementPolicy{{
			DeviceID: "device-a", InstanceID: "runner-a", Revision: 1, Generation: 1,
			HeartbeatSequence: 1, DataResidencyZones: []string{"us-west"},
			TrustZone: "untrusted", SandboxLevels: []string{"process"},
			ConcurrencyLimit: 1, ActiveConcurrency: 0,
		}, {
			DeviceID: "device-b", InstanceID: "runner-b", Revision: 2, Generation: 2,
			HeartbeatSequence: 2, DataResidencyZones: []string{"us-west"},
			TrustZone: "untrusted", SandboxLevels: []string{"process"},
			ConcurrencyLimit: 1, ActiveConcurrency: 0,
		}},
	}}
	return inventorySource, policySource
}

func schedulerLeaseProjectionConversationBackend() *fakeConversationBackend {
	conversation := runtimebridgemodel.Conversation{
		ID: "conversation-lease-instance-a", Scope: runtimebridgemodel.ConversationScope{Kind: "global"},
		Title: "Scheduler lease instance projection", CreatedAtMS: 1, UpdatedAtMS: 2,
	}
	return &fakeConversationBackend{
		listPage: runtimebridgemodel.OwnedConversationPage{
			Conversations: []runtimebridgemodel.OwnedConversationEntry{{Conversation: conversation, AggregateVersion: 1}},
		},
		detail: runtimebridgemodel.OwnedConversationEntry{Conversation: conversation, AggregateVersion: 1},
		promptPage: runtimebridgemodel.ConversationPromptPage{
			ConversationID: conversation.ID, Prompts: []runtimebridgemodel.ConversationPrompt{},
		},
		runPage: runmodel.OwnedRunPage{
			ConversationID: "conversation-lease-instance-a",
			Runs: []runmodel.OwnedRunSummary{{
				RunID: "run-lease-instance-a", PromptID: "prompt-lease-instance-a", CreatedAtMS: 1,
				LatestSequence: 1, Status: "completed",
			}},
		},
		timelinePage: runmodel.OwnedRunTimelinePage{
			ConversationID: conversation.ID, RunID: "run-lease-instance-a",
			AfterSequence: 0, ScannedThroughSequence: 0, Events: []runmodel.OwnedRunEventSummary{},
		},
	}
}

func (projection *schedulerLeaseProjectionE2E) startServer(t *testing.T, authenticator *authn.Authenticator, inventorySource *fixtureDeviceInventoryReadV2Source, policySource *fixtureSchedulerSelectionPolicySource) {
	t.Helper()
	backend := projection.backend
	leaseRegistryDir := t.TempDir()
	if err := os.Chmod(leaseRegistryDir, 0o700); err != nil {
		t.Fatal(err)
	}
	leaseRegistryPath := filepath.Join(leaseRegistryDir, "scheduler-lease-instance-projection.json")
	leaseClock := int64(300_000)
	leaseConfig := &schedulerSelectionLeaseConfig{
		Enabled: true, Source: inventorySource, PolicySource: policySource,
		Now:          func(context.Context) (int64, error) { leaseClock++; return leaseClock, nil },
		RegistryPath: leaseRegistryPath, Backend: backend,
	}
	testRoutes := http.NewServeMux()
	// The interactive TUI performs its ordinary owner-scoped session list on
	// startup before opening the explicit client-instance projection. Keep that
	// read available while excluding it from the pair ordering assertions below.
	conversationRoutes := newConversationRoutesWithBackend(backend)
	testRoutes.Handle(conversationCollectionPath, conversationRoutes)
	testRoutes.Handle(conversationCollectionPath+"/", conversationRoutes)
	testRoutes.Handle(clientInstanceSessionViewCandidatePath,
		newClientInstanceSessionViewCandidateRoutes(&clientInstanceSessionViewCandidateConfig{
			Enabled: true, Source: projection.sessionSource,
		}))
	testRoutes.Handle(clientInstanceResourceViewCandidatePath,
		newClientInstanceResourceViewCandidateRoutes(&clientInstanceResourceViewCandidateConfig{
			Enabled: true, Source: projection.resourceSource,
		}))
	testRoutes.Handle(deviceInventoryReadCandidateV2Path,
		newDeviceInventoryReadCandidateV2Routes(&deviceInventoryReadCandidateV2Config{
			Enabled: true, Source: inventorySource,
		}))
	testRoutes.Handle(schedulerSelectionLeasePath, newSchedulerSelectionLeaseRoutes(leaseConfig))
	testRoutes.Handle(schedulerSelectionLeaseRenewalPath, newSchedulerSelectionLeaseRenewalRoutes(leaseConfig))
	testRoutes.Handle(schedulerSelectionLeaseReleasePath, newSchedulerSelectionLeaseReleaseRoutes(leaseConfig))
	recordedRoutes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != conversationCollectionPath {
			projection.requestOrder = append(projection.requestOrder, r.Method+" "+r.URL.EscapedPath())
		}
		testRoutes.ServeHTTP(w, r)
	})
	server := httptest.NewServer(authenticator.Handler(recordedRoutes))
	t.Cleanup(server.Close)
	projection.apiURL = server.URL
}

func (projection *schedulerLeaseProjectionE2E) claim(t *testing.T, claimRequest schedulerSelectionLeaseRequest) ([]byte, string, schedulerSelectionLeaseResponse) {
	t.Helper()
	owner := projection.owner
	claimBody, err := json.Marshal(claimRequest)
	if err != nil {
		t.Fatal(err)
	}
	claimInput := filepath.Join(t.TempDir(), "scheduler-lease-instance-claim.json")
	if err := os.WriteFile(claimInput, claimBody, 0o600); err != nil {
		t.Fatal(err)
	}
	claimStart := len(projection.requestOrder)
	claimOutput, claimStderr, err := runForgeRuntimeCLI(
		t, projection.executable, projection.apiURL, projection.token, t.TempDir(),
		"--json", "--idempotency-key", "scheduler-lease-instance-claim-00001",
		"remote", "placement", "scheduler-lease", "--input", claimInput, "--instance", "client-cli-001",
	)
	if err != nil {
		t.Fatalf("instance-aware scheduler lease claim failed: stderr=%q stdout=%q err=%v", claimStderr, claimOutput, err)
	}
	var claimed schedulerSelectionLeaseResponse
	if err := json.Unmarshal([]byte(claimOutput), &claimed); err != nil {
		t.Fatalf("decode instance-aware scheduler lease claim: %v stdout=%q", err, claimOutput)
	}
	assertSchedulerLeaseE2EReceipt(t, claimed, deviceidentity.Owner{
		Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID,
	}, claimRequest, "device-a", "runner-a", false)
	assertSchedulerLeaseProjectionRequestOrder(t, projection.requestOrder[claimStart:], schedulerSelectionLeasePath)
	return claimBody, claimInput, claimed
}

func (projection *schedulerLeaseProjectionE2E) renew(t *testing.T, claimed schedulerSelectionLeaseResponse) ([]byte, string, schedulerSelectionLeaseResponse) {
	t.Helper()
	renewalRequest := schedulerSelectionLeaseRenewalRequest{
		ConversationID: claimed.ConversationID, RunID: claimed.RunID, AttemptID: claimed.AttemptID,
		TargetID: claimed.Grant.TargetID, Epoch: claimed.Grant.Epoch,
		FencingToken: claimed.Grant.FencingToken, TTLMS: 30_000,
	}
	renewalBody, err := json.Marshal(renewalRequest)
	if err != nil {
		t.Fatal(err)
	}
	renewalInput := filepath.Join(t.TempDir(), "scheduler-lease-instance-renewal.json")
	if err := os.WriteFile(renewalInput, renewalBody, 0o600); err != nil {
		t.Fatal(err)
	}
	renewalStart := len(projection.requestOrder)
	renewalOutput, renewalStderr, err := runForgeRuntimeCLI(
		t, projection.executable, projection.apiURL, projection.token, t.TempDir(),
		"--json", "--idempotency-key", "scheduler-lease-instance-renew-00001",
		"remote", "placement", "scheduler-lease-renew", "--input", renewalInput, "--instance", "client-cli-001",
	)
	if err != nil {
		t.Fatalf("instance-aware scheduler lease renewal failed: stderr=%q stdout=%q err=%v", renewalStderr, renewalOutput, err)
	}
	var renewed schedulerSelectionLeaseResponse
	if err := json.Unmarshal([]byte(renewalOutput), &renewed); err != nil {
		t.Fatalf("decode instance-aware scheduler lease renewal: %v stdout=%q", err, renewalOutput)
	}
	if renewed.Owner != claimed.Owner || renewed.ConversationID != claimed.ConversationID ||
		renewed.RunID != claimed.RunID || renewed.AttemptID != claimed.AttemptID ||
		renewed.DeviceID != claimed.DeviceID || renewed.InstanceID != claimed.InstanceID ||
		renewed.Replayed || renewed.Grant.Epoch != claimed.Grant.Epoch+1 ||
		renewed.Authority.ExecutionAuthorized || renewed.Authority.DispatchPerformed || renewed.Authority.AuditPublished {
		t.Fatalf("instance-aware scheduler lease renewal=%#v claimed=%#v", renewed, claimed)
	}
	assertSchedulerLeaseProjectionRequestOrder(t, projection.requestOrder[renewalStart:], schedulerSelectionLeaseRenewalPath)
	return renewalBody, renewalInput, renewed
}

func (projection *schedulerLeaseProjectionE2E) release(t *testing.T, renewed schedulerSelectionLeaseResponse) string {
	t.Helper()
	owner := projection.owner
	releaseRequest := schedulerSelectionLeaseReleaseRequest{
		ConversationID: renewed.ConversationID, RunID: renewed.RunID, AttemptID: renewed.AttemptID,
		TargetID: renewed.Grant.TargetID, Epoch: renewed.Grant.Epoch,
		FencingToken: renewed.Grant.FencingToken,
	}
	releaseBody, err := json.Marshal(releaseRequest)
	if err != nil {
		t.Fatal(err)
	}
	releaseInput := filepath.Join(t.TempDir(), "scheduler-lease-instance-release.json")
	if err := os.WriteFile(releaseInput, releaseBody, 0o600); err != nil {
		t.Fatal(err)
	}
	releaseStart := len(projection.requestOrder)
	releaseOutput, releaseStderr, err := runForgeRuntimeCLI(
		t, projection.executable, projection.apiURL, projection.token, t.TempDir(),
		"--json", "--idempotency-key", "scheduler-lease-instance-release-00001",
		"remote", "placement", "scheduler-lease-release", "--input", releaseInput, "--instance", "client-cli-001",
	)
	if err != nil {
		t.Fatalf("instance-aware scheduler lease release failed: stderr=%q stdout=%q err=%v", releaseStderr, releaseOutput, err)
	}
	var released schedulerSelectionLeaseReleaseResponse
	if err := json.Unmarshal([]byte(releaseOutput), &released); err != nil {
		t.Fatalf("decode instance-aware scheduler lease release: %v stdout=%q", err, releaseOutput)
	}
	assertSchedulerLeaseReleaseE2EReceipt(t, released, deviceidentity.Owner{
		Issuer: owner.Issuer, Subject: owner.Subject, TenantID: owner.TenantID,
	}, releaseRequest, "device-a", "runner-a", false)
	assertSchedulerLeaseProjectionRequestOrder(t, projection.requestOrder[releaseStart:], schedulerSelectionLeaseReleasePath)
	return releaseInput
}

func (projection *schedulerLeaseProjectionE2E) assertTUI(t *testing.T, requirements deviceplacement.Requirements) {
	t.Helper()
	// The authenticated TUI consumes the same owner-scoped pair through its
	// interactive client-instance projection.  This claim runs after the CLI
	// release, so it proves the TUI path can acquire a fresh fenced lease while
	// retaining the same production execution boundary.
	tuiClaimRequest := schedulerSelectionLeaseRequest{
		ConversationID: "conversation-lease-instance-a", RunID: "run-lease-instance-a",
		AttemptID: "attempt-lease-instance-tui", Requirements: requirements, TTLMS: 30_000,
	}
	tuiClaimRequest.Requirements.Runtime = "python"
	tuiClaimBody, err := json.Marshal(tuiClaimRequest)
	if err != nil {
		t.Fatal(err)
	}
	tuiClaimInput := filepath.Join(t.TempDir(), "scheduler-lease-instance-tui-claim.json")
	if err := os.WriteFile(tuiClaimInput, tuiClaimBody, 0o600); err != nil {
		t.Fatal(err)
	}
	tuiClaimStart := len(projection.requestOrder)
	runForgeRuntimeSchedulerLeaseRemoteTUIWithClientInstance(
		t, projection.executable, projection.apiURL, projection.token, tuiClaimInput, "client-tui-001", "device-b", "runner-b",
		true,
	)
	assertSchedulerLeaseProjectionRequestOrder(t, projection.requestOrder[tuiClaimStart:], schedulerSelectionLeasePath)

	// A foreign instance still reads the same pair, then stops before the
	// lease POST.  The TUI must expose the local display-filter rejection and
	// never turn that observation into an authorization attempt.
	tuiHiddenStart := len(projection.requestOrder)
	foreignTUIOutput := runForgeRuntimeSchedulerLeaseRemoteTUIWithClientInstance(
		t, projection.executable, projection.apiURL, projection.token, tuiClaimInput, "client-web-001", "device-b", "runner-b", false,
	)
	if !strings.Contains(foreignTUIOutput, "not declared") ||
		!strings.Contains(foreignTUIOutput, "No request was sent.") {
		t.Fatalf("hidden instance scheduler lease TUI was not rejected locally: %q", foreignTUIOutput)
	}
	assertSchedulerLeaseProjectionReadOnlyPair(t, projection.requestOrder[tuiHiddenStart:])
}
