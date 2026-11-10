package appserver

import (
	"context"
	"encoding/json"
	"fmt"
	"forgeos/forge-core/internal/deviceplacement"
	placementsession "forgeos/forge-core/internal/deviceplacement/session"
	"forgeos/forge-core/internal/runtimebridge/intentmodel"
	model "forgeos/forge-core/internal/runtimebridge/model"
	"forgeos/forge-core/internal/runtimebridge/runmodel"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func assertSnaplinkRustCLISharedSession(
	t *testing.T,
	executable, apiURL, issuer, tokenA, tokenB, conversationID string,
) intentmodel.PendingRunIntentSubmissionResult {
	t.Helper()
	assertSnaplinkRustCLISessionReads(t, executable, apiURL, tokenA, tokenB, conversationID)
	submitted := assertSnaplinkRustCLIReplayedIntent(t, executable, apiURL, tokenB, conversationID)
	freshSubmitted := assertSnaplinkRustCLIFreshIntent(t, executable, apiURL, tokenB, conversationID, submitted.Intent.IntentID)
	assertSnaplinkRustCLIHasNoRuns(t, executable, apiURL, tokenA, conversationID)
	assertSnaplinkRustCLIPendingIntentPage(t, executable, apiURL, tokenB, conversationID, submitted, freshSubmitted)
	assertSnaplinkRustCLIPendingIntentTimelines(t, executable, apiURL, tokenB, conversationID, submitted, freshSubmitted)
	assertSnaplinkRustCLIInventory(t, executable, apiURL, tokenB)
	assertSnaplinkRustCLIPlacement(t, executable, apiURL, issuer, tokenA)
	return freshSubmitted
}

func assertSnaplinkRustCLISessionReads(t *testing.T, executable, apiURL, tokenA, tokenB, conversationID string) {
	t.Helper()
	listOutput, listStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, tokenA, t.TempDir(), "--json", "remote", "sessions", "list",
	)
	if err != nil {
		t.Fatalf("Snaplink JWT Rust CLI session list failed: stderr=%q stdout=%q err=%v", listStderr, listOutput, err)
	}
	var page model.OwnedConversationPage
	if err := json.Unmarshal([]byte(listOutput), &page); err != nil || len(page.Conversations) != 1 ||
		page.Conversations[0].Conversation.ID != conversationID || page.HasMore {
		t.Fatalf("Snaplink JWT Rust CLI session page=%#v stdout=%q decode=%v", page, listOutput, err)
	}

	promptOutput, promptStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, tokenB, t.TempDir(), "--json", "remote", "prompts", "list", conversationID,
	)
	if err != nil {
		t.Fatalf("Snaplink JWT Rust CLI Prompt list failed: stderr=%q stdout=%q err=%v", promptStderr, promptOutput, err)
	}
	var history model.ConversationPromptPage
	if err := json.Unmarshal([]byte(promptOutput), &history); err != nil || history.ConversationID != conversationID ||
		len(history.Prompts) != 1 || history.Prompts[0].Content != "prompt sent from client B" {
		t.Fatalf("Snaplink JWT Rust CLI Prompt history=%#v stdout=%q decode=%v", history, promptOutput, err)
	}

	changeOutput, changeStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, tokenA, t.TempDir(), "--json", "remote", "changes", "list", "--after-cursor", "0",
	)
	if err != nil {
		t.Fatalf("Snaplink JWT Rust CLI change feed failed: stderr=%q stdout=%q err=%v", changeStderr, changeOutput, err)
	}
	var changes model.OwnedConversationChangePage
	if err := json.Unmarshal([]byte(changeOutput), &changes); err != nil || changes.AfterCursor != 0 ||
		changes.ScannedThroughCursor != 2 || changes.HasMore || len(changes.Changes) != 2 ||
		changes.Changes[0].ConversationID != conversationID ||
		changes.Changes[0].Kind != "conversation_created" ||
		changes.Changes[1].ConversationID != conversationID ||
		changes.Changes[1].Kind != "prompt_appended" {
		t.Fatalf("Snaplink JWT Rust CLI change feed=%#v stdout=%q decode=%v", changes, changeOutput, err)
	}
}

