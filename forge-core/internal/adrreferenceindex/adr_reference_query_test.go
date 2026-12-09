package adrreferenceindex

import (
	"slices"
	"strings"
	"testing"
)

const (
	queryFirstADR  = "docs/ADR-9001-query.md"
	querySecondADR = "docs/ADR-9002-query.md"
)

func adrQueryFixture() *ADRReferenceIndex {
	return &ADRReferenceIndex{
		wire: []byte("built"),
		view: adrReferenceWire{
			ProjectID: "query-project", RunID: "query-run",
			SourceEnvelopeSHA256: strings.Repeat("a", 64),
			Documents: []ADRReferenceDeclaration{
				{ADRID: "ADR-9001", Path: queryFirstADR},
				{ADRID: "ADR-9002", Path: querySecondADR},
			},
			ReferenceRows: []adrReferenceRow{
				{Family: "approver_refs", Token: "shared", Paths: []string{querySecondADR}},
				{Family: "implementation_refs", Token: "docs/Spec.md#L3", Paths: []string{queryFirstADR}},
				{Family: "owner_refs", Token: "shared", Paths: []string{queryFirstADR, querySecondADR}},
				{Family: "owner_refs", Token: "shared-after", Paths: []string{querySecondADR}},
			},
		},
	}
}

func TestADRReferenceLookupKeepsExactFamilyAndToken(t *testing.T) {
	index := adrQueryFixture()
	for _, tc := range []struct {
		family string
		token  string
		want   []string
	}{
		{"approver_refs", "shared", []string{querySecondADR}},
		{"owner_refs", "shared", []string{queryFirstADR, querySecondADR}},
		{"owner_refs", "shared-after", []string{querySecondADR}},
		{"implementation_refs", "docs/Spec.md#L3", []string{queryFirstADR}},
		{"implementation_refs", "docs/spec.md#L3", nil},
		{"owner_refs", "Shared", nil},
		{"scope_refs", "shared", nil},
	} {
		match, err := index.Lookup(tc.family, tc.token)
		if err != nil {
			t.Fatal(err)
		}
		paths := make([]string, 0, len(match.Declarations))
		for _, declaration := range match.Declarations {
			paths = append(paths, declaration.Path)
		}
		status := "matched_declarations"
		if len(tc.want) == 0 {
			status = "no_match_in_selected_documents"
		}
		if !slices.Equal(paths, tc.want) || match.Declarations == nil || match.Status != status {
			t.Fatalf("Lookup(%q, %q) = %s %v; want %s %v", tc.family, tc.token, match.Status, paths, status, tc.want)
		}
		if match.Family != tc.family || match.Token != tc.token ||
			match.ProjectID != index.view.ProjectID || match.RunID != index.view.RunID ||
			match.SourceEnvelopeSHA256 != index.view.SourceEnvelopeSHA256 {
			t.Fatalf("Lookup(%q, %q) lost exact query/capture identity: %+v", tc.family, tc.token, match)
		}
		if match.FreshnessStatus != "unknown" || match.SystemKnowledgeStatus != "unknown" ||
			match.ReferenceResolutionStatus != "not_performed" {
			t.Fatalf("Lookup(%q, %q) promoted an observation: %+v", tc.family, tc.token, match)
		}
	}
}

func TestADRReferenceLookupReceiptsAreDetached(t *testing.T) {
	index := adrQueryFixture()
	first, err := index.Lookup("owner_refs", "shared")
	if err != nil || len(first.Declarations) != 2 {
		t.Fatalf("lookup: %v %+v", err, first)
	}
	first.Declarations[0].Path = "modified"
	again, err := index.Lookup("owner_refs", "shared")
	if err != nil || len(again.Declarations) != 2 || again.Declarations[0].Path != queryFirstADR {
		t.Fatalf("caller changed index state: %v %+v", err, again)
	}
}

func TestADRReferenceLookupRejectsBadInput(t *testing.T) {
	for _, index := range []*ADRReferenceIndex{nil, {}} {
		if _, err := index.Lookup("owner_refs", "shared"); err == nil {
			t.Fatal("lookup accepted unset index")
		}
	}
	index := adrQueryFixture()
	for _, token := range []string{"", strings.Repeat("a", 4097), "has space", "has\nline", "has\x00nul", "has\xffbyte", "下", "x=y"} {
		if _, err := index.Lookup("owner_refs", token); err == nil {
			t.Fatalf("lookup accepted invalid token %q", token)
		}
	}
	for _, family := range []string{"", "Owner_refs", "owner_refs ", "resolved_owner"} {
		if _, err := index.Lookup(family, "shared"); err == nil {
			t.Fatalf("lookup accepted invalid family %q", family)
		}
	}
}

func TestADRReferenceLookupAcceptsAllDeclaredFamiliesAtTokenBound(t *testing.T) {
	index := adrQueryFixture()
	for _, family := range []string{
		"affected_node_ids", "approver_refs", "assumption_claim_ids", "context_claim_ids",
		"decision_driver_claim_ids", "evidence_record_ids", "implementation_refs", "owner_refs",
		"scope_refs", "supersedes",
	} {
		match, err := index.Lookup(family, strings.Repeat("a", 4096))
		if err != nil || match.Status != "no_match_in_selected_documents" {
			t.Fatalf("family %q valid literal at byte bound: %v %+v", family, err, match)
		}
	}
}

func TestADRReferenceLookupFailsOnUnknownReceipt(t *testing.T) {
	index := adrQueryFixture()
	index.view.ReferenceRows[2].Paths = []string{"docs/other.md"}
	if _, err := index.Lookup("owner_refs", "shared"); err == nil {
		t.Fatal("lookup concealed a missing receipt")
	}
}
