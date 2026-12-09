//go:build unix

package apicontractlexical

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"forgeos/forge-core/internal/projectsnapshot"
)

func TestHTTPDeltaSideRetainsExactNativeAndCaptureWitness(t *testing.T) {
	request := captureContractRequests(t)[1]
	side, err := projectHTTPDeltaSide(request)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := Project(request)
	if err != nil {
		t.Fatal(err)
	}
	var native contractWire
	if err := json.Unmarshal(wire, &native); err != nil {
		t.Fatal(err)
	}
	evidence := side.Evidence
	if evidence.Status != "observed" || side.Model == nil || len(side.Model.Operations) != len(native.HTTPContract.Operations) ||
		evidence.ArtifactSHA256 != rawDigest(wire) || evidence.DeclarationsSHA256 != native.DeclarationsSHA256 ||
		evidence.Source == nil || *evidence.Source != native.Source || !bytes.Equal(request.ContractSource, side.Raw) {
		t.Fatal("observed side differs from exact native projection")
	}
	requireDeltaCaptureIdentity(t, request, evidence)
	span := evidence.PathsRange
	if span == nil || span.StartByte < 0 || span.EndByte <= span.StartByte || span.EndByte > len(side.Raw) {
		t.Fatal("missing exact paths witness")
	}
	var paths map[string]json.RawMessage
	if err := json.Unmarshal(side.Raw[span.StartByte:span.EndByte], &paths); err != nil ||
		len(paths) != 1 || paths["/tasks"] == nil {
		t.Fatalf("paths range does not enclose the selected document's paths object: %v", err)
	}
	for _, operation := range side.Model.Operations {
		if operation.Range.StartByte < span.StartByte || operation.Range.EndByte > span.EndByte {
			t.Fatal("operation escaped the closed paths range")
		}
	}
	first := side.Raw[0]
	request.ContractSource[0] ^= 1
	if side.Raw[0] != first {
		t.Fatal("caller mutation reached the retained bound bytes")
	}
}

func TestHTTPDeltaSideKeepsMissingAndUnsupportedSeparate(t *testing.T) {
	observed := captureContractRequests(t)[1]
	absent := Request{ProjectProduction: observed.ProjectProduction, Profile: OpenAPI31PayloadDeclarations, Path: "missing.json"}
	tracked := captureTrackedAbsentDeltaRequest(t, observed)
	for _, request := range []Request{absent, tracked} {
		side, err := projectHTTPDeltaSide(request)
		if err != nil || side.Evidence.Status != "not_observed" || side.Model != nil || side.Evidence.Source != nil {
			t.Fatalf("absence became a selected document or an error: %+v, %v", side.Evidence, err)
		}
		requireNoDeltaNativeWitness(t, side.Evidence)
		requireDeltaCaptureIdentity(t, request, side.Evidence)
		request.ContractSource = observed.ContractSource
		if _, err := projectHTTPDeltaSide(request); err == nil {
			t.Fatal("detached bytes were accepted at an absent selected path")
		}
	}
	for _, raw := range [][]byte{[]byte(""), []byte("{broken"), []byte(`{"openapi":"3.2.0"}`)} {
		request := captureRefreshRequest(t, Request{
			Path: observed.Path, Profile: observed.Profile, ContractSource: raw,
		})
		side, err := projectHTTPDeltaSide(request)
		if err != nil || side.Evidence.Status != "unsupported_document" || side.Model != nil ||
			side.Evidence.Source == nil || side.Evidence.Source.Bytes != int64(len(raw)) ||
			side.Evidence.Source.ContentSHA256 != rawDigest(raw) {
			t.Fatalf("exact unsupported bytes lost their evidence: %+v, %v", side.Evidence, err)
		}
		requireNoDeltaNativeWitness(t, side.Evidence)
		requireDeltaCaptureIdentity(t, request, side.Evidence)
	}
}

func TestHTTPDeltaSideRejectsMissingEditedOrUnsafeSelection(t *testing.T) {
	request := captureContractRequests(t)[1]
	mutated := bytes.Clone(request.ContractSource)
	mutated[0] ^= 1
	for _, candidate := range []Request{
		{request.ProjectProduction, nil, request.Path, request.Profile},
		{request.ProjectProduction, mutated, request.Path, request.Profile},
		{request.ProjectProduction, request.ContractSource, request.Path, ClosedEventEnvelope202012},
		{append(bytes.Clone(request.ProjectProduction), '\n'), nil, "missing.json", request.Profile},
	} {
		if _, err := projectHTTPDeltaSide(candidate); err == nil {
			t.Fatal("exchanged or omitted exact capture input was accepted")
		}
	}
	for _, path := range []string{"/x.json", "a/../x.json", "C:x.json", "a\\x.json", "a//x.json", "x.txt", "a\u202ex.json", "a\xff.json"} {
		absent := Request{ProjectProduction: request.ProjectProduction, Profile: request.Profile, Path: path}
		if _, err := projectHTTPDeltaSide(absent); err == nil {
			t.Fatalf("unsafe absent source selector accepted: %q", path)
		}
	}
}

func requireNoDeltaNativeWitness(t *testing.T, proof deltaSideEvidence) {
	t.Helper()
	if proof.ArtifactSHA256 != "" || proof.DeclarationsSHA256 != "" || proof.PathsRange != nil {
		t.Fatal("side without a supported native document acquired artifact or paths evidence")
	}
}

func requireDeltaCaptureIdentity(t *testing.T, request Request, proof deltaSideEvidence) {
	t.Helper()
	captured, err := projectsnapshot.Decode(request.ProjectProduction)
	if err != nil {
		t.Fatal(err)
	}
	envelope := captured.Envelope()
	if proof.ProjectID != envelope.Snapshot.ProjectID || proof.RunID != envelope.Snapshot.RunID ||
		proof.SourceEnvelopeSHA256 != envelope.EnvelopeSHA256 || proof.SourceSnapshotSHA256 != envelope.Snapshot.SnapshotSHA256 ||
		proof.SourceManifestSHA256 != envelope.Snapshot.SourceManifestSHA256 {
		t.Fatal("side evidence did not retain the exact capture identity")
	}
}

func captureTrackedAbsentDeltaRequest(t *testing.T, source Request) Request {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	relative := "removed.json"
	filename := filepath.Join(root, relative)
	if err := os.WriteFile(filename, source.ContractSource, 0o644); err != nil {
		t.Fatal(err)
	}
	runContractGit(t, root, git, "init", "-q", "--object-format=sha1")
	runContractGit(t, root, git, "add", "--", relative)
	runContractGit(t, root, git, "-c", "user.name=Fixture", "-c", "user.email=f@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "track source before local removal")
	if err := os.Remove(filename); err != nil {
		t.Fatal(err)
	}
	production, err := projectsnapshot.Capture(context.Background(), root,
		[]string{"PATH=" + filepath.Dir(git)}, testProject, refreshRun)
	if err != nil {
		t.Fatal(err)
	}
	entries := production.Envelope().Snapshot.SourceManifest.Entries
	if len(entries) != 1 || entries[0].Path != relative || entries[0].Kind != "tracked_absent" {
		t.Fatal("test did not create the intended tracked-absent capture")
	}
	return Request{ProjectProduction: production.JSON(), Profile: source.Profile, Path: relative}
}
