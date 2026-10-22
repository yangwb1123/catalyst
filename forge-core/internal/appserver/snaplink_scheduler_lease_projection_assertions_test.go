package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/deviceplacement"
	"net/http"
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
		t.Fatalf("Flutter is required for client-instance scheduler lease projection E2E: %v", err)
	}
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
	temporaryDirectory := t.TempDir()
	inputPath := filepath.Join(temporaryDirectory, "client-instance-scheduler-lease-projection-input.json")
	if err := os.WriteFile(inputPath, inputJSON, 0o600); err != nil {
		t.Fatalf("write private Flutter client-instance scheduler lease input: %v", err)
	}
	flutterHome := filepath.Join(temporaryDirectory, "home")
	if err := os.Mkdir(flutterHome, 0o700); err != nil {
		t.Fatalf("create isolated Flutter home: %v", err)
	}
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
