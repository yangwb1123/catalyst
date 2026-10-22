package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/authn"
	"forgeos/forge-core/internal/deviceidentity"
	"forgeos/forge-core/internal/deviceplacement"
	runtimebridgemodel "forgeos/forge-core/internal/runtimebridge/model"
	runmodel "forgeos/forge-core/internal/runtimebridge/runmodel"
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

	owner := deviceplacement.Owner{
		Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant,
	}
	instances := []deviceplacement.ClientInstanceSessionViewInstance{
		{InstanceID: "client-cli-001", ClientKind: deviceplacement.ClientKindCLI, SessionIDs: []string{"conversation-lease-instance-a"}, ObservedAtMS: 200_500, Status: "active"},
		// Keep the TUI declaration on the same owner-scoped Conversation as
		// the CLI so the test can exercise a second authenticated client
		// against the released target without adding another backend fixture.
		{InstanceID: "client-tui-001", ClientKind: deviceplacement.ClientKindTUI, SessionIDs: []string{"conversation-lease-instance-a", "conversation-lease-instance-b"}, ObservedAtMS: 200_500, Status: "active"},
		{InstanceID: "client-web-001", ClientKind: deviceplacement.ClientKindWeb, SessionIDs: []string{"conversation-lease-instance-b"}, ObservedAtMS: 200_500, Status: "idle"},
		{InstanceID: "client-app-001", ClientKind: deviceplacement.ClientKindApp, SessionIDs: []string{"conversation-lease-instance-a"}, ObservedAtMS: 200_500, Status: "active"},
		{InstanceID: "client-mobile-001", ClientKind: deviceplacement.ClientKindMobile, SessionIDs: []string{"conversation-lease-instance-b"}, ObservedAtMS: 200_500, Status: "idle"},
	}
	sessionView, err := deviceplacement.ObserveClientInstanceSessionView(
		deviceplacement.ClientInstanceSessionViewRequest{Owner: owner, Instances: instances},
	)
	if err != nil {
		t.Fatalf("observe five-instance session view: %v", err)
	}
	resourceView := fixtureClientInstanceResourceView(owner)
	resourceView.Instances = append([]deviceplacement.ClientInstanceSessionViewInstance(nil), sessionView.Instances...)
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

	// The lease candidate consumes the same owner-scoped resource image as the
	// paired client-instance projection.  The policy image supplies the
	// planning attributes intentionally absent from the read-only resource view.
	inventory := fixtureDeviceInventoryReadV2Value(owner)
	inventory.Devices[0].Device.ReservationState = "none"
	inventory.Devices[0].Device.SnapshotObservedAtMS = 250_000
	inventory.Devices[0].Device.LeaseExpiresAtMS = 600_000
	inventory.Devices[0].Device.GPUs = []deviceplacement.GPUDeclarationV2{}
	secondInventory := inventory.Devices[0]
	secondInventory.InstanceID = "runner-b"
	secondInventory.Revision = 2
	secondInventory.Generation = 2
	secondInventory.HeartbeatSequence = 2
	secondInventory.Device.DeviceID = "device-b"
	secondInventory.Device.Runtimes = []string{"python"}
	inventory.Devices = append(inventory.Devices, secondInventory)
	inventorySource := &fixtureDeviceInventoryReadV2Source{value: inventory}
	policySource := &fixtureSchedulerSelectionPolicySource{value: deviceplacement.PlacementPolicyRegistry{
		SchemaVersion:  deviceplacement.PlacementPolicyRegistrySchemaVersion,
		EvaluationMode: deviceplacement.PlacementPolicyRegistryEvaluationMode,
		Owner:          owner,
		Policies: []deviceplacement.PlacementPolicy{{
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
	conversation := runtimebridgemodel.Conversation{
		ID: "conversation-lease-instance-a", Scope: runtimebridgemodel.ConversationScope{Kind: "global"},
		Title: "Scheduler lease instance projection", CreatedAtMS: 1, UpdatedAtMS: 2,
	}
	backend := &fakeConversationBackend{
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
			Enabled: true, Source: sessionSource,
		}))
	testRoutes.Handle(clientInstanceResourceViewCandidatePath,
		newClientInstanceResourceViewCandidateRoutes(&clientInstanceResourceViewCandidateConfig{
			Enabled: true, Source: resourceSource,
		}))
	testRoutes.Handle(deviceInventoryReadCandidateV2Path,
		newDeviceInventoryReadCandidateV2Routes(&deviceInventoryReadCandidateV2Config{
			Enabled: true, Source: inventorySource,
		}))
	testRoutes.Handle(schedulerSelectionLeasePath, newSchedulerSelectionLeaseRoutes(leaseConfig))
	testRoutes.Handle(schedulerSelectionLeaseRenewalPath, newSchedulerSelectionLeaseRenewalRoutes(leaseConfig))
	testRoutes.Handle(schedulerSelectionLeaseReleasePath, newSchedulerSelectionLeaseReleaseRoutes(leaseConfig))
	var requestOrder []string
	recordedRoutes := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != conversationCollectionPath {
			requestOrder = append(requestOrder, r.Method+" "+r.URL.EscapedPath())
		}
		testRoutes.ServeHTTP(w, r)
	})
	server := httptest.NewServer(authenticator.Handler(recordedRoutes))
	t.Cleanup(server.Close)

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
	claimBody, err := json.Marshal(claimRequest)
	if err != nil {
		t.Fatal(err)
	}
	claimInput := filepath.Join(t.TempDir(), "scheduler-lease-instance-claim.json")
	if err := os.WriteFile(claimInput, claimBody, 0o600); err != nil {
		t.Fatal(err)
	}
	claimStart := len(requestOrder)
	claimOutput, claimStderr, err := runForgeRuntimeCLI(
		t, executable, server.URL, token, t.TempDir(),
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
	assertSchedulerLeaseProjectionRequestOrder(t, requestOrder[claimStart:], schedulerSelectionLeasePath)

	// The shared Flutter Sessions Gate serves Web, desktop App, and Mobile. Give
	// each selected instance the same visible Conversation for this bounded
	// replay, then require both independently composed observation pairs before
	// the existing fenced lease can be replayed. The source image is restored
	// before the CLI/TUI hidden-instance assertions below.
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
	consoleResourceView := resourceView
	consoleResourceView.Instances = append([]deviceplacement.ClientInstanceSessionViewInstance(nil), consoleSessionView.Instances...)
	if err := consoleResourceView.Validate(); err != nil {
		t.Fatalf("validate Console scheduler lease resource view: %v", err)
	}
	originalSessionView := sessionSource.value
	originalResourceView := resourceSource.value
	sessionSource.value = consoleSessionView
	resourceSource.value = consoleResourceView
	consoleStart := len(requestOrder)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("Console scheduler lease projection requests: %#v backend list=%d detail=%d prompts=%d runs=%d timeline=%d",
				requestOrder[consoleStart:], backend.listCalls, backend.detailCalls, backend.promptCalls, backend.runCalls, backend.timelineCalls)
		}
	})
	runForgeConsoleClientInstanceSchedulerLeaseProjectionE2EWithToken(
		t, server.URL, token, owner, claimRequest,
		"scheduler-lease-instance-claim-00001", "device-a", "runner-a",
		"conversation-lease-instance-b",
	)
	assertConsoleClientInstanceSchedulerLeaseProjectionRequests(t, requestOrder[consoleStart:])
	sessionSource.value = originalSessionView
	resourceSource.value = originalResourceView

	// The Web instance does not declare the claimed Conversation.  The CLI
	// must read both pair members, then fail locally without contacting lease.
	hiddenClaimStart := len(requestOrder)
	_, hiddenClaimStderr, hiddenClaimErr := runForgeRuntimeCLI(
		t, executable, server.URL, token, t.TempDir(),
		"--json", "--idempotency-key", "scheduler-lease-instance-hidden-00001",
		"remote", "placement", "scheduler-lease", "--input", claimInput, "--instance", "client-web-001",
	)
	if hiddenClaimErr == nil || !strings.Contains(hiddenClaimStderr, "no scheduler lease request was sent") {
		t.Fatalf("hidden instance scheduler lease claim escaped pair guard: stderr=%q err=%v", hiddenClaimStderr, hiddenClaimErr)
	}
	assertSchedulerLeaseProjectionReadOnlyPair(t, requestOrder[hiddenClaimStart:])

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
	renewalStart := len(requestOrder)
	renewalOutput, renewalStderr, err := runForgeRuntimeCLI(
		t, executable, server.URL, token, t.TempDir(),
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
	assertSchedulerLeaseProjectionRequestOrder(t, requestOrder[renewalStart:], schedulerSelectionLeaseRenewalPath)

	hiddenRenewalStart := len(requestOrder)
	_, hiddenRenewalStderr, hiddenRenewalErr := runForgeRuntimeCLI(
		t, executable, server.URL, token, t.TempDir(),
		"--json", "--idempotency-key", "scheduler-lease-instance-hidden-renew-00001",
		"remote", "placement", "scheduler-lease-renew", "--input", renewalInput, "--instance", "client-web-001",
	)
	if hiddenRenewalErr == nil || !strings.Contains(hiddenRenewalStderr, "no scheduler lease renewal request was sent") {
		t.Fatalf("hidden instance scheduler lease renewal escaped pair guard: stderr=%q err=%v", hiddenRenewalStderr, hiddenRenewalErr)
	}
	assertSchedulerLeaseProjectionReadOnlyPair(t, requestOrder[hiddenRenewalStart:])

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
	releaseStart := len(requestOrder)
	releaseOutput, releaseStderr, err := runForgeRuntimeCLI(
		t, executable, server.URL, token, t.TempDir(),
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
	assertSchedulerLeaseProjectionRequestOrder(t, requestOrder[releaseStart:], schedulerSelectionLeaseReleasePath)

	hiddenReleaseStart := len(requestOrder)
	_, hiddenReleaseStderr, hiddenReleaseErr := runForgeRuntimeCLI(
		t, executable, server.URL, token, t.TempDir(),
		"--json", "--idempotency-key", "scheduler-lease-instance-hidden-release-00001",
		"remote", "placement", "scheduler-lease-release", "--input", releaseInput, "--instance", "client-web-001",
	)
	if hiddenReleaseErr == nil || !strings.Contains(hiddenReleaseStderr, "no scheduler lease release request was sent") {
		t.Fatalf("hidden instance scheduler lease release escaped pair guard: stderr=%v err=%v", hiddenReleaseStderr, hiddenReleaseErr)
	}
	assertSchedulerLeaseProjectionReadOnlyPair(t, requestOrder[hiddenReleaseStart:])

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
	tuiClaimStart := len(requestOrder)
	runForgeRuntimeSchedulerLeaseRemoteTUIWithClientInstance(
		t, executable, server.URL, token, tuiClaimInput, "client-tui-001", "device-b", "runner-b",
		true,
	)
	assertSchedulerLeaseProjectionRequestOrder(t, requestOrder[tuiClaimStart:], schedulerSelectionLeasePath)

	// A foreign instance still reads the same pair, then stops before the
	// lease POST.  The TUI must expose the local display-filter rejection and
	// never turn that observation into an authorization attempt.
	tuiHiddenStart := len(requestOrder)
	foreignTUIOutput := runForgeRuntimeSchedulerLeaseRemoteTUIWithClientInstance(
		t, executable, server.URL, token, tuiClaimInput, "client-web-001", "device-b", "runner-b", false,
	)
	if !strings.Contains(foreignTUIOutput, "not declared") ||
		!strings.Contains(foreignTUIOutput, "No request was sent.") {
		t.Fatalf("hidden instance scheduler lease TUI was not rejected locally: %q", foreignTUIOutput)
	}
	assertSchedulerLeaseProjectionReadOnlyPair(t, requestOrder[tuiHiddenStart:])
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