func assertSnaplinkRustCLIReplayedIntent(
	t *testing.T, executable, apiURL, tokenB, conversationID string,
) intentmodel.PendingRunIntentSubmissionResult {
	t.Helper()
	submitOutput, submitStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, tokenB, t.TempDir(), "--json", "--idempotency-key", "snaplink-execution-submit",
		"remote", "run-intents", "submit", conversationID, "--expected-version", "1", "prompt sent from client B",
	)
	if err != nil {
		t.Fatalf("Snaplink JWT Rust CLI pending Run-intent submit failed: stderr=%q stdout=%q err=%v", submitStderr, submitOutput, err)
	}
	var submitted intentmodel.PendingRunIntentSubmissionResult
	if err := json.Unmarshal([]byte(submitOutput), &submitted); err != nil ||
		!submitted.Replayed || submitted.Prompt.Content != "prompt sent from client B" ||
		submitted.Intent.Status != "pending" {
		t.Fatalf("Snaplink JWT Rust CLI pending Run-intent submit=%#v stdout=%q decode=%v", submitted, submitOutput, err)
	}
	return submitted
}

func assertSnaplinkRustCLIFreshIntent(
	t *testing.T, executable, apiURL, tokenB, conversationID, originalIntentID string,
) intentmodel.PendingRunIntentSubmissionResult {
	t.Helper()
	freshSubmitOutput, freshSubmitStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, tokenB, t.TempDir(), "--json", "--idempotency-key", "snaplink-cli-pending-fresh",
		"remote", "run-intents", "submit", conversationID, "--expected-version", "2", "pending intent from Rust CLI",
	)
	if err != nil {
		t.Fatalf("Snaplink JWT Rust CLI fresh pending Run-intent submit failed: stderr=%q stdout=%q err=%v", freshSubmitStderr, freshSubmitOutput, err)
	}
	var freshSubmitted intentmodel.PendingRunIntentSubmissionResult
	if err := json.Unmarshal([]byte(freshSubmitOutput), &freshSubmitted); err != nil ||
		freshSubmitted.Replayed || freshSubmitted.Prompt.Content != "pending intent from Rust CLI" ||
		freshSubmitted.Intent.Status != "pending" || freshSubmitted.Intent.IntentID == originalIntentID {
		t.Fatalf("Snaplink JWT Rust CLI fresh pending Run-intent submit=%#v stdout=%q decode=%v", freshSubmitted, freshSubmitOutput, err)
	}
	return freshSubmitted
}

func assertSnaplinkRustCLIHasNoRuns(t *testing.T, executable, apiURL, tokenA, conversationID string) {
	t.Helper()
	runOutput, runStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, tokenA, t.TempDir(), "--json", "remote", "runs", "list", conversationID, "--limit", "25",
	)
	if err != nil {
		t.Fatalf("Snaplink JWT Rust CLI Run observation failed: stderr=%q stdout=%q err=%v", runStderr, runOutput, err)
	}
	var runs runmodel.OwnedRunPage
	if err := json.Unmarshal([]byte(runOutput), &runs); err != nil || runs.ConversationID != conversationID ||
		runs.Runs == nil || len(runs.Runs) != 0 || runs.HasMore {
		t.Fatalf("Snaplink JWT Rust CLI observed an ordinary Run: page=%#v stdout=%q decode=%v", runs, runOutput, err)
	}
}

