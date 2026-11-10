package appserver

import (
	"encoding/json"
	"forgeos/forge-core/internal/deviceidentity"
	inventorylifecycle "forgeos/forge-core/internal/deviceinventory/lifecycle"
	placementclient "forgeos/forge-core/internal/deviceplacement/client"
	"forgeos/forge-core/internal/runtimebridge/model"
	"strconv"
	"strings"
	"testing"
)

func clientInstanceLiveRefreshRows(suffix string) []placementclient.ClientInstanceSessionViewInstance {
	return clientInstanceLiveRefreshRowsForConversations(suffix, "conversation-a", "conversation-b")
}

func clientInstanceLiveRefreshRowsForConversations(
	suffix, firstConversationID, secondConversationID string,
) []placementclient.ClientInstanceSessionViewInstance {
	return []placementclient.ClientInstanceSessionViewInstance{
		{InstanceID: "client-cli-live-" + suffix, ClientKind: placementclient.ClientKindCLI, SessionIDs: []string{firstConversationID, secondConversationID}, ObservedAtMS: 201500, Status: "active"},
		{InstanceID: "client-tui-live-" + suffix, ClientKind: placementclient.ClientKindTUI, SessionIDs: []string{secondConversationID}, ObservedAtMS: 201500, Status: "active"},
		{InstanceID: "client-web-live-" + suffix, ClientKind: placementclient.ClientKindWeb, SessionIDs: []string{firstConversationID}, ObservedAtMS: 201500, Status: "active"},
		{InstanceID: "client-app-live-" + suffix, ClientKind: placementclient.ClientKindApp, SessionIDs: []string{firstConversationID}, ObservedAtMS: 201500, Status: "active"},
		{InstanceID: "client-mobile-live-" + suffix, ClientKind: placementclient.ClientKindMobile, SessionIDs: []string{secondConversationID}, ObservedAtMS: 201500, Status: "active"},
	}
}

func runForgeRuntimeClientInstanceViewsCLIRefreshE2EWithToken(
	t *testing.T,
	executable, apiURL, accessToken, clientInstancePath string,
	owner deviceidentity.Owner,
) {
	t.Helper()
	writeClientInstanceSessionViewSourceFileAtPath(t, clientInstancePath, owner, clientInstanceLiveRefreshRows("003"))

	sessionOutput, sessionStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, accessToken, t.TempDir(),
		"--json", "remote", "client-instances", "session-view",
	)
	if err != nil {
		t.Fatalf("live client-instance session CLI refresh failed: stderr=%q stdout=%q err=%v", sessionStderr, sessionOutput, err)
	}
	var sessionView placementclient.ClientInstanceSessionViewObservation
	if err := json.Unmarshal([]byte(sessionOutput), &sessionView); err != nil {
		t.Fatalf("decode live client-instance session CLI refresh: %v stdout=%q", err, sessionOutput)
	}
	if err := sessionView.Validate(); err != nil || len(sessionView.Instances) != 5 ||
		sessionView.Instances[0].InstanceID != "client-app-live-003" ||
		sessionView.Instances[4].InstanceID != "client-web-live-003" {
		t.Fatalf("live client-instance session CLI refresh=%#v err=%v", sessionView, err)
	}

	resourceOutput, resourceStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, accessToken, t.TempDir(),
		"--json", "remote", "client-instances", "resource-view",
	)
	if err != nil {
		t.Fatalf("live client-instance resource CLI refresh failed: stderr=%q stdout=%q err=%v", resourceStderr, resourceOutput, err)
	}
	var resourceView placementclient.ClientInstanceResourceViewObservation
	if err := json.Unmarshal([]byte(resourceOutput), &resourceView); err != nil {
		t.Fatalf("decode live client-instance resource CLI refresh: %v stdout=%q", err, resourceOutput)
	}
	if err := resourceView.Validate(); err != nil || len(resourceView.Instances) != 5 || len(resourceView.Devices) != 2 ||
		resourceView.Instances[0].InstanceID != "client-app-live-003" ||
		resourceView.Instances[4].InstanceID != "client-web-live-003" ||
		resourceView.Devices[0].DeviceID != "device-a" {
		t.Fatalf("live client-instance resource CLI refresh=%#v err=%v", resourceView, err)
	}
}

