package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/deviceplacement"
	placementowner "forgeos/forge-core/internal/deviceplacement/owner"
	placementrunner "forgeos/forge-core/internal/deviceplacement/runner"
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
	"forgeos/forge-core/internal/runtimebridge/runmodel"
	"net/http"
	"os/exec"
	"testing"
	"time"
)

func assertForgeConsoleBrowserRunObservationRequests(
	t *testing.T, requests []recordedConversationRequest, conversationID, runID string,
	expectSessionObservation, expectReceiptPreview bool,
) {
	t.Helper()
	want := map[recordedConversationRequest]bool{
		{method: http.MethodGet, path: conversationCollectionPath, query: "limit=50"}:                                         true,
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/prompts", query: "limit=100"}:    true,
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/runs", query: "limit=25"}:        true,
		{method: http.MethodGet, path: conversationCollectionPath + "/" + conversationID + "/runs/" + runID + "/observation"}: true,
	}
	timelinePath := conversationCollectionPath + "/" + conversationID + "/runs/" + runID + "/timeline"
	receiptPreviewRequest := recordedConversationRequest{
		method: http.MethodPost,
		path:   conversationCollectionPath + "/" + conversationID + "/runs/" + runID + "/runner-receipt-observation/preview",
	}
	sessionObservationRequest := recordedConversationRequest{
		method: http.MethodPost,
		path:   conversationCollectionPath + "/" + conversationID + "/runs/" + runID + "/device-observation/preview",
	}
	seen, timelineAfter, sessionObservationCount, receiptPreviewCount := scanForgeConsoleBrowserRunObservationRequests(
		t, requests, want, timelinePath, sessionObservationRequest, receiptPreviewRequest, expectSessionObservation, expectReceiptPreview)
	if len(timelineAfter) < 2 || timelineAfter[0] != 0 || timelineAfter[1] == 0 {
		t.Fatalf("Forge browser Run timeline resume cursors=%#v; want [0, positive, ...]", timelineAfter)
	}
	for _, sequence := range timelineAfter[1:] {
		if sequence == 0 {
			t.Fatalf("Forge browser Run timeline replayed a zero cursor after resume: %#v", timelineAfter)
		}
	}
	for request := range want {
		if !seen[request] {
			t.Fatalf("Forge browser omitted Run observation request %#v; observed %#v", request, requests)
		}
	}
	if expectSessionObservation && sessionObservationCount != 1 {
		t.Fatalf("Forge browser session device observation POST count=%d want=1; observed %#v", sessionObservationCount, requests)
	}
	if expectReceiptPreview && receiptPreviewCount != 1 {
		t.Fatalf("Forge browser receipt preview POST count=%d want=1; observed %#v", receiptPreviewCount, requests)
	}
}

func scanForgeConsoleBrowserRunObservationRequests(t *testing.T, requests []recordedConversationRequest, want map[recordedConversationRequest]bool, timelinePath string, sessionObservationRequest, receiptPreviewRequest recordedConversationRequest, expectSessionObservation, expectReceiptPreview bool) (map[recordedConversationRequest]bool, []uint64, int, int) {
	t.Helper()
	seen := make(map[recordedConversationRequest]bool, len(want))
	sessionObservationCount := 0
	receiptPreviewCount := 0
	var timelineAfter []uint64
	for _, request := range requests {
		if request.path == conversationChangesPath {
			if request.method != http.MethodGet || request.query != "after_cursor=0&limit=128" {
				t.Fatalf("unexpected Forge browser change-feed request %#v", request)
			}
			continue
		}
		if request.path == timelinePath {
			if request.method != http.MethodGet {
				t.Fatalf("unexpected Forge browser Run timeline request %#v", request)
			}
			sequence, ok := parseCursorQuery(request.query, "after_sequence")
			if !ok {
				t.Fatalf("unexpected Forge browser Run timeline cursor %#v", request)
			}
			timelineAfter = append(timelineAfter, sequence)
			continue
		}
		if expectSessionObservation && request == sessionObservationRequest {
			sessionObservationCount++
			continue
		}
		if expectReceiptPreview && request == receiptPreviewRequest {
			receiptPreviewCount++
			continue
		}
		if request.method != http.MethodGet || !want[request] {
			t.Fatalf("unexpected Forge browser Run observation request %#v", request)
		}
		seen[request] = true
	}
	return seen, timelineAfter, sessionObservationCount, receiptPreviewCount
}

