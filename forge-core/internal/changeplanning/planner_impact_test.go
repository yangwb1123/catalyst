//go:build unix

package changeplanning

import (
	"bytes"
	"cmp"
	"encoding/base64"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/sourcealignedindex"
)

const impactRecording = "../../../docs/contracts/fixtures/source-bound-http-contract-impact-prescan-v1.json"

type planningImpactFixture struct {
	BindingPath   string `json:"binding_path"`
	BindingSource string `json:"binding_source_base64url"`
	Common        struct {
		EventPath   string `json:"event_path"`
		EventSource string `json:"event_source_base64url"`
		GoNative    string `json:"go_dependency_production_base64url"`
		GoFiles     []struct {
			Path    string `json:"path"`
			Content string `json:"content_base64url"`
		} `json:"go_selected_files"`
		HTTPPath     string `json:"http_path"`
		SQLiteConst  string `json:"sqlite_const_identifier"`
		SQLitePath   string `json:"sqlite_path"`
		SQLiteSource string `json:"sqlite_source_base64url"`
	} `json:"common"`
	Index struct {
		HTTPSource string `json:"http_source_base64url"`
	} `json:"index"`
	Selector sourcealignedindex.ContractOperation `json:"selector"`
}

func TestPlanningLexicalEvidenceAndCaptureDriftDoNotCloseImpact(t *testing.T) {
	request := planningFixture(t)
	native, selected := withImpactFixture(t, &request)
	request.ProjectProduction = captureImpactInputs(t, request.Evidence)
	native.ProjectProduction = request.ProjectProduction
	index, err := sourcealignedindex.BuildExtended(native)
	if err != nil {
		t.Fatal(err)
	}
	selected.Index, request.Impact = index, &selected
	exact, current := mustBuildPlanning(t, request)
	if current.Impact.EvidenceStatus != "source_bound_lexical_only" || current.Impact.ObservedPaths != 5 ||
		len(current.Impact.PrescanWireSHA256) != 64 || len(current.Impact.Investigations) != 6 ||
		Replay(exact, request) != nil {
		t.Fatal("same-capture lexical witness not retained within its narrow scope")
	}
	for _, investigation := range current.Impact.Investigations {
		if investigation.Status != "unknown" {
			t.Fatal("a lexical path closed an impact surface")
		}
	}
	checkPlanningPrescanFailures(t, request, exact)
}

func checkPlanningPrescanFailures(t *testing.T, request Request, exact []byte) {
	t.Helper()
	missing := request
	selector := *missing.Impact
	selector.BindingPath, selector.BindingSource = "", nil
	missing.Impact = &selector
	_, unresolved := mustBuildPlanning(t, missing)
	if unresolved.Impact.EvidenceStatus != "lexical_scope_unresolved" || unresolved.Impact.ObservedPaths != 0 {
		t.Fatal("absent binding retained a lexical path or an impact conclusion")
	}
	tampered := selector
	tampered.BindingPath = request.Impact.BindingPath
	tampered.BindingSource = bytes.Clone(request.Impact.BindingSource)
	tampered.BindingSource[0] ^= 1
	missing.Impact = &tampered
	if raw, err := Build(missing); err == nil || raw != nil {
		t.Fatal("changed association bytes accepted")
	}
	request.Evidence = slices.Clone(request.Evidence)
	for i, source := range request.Evidence {
		if source.Path == testDesign {
			request.Evidence[i].Content = []byte("Revised synthetic design, recaptured from Git.\n")
		}
	}
	request.ProjectProduction = captureImpactInputs(t, request.Evidence)
	_, stale := mustBuildPlanning(t, request)
	if stale.Impact.EvidenceStatus != "index_not_bound_to_capture" || stale.Impact.ObservedPaths != 0 ||
		len(stale.Impact.Investigations) != 6 || Replay(exact, request) == nil {
		t.Fatal("a different capture reused an old bound lexical observation")
	}
	request.ProjectProduction = capturePlanningSources(t, request.Evidence, "different-project", "synthetic-run")
	if raw, err := Build(request); err == nil || raw != nil {
		t.Fatal("foreign project index accepted")
	}
}

func captureImpactInputs(t *testing.T, inputs []SourceInput) []byte {
	t.Helper()
	return capturePlanningSources(t, inputs, "taskd-data-fixture", "source-aligned-index-fixture")
}

func withImpactFixture(t *testing.T, request *Request) (sourcealignedindex.ExtendedRequest, PrescanInput) {
	t.Helper()
	raw, err := os.ReadFile(impactRecording)
	if err != nil {
		t.Fatal(err)
	}
	var record planningImpactFixture
	if err := json.Unmarshal(raw, &record); err != nil {
		t.Fatal(err)
	}
	decoded := func(text string) []byte {
		out, err := base64.RawURLEncoding.Strict().DecodeString(text)
		if err != nil || len(out) == 0 {
			t.Fatal("invalid recorded fixture source")
		}
		return out
	}
	common := record.Common
	native := sourcealignedindex.ExtendedRequest{
		GoProduction: decoded(common.GoNative), SQLitePath: common.SQLitePath, SQLiteConstant: common.SQLiteConst,
		SQLiteSource: decoded(common.SQLiteSource),
		Event:        sourcealignedindex.ContractSource{Path: common.EventPath, Source: decoded(common.EventSource)},
		HTTP:         sourcealignedindex.ContractSource{Path: common.HTTPPath, Source: decoded(record.Index.HTTPSource)},
	}
	selected := PrescanInput{Selector: record.Selector, BindingPath: record.BindingPath, BindingSource: decoded(record.BindingSource)}
	request.Evidence = append(request.Evidence, SourceInput{native.SQLitePath, native.SQLiteSource},
		SourceInput{native.Event.Path, native.Event.Source}, SourceInput{native.HTTP.Path, native.HTTP.Source},
		SourceInput{selected.BindingPath, selected.BindingSource})
	for _, item := range common.GoFiles {
		source := decoded(item.Content)
		request.Evidence = append(request.Evidence, SourceInput{item.Path, source})
		native.GoFiles = append(native.GoFiles, golexicalhttp.SourceFile{Path: item.Path, Content: source})
	}
	slices.SortFunc(request.Evidence, func(a, b SourceInput) int { return cmp.Compare(a.Path, b.Path) })
	return native, selected
}
