package appserver

import (
	"encoding/json"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
	"forgeos/forge-core/internal/runtimebridge/model"
	"os"
	"path/filepath"
	"testing"
)

func runAcceptedInventoryConsoleGateRefresh(
	t *testing.T,
	executable, apiURL, token, issuer, registryPath, clientInstancePath, conversationID, firstConversationID string,
	owner deviceidentity.Owner,
) {
	t.Helper()
	updated := lifecycleRegistrySourceStateRevision(t, owner, "device-a", "runner-a", 3)
	second := lifecycleRegistrySourceState(t, owner, "device-b", "runner-b", 1)
	updatedPath := filepath.Join(t.TempDir(), "accepted-inventory-gate-refresh.json")
	writeLifecycleRegistrySourceFileAtPath(t, updatedPath, owner,
		[]inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState{second, updated})
	updatedJSON, err := os.ReadFile(updatedPath)
	if err != nil {
		t.Fatalf("read accepted inventory Gate refresh image: %v", err)
	}
	updatedClientPath := filepath.Join(t.TempDir(), "accepted-client-instance-gate-refresh.json")
	writeClientInstanceSessionViewSourceFileAtPath(
		t,
		updatedClientPath,
		owner,
		clientInstanceLiveRefreshRowsForConversations("002", firstConversationID, conversationID),
	)
	updatedClientJSON, err := os.ReadFile(updatedClientPath)
	if err != nil {
		t.Fatalf("read accepted client-instance Gate refresh image: %v", err)
	}
	runForgeConsoleAcceptedDeviceInventoryGateE2EWithToken(
		t, apiURL, token, issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant,
		acceptedInventoryGateRefreshInput{
			registryPath:                   registryPath,
			updatedJSON:                    string(updatedJSON),
			marker:                         "Persisted counters: revision 3 · generation 1 · heartbeat 3",
			clientInstancePath:             clientInstancePath,
			updatedClientInstanceJSON:      string(updatedClientJSON),
			expectedResourceRefreshMarker:  "state: revision=3 · generation=1 · heartbeat=3",
			expectedResourceInstanceMarker: "client-web-live-002",
			promptConversationID:           conversationID,
			promptInstanceBefore:           "client-tui-001",
			promptInstanceAfter:            "client-tui-live-002",
			promptContent:                  "Prompt from Console after client-instance refresh",
		},
	)
	runForgeConsoleInventoryRefreshConvergenceE2EWithToken(
		t, apiURL, token, issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant,
		3, 1, 3,
	)
	assertAcceptedInventoryConsolePromptHistory(t, executable, apiURL, token, conversationID)
}

// assertAcceptedInventoryConsolePromptHistory proves the Console write is
// visible to the Go client after the client-instance refresh.
func assertAcceptedInventoryConsolePromptHistory(
	t *testing.T, executable, apiURL, token, conversationID string,
) {
	t.Helper()
	promptOutput, promptStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, token, t.TempDir(),
		"--json", "remote", "prompts", "list", conversationID,
	)
	if err != nil {
		t.Fatalf("accepted production Console live-refresh Prompt read failed: stderr=%q stdout=%q err=%v", promptStderr, promptOutput, err)
	}
	var promptHistory model.ConversationPromptPage
	if err := json.Unmarshal([]byte(promptOutput), &promptHistory); err != nil ||
		!promptPageContains(promptHistory, "Prompt from Console after client-instance refresh") {
		t.Fatalf("accepted production Console live-refresh Prompt history=%#v stdout=%q decode=%v", promptHistory, promptOutput, err)
	}
}
