//go:build unix

package planningconstraints

import (
	"bytes"
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"forgeos/forge-core/internal/assessmentinput"
	"forgeos/forge-core/internal/changeplanning"
)

const constraintsIntegrationDomain = "forgeos.governance.planning-control-constraints-preview.v1\x00"

type constraintsObservedReport struct {
	AssessmentJoinStatus  string `json:"assessment_join_status"`
	AuthorizationDecision string `json:"authorization_decision"`
	ExecutionReady        bool   `json:"execution_ready"`
	FreshnessStatus       string `json:"freshness_status"`
	G3Eligible            bool   `json:"g3_eligible"`
	RequiresInvestigation bool   `json:"requires_investigation"`
	ChangeID              string `json:"change_id"`
	ProjectID             string `json:"project_id"`
	RunID                 string `json:"run_id"`
	SourceEnvelopeSHA256  string `json:"source_envelope_sha256"`
	SourceManifestSHA256  string `json:"source_manifest_sha256"`
	SourceSnapshotSHA256  string `json:"source_snapshot_sha256"`
	Prerequisites         struct {
		ContextPackageRawSHA256 string `json:"context_package_raw_sha256"`
		ContextSourceTreeSHA256 string `json:"context_source_tree_sha256"`
		ContextTreeAlignment    string `json:"context_tree_alignment"`
		DesignManifestRawSHA256 string `json:"design_manifest_raw_sha256"`
		GraphStatus             string `json:"graph_status"`
		SharedDocumentBinding   string `json:"shared_document_binding"`
	} `json:"prerequisites"`
	Obligations struct {
		EffectiveMateriality  string                    `json:"effective_materiality"`
		EngineeringGates      []string                  `json:"engineering_gates"`
		HighestKnownRisk      string                    `json:"highest_known_risk"`
		MinimumMateriality    string                    `json:"minimum_materiality"`
		MinimumWorkflow       string                    `json:"minimum_workflow"`
		HumanApproval         constraintsObservedReview `json:"human_approval"`
		IndependentRiskReview constraintsObservedReview `json:"independent_risk_review"`
		RequiredReviewers     []string                  `json:"required_reviewers"`
		RequiredWorkflows     []string                  `json:"required_workflows"`
		SeparationOfDuties    struct {
			IdentityStatus string `json:"identity_status"`
			Requirement    string `json:"requirement"`
		} `json:"separation_of_duties"`
	} `json:"obligations"`
	Topology struct {
		Nodes  []constraintsObservedNode `json:"nodes"`
		Scope  string                    `json:"scope"`
		Status string                    `json:"status"`
		Waves  [][]string                `json:"waves"`
	} `json:"topology"`
}

type constraintsObservedReview struct {
	EvidenceStatus string   `json:"evidence_status"`
	Requirement    string   `json:"requirement"`
	Reasons        []string `json:"reasons"`
}

type constraintsObservedNode struct {
	ID                   string   `json:"id"`
	Kind                 string   `json:"kind"`
	Status               string   `json:"status"`
	DeclaredDesignStatus string   `json:"declared_design_status"`
	DependsOn            []string `json:"depends_on"`
}

func buildConstraintsIntegration(t *testing.T, request Request) ([]byte, constraintsObservedReport) {
	t.Helper()
	raw, err := Build(request)
	if err != nil {
		t.Fatal(err)
	}
	var report constraintsObservedReport
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatal(err)
	}
	if report.ExecutionReady || report.G3Eligible || report.AuthorizationDecision != "none" ||
		report.AssessmentJoinStatus != "not_performed" || !report.RequiresInvestigation ||
		report.FreshnessStatus != "unknown" {
		t.Fatal("preview gained final assessment, freshness, or authority")
	}
	return raw, report
}

