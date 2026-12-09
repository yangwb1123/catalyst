package reflectioncase

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"testing"

	command "forgeos/forge-core/internal/commandobservationevidencecontract"
	"forgeos/forge-core/internal/contextpackagecontract"
	"forgeos/forge-core/internal/governancecontract"
)

func readFixture(t *testing.T, name string, target any) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "contracts", "fixtures", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatal(err)
	}
}

func assembleContext(t *testing.T) (Binding, []byte, []byte) {
	t.Helper()
	var fixture struct {
		Request contextpackagecontract.BuildRequest `json:"request"`
	}
	readFixture(t, "context-package-v1.json", &fixture)
	req, err := contextpackagecontract.CanonicalRequestJSON(&fixture.Request)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := contextpackagecontract.Assemble(&fixture.Request, byteCounter{})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := contextpackagecontract.CanonicalPackageJSON(pkg)
	if err != nil {
		t.Fatal(err)
	}
	task, source := pkg.TaskBinding, pkg.SourceBinding
	return Binding{ArtifactSHA256: rawDigest([]byte("selected design")), AsOfUnixMS: source.AsOfUnixMS, ChangeID: task.ChangeID,
		ContextSHA256: pkg.ContextSHA256, PolicySHA256: source.PolicySHA256, ProjectID: task.ProjectID, RunID: task.RunID,
		SourceRevision: source.SourceRevision, SourceTreeSHA256: source.SourceTreeSHA256, TaskID: task.TaskID}, req, raw
}

func commandEvidence(t *testing.T, b Binding, exitCode int64) *command.Adaptation {
	t.Helper()
	return adaptCommand(t, b, exitCode, func(*command.Request) {})
}

func adaptCommand(t *testing.T, b Binding, exitCode int64, change func(*command.Request)) *command.Adaptation {
	t.Helper()
	var fixture struct {
		Request command.Request `json:"request"`
	}
	readFixture(t, "command-observation-evidence-adapter-v1.json", &fixture)
	req := fixture.Request
	req.Binding.ContextSHA256, req.Binding.PolicySHA256 = b.ContextSHA256, b.PolicySHA256
	req.Binding.ProjectID, req.Binding.Scope = b.ProjectID, b.TaskID
	req.Binding.Subjects = []string{"artifact:" + b.ArtifactSHA256, "check:architecture"}
	req.Observation.Source.SourceRevision, req.Observation.Source.SourceTreeSHA256 = b.SourceRevision, b.SourceTreeSHA256
	req.Observation.Producer.RunID, req.Observation.Termination.ExitCode = b.RunID, &exitCode
	req.Observation.StartedAtUnixMS, req.Observation.EndedAtUnixMS = b.AsOfUnixMS-2, b.AsOfUnixMS-1
	change(&req)
	observed, err := command.Adapt(req)
	if err != nil {
		t.Fatal(err)
	}
	return observed
}

func fixtureAssumption(t *testing.T, b Binding, expire bool) []byte {
	t.Helper()
	claim := nativeAssumption(b)
	if expire {
		claim.Status.ValidUntilUnixMS = &b.AsOfUnixMS
	}
	raw, err := encode(claim, maxCaseBytes)
	if err != nil {
		t.Fatal(err)
	}
	claim.Integrity.CanonicalSHA256 = sealedDigest("forgeos.governance.knowledge-claim.v1", raw)
	raw, err = encode(claim, maxCaseBytes)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := governancecontract.DecodeRecord(raw); err != nil {
		t.Fatal(err)
	}
	return raw
}