func appendSnaplinkRunObservationPrompt(
	t *testing.T, client *http.Client, baseURL, token, conversationID string,
) string {
	t.Helper()
	response := snaplinkConversationRequest(t, client, baseURL, token, http.MethodPost,
		conversationCollectionPath+"/"+conversationID+"/prompts", "run-observation-prompt",
		`{"content":"observe this completed Run","expected_version":1}`)
	var result struct {
		Prompt struct {
			ID             string `json:"id"`
			ConversationID string `json:"conversation_id"`
			Role           string `json:"role"`
		} `json:"prompt"`
		AggregateVersion uint64 `json:"aggregate_version"`
		Replayed         bool   `json:"replayed"`
	}
	if response.StatusCode != http.StatusCreated || !decodeSnaplinkResponse(t, response, &result) ||
		result.Prompt.ID == "" || result.Prompt.ConversationID != conversationID ||
		result.Prompt.Role != "user" || result.AggregateVersion != 2 || result.Replayed {
		t.Fatalf("Run observation Prompt status=%d result=%#v", response.StatusCode, result)
	}
	return result.Prompt.ID
}

func seedSnaplinkDeterministicRun(
	t *testing.T, executable, runtimeState, projectPath, conversationID, promptID string,
) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, executable,
		"--state-dir", runtimeState, "--json", "--idempotency-key", "snaplink-run-observation",
		"-C", projectPath, "run", "start", conversationID, promptID, "--read", "README.md")
	command.Env = []string{}
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("seed deterministic Run: %v: %s", err, output)
	}
	if len(output) == 0 {
		t.Fatal("seed deterministic Run returned no runtime evidence")
	}
}

func snaplinkRunPlacementObservation(t *testing.T, placementInput deviceplacement.Request, sessionBody, conversationID, runID string) placementsession.SessionPlacementObservation {
	t.Helper()
	var sessionObservationInput struct {
		Candidates []placementsession.SessionPlacementCandidate `json:"candidates"`
	}
	if err := json.Unmarshal([]byte(sessionBody), &sessionObservationInput); err != nil {
		t.Fatalf("decode session observation input: %v", err)
	}
	placementObservation, err := placementsession.ObserveSessionPlacement(placementsession.SessionPlacementObservationRequest{
		Owner: placementInput.Owner, ConversationID: conversationID, RunID: runID,
		Placement: placementInput, Candidates: sessionObservationInput.Candidates,
	})
	if err != nil {
		t.Fatalf("bind placement observation to Run: %v", err)
	}
	return placementObservation
}

func snaplinkRunIntentPrompt(conversationID, promptID string, summary runmodel.OwnedRunSummary) placementsession.RunIntentPromptReceipt {
	return placementsession.RunIntentPromptReceipt{
		PromptID: promptID, ConversationID: conversationID, Role: "user",
		AcceptedAtMS: int64(summary.CreatedAtMS), IntentID: "fixture-intent",
		InitialEventID: "fixture-event", InitialEventSequence: 1,
		InitialEventType: "submitted", Replayed: false,
	}
}

func snaplinkRunIntentReference(conversationID, promptID string, summary runmodel.OwnedRunSummary) placementsession.RunIntentRunReference {
	return placementsession.RunIntentRunReference{
		RunID: summary.RunID, ConversationID: conversationID, PromptID: promptID,
		CreatedAtMS: int64(summary.CreatedAtMS), LatestSequence: summary.LatestSequence,
		Status: summary.Status,
	}
}

func snaplinkRunIntentObservationJSON(t *testing.T, owner placementowner.Owner, conversationID, promptID string, summary runmodel.OwnedRunSummary, placement placementsession.SessionPlacementObservation) json.RawMessage {
	t.Helper()
	runIntentObservation, err := placementsession.ObserveRunIntent(placementsession.RunIntentObservationRequest{
		Owner: owner, ConversationID: conversationID,
		Prompt: snaplinkRunIntentPrompt(conversationID, promptID, summary),
		Run:    snaplinkRunIntentReference(conversationID, promptID, summary), Placement: placement,
	})
	if err != nil || !runIntentObservation.PromptRunBindingValid || !runIntentObservation.PlacementObservationBound ||
		!runIntentObservation.PreviewOnly || runIntentObservation.Owner != owner ||
		runIntentObservation.ConversationID != conversationID || runIntentObservation.PromptID != promptID ||
		runIntentObservation.RunID != summary.RunID || runIntentObservation.SelectedDeviceID != nil ||
		runIntentObservation.SelectedInstanceID != nil || runIntentObservation.Authority != (placementsession.SessionPlacementAuthority{}) {
		t.Fatalf("Run/placement observation=%#v err=%v", runIntentObservation, err)
	}
	runIntentObservationJSON, err := json.Marshal(runIntentObservation)
	if err != nil {
		t.Fatalf("encode Run-intent observation for Flutter: %v", err)
	}
	return runIntentObservationJSON
}