func assertConstraintRefs(t *testing.T, report constraintsObservedReport, request Request) {
	t.Helper()
	capture := constraintsDecodeCapture(t, request.Planning.ProjectProduction)
	assessment := request.Assessment
	refs := report.Prerequisites
	if report.ChangeID != constraintsFixtureChange || report.ProjectID != constraintsFixtureProject ||
		report.RunID != constraintsFixtureRun || report.SourceEnvelopeSHA256 != capture.EnvelopeSHA256 ||
		report.SourceManifestSHA256 != capture.Snapshot.SourceManifestSHA256 ||
		report.SourceSnapshotSHA256 != capture.Snapshot.SnapshotSHA256 {
		t.Fatal("constraint output does not bind one exact source/change scope")
	}
	if refs.SharedDocumentBinding != "matched_captured_raw_files" ||
		refs.ContextPackageRawSHA256 != constraintsTestDigest(assessment.ContextPackage) ||
		refs.DesignManifestRawSHA256 != constraintsTestDigest(assessment.DesignManifest) ||
		refs.ContextSourceTreeSHA256 == capture.Snapshot.SourceManifestSHA256 ||
		refs.ContextTreeAlignment != "unknown" || refs.GraphStatus != "not_observed" {
		t.Fatal("matching raw documents changed context-tree or graph epistemic scope")
	}
}

func assertConstraintTopology(t *testing.T, report constraintsObservedReport) {
	t.Helper()
	topology := report.Topology
	want := [][]string{
		{"step:00:intake_routing"}, {"join:planning_authorization"}, {"gate:G0"},
		{"step:01:requirement_baseline"}, {"gate:G1"}, {"slot:02"}, {"slot:03", "slot:04"},
		{"gate:G2"}, {"slot:05"}, {"slot:06"}, {"slot:07"}, {"join:assessment"}, {"gate:G3"},
		{"step:08:plan_finalization"}, {"join:authorization"}, {"gate:G4"}, {"step:09:implementation_entry"},
	}
	if topology.Scope != "intake_to_implementation_entry" || topology.Status != "not_evaluated" ||
		!reflect.DeepEqual(topology.Waves, want) || len(topology.Nodes) != 18 {
		t.Fatalf("unexpected inert topology/waves: %v", topology.Waves)
	}
	nodes := make(map[string]constraintsObservedNode, len(topology.Nodes))
	for _, node := range topology.Nodes {
		if _, found := nodes[node.ID]; found || node.Status != "not_evaluated" {
			t.Fatal("duplicate or evaluated lifecycle node")
		}
		nodes[node.ID] = node
	}
	for _, gate := range []string{"gate:G0", "gate:G1", "gate:G2", "gate:G3", "gate:G4"} {
		if nodes[gate].Kind != "lifecycle_gate" {
			t.Fatalf("%s classified as a non-lifecycle gate", gate)
		}
	}
	assertConstraintTopologyDesign(t, nodes)
}

func assertConstraintTopologyDesign(t *testing.T, nodes map[string]constraintsObservedNode) {
	t.Helper()
	if nodes["slot:03"].DeclaredDesignStatus != "declared_not_applicable" ||
		nodes["slot:04"].DeclaredDesignStatus != "unknown" ||
		!slices.Equal(nodes["join:assessment"].DependsOn, []string{"slot:02", "slot:03", "slot:04", "slot:05", "slot:06", "slot:07"}) ||
		!slices.Equal(nodes["gate:G3"].DependsOn, []string{"join:assessment"}) ||
		!slices.Equal(nodes["gate:G4"].DependsOn, []string{"join:authorization"}) {
		t.Fatal("N/A/unknown/applicability skipped a structural prerequisite")
	}
}

func assertConstraintFloorL4(t *testing.T, report constraintsObservedReport) {
	t.Helper()
	obs := report.Obligations
	if obs.MinimumMateriality != "L4" || obs.MinimumWorkflow != "W3_systemic" ||
		obs.EffectiveMateriality != "unknown" || obs.HighestKnownRisk != "unknown" {
		t.Fatal("low costs or unknown hazard hid the production-data lifecycle floor")
	}
	if !slices.Equal(obs.EngineeringGates, []string{"arch", "build", "complexity", "lint", "security", "test"}) ||
		!slices.Equal(obs.RequiredReviewers, []string{"architect", "cto", "performance-engineer", "qa", "release-engineer", "reviewer", "security-engineer"}) ||
		!slices.Equal(obs.RequiredWorkflows, []string{"build", "deploy", "design", "discover", "evolve", "review"}) {
		t.Fatal("W3 obligations drifted or promoted engineering checks to lifecycle gates")
	}
	if obs.HumanApproval.Requirement != "required" || obs.HumanApproval.EvidenceStatus != "not_evaluated" ||
		!slices.Equal(obs.HumanApproval.Reasons, []string{"workflow_policy_floor"}) ||
		obs.IndependentRiskReview.Requirement != "required" ||
		!slices.Equal(obs.IndependentRiskReview.Reasons, []string{"materiality_floor"}) ||
		obs.SeparationOfDuties.IdentityStatus != "unverified" || obs.SeparationOfDuties.Requirement != "required" {
		t.Fatal("approval obligation promoted to evidence or lost independent assessment separation")
	}
}