func nativeAssumption(b Binding) governancecontract.KnowledgeClaim {
	created, confidence := b.AsOfUnixMS-20, int64(100)
	return governancecontract.KnowledgeClaim{
		APIVersion: governancecontract.APIVersion, Integrity: governancecontract.Integrity{Canonicalization: Canonicalization},
		Kind: governancecontract.ClaimKind,
		Metadata: governancecontract.Metadata{AggregateID: "assumption-ldap", ContextSHA256: b.ContextSHA256, CreatedAtUnixMS: created,
			CreatedBy: governancecontract.Principal{AuthorityDomain: "shadow", PrincipalID: "synthetic-planner", PrincipalType: "agent",
				Role: "planner", RunID: b.RunID}, PolicySHA256: b.PolicySHA256, ProjectID: b.ProjectID, RecordID: "assumption-ldap-v1",
			Scope: b.TaskID, Sequence: 1, SourceRevision: b.SourceRevision, SourceTreeSHA256: b.SourceTreeSHA256, SupersedesRecordIDs: []string{}},
		Spec: governancecontract.ClaimSpec{ClaimType: "assumption", ConfidenceMicros: &confidence, ContradictingEvidenceRecordIDs: []string{},
			DerivedFromClaimRecordIDs: []string{}, ObjectType: "boolean", ObjectValue: governancecontract.Scalar{Kind: "boolean", Boolean: true},
			Owner: governancecontract.ClaimOwner{PrincipalID: "declared-data-owner", PrincipalType: "human"}, Predicate: "ldap_required",
			Reasoning: "A synthetic unverified planner explanation", Subject: "employee-directory", SupportingEvidenceRecordIDs: []string{},
			ValidationPlan: &governancecontract.ValidationPlan{DueAtUnixMS: b.AsOfUnixMS + 20, ImpactIfFalse: "Independent migration behavior",
				Method: "Inspect selected scope", OwnerID: "declared-data-owner", RequiredEvidenceTypes: []string{"repo_locator"}}},
		Status: governancecontract.Status{ReasonCodes: []string{}, State: "open", ValidFromUnixMS: created},
	}
}

func fixtureInputs(t *testing.T, exitCode int64) (FirstPassInput, Case) {
	t.Helper()
	b, req, pkg := assembleContext(t)
	observation := commandEvidence(t, b, exitCode)
	ref := observation.Evidence.Header().RecordID
	c := Case{APIVersion: CaseAPI, Assumptions: []AssumptionRequirement{{RecordID: "assumption-ldap-v1", UsedAsGuard: true}},
		Binding: b, Canonicalization: Canonicalization, CaseID: "r0-feature-case", RequiredVerifications: []VerificationRequirement{
			{CheckID: "architecture", CommandSHA256: observation.CommandSHA256, EvidenceID: &ref, EvidenceType: "gate_result"},
			{CheckID: "integration", CommandSHA256: rawDigest([]byte("expected integration command")), EvidenceType: "test_run"},
		}}
	return FirstPassInput{CaseJSON: canonicalCase(t, c), CommandWitnesses: []CommandWitness{{EvidenceID: ref, RequestJSON: observation.RequestJSON()}},
		ContextPackageJSON: pkg, ContextRequestJSON: req,
		RecordsJSON: exactSet(t, observation.EvidenceJSON(), fixtureAssumption(t, b, false))}, c
}

func exactSet(t *testing.T, values ...[]byte) []byte {
	t.Helper()
	sort.Slice(values, func(i, j int) bool {
		left, leftErr := governancecontract.DecodeRecord(values[i])
		right, rightErr := governancecontract.DecodeRecord(values[j])
		if leftErr != nil || rightErr != nil {
			t.Fatalf("invalid native fixture record: %v, %v", leftErr, rightErr)
		}
		return left.Header().RecordID < right.Header().RecordID
	})
	result := append([]byte{'['}, bytes.Join(values, []byte{','})...)
	return append(result, ']')
}

func canonicalCase(t *testing.T, c Case) []byte {
	t.Helper()
	raw, err := CanonicalCaseJSON(c)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func canonicalLock(t *testing.T, input FirstPassInput) ([]byte, firstPass) {
	t.Helper()
	raw, err := LockFirstPass(input)
	if err != nil {
		t.Fatal(err)
	}
	var lock firstPass
	if err := json.Unmarshal(raw, &lock); err != nil {
		t.Fatal(err)
	}
	return raw, lock
}

func selectRoute(lock firstPass, destination string) RoutingRequest {
	out := RoutingRequest{APIVersion: RouteAPI, Canonicalization: Canonicalization,
		FirstPassSHA256: lock.FirstPassSHA256, Routes: []RoutingChoice{}}
	for _, f := range lock.Findings {
		out.Routes = append(out.Routes, RoutingChoice{Destination: destination, FindingID: f.FindingID, OwnerRef: "declared-proposal-owner"})
	}
	return out
}

func canonicalRoutes(t *testing.T, value RoutingRequest) []byte {
	t.Helper()
	raw, err := CanonicalRoutingRequestJSON(value)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
