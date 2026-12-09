//go:build unix

package assessmentinput

import (
	"bytes"
	"encoding/json"
	"strconv"
	"testing"

	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/sourcealignedindex"
)

func assertInputFields(t *testing.T, object, expected map[string]any) {
	t.Helper()
	for key, value := range expected {
		if actual, exists := object[key]; !exists || actual != value {
			t.Errorf("field %q: got %v, want %v", key, actual, value)
		}
	}
}

func assertInputContext(t *testing.T, request Request, report map[string]any) {
	t.Helper()
	ctx, pkg := inputObject(t, report, "context"), inputJSON(t, request.ContextPackage)
	source := inputObject(t, pkg, "source_binding")
	assertInputFields(t, ctx, map[string]any{
		"context_sha256": pkg["context_sha256"], "package_artifact_sha256": inputDigest(request.ContextPackage),
		"request_sha256": pkg["request_sha256"], "request_artifact_sha256": inputDigest(request.ContextRequest),
		"source_revision_alignment": "matched_declared_label_only", "source_revision": source["source_revision"],
		"source_tree_alignment": "unknown", "source_tree_sha256": source["source_tree_sha256"], "freshness_status": "unknown",
	})
}

func assertInputDesign(t *testing.T, request Request, report map[string]any) {
	t.Helper()
	design, manifest := inputObject(t, report, "design"), inputJSON(t, request.DesignManifest)
	assertInputFields(t, design, map[string]any{"status": "source_bound_declarations", "manifest_sha256": manifest["manifest_sha256"],
		"manifest_raw_sha256": inputDigest(request.DesignManifest), "source_envelope_sha256": report["source_envelope_sha256"]})
	digest := design["design_sha256"]
	design["design_sha256"] = ""
	if digest != inputDigest(append([]byte("forgeos.governance.assessment-input-design-bindings.v1\x00"), inputCanonical(t, design)...)) {
		t.Fatal("independent design seal mismatch")
	}
	design["design_sha256"] = digest
	assertInputDesignNodes(t, request, design)
}

func assertInputDesignNodes(t *testing.T, request Request, design map[string]any) {
	t.Helper()
	rows, ok := design["nodes"].([]any)
	if !ok || len(rows) != 6 {
		t.Fatal("expected one explicit declaration per frozen-design slot 02–07")
	}
	entries := make(map[string]projectsnapshot.Entry)
	for _, entry := range inputSnapshot(t, request.ProjectProduction).Snapshot.SourceManifest.Entries {
		entries[entry.Path] = entry
	}
	for i, declared := range request.DesignNodes {
		row, ok := rows[i].(map[string]any)
		if !ok {
			t.Fatalf("slot %d is not an object", i)
		}
		assertInputFields(t, row, map[string]any{"node_id": declared.NodeID, "reason": declared.Reason, "status": declared.Status})
		witnesses, ok := row["witnesses"].([]any)
		if !ok || len(witnesses) != len(declared.Paths) {
			t.Fatalf("slot %s lost, fabricated, or nullified evidence", declared.NodeID)
		}
		for j, path := range declared.Paths {
			checkInputDesignWitness(t, witnesses[j], entries[path])
		}
	}
}

func checkInputDesignWitness(t *testing.T, got any, entry projectsnapshot.Entry) {
	t.Helper()
	actual, ok := got.(map[string]any)
	if !ok || entry.Kind != "regular" || entry.ContentSHA256 == nil {
		t.Fatal("expected a witness for an independently captured regular file")
	}
	assertInputFields(t, actual, map[string]any{
		"path": entry.Path, "path_sha256": entry.PathSHA256, "content_sha256": *entry.ContentSHA256,
		"entry_sha256": entry.EntrySHA256, "bytes": json.Number(strconv.FormatInt(entry.Bytes, 10)),
	})
}

func assertInputGraph(t *testing.T, current *sourcealignedindex.ExtendedProjection, report map[string]any) {
	t.Helper()
	expected := map[string]any{"freshness_status": "unknown", "system_knowledge_status": "unknown",
		"status": "index_not_bound_to_capture", "artifact_sha256": "", "index_sha256": ""}
	if current != nil {
		raw := current.JSON()
		expected["status"], expected["artifact_sha256"] = "source_bound_partial_only", inputDigest(raw)
		expected["index_sha256"] = inputJSON(t, raw)["index_sha256"]
	}
	assertInputFields(t, inputObject(t, report, "graph"), expected)
}

func assertInputReportSeal(t *testing.T, req Request, wire []byte, report map[string]any) {
	t.Helper()
	spine := inputSnapshot(t, req.ProjectProduction)
	assertInputFields(t, report, map[string]any{"alignment_status": "unknown", "assessment_join_status": "not_performed",
		"assessment_receipt": nil, "authority": "none", "g3_eligible": false, "freshness_status": "unknown",
		"requires_investigation": true, "source_envelope_sha256": spine.EnvelopeSHA256,
		"source_manifest_sha256": spine.Snapshot.SourceManifestSHA256, "source_snapshot_sha256": spine.Snapshot.SnapshotSHA256})
	assertInputFields(t, inputObject(t, report, "participants"), map[string]any{
		"independence_requirement": "required_by_declared_floor", "independence_status": "unverified"})
	const domain = "forgeos.governance.assessment-input-alignment-preview.v1\x00"
	if !bytes.Equal(wire, inputCanonical(t, report)) {
		t.Fatal("not canonical JSON")
	}
	want := report["report_sha256"]
	report["report_sha256"] = ""
	if want != inputDigest(append([]byte(domain), inputCanonical(t, report)...)) {
		t.Fatal("independent report seal mismatch")
	}
	report["g3_eligible"] = true
	report["report_sha256"] = inputDigest(append([]byte(domain), inputCanonical(t, report)...))
	if Replay(inputCanonical(t, report), req) == nil {
		t.Fatal("independently resealed false G3 eligibility replayed")
	}
}
