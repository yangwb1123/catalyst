//go:build unix

package planningconstraints

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"forgeos/forge-core/internal/assessmentinput"
	"forgeos/forge-core/internal/changeplanning"
	"forgeos/forge-core/internal/contextpackagecontract"
	"forgeos/forge-core/internal/outputbinding"
	"forgeos/forge-core/internal/projectsnapshot"
)

const (
	constraintsFixtureProject = "workflow-constraints-fixture"
	constraintsFixtureRun     = "workflow-constraints-run"
	constraintsFixtureChange  = "change-lifecycle-dependency"
	constraintsContextPath    = "docs/fixture/captured/primary-context.json"
	constraintsDesignPath     = "docs/fixture/captured/primary-design.json"
	constraintsOtherContext   = "docs/fixture/captured/alternate-context.json"
	constraintsOtherDesign    = "docs/fixture/captured/alternate-design.json"
	constraintsProductPath    = "docs/fixture/design/02-product.md"
	constraintsNAPath         = "docs/fixture/design/03-declared-ui-na.md"
	constraintsArchPath       = "docs/fixture/design/05-architecture.md"
	constraintsBasisPath      = "docs/fixture/planning-basis.md"
	constraintsWorkflowPath   = ".agent/engineering/workflow-profiles.yml"
	constraintsBackendPath    = ".agent/engineering/backend-decision-gates.yml"
)

type constraintsTestRepo struct{ root, git string }

type constraintsFixture struct {
	repo    constraintsTestRepo
	request Request
}

func newConstraintsFixture(t *testing.T) constraintsFixture {
	t.Helper()
	repo := initConstraintsRepo(t)
	design := constraintsDesignSources()
	for _, source := range design {
		repo.write(t, source.Path, source.Content)
	}
	evidence := []changeplanning.SourceInput{
		{Path: constraintsWorkflowPath, Content: constraintsReadRepo(t, constraintsWorkflowPath)},
		{Path: constraintsBackendPath, Content: constraintsReadRepo(t, constraintsBackendPath)},
		{Path: constraintsBasisPath, Content: []byte("# Synthetic cost and risk worksheet\n")},
	}
	for _, source := range evidence {
		repo.write(t, source.Path, source.Content)
	}
	repo.commit(t)
	originalRaw := repo.capture(t)
	original := constraintsDecodeCapture(t, originalRaw)
	assessment := makeConstraintsAssessment(t, original, design)
	evidence = append(evidence, writeConstraintsWitnesses(t, repo, original, assessment)...)
	slices.SortFunc(evidence, func(a, b changeplanning.SourceInput) int { return cmp.Compare(a.Path, b.Path) })
	assessment.ProjectProduction = repo.capture(t)
	current := constraintsDecodeCapture(t, assessment.ProjectProduction)
	if original.Snapshot.SourceManifest.SourceRevision != current.Snapshot.SourceManifest.SourceRevision ||
		original.Snapshot.SourceManifestSHA256 == current.Snapshot.SourceManifestSHA256 {
		t.Fatal("writing captured context/design witnesses should change the manifest without moving HEAD")
	}
	return constraintsFixture{repo: repo, request: Request{
		Planning:   makeConstraintsPlanning(assessment.ProjectProduction, evidence),
		Assessment: assessment,
	}}
}

func writeConstraintsWitnesses(t *testing.T, repo constraintsTestRepo, capture projectsnapshot.Envelope,
	assessment assessmentinput.Request) []changeplanning.SourceInput {
	t.Helper()
	_, otherContext := makeConstraintsContext(t, capture, "other-task-same-change")
	otherDesign := constraintsManifest(t, assessment.DesignSources[:1])
	evidence := []changeplanning.SourceInput{
		{Path: constraintsContextPath, Content: assessment.ContextPackage},
		{Path: constraintsDesignPath, Content: assessment.DesignManifest},
		{Path: constraintsOtherContext, Content: otherContext},
		{Path: constraintsOtherDesign, Content: otherDesign},
	}
	for _, source := range evidence {
		repo.write(t, source.Path, source.Content)
	}
	return evidence
}