func assertSnaplinkRustCLIPendingIntentPage(
	t *testing.T, executable, apiURL, tokenB, conversationID string,
	submitted, freshSubmitted intentmodel.PendingRunIntentSubmissionResult,
) {
	t.Helper()
	intentOutput, intentStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, tokenB, t.TempDir(), "--json", "remote", "run-intents", "list", conversationID,
	)
	if err != nil {
		t.Fatalf("Snaplink JWT Rust CLI pending Run-intent list failed: stderr=%q stdout=%q err=%v", intentStderr, intentOutput, err)
	}
	var intents intentmodel.OwnedPendingRunIntentPage
	if err := json.Unmarshal([]byte(intentOutput), &intents); err != nil || intents.ConversationID != conversationID ||
		len(intents.Intents) != 2 || intents.Intents[0].Status != "pending" || intents.Intents[0].IntentID == "" || intents.HasMore {
		t.Fatalf("Snaplink JWT Rust CLI pending Run-intent page=%#v stdout=%q decode=%v", intents, intentOutput, err)
	}
	var originalIntentPresent bool
	var freshIntentPresent bool
	for _, intent := range intents.Intents {
		if intent.IntentID == submitted.Intent.IntentID {
			originalIntentPresent = true
		}
		if intent.IntentID == freshSubmitted.Intent.IntentID &&
			intent.Status == "pending" && intent.AggregateVersion == freshSubmitted.Intent.AggregateVersion &&
			intent.PromptID == freshSubmitted.Prompt.ID && intent.LatestSequence == 1 {
			freshIntentPresent = true
		}
	}
	if !originalIntentPresent {
		t.Fatalf("Snaplink JWT Rust CLI pending Run-intent page omitted original receipt: %#v", intents)
	}
	if !freshIntentPresent {
		t.Fatalf("Snaplink JWT Rust CLI pending Run-intent page omitted fresh receipt: page=%#v fresh=%#v", intents, freshSubmitted)
	}
}

func assertSnaplinkRustCLIPendingIntentTimelines(
	t *testing.T, executable, apiURL, tokenB, conversationID string,
	submitted, freshSubmitted intentmodel.PendingRunIntentSubmissionResult,
) {
	t.Helper()
	timelineOutput, timelineStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, tokenB, t.TempDir(), "--json", "remote", "run-intents", "timeline", conversationID, submitted.Intent.IntentID,
	)
	if err != nil {
		t.Fatalf("Snaplink JWT Rust CLI pending Run-intent timeline failed: stderr=%q stdout=%q err=%v", timelineStderr, timelineOutput, err)
	}
	var timeline intentmodel.OwnedPendingRunIntentTimelinePage
	if err := json.Unmarshal([]byte(timelineOutput), &timeline); err != nil || timeline.ConversationID != conversationID ||
		timeline.IntentID != submitted.Intent.IntentID || len(timeline.Events) != 1 || timeline.Events[0].Type != "submitted" || timeline.HasMore {
		t.Fatalf("Snaplink JWT Rust CLI pending Run-intent timeline=%#v stdout=%q decode=%v", timeline, timelineOutput, err)
	}
	freshTimelineOutput, freshTimelineStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, tokenB, t.TempDir(), "--json", "remote", "run-intents", "timeline", conversationID, freshSubmitted.Intent.IntentID,
	)
	if err != nil {
		t.Fatalf("Snaplink JWT Rust CLI fresh pending Run-intent timeline failed: stderr=%q stdout=%q err=%v", freshTimelineStderr, freshTimelineOutput, err)
	}
	var freshTimeline intentmodel.OwnedPendingRunIntentTimelinePage
	if err := json.Unmarshal([]byte(freshTimelineOutput), &freshTimeline); err != nil ||
		freshTimeline.ConversationID != conversationID || freshTimeline.IntentID != freshSubmitted.Intent.IntentID ||
		len(freshTimeline.Events) != 1 || freshTimeline.Events[0].Type != "submitted" || freshTimeline.HasMore {
		t.Fatalf("Snaplink JWT Rust CLI fresh pending Run-intent timeline=%#v stdout=%q decode=%v", freshTimeline, freshTimelineOutput, err)
	}
}