func runForgeRuntimeClientInstanceCLIPromptAfterRefreshE2EWithToken(
	t *testing.T,
	executable, apiURL, accessToken, clientInstancePath string,
	owner deviceidentity.Owner,
	conversationID string,
) {
	t.Helper()
	const prompt = "Prompt from Runtime CLI after client-instance refresh"
	writeClientInstanceSessionViewSourceFileAtPath(
		t,
		clientInstancePath,
		owner,
		clientInstanceLiveRefreshRowsForConversations("004", conversationID, conversationID+"-other"),
	)

	expectedVersion := clientInstanceRefreshPromptVersion(t, executable, apiURL, accessToken, conversationID)
	promptOutput, promptStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, accessToken, t.TempDir(),
		"--json", "--idempotency-key", "accepted-production-live-cli-prompt",
		"remote", "prompts", "add", conversationID,
		"--expected-version", strconv.FormatUint(expectedVersion, 10),
		"--instance", "client-cli-live-004", prompt,
	)
	if err != nil || !strings.Contains(promptOutput, prompt) {
		t.Fatalf("live client-instance CLI Prompt failed: stderr=%q stdout=%q err=%v", promptStderr, promptOutput, err)
	}
	historyOutput, historyStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, accessToken, t.TempDir(),
		"--json", "remote", "prompts", "list", conversationID,
	)
	if err != nil {
		t.Fatalf("live client-instance CLI Prompt history read failed: stderr=%q stdout=%q err=%v", historyStderr, historyOutput, err)
	}
	var history model.ConversationPromptPage
	if err := json.Unmarshal([]byte(historyOutput), &history); err != nil ||
		!promptPageContains(history, prompt) {
		t.Fatalf("live client-instance CLI Prompt history=%#v stdout=%q decode=%v", history, historyOutput, err)
	}
}

func clientInstanceRefreshPromptVersion(t *testing.T, executable, apiURL, accessToken, conversationID string) uint64 {
	t.Helper()
	sessionOutput, sessionStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, accessToken, t.TempDir(),
		"--json", "remote", "sessions", "list", "--instance", "client-cli-live-004",
	)
	if err != nil {
		t.Fatalf("live client-instance CLI Prompt session read failed: stderr=%q stdout=%q err=%v", sessionStderr, sessionOutput, err)
	}
	var sessions model.OwnedConversationPage
	if err := json.Unmarshal([]byte(sessionOutput), &sessions); err != nil {
		t.Fatalf("decode live client-instance CLI Prompt sessions: %v stdout=%q", err, sessionOutput)
	}
	var expectedVersion uint64
	for _, entry := range sessions.Conversations {
		if entry.Conversation.ID == conversationID {
			expectedVersion = entry.AggregateVersion
			break
		}
	}
	if expectedVersion == 0 {
		t.Fatalf("live client-instance CLI Prompt session page omitted %q: %#v", conversationID, sessions)
	}
	return expectedVersion
}

func lifecycleRegistrySourceStateRevision(
	t *testing.T,
	owner deviceidentity.Owner,
	deviceID, instanceID string,
	revision uint64,
) inventorylifecycle.PersistedEnrollmentHeartbeatLifecycleState {
	t.Helper()
	if revision == 0 {
		t.Fatal("lifecycle registry revision must be positive")
	}
	value := lifecycleRegistrySourceState(t, owner, deviceID, instanceID, 1)
	value.Revision = revision
	value.Heartbeat.Revision = revision
	value.Heartbeat.Instance.HeartbeatSequence = revision
	value.Heartbeat.Instance.ServerObservedAtMS += (revision - 1) * 1_000
	value.Heartbeat.Instance.CapabilityLeaseExpiresAtMS += (revision - 1) * 1_000
	value.Inventory.Revision = revision
	value.Inventory.Runner.HeartbeatSequence = revision
	value.Inventory.Runner.ServerObservedAtMS += (revision - 1) * 1_000
	value.Inventory.Runner.CapabilityLeaseExpiresAtMS += (revision - 1) * 1_000
	return value
}