func assertConstraintReview(t *testing.T, report constraintsObservedReport, human, independent string, reasons []string) {
	t.Helper()
	obs := report.Obligations
	if obs.HumanApproval.Requirement != human || obs.HumanApproval.EvidenceStatus != "not_evaluated" ||
		obs.IndependentRiskReview.Requirement != independent ||
		!slices.Equal(obs.HumanApproval.Reasons, reasons) || !slices.Equal(obs.IndependentRiskReview.Reasons, reasons) {
		t.Fatal("risk reasons weakened minimum or promoted a reviewed decision")
	}
}

func assertConstraintMutations(t *testing.T, raw []byte, request Request) {
	t.Helper()
	original := decodeConstraintJSON(t, raw)
	if !bytes.Equal(raw, canonicalConstraintJSON(t, original)) ||
		!bytes.Equal(raw, resealConstraintsForTest(t, original)) {
		t.Fatal("constraint report disagrees with independent canonical/domain encoder")
	}
	for _, mutant := range []struct {
		name string
		edit func(map[string]any)
	}{
		{"claim execution and receipt", func(obj map[string]any) {
			obj["execution_ready"], obj["g3_eligible"] = true, true
			obj["assessment_join_status"], obj["authorization_decision"] = "performed", "approved"
		}},
		{"retitle approval as accepted", func(obj map[string]any) {
			obj["obligations"].(map[string]any)["human_approval"].(map[string]any)["evidence_status"] = "approved"
		}},
		{"let G3 precede assessment join", func(obj map[string]any) {
			waves := obj["topology"].(map[string]any)["waves"].([]any)
			waves[11], waves[12] = waves[12], waves[11]
		}},
		{"remove N/A design slot edge", func(obj map[string]any) {
			for _, value := range obj["topology"].(map[string]any)["nodes"].([]any) {
				node := value.(map[string]any)
				if node["id"] == "join:assessment" {
					node["depends_on"] = []string{"slot:02", "slot:04", "slot:05", "slot:06", "slot:07"}
				}
			}
		}},
	} {
		t.Run(mutant.name, func(t *testing.T) {
			obj := decodeConstraintJSON(t, raw)
			mutant.edit(obj)
			if Replay(resealConstraintsForTest(t, obj), request) == nil {
				t.Fatal("independently re-sealed false authority or ordering replayed")
			}
		})
	}
}

func assertNativeSealBindings(t *testing.T, raw []byte, request Request) {
	t.Helper()
	p, err := changeplanning.Build(request.Planning)
	if err != nil {
		t.Fatal(err)
	}
	a, err := assessmentinput.Build(request.Assessment)
	if err != nil {
		t.Fatal(err)
	}
	refs := decodeConstraintJSON(t, raw)["prerequisites"].(map[string]any)
	pReport, aReport := decodeConstraintJSON(t, p), decodeConstraintJSON(t, a)
	if refs["planning_artifact_sha256"] != constraintsTestDigest(p) || refs["planning_report_sha256"] != pReport["report_sha256"] ||
		refs["assessment_artifact_sha256"] != constraintsTestDigest(a) || refs["assessment_report_sha256"] != aReport["report_sha256"] ||
		refs["context_sha256"] != aReport["context"].(map[string]any)["context_sha256"] ||
		refs["design_bindings_sha256"] != aReport["design"].(map[string]any)["design_sha256"] {
		t.Fatal("joined proof changed native SHA domains or raw preview digests")
	}
}

func decodeConstraintJSON(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var decoded map[string]any
	if err := decoder.Decode(&decoded); err != nil {
		t.Fatal(err)
	}
	return decoded
}

func canonicalConstraintJSON(t *testing.T, obj map[string]any) []byte {
	t.Helper()
	var buf bytes.Buffer
	encoder := json.NewEncoder(&buf)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(obj); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
}

func resealConstraintsForTest(t *testing.T, obj map[string]any) []byte {
	t.Helper()
	obj["report_sha256"] = ""
	obj["report_sha256"] = constraintsTestDigest(append([]byte(constraintsIntegrationDomain), canonicalConstraintJSON(t, obj)...))
	return canonicalConstraintJSON(t, obj)
}