func assertSnaplinkRustCLIInventory(t *testing.T, executable, apiURL, tokenB string) {
	t.Helper()
	inventoryOutput, inventoryStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, tokenB, t.TempDir(), "--json", "remote", "inventory", "show",
	)
	if err != nil {
		t.Fatalf("Snaplink JWT Rust CLI inventory candidate failed: stderr=%q stdout=%q err=%v", inventoryStderr, inventoryOutput, err)
	}
	var inventory placementsession.SessionDeviceObservationInventory
	if err := json.Unmarshal([]byte(inventoryOutput), &inventory); err != nil ||
		inventory.Owner.Subject != snaplinkForgeTestUser || inventory.Owner.TenantID != snaplinkForgeTestTenant ||
		len(inventory.Devices) != 2 || inventory.Devices[0].Device.DeviceID != "device-a" ||
		inventory.Devices[0].InstanceID != "runner-a" || inventory.Devices[1].Device.DeviceID != "device-b" ||
		inventory.Devices[1].InstanceID != "runner-b" || inventory.Devices[0].Device.Owner != inventory.Owner ||
		inventory.Devices[1].Device.Owner != inventory.Owner ||
		inventory.Devices[0].Device.OS != "linux" || inventory.Devices[0].Device.Architecture != "amd64" ||
		inventory.Devices[0].Device.AvailableCPUCores != 8 || inventory.Devices[0].Device.AvailableMemoryBytes != 16384 ||
		inventory.Devices[0].Device.AvailableStorage != 8192 || len(inventory.Devices[0].Device.Runtimes) != 1 ||
		inventory.Devices[0].Device.Runtimes[0] != "oci" || inventory.Devices[0].Device.ConcurrencyLimit != 4 ||
		inventory.Devices[0].Device.ActiveConcurrency != 1 ||
		inventory.Devices[1].Device.OS != "linux" || inventory.Devices[1].Device.Architecture != "arm64" ||
		inventory.Devices[1].Device.AvailableCPUCores != 4 || inventory.Devices[1].Device.AvailableMemoryBytes != 8192 ||
		inventory.Devices[1].Device.AvailableStorage != 4096 || len(inventory.Devices[1].Device.Runtimes) != 1 ||
		inventory.Devices[1].Device.Runtimes[0] != "oci" || inventory.Devices[1].Device.ConcurrencyLimit != 2 ||
		inventory.Devices[1].Device.ActiveConcurrency != 0 ||
		!inventory.OwnerDeclarationUnverified || !inventory.InventoryUnverified ||
		inventory.ExecutionAuthorized || inventory.ReservationCreated || inventory.DispatchPerformed {
		t.Fatalf("Snaplink JWT Rust CLI inventory candidate=%#v stdout=%q decode=%v", inventory, inventoryOutput, err)
	}
}

func assertSnaplinkRustCLIPlacement(t *testing.T, executable, apiURL, issuer, tokenA string) {
	t.Helper()
	placementInput := filepath.Join(t.TempDir(), "placement.json")
	if err := os.WriteFile(placementInput,
		[]byte(devicePlacementPreviewBody(issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant)), 0o600); err != nil {
		t.Fatal(err)
	}
	placementOutput, placementStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, tokenA, t.TempDir(), "--json", "remote", "placement", "preview", "--input", placementInput,
	)
	if err != nil {
		t.Fatalf("Snaplink JWT Rust CLI placement preview failed: stderr=%q stdout=%q err=%v", placementStderr, placementOutput, err)
	}
	var placement deviceplacement.Result
	if err := json.Unmarshal([]byte(placementOutput), &placement); err != nil ||
		placement.SchemaVersion != deviceplacement.ResultSchemaVersion ||
		placement.EvaluationMode != deviceplacement.EvaluationMode ||
		!placement.OwnerDeclarationUnverified || !placement.DeviceAttributesUnverified ||
		placement.ExecutionAuthorized || placement.ReservationCreated || placement.DispatchPerformed ||
		len(placement.DeviceResults) != 1 || placement.DeviceResults[0].DeviceID != "device-1" {
		t.Fatalf("Snaplink JWT Rust CLI placement preview=%#v stdout=%q decode=%v", placement, placementOutput, err)
	}
}