type snaplinkRunnerObservationFixture struct {
	observation   placementrunner.RunnerExecutionIntentObservation
	command       placementrunner.RunnerTerminalCommand
	proof         placementrunner.RunnerTerminalLeaseProof
	commandSHA256 string
	json          json.RawMessage
}

func snaplinkRunObservationRunnerCommand(t *testing.T, promptID, runID string) snaplinkRunnerObservationFixture {
	t.Helper()
	const (
		runnerAttemptID = "attempt-1"
		runnerCommandID = "command-1"
		runnerTargetID  = "runner-1"
	)
	runnerIdempotencyKey := runID + ":" + runnerAttemptID + ":" + runnerCommandID
	runnerLeaseProof := placementrunner.RunnerTerminalLeaseProof{
		AttemptID: runnerAttemptID, TargetID: runnerTargetID, Epoch: 1, FencingToken: "fence-001",
	}
	runnerTerminalCommand := placementrunner.RunnerTerminalCommand{
		V: 1, CommandID: runnerCommandID, LeaseProof: runnerLeaseProof,
		IdempotencyKey: runnerIdempotencyKey, WorkspaceRef: "workspace-001",
		Argv: []string{"forge-task", "--prompt-ref", promptID}, TimeoutMS: 5000, MaxOutputBytes: 65536,
	}
	runnerCommandSHA256, err := runnerTerminalCommand.CommandSHA256()
	if err != nil {
		t.Fatalf("compute Runner execution intent command digest: %v", err)
	}
	return snaplinkRunnerObservationFixture{command: runnerTerminalCommand, proof: runnerLeaseProof, commandSHA256: runnerCommandSHA256}
}

func snaplinkRunnerExecutionObservation(t *testing.T, owner placementowner.Owner, conversationID, promptID string, summary runmodel.OwnedRunSummary) snaplinkRunnerObservationFixture {
	t.Helper()
	runner := snaplinkRunObservationRunnerCommand(t, promptID, summary.RunID)
	command, proof := runner.command, runner.proof
	runnerExecutionObservation, err := placementrunner.ObserveRunnerExecutionIntent(placementrunner.RunnerExecutionIntentRequest{
		Owner: owner, ConversationID: conversationID,
		Prompt: snaplinkRunIntentPrompt(conversationID, promptID, summary),
		Run:    snaplinkRunIntentReference(conversationID, promptID, summary),
		Binding: placementrunner.RunnerExecutionIntentBinding{
			ConversationID: conversationID, PromptID: promptID, RunID: summary.RunID,
			AttemptID: proof.AttemptID, CommandID: command.CommandID, TargetID: proof.TargetID,
			CommandSHA256: runner.commandSHA256, IdempotencyKey: command.IdempotencyKey,
		},
		Command: placementrunner.RunnerExecutionCommand{
			V: command.V, CommandID: command.CommandID,
			LeaseProof: placementrunner.RunnerExecutionLeaseProof{
				AttemptID: proof.AttemptID, TargetID: proof.TargetID, Epoch: proof.Epoch, FencingToken: proof.FencingToken,
			},
			IdempotencyKey: command.IdempotencyKey, WorkspaceRef: command.WorkspaceRef,
			Argv: command.Argv, TimeoutMS: command.TimeoutMS, MaxOutputBytes: command.MaxOutputBytes,
		},
	})
	if err != nil || !runnerExecutionObservation.PromptRunBindingValid || !runnerExecutionObservation.RunnerCommandBindingValid ||
		!runnerExecutionObservation.PreviewOnly || runnerExecutionObservation.SelectedTargetID != nil ||
		runnerExecutionObservation.Authority != (placementrunner.RunnerExecutionIntentAuthority{}) {
		t.Fatalf("Runner execution observation=%#v err=%v", runnerExecutionObservation, err)
	}
	runnerExecutionObservationJSON, err := json.Marshal(runnerExecutionObservation)
	if err != nil {
		t.Fatalf("encode Runner execution observation for Flutter: %v", err)
	}
	runner.observation, runner.json = runnerExecutionObservation, runnerExecutionObservationJSON
	return runner
}

func (runner snaplinkRunnerObservationFixture) marshalReceipt(t *testing.T, owner placementowner.Owner, conversationID, promptID, runID string, disposition placementrunner.RunnerTerminalDisposition, failureMessage string) []byte {
	t.Helper()
	value, err := marshalSessionRunnerReceiptObservation(t, owner, conversationID, promptID, runID,
		runner.observation, runner.command, runner.proof, runner.commandSHA256, disposition)
	if err != nil {
		t.Fatalf(failureMessage, err)
	}
	return value
}
