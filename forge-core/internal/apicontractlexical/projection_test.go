//go:build unix

package apicontractlexical

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	eventPath       = "docs/contracts/forge-prompt-accepted-audit-v1.schema.json"
	openAPITestPath = "docs/contracts/fixtures/openapi-taskd-contract-source.json"
	testProject     = "contract-observation-fixture"
	testRun         = "contract-synthetic-capture"
)

func TestBoundContractProjectionAndReplay(t *testing.T) {
	requests := captureContractRequests(t)
	for _, request := range requests {
		t.Run(request.Profile, func(t *testing.T) {
			first, err := Project(request)
			if err != nil {
				t.Fatal(err)
			}
			checkContractOutput(t, first, request)
			if err := Replay(first, request); err != nil {
				t.Fatal(err)
			}
			first[0] ^= 1
			if err := Replay(first, request); err == nil {
				t.Fatal("caller mutation of output survived exact replay")
			}
			second, err := Project(request)
			if err != nil {
				t.Fatal(err)
			}
			checkContractOutput(t, second, request)
		})
	}
}

func TestBoundContractRejectsDriftAndProfileConfusion(t *testing.T) {
	requests := captureContractRequests(t)
	event, http := requests[0], requests[1]
	eventWire, err := Project(event)
	if err != nil {
		t.Fatal(err)
	}
	sameSize := bytes.Clone(event.ContractSource)
	sameSize[0] ^= 1
	for _, candidate := range []Request{
		{event.ProjectProduction, sameSize, event.Path, event.Profile},
		{event.ProjectProduction, event.ContractSource, http.Path, event.Profile},
		{event.ProjectProduction, event.ContractSource, event.Path, http.Profile},
		{event.ProjectProduction, event.ContractSource, event.Path, "guessed"},
		{append(bytes.Clone(event.ProjectProduction), '\n'), event.ContractSource, event.Path, event.Profile},
	} {
		if result, err := Project(candidate); err == nil || result != nil {
			t.Fatal("source drift or confused profile did not fail closed")
		}
	}
	if err := Replay(eventWire, http); err == nil {
		t.Fatal("one contract profile was able to supply the other's expected artifact")
	}
	forged := mutateContractField(t, eventWire, "consumer_status", json.RawMessage(`"observed"`))
	if err := Replay(forged, event); err == nil {
		t.Fatal("re-sealed unsupported consumer claim survived native replay")
	}
}

func checkContractOutput(t *testing.T, raw []byte, request Request) {
	t.Helper()
	var result contractWire
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if result.APIVersion != wireAPI || result.Atomic || result.ContractProfile != request.Profile ||
		result.APIEventCoverage != "partial" || result.ConsumerStatus != "not_observed" ||
		result.TransportStatus != "not_observed" || result.SystemKnowledgeStatus != "unknown" ||
		result.FreshnessStatus != "unknown" || result.SchemaEvaluationStatus != "not_performed" {
		t.Fatal("wire overclaims knowledge or confuses selected profile")
	}
	hasEvent := result.EventContract != nil
	hasHTTP := result.HTTPContract != nil
	if hasEvent == hasHTTP || (request.Profile == ClosedEventEnvelope202012) != hasEvent {
		t.Fatal("contract profile did not produce exactly its own declaration family")
	}
	sourceDigest := sha256.Sum256(request.ContractSource)
	if result.Source.Path != request.Path || result.Source.Bytes != int64(len(request.ContractSource)) ||
		result.Source.ContentSHA256 != hex.EncodeToString(sourceDigest[:]) ||
		result.ProjectID != testProject || result.RunID != testRun {
		t.Fatal("bound contract wire lost its exact source entry or inherited declarations")
	}
	if independently := mutateContractField(t, raw, "declarations_sha256", json.RawMessage(`""`)); !bytes.Equal(independently, raw) {
		t.Fatal("wire is not canonical or its self-seal did not bind the complete source artifact")
	}
}

func mutateContractField(t *testing.T, raw []byte, name string, replacement json.RawMessage) []byte {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	fields[name], fields["declarations_sha256"] = replacement, json.RawMessage(`""`)
	payload := encodeContractTestFields(t, fields)
	digest := sha256.Sum256(append([]byte("forgeos.governance.source-bound-api-event-declarations.v1\x00"), payload...))
	fields["declarations_sha256"] = json.RawMessage(`"` + hex.EncodeToString(digest[:]) + `"`)
	return encodeContractTestFields(t, fields)
}

func encodeContractTestFields(t *testing.T, fields map[string]json.RawMessage) []byte {
	t.Helper()
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(fields); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSuffix(out.Bytes(), []byte{'\n'})
}

func captureContractRequests(t *testing.T) []Request {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	requests := []Request{
		{Path: eventPath, Profile: ClosedEventEnvelope202012},
		{Path: openAPITestPath, Profile: OpenAPI31PayloadDeclarations},
	}
	for i := range requests {
		requests[i].ContractSource = copyContractSource(t, root, requests[i].Path)
	}
	runContractGit(t, root, git, "init", "-q", "--object-format=sha1")
	runContractGit(t, root, git, "add", "--", eventPath, openAPITestPath)
	runContractGit(t, root, git, "-c", "user.name=Fixture", "-c", "user.email=f@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic capture of exact declared contract sources")
	production, err := projectsnapshot.Capture(context.Background(), root, []string{"PATH=" + filepath.Dir(git)},
		testProject, testRun)
	if err != nil {
		t.Fatal(err)
	}
	for i := range requests {
		requests[i].ProjectProduction = production.JSON()
	}
	return requests
}

func copyContractSource(t *testing.T, root, relativePath string) []byte {
	t.Helper()
	path := filepath.FromSlash(relativePath)
	content, err := os.ReadFile(filepath.Join("..", "..", "..", path))
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, content, 0o644); err != nil {
		t.Fatal(err)
	}
	return content
}

func runContractGit(t *testing.T, root, git string, args ...string) {
	t.Helper()
	command := exec.Command(git, append([]string{"-C", root}, args...)...)
	command.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_AUTHOR_DATE=2020-02-03T04:05:06Z", "GIT_COMMITTER_DATE=2020-02-03T04:05:06Z")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("synthetic capture fixture: %v: %s", err, output)
	}
}