func assertSnaplinkRustTUISharedSession(
	t *testing.T, executable, apiURL, issuer, accessToken, conversationID, intentID string,
	initialAggregateVersion, initialChangeCursor uint64,
) {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Logf("skipping Snaplink JWT Rust TUI sub-check: script PTY launcher is unavailable: %v", err)
		return
	}
	home := t.TempDir()
	placementInput := filepath.Join(home, "placement.json")
	if err := os.WriteFile(placementInput,
		[]byte(devicePlacementPreviewBody(issuer, snaplinkForgeTestUser, snaplinkForgeTestTenant)), 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, ptyScript,
		"-q", "-e", "-f", "/dev/null", "--", executable, "remote", "tui",
	)
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(apiURL, accessToken, home)
	command.Stdin = strings.NewReader(
		"open " + conversationID + "\nsync\nrun-intents\nrun-intents timeline " + intentID + "\nrun-intents submit pending intent from Rust TUI\nsync\nrun-intents\ninventory read\nprompt Prompt from Snaplink-authenticated Rust TUI\nplacement-preview --input " + placementInput + "\nquit\n",
	)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("Snaplink JWT Rust TUI failed: stdout=%q stderr=%q err=%v",
			stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("Snaplink JWT Rust TUI output exceeded the size limit")
	}
	assertSnaplinkRustTUISharedSessionOutput(t, stdoutBuffer.String(), intentID, initialAggregateVersion, initialChangeCursor)
}

func assertSnaplinkRustTUISharedSessionOutput(
	t *testing.T, output, intentID string, initialAggregateVersion, initialChangeCursor uint64,
) {
	t.Helper()
	for _, want := range []string{
		"Shared from client A",
		"prompt sent from client B",
		"Pending Run-intent",
		"No Run was started",
		"Prompt stored. No Run was started.",
		"Prompt from Snaplink-authenticated Rust TUI",
		"Run-intent",
		"Run-intent event",
		"remote device inventory [forge.device-inventory-observation/v1]",
		"device-a / runner-a: approval=approved cordon=clear liveness=online cpu=8 memory=16384 storage=8192 gpu=false gpu_memory=0 runtimes=oci",
		"device-b / runner-b: approval=approved cordon=clear liveness=online cpu=4 memory=8192 storage=4096 gpu=false gpu_memory=0 runtimes=oci",
		"offline placement preview",
		"device-1: matches",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("Snaplink JWT Rust TUI output omitted %q: %q", want, output)
		}
	}
	if !strings.Contains(output, "Synced ") ||
		!strings.Contains(output, " owner-visible changes through cursor ") {
		t.Fatalf("Snaplink JWT Rust TUI did not report a change-feed sync: %q", output)
	}
	if !strings.Contains(output, fmt.Sprintf("owner-visible changes through cursor %d", initialChangeCursor+1)) {
		t.Fatalf("Snaplink JWT Rust TUI did not sync the fresh pending-intent change: cursor=%d output=%q", initialChangeCursor+1, output)
	}
	if !strings.Contains(output, fmt.Sprintf("(version %d)", initialAggregateVersion+1)) {
		t.Fatalf("Snaplink JWT Rust TUI did not render the fresh pending-intent aggregate version: %q", output)
	}
	const freshMarker = `Pending Run-intent "`
	freshStart := strings.Index(output, freshMarker)
	if freshStart < 0 {
		t.Fatalf("Snaplink JWT Rust TUI did not print the fresh pending-intent receipt: %q", output)
	}
	freshIDStart := freshStart + len(freshMarker)
	freshIDEnd := strings.Index(output[freshIDStart:], `" stored.`)
	if freshIDEnd <= 0 {
		t.Fatalf("Snaplink JWT Rust TUI fresh pending-intent receipt was not parseable: %q", output)
	}
	freshID := output[freshIDStart : freshIDStart+freshIDEnd]
	if strings.Count(output, freshID) < 2 || strings.Count(output, intentID) < 2 ||
		!strings.Contains(output, "latest_sequence=1") {
		t.Fatalf("Snaplink JWT Rust TUI did not read back the fresh pending-intent receipt: id=%q output=%q", freshID, output)
	}
}

