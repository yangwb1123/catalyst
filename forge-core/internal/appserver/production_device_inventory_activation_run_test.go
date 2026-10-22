package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/deviceidentity"
	"forgeos/forge-core/internal/deviceinventory"
	"forgeos/forge-core/internal/deviceplacement"
	model "forgeos/forge-core/internal/runtimebridge/model"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRunAcceptedInventoryActivationMountsOwnerScopedDeviceRoute(t *testing.T) {
	issuer, ssoClient, _, token, closeSnaplink := startSnaplinkForgeTestIssuer(t)
	t.Cleanup(closeSnaplink)

	root := privateTestParent(t)
	stateDir := filepath.Join(root, "app-state-activated")
	runtimeStateDir := filepath.Join(root, "runtime-state-activated")
	if err := os.Mkdir(runtimeStateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	runtimeExecutable := filepath.Join(root, "forge-runtime-activated")
	if configuredRuntime := os.Getenv("FORGE_RUNTIME_BIN"); configuredRuntime != "" {
		runtimeExecutable = configuredRuntime
		initializeRuntimeHubForIntegration(t, runtimeExecutable, runtimeStateDir)
	} else if err := os.WriteFile(runtimeExecutable, []byte("test runtime"), 0o700); err != nil {
		t.Fatal(err)
	}
	owner := deviceidentity.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant}
	first := lifecycleRegistrySourceState(t, owner, "device-a", "runner-a", 1)
	second := lifecycleRegistrySourceState(t, owner, "device-b", "runner-b", 1)
	second.Inventory.Runner.Liveness = "offline"
	registryPath := writeLifecycleRegistrySourceFile(t, owner, []deviceinventory.PersistedEnrollmentHeartbeatLifecycleState{second, first})
	clientInstancePath := writeClientInstanceSessionViewSourceFile(t, owner)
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
		DeviceFabricActivation:               ptrDeviceFabricRequest(acceptedInventoryActivation()),
		DeviceInventoryLifecycleRegistryFile: registryPath,
		DeviceClientInstanceSessionViewFile:  clientInstancePath,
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
		t.Fatalf("activated server failed before readiness: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("activated server did not announce readiness")
	}
	t.Cleanup(func() {
		cancel()
		if err := waitResult(t, result); err != nil {
			t.Error(err)
		}
	})

	request, err := http.NewRequest(http.MethodGet, ready.Listen+deviceInventoryReadCandidatePath, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("activated production inventory status=%d body=%q", response.StatusCode, body)
	}
	var inventory deviceplacement.SessionDeviceObservationInventory
	if err := json.Unmarshal(body, &inventory); err != nil {
		t.Fatalf("decode activated production inventory: %v body=%q", err, body)
	}
	if err := deviceplacement.ValidateSessionDeviceObservationInventory(inventory); err != nil {
		t.Fatalf("validate activated production inventory: %v", err)
	}
	if inventory.Owner != (deviceplacement.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant}) ||
		len(inventory.Devices) != 2 || inventory.ExecutionAuthorized || inventory.ReservationCreated || inventory.DispatchPerformed {
		t.Fatalf("activated production inventory=%#v", inventory)
	}

	request, err = http.NewRequest(http.MethodGet, ready.Listen+lifecycleRegistryCandidatePath, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err = (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err = io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("activated production lifecycle registry status=%d body=%q", response.StatusCode, body)
	}
	var lifecycle lifecycleRegistryCandidateEnvelope
	if err := json.Unmarshal(body, &lifecycle); err != nil {
		t.Fatalf("decode activated production lifecycle registry: %v", err)
	}
	if lifecycle.Owner.Issuer != issuer || lifecycle.Owner.Subject != snaplinkForgeTestUser ||
		lifecycle.Owner.TenantID != snaplinkForgeTestTenant || len(lifecycle.States) != 2 {
		t.Fatalf("activated production lifecycle registry=%#v", lifecycle)
	}

	var inventoryV2 deviceplacement.SessionDeviceObservationInventoryV2
	request, err = http.NewRequest(http.MethodGet, ready.Listen+deviceInventoryReadCandidateV2Path, nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err = (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err = io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("activated production inventory v2 status=%d body=%q", response.StatusCode, body)
	}
	if err := json.Unmarshal(body, &inventoryV2); err != nil {
		t.Fatalf("decode activated production inventory v2: %v body=%q", err, body)
	}
	if err := deviceplacement.ValidateSessionDeviceObservationInventoryV2(inventoryV2); err != nil {
		t.Fatalf("validate activated production inventory v2: %v", err)
	}
	if inventoryV2.Owner.Subject != snaplinkForgeTestUser || len(inventoryV2.Devices) != 2 ||
		inventoryV2.ExecutionAuthorized || inventoryV2.ReservationCreated || inventoryV2.DispatchPerformed {
		t.Fatalf("activated production inventory v2=%#v", inventoryV2)
	}

	request, err = http.NewRequest(
		http.MethodPost, ready.Listen+devicePlacementRegistryCandidatePath,
		strings.NewReader(registryPlacementRequirementsBody(t)),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response, err = (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err = io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("activated production registry placement status=%d body=%q", response.StatusCode, body)
	}
	var placement deviceplacement.PersistedInventoryPlacementV2Evaluation
	if err := json.Unmarshal(body, &placement); err != nil {
		t.Fatalf("decode activated production registry placement: %v body=%q", err, body)
	}
	if !validDevicePlacementRegistryCandidateResult(
		placement,
		model.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
		placement.EvaluatedAtMS,
	) || len(placement.Decisions) != 2 || placement.SelectedDeviceID != nil || placement.SelectedInstanceID != nil ||
		placement.Authority != (deviceplacement.PersistedInventoryPlacementBatchAuthority{}) {
		t.Fatalf("activated production registry placement=%#v", placement)
	}

	for _, path := range []string{clientInstanceSessionViewCandidatePath, clientInstanceResourceViewCandidatePath} {
		request, err := http.NewRequest(http.MethodGet, ready.Listen+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != http.StatusOK {
			t.Fatalf("activated production client-instance path=%s status=%d body=%q", path, response.StatusCode, body)
		}
		if path == clientInstanceSessionViewCandidatePath {
			var view deviceplacement.ClientInstanceSessionViewObservation
			if err := json.Unmarshal(body, &view); err != nil {
				t.Fatalf("decode activated production session view: %v", err)
			}
			if err := view.Validate(); err != nil || len(view.Instances) != 5 || view.Owner.Subject != snaplinkForgeTestUser {
				t.Fatalf("activated production session view=%#v err=%v", view, err)
			}
			continue
		}
		var view deviceplacement.ClientInstanceResourceViewObservation
		if err := json.Unmarshal(body, &view); err != nil {
			t.Fatalf("decode activated production resource view: %v", err)
		}
		if err := view.Validate(); err != nil || len(view.Instances) != 5 || len(view.Devices) != 2 || view.Authority.ExecutionAuthorized || view.Authority.DispatchPerformed {
			t.Fatalf("activated production resource view=%#v err=%v", view, err)
		}
	}

	var acceptedFirstConversationID, acceptedSecondConversationID string
	if executable := os.Getenv("FORGE_RUNTIME_BIN"); executable != "" {
		activatedInventoryV2 := inventoryV2
		activatedInventoryV2.EvaluatedAtMS = 0
		runForgeRuntimeDeviceInventoryV2CandidateE2EWithToken(t, ready.Listen, token, activatedInventoryV2)
		runForgeRuntimeLifecycleRegistryRemoteCLI(t, executable, ready.Listen, token, issuer)
		runForgeRuntimeLifecycleRegistryRemoteTUI(t, executable, ready.Listen, token, issuer)
		runForgeRuntimeRegistryPlacementRemoteCLI(
			t,
			executable,
			ready.Listen,
			token,
			model.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
		)
		runForgeRuntimeClientInstanceSessionViewRemoteCLI(t, executable, ready.Listen, token)
		runForgeRuntimeClientInstanceResourceViewRemoteCLI(t, executable, ready.Listen, token)
	}
	if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
		runForgeConsoleClientInstanceSessionViewE2EWithToken(
			t, ready.Listen, token, issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant,
		)
		runForgeConsoleClientInstanceResourceViewE2EWithGenericResources(
			t, ready.Listen, token, issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant,
		)
		runForgeConsoleLifecycleRegistryE2EWithToken(
			t, ready.Listen, token, issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant,
		)
		runForgeConsoleRegistryPlacementE2EWithToken(
			t, ready.Listen, token, issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant,
		)
		runForgeConsoleAcceptedDeviceInventoryE2EWithToken(
			t, ready.Listen, token, issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant,
		)
		runForgeConsoleAcceptedDeviceInventoryGateE2EWithToken(
			t, ready.Listen, token, issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant,
		)
		if executable := os.Getenv("FORGE_RUNTIME_BIN"); executable != "" {
			httpClient := &http.Client{Timeout: 20 * time.Second}
			first := createSharedConversationAsClientA(t, httpClient, ready.Listen, token)
			second := createProjectionConversation(t, httpClient, ready.Listen, token)
			acceptedFirstConversationID = first.ID
			acceptedSecondConversationID = second.ID
			writeClientInstanceSessionViewSourceFileAtPath(t, clientInstancePath, owner, []deviceplacement.ClientInstanceSessionViewInstance{
				{InstanceID: "client-cli-001", ClientKind: deviceplacement.ClientKindCLI, SessionIDs: []string{first.ID, second.ID}, ObservedAtMS: 200500, Status: "active"},
				{InstanceID: "client-tui-001", ClientKind: deviceplacement.ClientKindTUI, SessionIDs: []string{second.ID}, ObservedAtMS: 200500, Status: "active"},
				{InstanceID: "client-web-001", ClientKind: deviceplacement.ClientKindWeb, SessionIDs: []string{first.ID}, ObservedAtMS: 200500, Status: "active"},
				{InstanceID: "client-app-001", ClientKind: deviceplacement.ClientKindApp, SessionIDs: []string{first.ID}, ObservedAtMS: 200500, Status: "active"},
				{InstanceID: "client-mobile-001", ClientKind: deviceplacement.ClientKindMobile, SessionIDs: []string{second.ID}, ObservedAtMS: 200500, Status: "active"},
			})
			productionOwner := deviceplacement.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant}
			for _, projection := range []struct {
				name       string
				instanceID string
				visible    model.Conversation
				hidden     model.Conversation
				prompt     string
			}{
				{name: "web", instanceID: "client-web-001", visible: first, hidden: second, prompt: "Prompt from accepted production Web instance"},
				{name: "app", instanceID: "client-app-001", visible: first, hidden: second, prompt: "Prompt from accepted production desktop App instance"},
				{name: "mobile", instanceID: "client-mobile-001", visible: second, hidden: first, prompt: "Prompt from accepted production Mobile instance"},
			} {
				t.Run("production_"+projection.name+"_prompt", func(t *testing.T) {
					runForgeConsoleClientInstanceSessionProjectionE2EWithToken(
						t, ready.Listen, token, productionOwner, projection.instanceID,
						projection.visible, projection.hidden, projection.prompt,
					)
				})
			}
			tuiOutput := runForgeRuntimeClientInstanceProjectionTUI(t, executable, ready.Listen, token, second.ID)
			if !strings.Contains(tuiOutput, `Client-instance filter set to "client-tui-001"`) ||
				!strings.Contains(tuiOutput, "Prompt stored. No Run was started.") ||
				!strings.Contains(tuiOutput, "Prompt submitted from client-instance TUI") {
				t.Fatalf("accepted production TUI omitted instance filter or Prompt receipt: %q", tuiOutput)
			}
			cliSessionsOutput, cliSessionsStderr, err := runForgeRuntimeCLI(
				t, executable, ready.Listen, token, t.TempDir(),
				"--json", "remote", "sessions", "list", "--instance", "client-cli-001",
			)
			if err != nil {
				t.Fatalf("accepted production CLI instance session read failed: stderr=%q stdout=%q err=%v", cliSessionsStderr, cliSessionsOutput, err)
			}
			var cliSessions model.OwnedConversationPage
			if err := json.Unmarshal([]byte(cliSessionsOutput), &cliSessions); err != nil {
				t.Fatalf("decode accepted production CLI instance sessions: %v stdout=%q", err, cliSessionsOutput)
			}
			var cliExpectedVersion uint64
			for _, entry := range cliSessions.Conversations {
				if entry.Conversation.ID == first.ID {
					cliExpectedVersion = entry.AggregateVersion
					break
				}
			}
			if cliExpectedVersion == 0 {
				t.Fatalf("accepted production CLI instance session page omitted %q: %#v", first.ID, cliSessions)
			}
			cliOutput, cliStderr, err := runForgeRuntimeCLI(
				t, executable, ready.Listen, token, t.TempDir(),
				"--json", "--idempotency-key", "accepted-production-cli-prompt",
				"remote", "prompts", "add", first.ID, "--expected-version", strconv.FormatUint(cliExpectedVersion, 10),
				"--instance", "client-cli-001", "Prompt from accepted production CLI instance",
			)
			if err != nil || !strings.Contains(cliOutput, "Prompt from accepted production CLI instance") {
				t.Fatalf("accepted production CLI Prompt failed: stderr=%q stdout=%q err=%v", cliStderr, cliOutput, err)
			}
			for _, expected := range []struct {
				conversationID string
				prompt         string
			}{
				{conversationID: first.ID, prompt: "Prompt from accepted production Web instance"},
				{conversationID: first.ID, prompt: "Prompt from accepted production desktop App instance"},
				{conversationID: first.ID, prompt: "Prompt from accepted production CLI instance"},
				{conversationID: second.ID, prompt: "Prompt from accepted production Mobile instance"},
				{conversationID: second.ID, prompt: "Prompt submitted from client-instance TUI"},
			} {
				output, stderr, err := runForgeRuntimeCLI(
					t, executable, ready.Listen, token, t.TempDir(),
					"--json", "remote", "prompts", "list", expected.conversationID,
				)
				if err != nil {
					t.Fatalf("accepted production Prompt read failed: stderr=%q stdout=%q err=%v", stderr, output, err)
				}
				var history model.ConversationPromptPage
				if err := json.Unmarshal([]byte(output), &history); err != nil ||
					history.ConversationID != expected.conversationID || !promptPageContains(history, expected.prompt) {
					t.Fatalf("accepted production Prompt history=%#v stdout=%q decode=%v", history, output, err)
				}
			}
			liveTUIOutput := runForgeRuntimeClientInstanceLiveRefreshPromptE2EWithToken(
				t, executable, ready.Listen, token, clientInstancePath, owner, second.ID,
			)
			// Restore the canonical five-instance image before the later Gate
			// refresh starts its own before/after assertion.
			writeClientInstanceSessionViewSourceFileAtPath(t, clientInstancePath, owner, []deviceplacement.ClientInstanceSessionViewInstance{
				{InstanceID: "client-cli-001", ClientKind: deviceplacement.ClientKindCLI, SessionIDs: []string{first.ID, second.ID}, ObservedAtMS: 200500, Status: "active"},
				{InstanceID: "client-tui-001", ClientKind: deviceplacement.ClientKindTUI, SessionIDs: []string{second.ID}, ObservedAtMS: 200500, Status: "active"},
				{InstanceID: "client-web-001", ClientKind: deviceplacement.ClientKindWeb, SessionIDs: []string{first.ID}, ObservedAtMS: 200500, Status: "active"},
				{InstanceID: "client-app-001", ClientKind: deviceplacement.ClientKindApp, SessionIDs: []string{first.ID}, ObservedAtMS: 200500, Status: "active"},
				{InstanceID: "client-mobile-001", ClientKind: deviceplacement.ClientKindMobile, SessionIDs: []string{second.ID}, ObservedAtMS: 200500, Status: "idle"},
			})
			for _, want := range []string{
				"Selected client-instance/session-view refreshed.",
				`Client-instance filter set to "client-tui-live-002"`,
				"Opened session",
				"Prompt stored. No Run was started.",
				"Prompt submitted after client-instance refresh",
			} {
				if !strings.Contains(liveTUIOutput, want) {
					t.Fatalf("accepted production live client-instance TUI omitted %q: %q", want, liveTUIOutput)
				}
			}
			livePromptOutput, livePromptStderr, err := runForgeRuntimeCLI(
				t, executable, ready.Listen, token, t.TempDir(),
				"--json", "remote", "prompts", "list", second.ID,
			)
			if err != nil {
				t.Fatalf("accepted production live-refresh Prompt read failed: stderr=%q stdout=%q err=%v", livePromptStderr, livePromptOutput, err)
			}
			var livePromptHistory model.ConversationPromptPage
			if err := json.Unmarshal([]byte(livePromptOutput), &livePromptHistory); err != nil ||
				!promptPageContains(livePromptHistory, "Prompt submitted after client-instance refresh") {
				t.Fatalf("accepted production live-refresh Prompt history=%#v stdout=%q decode=%v", livePromptHistory, livePromptOutput, err)
			}
			externalTUIOutput := runForgeRuntimeClientInstanceExternalPromptConvergenceE2EWithToken(
				t, executable, ready.Listen, token, clientInstancePath, owner, second.ID,
			)
			for _, want := range []string{
				`Client-instance filter set to "client-tui-live-005"`,
				"Opened session",
				"Prompt history refreshed for the selected session.",
				"Prompt from external Runtime CLI after client-instance refresh",
			} {
				if !strings.Contains(externalTUIOutput, want) {
					t.Fatalf("accepted production external Prompt convergence omitted %q: %q", want, externalTUIOutput)
				}
			}
			writeClientInstanceSessionViewSourceFileAtPath(
				t,
				clientInstancePath,
				owner,
				clientInstanceLiveRefreshRowsForConversations("006", first.ID, second.ID),
			)
			runForgeConsoleClientInstanceExternalPromptConvergenceE2EWithToken(
				t,
				ready.Listen,
				token,
				executable,
				model.Owner{Issuer: issuer, Subject: snaplinkForgeTestUser, TenantID: snaplinkForgeTestTenant},
				first.ID,
				"client-web-live-006",
				"Prompt from external Runtime CLI through the Console Gate",
			)
			writeClientInstanceSessionViewSourceFileAtPath(t, clientInstancePath, owner, []deviceplacement.ClientInstanceSessionViewInstance{
				{InstanceID: "client-cli-001", ClientKind: deviceplacement.ClientKindCLI, SessionIDs: []string{first.ID, second.ID}, ObservedAtMS: 200500, Status: "active"},
				{InstanceID: "client-tui-001", ClientKind: deviceplacement.ClientKindTUI, SessionIDs: []string{second.ID}, ObservedAtMS: 200500, Status: "active"},
				{InstanceID: "client-web-001", ClientKind: deviceplacement.ClientKindWeb, SessionIDs: []string{first.ID}, ObservedAtMS: 200500, Status: "active"},
				{InstanceID: "client-app-001", ClientKind: deviceplacement.ClientKindApp, SessionIDs: []string{first.ID}, ObservedAtMS: 200500, Status: "active"},
				{InstanceID: "client-mobile-001", ClientKind: deviceplacement.ClientKindMobile, SessionIDs: []string{second.ID}, ObservedAtMS: 200500, Status: "idle"},
			})
		}
	}
	if executable := os.Getenv("FORGE_RUNTIME_BIN"); executable != "" {
		runForgeRuntimePersistedInventoryV2TUILiveRefreshE2EWithToken(
			t, executable, ready.Listen, token, registryPath, owner,
		)
		if os.Getenv("FORGE_CONSOLE_E2E") == "1" {
			runAcceptedInventoryConsoleGateRefresh(
				t, executable, ready.Listen, token, issuer, registryPath, clientInstancePath,
				acceptedSecondConversationID, acceptedFirstConversationID, owner,
			)
		}
		runForgeRuntimeClientInstanceViewsTUILiveRefreshE2EWithToken(
			t, executable, ready.Listen, token, clientInstancePath, owner,
		)
		runForgeRuntimeClientInstanceViewsCLIRefreshE2EWithToken(
			t, executable, ready.Listen, token, clientInstancePath, owner,
		)
		if acceptedFirstConversationID != "" && acceptedSecondConversationID != "" {
			runForgeRuntimeClientInstanceCLIPromptAfterRefreshE2EWithToken(
				t,
				executable,
				ready.Listen,
				token,
				clientInstancePath,
				owner,
				acceptedFirstConversationID,
			)
		}
	}
}