func constraintsDesignSources() []assessmentinput.DesignSource {
	return []assessmentinput.DesignSource{
		{Path: constraintsProductPath, Content: []byte("# Product scope\nSynthetic checkout migration.\n")},
		{Path: constraintsNAPath, Content: []byte("# Declared UX not applicable\nEvidence is not a signed decision.\n")},
		{Path: constraintsArchPath, Content: []byte("# Architecture\nCompatibility and rollback are unresolved.\n")},
	}
}

func makeConstraintsAssessment(t *testing.T, capture projectsnapshot.Envelope, design []assessmentinput.DesignSource) assessmentinput.Request {
	t.Helper()
	contextRequest, contextPackage := makeConstraintsContext(t, capture, "assessment-task")
	return assessmentinput.Request{
		ChangeID: constraintsFixtureChange, ContextRequest: contextRequest, ContextPackage: contextPackage,
		DesignManifest: constraintsManifest(t, design), DesignSources: design,
		DesignNodes: []assessmentinput.DesignNodeInput{
			{NodeID: "02", Status: "present", Paths: []string{constraintsProductPath}},
			{NodeID: "03", Status: "declared_not_applicable", Reason: "no_ux_selected", Paths: []string{constraintsNAPath}},
			{NodeID: "04", Status: "unknown", Reason: "domain_not_observed"},
			{NodeID: "05", Status: "present", Paths: []string{constraintsArchPath}},
			{NodeID: "06", Status: "unknown", Reason: "data_not_observed"},
			{NodeID: "07", Status: "unknown", Reason: "api_not_observed"},
		},
		Participants: assessmentinput.ParticipantInput{
			AssessorRef: "person:reviewer", PrincipalDesignerRef: "person:designer",
		},
	}
}

func makeConstraintsPlanning(production []byte, evidence []changeplanning.SourceInput) changeplanning.Request {
	return changeplanning.Request{
		ProjectProduction: production, ChangeID: constraintsFixtureChange, Evidence: evidence,
		ContextPath: constraintsContextPath, DesignPath: constraintsDesignPath,
		Cost: changeplanning.CostRequest{BandThresholds: changeplanning.CandidateBands{MediumAt: 100, HighAt: 300, CriticalAt: 500},
			HorizonDays: 90, Items: constraintsCostRows(), PolicyBasisPath: constraintsBasisPath},
		Risk: changeplanning.RiskRequest{Bands: changeplanning.RiskBands{MediumAt: 4, HighAt: 8, CriticalAt: 12},
			PolicyBasisPath: constraintsBasisPath},
		Floor: changeplanning.FloorRequest{DeclaredMinimum: "L0", BackendTriggers: []string{"production_data"}},
	}
}

func constraintsCostRows() []changeplanning.CostInput {
	var result []changeplanning.CostInput
	for _, category := range []string{"cross_team_coordination", "future_maintenance", "implementation", "migration_backfill",
		"operations_support", "rollout_rollback", "test_review"} {
		low, high := int64(1), int64(2)
		result = append(result, changeplanning.CostInput{
			Basis: "synthetic worksheet bounds", BasisPath: constraintsBasisPath, Category: category,
			Confidence: "low", MinMinutes: &low, MaxMinutes: &high, Status: "estimated",
		})
	}
	return result
}

func constraintsHighHazard() []changeplanning.HazardInput {
	return []changeplanning.HazardInput{{
		ID: "service-delay", Scenario: "Synthetic interruption needing manual recovery", BasisPath: constraintsBasisPath,
		Likelihood: 3, Impact: 3, BlastRadius: "one service", Reversibility: "recoverable",
		Exposure: "internal", Detectability: "post-change validation", SecurityPrivacyData: "none",
		RiskOwner: "service-owner",
	}}
}

