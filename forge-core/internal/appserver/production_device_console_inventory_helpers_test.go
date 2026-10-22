package appserver

import (
	"context"
	"encoding/json"
	"forgeos/forge-core/internal/deviceplacement"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func writeForgeConsoleE2EInput(t *testing.T, input any, fileName, encodeMessage, writeMessage, homeMessage string) (string, string) {
	t.Helper()
	inputJSON, err := json.Marshal(input)
	if err != nil {
		fatalfOrFatal(t, encodeMessage, err)
	}
	temporaryDirectory := t.TempDir()
	inputPath := filepath.Join(temporaryDirectory, fileName)
	if err := os.WriteFile(inputPath, inputJSON, 0o600); err != nil {
		fatalfOrFatal(t, writeMessage, err)
	}
	flutterHome := filepath.Join(temporaryDirectory, "home")
	if err := os.Mkdir(flutterHome, 0o700); err != nil {
		fatalfOrFatal(t, homeMessage, err)
	}
	return inputPath, flutterHome
}

func fatalfOrFatal(t *testing.T, message string, err error) {
	t.Helper()
	if message == "" {
		t.Fatal(err)
	}
	t.Fatalf(message, err)
}

func runForgeConsoleFlutterE2E(
	t *testing.T, flutterExecutable, consoleRoot, inputPath, flutterHome string,
	envAssignment, failurePrefix, sizeMessage string, args ...string,
) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, flutterExecutable, args...)
	command.Dir = consoleRoot
	command.Env = append(forgeConsoleTestEnvironment(inputPath, flutterHome), envAssignment)
	var stdoutBuffer, stderrBuffer boundedCLIOutput
	command.Stdout = &stdoutBuffer
	command.Stderr = &stderrBuffer
	if err := command.Run(); err != nil {
		t.Fatalf("%s: stdout=%q stderr=%q err=%v", failurePrefix, stdoutBuffer.String(), stderrBuffer.String(), err)
	}
	if stdoutBuffer.exceeded || stderrBuffer.exceeded {
		t.Fatalf("%s", sizeMessage)
	}
}

func runForgeConsoleLifecycleRegistryE2EWithToken(
	t *testing.T, apiURL, token, issuer, subject, tenant string,
) {
	t.Helper()
	consoleRoot := forgeConsoleE2ERoot(t)
	flutterExecutable := forgeConsoleFlutterExecutable(t, "the lifecycle registry E2E")
	input := struct {
		APIURL      string `json:"api_url"`
		AccessToken string `json:"access_token"`
		Issuer      string `json:"issuer"`
		Subject     string `json:"subject"`
		Tenant      string `json:"tenant_id"`
	}{APIURL: apiURL, AccessToken: token, Issuer: issuer, Subject: subject, Tenant: tenant}
	inputPath, flutterHome := writeForgeConsoleE2EInput(t, input, "lifecycle-registry-e2e-input.json",
		"encode Flutter lifecycle registry input: %v", "write private Flutter lifecycle registry input: %v", "create isolated Flutter home: %v")
	runForgeConsoleFlutterE2E(t, flutterExecutable, consoleRoot, inputPath, flutterHome,
		"FORGE_LIFECYCLE_REGISTRY_E2E_INPUT="+inputPath,
		"Flutter lifecycle registry E2E failed", "lifecycle registry Flutter output exceeded the size limit",
		"test", "--no-pub", "test/forge_lifecycle_registry_api_e2e_test.dart")
}

func runForgeConsoleRegistryPlacementE2EWithToken(
	t *testing.T, apiURL, token, issuer, subject, tenant string,
) {
	t.Helper()
	consoleRoot := forgeConsoleE2ERoot(t)
	flutterExecutable := forgeConsoleFlutterExecutable(t, "registry placement E2E")
	var request devicePlacementRegistryCandidateRequest
	if err := json.Unmarshal([]byte(registryPlacementRequirementsBody(t)), &request); err != nil {
		t.Fatalf("decode registry placement requirements for Flutter: %v", err)
	}
	input := struct {
		APIURL       string                       `json:"api_url"`
		AccessToken  string                       `json:"access_token"`
		Issuer       string                       `json:"issuer"`
		Subject      string                       `json:"subject"`
		Tenant       string                       `json:"tenant_id"`
		Requirements deviceplacement.Requirements `json:"requirements"`
	}{
		APIURL: apiURL, AccessToken: token, Issuer: issuer, Subject: subject, Tenant: tenant,
		Requirements: request.Requirements,
	}
	inputPath, flutterHome := writeForgeConsoleE2EInput(t, input, "registry-placement-e2e-input.json",
		"encode Flutter registry placement input: %v", "write private Flutter registry placement input: %v", "create isolated Flutter home: %v")
	runForgeConsoleFlutterE2E(t, flutterExecutable, consoleRoot, inputPath, flutterHome,
		"FORGE_REGISTRY_PLACEMENT_E2E_INPUT="+inputPath,
		"Flutter registry placement E2E failed", "registry placement Flutter output exceeded the size limit",
		"test", "--no-pub", "test/forge_registry_placement_api_e2e_test.dart")
}

