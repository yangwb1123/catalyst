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

const refreshRun = "contract-changed-capture"

func TestRefreshRebindsBothProfilesAndMatchesCold(t *testing.T) {
	for _, original := range captureContractRequests(t) {
		t.Run(original.Profile, func(t *testing.T) {
			prior, reused, err := Refresh(nil, original)
			if err != nil || reused || len(prior.JSON()) == 0 {
				t.Fatalf("unexpected cold result: reused=%v err=%v", reused, err)
			}
			fresh := captureRefreshRequest(t, original)
			warm := requireFreshContract(t, prior, fresh, true)
			if warm.event != prior.event || warm.http != prior.http {
				t.Fatal("warm output did not reuse the validated declaration facts")
			}
			var before, after contractWire
			if err := json.Unmarshal(prior.JSON(), &before); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(warm.JSON(), &after); err != nil {
				t.Fatal(err)
			}
			if before.Source.EnvelopeSHA256 == after.Source.EnvelopeSHA256 ||
				before.Source.SnapshotSHA256 == after.Source.SnapshotSHA256 ||
				before.DeclarationsSHA256 == after.DeclarationsSHA256 ||
				before.Source.ContentSHA256 != after.Source.ContentSHA256 ||
				after.RunID != refreshRun || after.ProjectID != testProject ||
				after.FreshnessStatus != "unknown" {
				t.Fatal("warm capture did not rebind/reseal source evidence with unchanged lexical facts")
			}
			if err := Replay(prior.JSON(), fresh); err == nil {
				t.Fatal("stale capture output passed replay on the fresh capture")
			}
		})
	}
}

func TestRefreshReextractsChangedContentAndSameBytesAtNewPath(t *testing.T) {
	original := captureContractRequests(t)[0]
	prior := requireFreshContract(t, nil, original, false)
	changed := original
	changed.ContractSource = bytes.ReplaceAll(original.ContractSource,
		[]byte("forge.prompt.accepted.v1"), []byte("forge.prompt.accepted.v2"))
	if bytes.Equal(original.ContractSource, changed.ContractSource) ||
		len(original.ContractSource) != len(changed.ContractSource) {
		t.Fatal("fixture did not exercise a same-length byte edit")
	}
	changed = captureRefreshRequest(t, changed)
	projected := requireFreshContract(t, prior, changed, false)
	if projected.event == prior.event || projected.event.EventType != "forge.prompt.accepted.v2" {
		t.Fatal("byte edit did not produce fresh lexical declarations")
	}

	moved := original
	moved.Path = "docs/contracts/moved-audit-schema.json"
	moved = captureRefreshRequest(t, moved)
	projected = requireFreshContract(t, prior, moved, false)
	if projected.event == prior.event || projected.path != moved.Path {
		t.Fatal("a new source path reused facts despite changed selection")
	}
}

func TestRefreshRejectsStalePreimageEvenForReusableSeed(t *testing.T) {
	original := captureContractRequests(t)[0]
	prior := requireFreshContract(t, nil, original, false)
	badEnvelope := original
	badEnvelope.ProjectProduction = append(bytes.Clone(original.ProjectProduction), '\n')
	absent := original
	absent.ProjectProduction = captureRefreshRequest(t, Request{
		Path: "docs/contracts/other-audit-schema.json", ContractSource: original.ContractSource,
	}).ProjectProduction
	mismatch := original
	changed := original
	changed.ContractSource = append(bytes.Clone(original.ContractSource), ' ')
	mismatch.ProjectProduction = captureRefreshRequest(t, changed).ProjectProduction
	confused := original
	confused.Profile = OpenAPI31PayloadDeclarations
	for _, rejected := range []Request{badEnvelope, absent, mismatch, confused} {
		if projected, reused, err := Refresh(prior, rejected); projected != nil || reused || err == nil {
			t.Fatalf("unbound or incompatible request accepted: reused=%v err=%v", reused, err)
		}
	}
}

func TestRefreshKeepsSeedAndOutputOwnership(t *testing.T) {
	input := captureContractRequests(t)[1]
	pristine := bytes.Clone(input.ContractSource)
	zero := &Projection{}
	if zero.JSON() != nil || (*Projection)(nil).JSON() != nil {
		t.Fatal("empty projection unexpectedly exposes an artifact")
	}
	prior := requireFreshContract(t, zero, input, false)
	output := prior.JSON()
	first := output[0]
	output[0] ^= 1
	input.ContractSource[0] ^= 1
	input.ContractSource = pristine
	warm := requireFreshContract(t, prior, input, true)
	if prior.JSON()[0] != first || warm.JSON()[0] != first {
		t.Fatal("caller mutation reached immutable retained projection data")
	}
}

func requireFreshContract(t *testing.T, prior *Projection, request Request, expectReuse bool) *Projection {
	t.Helper()
	projected, reused, err := Refresh(prior, request)
	if err != nil || reused != expectReuse || len(projected.JSON()) == 0 {
		t.Fatalf("refresh: reused=%v (want %v), err=%v", reused, expectReuse, err)
	}
	cold, err := Project(request)
	if err != nil || !bytes.Equal(projected.JSON(), cold) {
		t.Fatalf("warm/cold exact bytes differ: err=%v", err)
	}
	return projected
}

func captureRefreshRequest(t *testing.T, request Request) Request {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	filename := filepath.Join(root, filepath.FromSlash(request.Path))
	if err := os.MkdirAll(filepath.Dir(filename), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, request.ContractSource, 0o644); err != nil {
		t.Fatal(err)
	}
	runContractGit(t, root, git, "init", "-q", "--object-format=sha1")
	runContractGit(t, root, git, "add", "--", request.Path)
	runContractGit(t, root, git, "-c", "user.name=Fixture", "-c", "user.email=f@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "separate capture for refresh")
	production, err := projectsnapshot.Capture(context.Background(), root,
		[]string{"PATH=" + filepath.Dir(git)}, testProject, refreshRun)
	if err != nil {
		t.Fatal(err)
	}
	request.ProjectProduction = production.JSON()
	return request
}