func constraintsManifest(t *testing.T, sources []assessmentinput.DesignSource) []byte {
	t.Helper()
	var items []outputbinding.ManifestItem
	for _, source := range sources {
		items = append(items, outputbinding.ManifestItem{Path: source.Path, Bytes: int64(len(source.Content)),
			SHA256: constraintsTestDigest(source.Content)})
	}
	m, err := outputbinding.SealManifest(items)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := outputbinding.CanonicalManifestJSON(m)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

type constraintsByteCounter struct{}

func (constraintsByteCounter) Identity() contextpackagecontract.TokenizerIdentity {
	return contextpackagecontract.TokenizerIdentity{
		TokenizerID:     "forgeos.token-counter.utf8-bytes/v1",
		TokenizerSHA256: "44799f99769528ecb46bcad483faf2d8ff4ab086bf32b2fe692a18f0eebea3cf",
	}
}

func (constraintsByteCounter) Count(raw []byte) (uint64, error) { return uint64(len(raw)), nil }

func makeConstraintsContext(t *testing.T, capture projectsnapshot.Envelope, task string) ([]byte, []byte) {
	t.Helper()
	var source struct {
		Request contextpackagecontract.BuildRequest `json:"request"`
	}
	raw := constraintsReadRepo(t, "docs/contracts/fixtures/context-package-v1.json")
	if err := json.Unmarshal(raw, &source); err != nil {
		t.Fatal(err)
	}
	req := &source.Request
	req.TaskBinding.ProjectID = capture.Snapshot.ProjectID
	req.TaskBinding.RunID = capture.Snapshot.RunID
	req.TaskBinding.ChangeID = constraintsFixtureChange
	req.TaskBinding.TaskID = task
	req.SourceBinding.SourceRevision = capture.Snapshot.SourceManifest.SourceRevision
	req.SourceBinding.SourceTreeSHA256 = constraintsTestDigest([]byte("context-native declared tree"))
	reqRaw, err := contextpackagecontract.CanonicalRequestJSON(req)
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := contextpackagecontract.Assemble(req, constraintsByteCounter{})
	if err != nil {
		t.Fatal(err)
	}
	pkgRaw, err := contextpackagecontract.CanonicalPackageJSON(pkg)
	if err != nil {
		t.Fatal(err)
	}
	return reqRaw, pkgRaw
}

func initConstraintsRepo(t *testing.T) constraintsTestRepo {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	repo := constraintsTestRepo{root, git}
	repo.run(t, "init", "-q", "--object-format=sha1")
	return repo
}

func (repo constraintsTestRepo) write(t *testing.T, path string, raw []byte) {
	t.Helper()
	destination := filepath.Join(repo.root, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

func (repo constraintsTestRepo) commit(t *testing.T) {
	t.Helper()
	repo.run(t, "add", "--", ".")
	repo.run(t, "-c", "user.name=Fixtures", "-c", "user.email=fixture@example.invalid",
		"-c", "commit.gpgsign=false", "commit", "-qm", "synthetic constraints baseline")
}

func (repo constraintsTestRepo) run(t *testing.T, arguments ...string) {
	t.Helper()
	args := append([]string{"-C", repo.root, "-c", "core.autocrlf=false", "-c", "core.hooksPath=" + os.DevNull}, arguments...)
	cmd := exec.Command(repo.git, args...)
	cmd.Env = []string{"PATH=" + filepath.Dir(repo.git), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull,
		"GIT_AUTHOR_DATE=2020-01-02T03:04:05Z", "GIT_COMMITTER_DATE=2020-01-02T03:04:05Z"}
	if raw, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture Git %q: %v: %s", arguments, err, raw)
	}
}

func (repo constraintsTestRepo) capture(t *testing.T) []byte {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	value, err := projectsnapshot.Capture(ctx, repo.root, []string{"PATH=" + filepath.Dir(repo.git)},
		constraintsFixtureProject, constraintsFixtureRun)
	if err != nil {
		t.Fatal(err)
	}
	return value.JSON()
}

func constraintsDecodeCapture(t *testing.T, raw []byte) projectsnapshot.Envelope {
	t.Helper()
	value, err := projectsnapshot.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return value.Envelope()
}

func constraintsReadRepo(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(path)))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func constraintsTestDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}