func runForgeConsoleAcceptedDeviceInventoryE2EWithToken(
	t *testing.T, apiURL, token, issuer, subject, tenant string,
) {
	t.Helper()
	consoleRoot := forgeConsoleE2ERoot(t)
	flutterExecutable := forgeConsoleFlutterExecutable(t, "accepted device inventory E2E")
	input := struct {
		APIURL      string `json:"api_url"`
		AccessToken string `json:"access_token"`
		Issuer      string `json:"issuer"`
		Subject     string `json:"subject"`
		Tenant      string `json:"tenant_id"`
	}{APIURL: apiURL, AccessToken: token, Issuer: issuer, Subject: subject, Tenant: tenant}
	inputPath, flutterHome := writeForgeConsoleE2EInput(t, input, "accepted-device-inventory-e2e-input.json",
		"encode accepted device inventory input: %v", "write private accepted device inventory input: %v", "create isolated Flutter home: %v")
	runForgeConsoleFlutterE2E(t, flutterExecutable, consoleRoot, inputPath, flutterHome,
		"FORGE_ACCEPTED_DEVICE_INVENTORY_E2E_INPUT="+inputPath,
		"Flutter accepted device inventory E2E failed", "accepted device inventory Flutter output exceeded the size limit",
		"test", "--no-pub",
		"--dart-define=FORGE_CONVERSATIONS_API_ORIGIN="+apiURL,
		"test/forge_accepted_device_inventory_e2e_test.dart")
}

type acceptedInventoryGateRefreshInput struct {
	registryPath                   string
	updatedJSON                    string
	marker                         string
	clientInstancePath             string
	updatedClientInstanceJSON      string
	expectedResourceRefreshMarker  string
	expectedResourceInstanceMarker string
	promptConversationID           string
	promptInstanceBefore           string
	promptInstanceAfter            string
	promptContent                  string
}

type acceptedInventoryGateInput struct {
	APIURL                         string `json:"api_url"`
	AccessToken                    string `json:"access_token"`
	Issuer                         string `json:"issuer"`
	Subject                        string `json:"subject"`
	Tenant                         string `json:"tenant_id"`
	RegistryPath                   string `json:"registry_path,omitempty"`
	UpdatedRegistryJSON            string `json:"updated_registry_json,omitempty"`
	ExpectedMarker                 string `json:"expected_refresh_marker,omitempty"`
	ClientInstancePath             string `json:"client_instance_path,omitempty"`
	UpdatedClientJSON              string `json:"updated_client_instance_json,omitempty"`
	ExpectedResourceMarker         string `json:"expected_resource_refresh_marker,omitempty"`
	ExpectedResourceInstanceMarker string `json:"expected_resource_instance_marker,omitempty"`
	PromptConversationID           string `json:"live_prompt_conversation_id,omitempty"`
	PromptInstanceBefore           string `json:"live_prompt_instance_before,omitempty"`
	PromptInstanceAfter            string `json:"live_prompt_instance_after,omitempty"`
	PromptContent                  string `json:"live_prompt_content,omitempty"`
}

func (input *acceptedInventoryGateInput) applyRefresh(refresh acceptedInventoryGateRefreshInput) {
	input.RegistryPath = refresh.registryPath
	input.UpdatedRegistryJSON = refresh.updatedJSON
	input.ExpectedMarker = refresh.marker
	input.ClientInstancePath = refresh.clientInstancePath
	input.UpdatedClientJSON = refresh.updatedClientInstanceJSON
	input.ExpectedResourceMarker = refresh.expectedResourceRefreshMarker
	input.ExpectedResourceInstanceMarker = refresh.expectedResourceInstanceMarker
	input.PromptConversationID = refresh.promptConversationID
	input.PromptInstanceBefore = refresh.promptInstanceBefore
	input.PromptInstanceAfter = refresh.promptInstanceAfter
	input.PromptContent = refresh.promptContent
}

func runForgeConsoleAcceptedDeviceInventoryGateE2EWithToken(
	t *testing.T, apiURL, token, issuer, subject, tenant string,
	refresh ...acceptedInventoryGateRefreshInput,
) {
	t.Helper()
	if len(refresh) > 1 {
		t.Fatalf("accepted inventory Gate refresh input may be supplied at most once")
	}
	consoleRoot := forgeConsoleE2ERoot(t)
	flutterExecutable := forgeConsoleFlutterExecutable(t, "accepted device inventory Gate E2E")
	input := acceptedInventoryGateInput{APIURL: apiURL, AccessToken: token, Issuer: issuer, Subject: subject, Tenant: tenant}
	if len(refresh) == 1 {
		input.applyRefresh(refresh[0])
	}
	inputPath, flutterHome := writeForgeConsoleE2EInput(t, input, "accepted-device-inventory-gate-e2e-input.json",
		"encode accepted device inventory Gate input: %v", "write private accepted device inventory Gate input: %v", "create isolated Flutter home: %v")
	runForgeConsoleFlutterE2E(t, flutterExecutable, consoleRoot, inputPath, flutterHome,
		"FORGE_ACCEPTED_DEVICE_INVENTORY_GATE_E2E_INPUT="+inputPath,
		"Flutter accepted device inventory Gate E2E failed", "accepted device inventory Gate Flutter output exceeded the size limit",
		"test", "--no-pub",
		"--dart-define=FORGE_CONVERSATIONS_API_ORIGIN="+apiURL,
		"test/forge_accepted_device_inventory_gate_e2e_test.dart")
}
