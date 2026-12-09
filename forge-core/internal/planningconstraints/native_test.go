package planningconstraints

import (
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/assessmentinput"
	"forgeos/forge-core/internal/changeplanning"
)

func TestSharedPreimagesDoNotAcceptLabelsOrDetachedDocuments(t *testing.T) {
	context, design, snapshot := []byte("context bytes"), []byte("manifest bytes"), []byte("capture bytes")
	good := Request{
		Planning: changeplanning.Request{
			ChangeID: "same-change", ProjectProduction: snapshot, ContextPath: "design/context", DesignPath: "design/manifest",
			Evidence: []changeplanning.SourceInput{
				{Path: "design/context", Content: context}, {Path: "design/manifest", Content: design},
			},
		},
		Assessment: assessmentinput.Request{
			ChangeID: "same-change", ProjectProduction: slices.Clone(snapshot),
			ContextPackage: slices.Clone(context), DesignManifest: slices.Clone(design),
		},
	}
	if err := checkSharedPreimages(good); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*Request){
		func(r *Request) { r.Assessment.ChangeID = "other-change" },
		func(r *Request) { r.Assessment.ProjectProduction = []byte("differ bytes") },
		func(r *Request) { r.Assessment.ContextPackage = nil },
		func(r *Request) { r.Assessment.DesignManifest = context },
		func(r *Request) { r.Planning.DesignPath = "other/path" },
		func(r *Request) { r.Planning.Evidence = make([]changeplanning.SourceInput, 129) },
	} {
		bad := good
		change(&bad)
		if checkSharedPreimages(bad) == nil {
			t.Fatal("same labels or missing exact bytes satisfied shared prerequisites")
		}
	}
}

func TestNativeScopeRequiresExplicitNoG3AndReadOnlyBoundary(t *testing.T) {
	digest := strings.Repeat("a", 64)
	denied, elevated := false, true
	base := nativeScope{
		APIVersion: planningAPI, AssessmentJoinStatus: "not_performed", Authority: "none", ChangeID: "test-change",
		FreshnessStatus: "unknown", G3Eligible: &denied, ProjectID: "test-project", RunID: "test-run",
		ReportSHA256: digest, SourceEnvelopeSHA256: digest, SourceManifestSHA256: digest,
	}
	if !base.valid(planningAPI) || base.valid(assessmentAPI) {
		t.Fatal("valid native proof missing or its version was interchangeable")
	}
	for _, change := range []func(*nativeScope){
		func(s *nativeScope) { s.G3Eligible = nil },
		func(s *nativeScope) { s.G3Eligible = &elevated },
		func(s *nativeScope) { s.FreshnessStatus = "fresh" },
		func(s *nativeScope) { s.AssessmentJoinStatus = "performed" },
		func(s *nativeScope) { s.Authority = "approval" },
		func(s *nativeScope) { s.ReportSHA256 = strings.ToUpper(digest) },
	} {
		spoof := base
		change(&spoof)
		if spoof.valid(planningAPI) {
			t.Fatal("native preview with promoted or incomplete advisory fields accepted")
		}
	}
}