func assertSnaplinkRustTUILiveExternalPendingIntent(
	t *testing.T, executable, apiURL, accessToken, conversationID string,
	expectedVersion uint64, content, idempotencyKey string,
) intentmodel.PendingRunIntentSubmissionResult {
	t.Helper()
	ptyScript, err := exec.LookPath("script")
	if err != nil {
		t.Skipf("skipping live Snaplink JWT Rust TUI convergence sub-check: script PTY launcher is unavailable: %v", err)
	}
	home := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, ptyScript,
		"-q", "-e", "-f", "/dev/null", "--", executable, "remote", "tui",
	)
	command.Dir = home
	command.Env = forgeRuntimeCLIEnvironment(apiURL, accessToken, home)
	stdin, err := command.StdinPipe()
	if err != nil {
		t.Fatalf("live Snaplink JWT Rust TUI stdin pipe: %v", err)
	}
	var stdoutBuffer, stderrBuffer synchronizedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Start(); err != nil {
		t.Fatalf("live Snaplink JWT Rust TUI start: stdout=%q stderr=%q err=%v",
			stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	writeTUI := func(script string) {
		if _, err := stdin.Write([]byte(script)); err != nil {
			t.Fatalf("live Snaplink JWT Rust TUI input %q: %v", script, err)
		}
	}
	writeTUI("open " + conversationID + "\nrun-intents\n")
	waitForTUIOutput(t, &stdoutBuffer, "Run-intent \"")

	submitted := submitSnaplinkRustTUILiveExternalIntent(t, command, stdin,
		executable, apiURL, accessToken, conversationID, expectedVersion, content, idempotencyKey)

	writeTUI("sync\nrun-intents\nrun-intents timeline " + submitted.Intent.IntentID + "\nquit\n")
	finishSnaplinkRustTUILiveExternalIntent(t, command, stdin, &stdoutBuffer, &stderrBuffer, submitted)
	return submitted
}

func submitSnaplinkRustTUILiveExternalIntent(
	t *testing.T, command *exec.Cmd, stdin io.Closer,
	executable, apiURL, accessToken, conversationID string, expectedVersion uint64, content, idempotencyKey string,
) intentmodel.PendingRunIntentSubmissionResult {
	t.Helper()
	submitOutput, submitStderr, err := runForgeRuntimeCLI(
		t, executable, apiURL, accessToken, t.TempDir(), "--json", "--idempotency-key", idempotencyKey,
		"remote", "run-intents", "submit", conversationID,
		"--expected-version", fmt.Sprintf("%d", expectedVersion), content,
	)
	if err != nil {
		_ = stdin.Close()
		_ = command.Process.Kill()
		_ = command.Wait()
		t.Fatalf("live external pending Run-intent submit failed: stderr=%q stdout=%q err=%v", submitStderr, submitOutput, err)
	}
	var submitted intentmodel.PendingRunIntentSubmissionResult
	if err := json.Unmarshal([]byte(submitOutput), &submitted); err != nil || submitted.Replayed ||
		submitted.Intent.Status != "pending" || submitted.Intent.AggregateVersion != expectedVersion+1 ||
		submitted.Prompt.Content != content || submitted.Intent.IntentID == "" {
		_ = stdin.Close()
		_ = command.Process.Kill()
		_ = command.Wait()
		t.Fatalf("live external pending Run-intent=%#v stdout=%q decode=%v", submitted, submitOutput, err)
	}
	return submitted
}

func finishSnaplinkRustTUILiveExternalIntent(
	t *testing.T, command *exec.Cmd, stdin io.Closer, stdoutBuffer, stderrBuffer *synchronizedCLIOutput,
	submitted intentmodel.PendingRunIntentSubmissionResult,
) {
	t.Helper()
	if err := stdin.Close(); err != nil {
		t.Fatalf("live Snaplink JWT Rust TUI stdin close: %v", err)
	}
	if err := command.Wait(); err != nil {
		t.Fatalf("live Snaplink JWT Rust TUI failed: stdout=%q stderr=%q err=%v",
			stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.Exceeded() || stderrBuffer.Exceeded() {
		t.Fatalf("live Snaplink JWT Rust TUI output exceeded the size limit")
	}
	output := stdoutBuffer.String()
	for _, want := range []string{
		"Selected pending Run-intent metadata refreshed.",
		fmt.Sprintf("Run-intent %q status=\"pending\"", submitted.Intent.IntentID),
		"Run-intent event seq=1",
		"Synced ",
		"owner-visible changes through cursor ",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("live Snaplink JWT Rust TUI output omitted %q: %q", want, output)
		}
	}
	if strings.Contains(output, "Prompt stored. No Run was started.") {
		t.Fatalf("live Snaplink JWT Rust TUI unexpectedly submitted a Prompt: %q", output)
	}
}
