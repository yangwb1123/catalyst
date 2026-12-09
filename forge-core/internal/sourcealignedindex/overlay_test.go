//go:build unix

package sourcealignedindex

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"forgeos/forge-core/internal/projectsnapshot"
)

func TestOverlayEventOnlyWithoutWitnessesStaysUnknown(t *testing.T) {
	raw, err := os.ReadFile(refreshGoldenPath)
	if err != nil {
		t.Fatal(err)
	}
	request, _ := decodeRefreshGolden(t, raw).requests(t)
	index := buildExtendedFixture(t, request)
	_, _, query, _ := overlayEventFixture(t)
	query.Documents, query.RegistrySource, query.RegistryPath = nil, nil, ""
	inputs := OverlayInputs{Event: &query}
	wire, err := BuildObservationOverlay(index, request.ProjectProduction, inputs)
	if err != nil {
		t.Fatal(err)
	}
	var report observationOverlayWire
	if err := json.Unmarshal(wire, &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Attachments) != 1 || report.Attachments[0].ObservationStatus != "unknown" ||
		report.Attachments[0].Witnesses == nil || len(report.Attachments[0].Witnesses) != 0 ||
		report.CoverageAggregation != "not_performed" || !report.InvestigationRequired ||
		report.SystemKnowledgeStatus != "unknown" || ReplayObservationOverlay(wire, request, inputs) != nil {
		t.Fatal("unknown event query gained a source witness, coverage verdict, or conclusive observation")
	}
}

func TestOverlayRefusesUnboundBaseOrEmptySelection(t *testing.T) {
	raw, err := os.ReadFile(refreshGoldenPath)
	if err != nil {
		t.Fatal(err)
	}
	before, after := decodeRefreshGolden(t, raw).requests(t)
	index := buildExtendedFixture(t, before)
	variants := []struct {
		name    string
		index   *ExtendedProjection
		capture []byte
		inputs  OverlayInputs
	}{
		{"nil base", nil, before.ProjectProduction, OverlayInputs{}},
		{"zero base", &ExtendedProjection{}, before.ProjectProduction, OverlayInputs{}},
		{"wrong captured worktree", index, after.ProjectProduction, OverlayInputs{}},
		{"tampered capture bytes", index, append(bytes.Clone(before.ProjectProduction), '\n'), OverlayInputs{}},
		{"no additional contributor", index, before.ProjectProduction, OverlayInputs{}},
		{"selected empty release", index, before.ProjectProduction, OverlayInputs{ReleaseWorkflow: []byte{}}},
	}
	for _, variant := range variants {
		t.Run(variant.name, func(t *testing.T) {
			result, err := BuildObservationOverlay(variant.index, variant.capture, variant.inputs)
			if err == nil || result != nil {
				t.Fatal("invalid capture or input unexpectedly emitted a partial overlay")
			}
		})
	}
	if ReplayObservationOverlay(nil, before, OverlayInputs{}) == nil ||
		ReplayObservationOverlay(make([]byte, maxWireBytes+1), before, OverlayInputs{}) == nil {
		t.Fatal("empty or oversized expected overlay accepted")
	}
}

func TestOverlayWitnessRequiresExactIncludedRegularSource(t *testing.T) {
	const path = "docs/contracts/example.json"
	raw := []byte("included declaration")
	hash := rawDigest(raw)
	entry := projectsnapshot.Entry{Path: path, Kind: "regular", Bytes: int64(len(raw)),
		ContentSHA256: &hash, EntrySHA256: "entry-seal", PathSHA256: "path-seal"}
	result, err := overlayWitness([]projectsnapshot.Entry{entry}, path, "profile", raw)
	if err != nil || result.ContentSHA256 != hash || result.EntrySHA256 != entry.EntrySHA256 ||
		result.PathSHA256 != entry.PathSHA256 || result.Profile != "profile" {
		t.Fatalf("missing exact regular source witness: %+v %v", result, err)
	}
	if _, err := overlayWitness([]projectsnapshot.Entry{entry}, "different/path", "profile", raw); err == nil {
		t.Fatal("identical bytes borrowed from a different path")
	}
	tampered := bytes.Clone(raw)
	tampered[0] ^= 1
	if _, err := overlayWitness([]projectsnapshot.Entry{entry}, path, "profile", tampered); err == nil {
		t.Fatal("same-length replacement source accepted")
	}
	for _, nonregular := range []string{"tracked_absent", "symlink", "excluded"} {
		entry.Kind = nonregular
		if _, err := overlayWitness([]projectsnapshot.Entry{entry}, path, "profile", raw); err == nil {
			t.Fatalf("nonregular %s admitted as observed witness", nonregular)
		}
	}
	if _, err := overlayWitness(nil, path, "profile", nil); err == nil {
		t.Fatal("missing payload admitted as an empty declaration")
	}
}
