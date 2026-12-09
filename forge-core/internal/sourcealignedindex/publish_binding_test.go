//go:build unix

package sourcealignedindex

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/golexicalhttp"
	"forgeos/forge-core/internal/projectsnapshot"
)

const testPublishPath = "docs/contracts/publish-association.json"

func TestPublishDeclarationBindsExactRegularCapturedBytes(t *testing.T) {
	http, declaration := testObservedPublishTarget(t)
	raw := encodeTestPublish(t, declaration)
	entry := testPublishEntry(raw)
	actual, proof, err := bindPublishDeclaration([]projectsnapshot.Entry{entry}, testPublishPath, raw)
	if err != nil || actual != declaration || proof == nil ||
		proof.Path != entry.Path || proof.PathSHA256 != entry.PathSHA256 || proof.EntrySHA256 != entry.EntrySHA256 ||
		proof.ContentSHA256 != *entry.ContentSHA256 || proof.Bytes != entry.Bytes || proof.StartByte != 0 || proof.EndByte != len(raw) {
		t.Fatalf("exact captured declaration not bound: %+v %+v %v", actual, proof, err)
	}
	if path, matched, err := matchPublishHTTP(http, actual); path == nil || !matched || err != nil {
		t.Fatalf("captured publish declaration did not match its native HTTP proof: %+v %v %v", path, matched, err)
	}
	absent := entry
	absent.Kind = "tracked_absent"
	for _, candidate := range [][]projectsnapshot.Entry{nil, {absent}} {
		if _, omitted, err := bindPublishDeclaration(candidate, testPublishPath, nil); err != nil || omitted != nil {
			t.Fatalf("missing optional association asserted evidence: %+v %v", omitted, err)
		}
	}
	changed := bytes.Clone(raw)
	changed[len(changed)-2] ^= 1
	for _, candidate := range []struct {
		entries []projectsnapshot.Entry
		path    string
		raw     []byte
	}{
		{nil, testPublishPath, raw},
		{[]projectsnapshot.Entry{entry}, testPublishPath, nil},
		{[]projectsnapshot.Entry{entry}, testPublishPath, changed},
		{[]projectsnapshot.Entry{entry, entry}, testPublishPath, raw},
		{[]projectsnapshot.Entry{absent}, testPublishPath, raw},
		{[]projectsnapshot.Entry{entry}, "docs/alternate.yaml", raw},
	} {
		if _, accepted, err := bindPublishDeclaration(candidate.entries, candidate.path, candidate.raw); err == nil || accepted != nil {
			t.Fatal("detached, omitted, changed, duplicate, nonregular or unsupported publish source accepted")
		}
	}
}

func TestPublishDeclarationRejectsRecapturedMalformedClaims(t *testing.T) {
	_, baseline := testObservedPublishTarget(t)
	raw := encodeTestPublish(t, baseline)
	withExtra := append(bytes.Clone(raw[:len(raw)-1]), []byte(`,"source_envelope_sha256":"detached"}`)...)
	duplicate := append(bytes.Clone(raw[:len(raw)-1]), []byte(`,"api_version":"`+publishBindingAPI+`"}`)...)
	for _, invalid := range [][]byte{withExtra, duplicate, append(bytes.Clone(raw), '\n'), bytes.Repeat([]byte{' '}, maxBindingBytes+1)} {
		if _, proof, err := bindPublishDeclaration([]projectsnapshot.Entry{testPublishEntry(invalid)}, testPublishPath, invalid); proof != nil || err == nil {
			t.Fatal("recaptured noncanonical, duplicate, extra capture-domain or oversized claim accepted")
		}
	}
	for _, change := range []func(*publishDeclaration){
		func(d *publishDeclaration) { d.APIVersion = bindingAPI },
		func(d *publishDeclaration) { d.EventSender.Endpoint.ApplicationID = "urn:invalid-:order" },
		func(d *publishDeclaration) { d.EventSender.Endpoint.OperationID = "../publish" },
		func(d *publishDeclaration) { d.EventSender.Endpoint.Path = "docs/" + strings.Repeat("x", 256) },
		func(d *publishDeclaration) { d.EventSender.SourceContentSHA256 = strings.Repeat("A", 64) },
		func(d *publishDeclaration) { d.GoCallEdgeID = strings.Repeat("b", 64) },
		func(d *publishDeclaration) { d.GoTarget.Definition.Path = "docs/publish.json" },
		func(d *publishDeclaration) { d.GoTarget.Definition.EndByte = d.GoTarget.Definition.StartByte },
		func(d *publishDeclaration) { d.HTTPContract.Path = "docs/../http.json" },
		func(d *publishDeclaration) { d.HTTPRouteBinding.ContentSHA256 = "authority-claim" },
	} {
		changed := baseline
		change(&changed)
		recaptured := encodeTestPublish(t, changed)
		if _, proof, err := bindPublishDeclaration([]projectsnapshot.Entry{testPublishEntry(recaptured)}, testPublishPath, recaptured); proof != nil || err == nil {
			t.Fatal("recaptured declaration does not bypass exact grammar")
		}
	}
}

func TestPublishMatchesOnlyExactDirectNativeCallDefinition(t *testing.T) {
	http, baseline := testObservedPublishTarget(t)
	for _, change := range []func(*publishDeclaration){
		func(d *publishDeclaration) { d.HTTPContract.ContentSHA256 = strings.Repeat("a", 64) },
		func(d *publishDeclaration) { d.HTTPRouteBinding.Path = "docs/other-binding.json" },
		func(d *publishDeclaration) { d.GoCallEdgeID = "http-overlay-edge-" + strings.Repeat("b", 64) },
		func(d *publishDeclaration) { d.GoTarget.Definition.EndByte++ },
		func(d *publishDeclaration) { d.GoTarget.Definition.ContentSHA256 = strings.Repeat("c", 64) },
		func(d *publishDeclaration) { d.GoTarget.NodeID = testNonCallTarget(t, http) },
	} {
		changed := baseline
		change(&changed)
		if path, matched, err := matchPublishHTTP(http, changed); path != nil || matched || err != nil {
			t.Fatalf("well-formed unrelated source, range, call or target admitted: %+v %v %v", path, matched, err)
		}
	}
	for _, proofSide := range []string{"node", "edge"} {
		spoofed := removeTestPublishDefinition(t, http, baseline, proofSide)
		if path, matched, err := matchPublishHTTP(spoofed, baseline); path != nil || matched || err != nil {
			t.Fatalf("detached definition on %s side matched: %+v %v %v", proofSide, path, matched, err)
		}
	}
}

func TestPublishRejectsInconsistentOrAmbiguousNativeReport(t *testing.T) {
	http, baseline := testObservedPublishTarget(t)
	matched, ok, err := matchPublishHTTP(http, baseline)
	if err != nil || !ok {
		t.Fatal("fixture lacks exact lexical path")
	}
	for _, mutation := range []func(*impactWire){
		func(h *impactWire) { h.APIVersion = bindingAPI },
		func(h *impactWire) { h.Binding = nil },
		func(h *impactWire) { h.Paths = append(slices.Clone(h.Paths), *matched) },
		func(h *impactWire) {
			h.Paths = slices.Clone(h.Paths)
			for i := range h.Paths {
				if h.Paths[i].TargetNodeID == baseline.GoTarget.NodeID {
					h.Paths[i].Steps = slices.Clone(h.Paths[i].Steps)
					h.Paths[i].Steps[1].Direction = "forward"
				}
			}
		},
		func(h *impactWire) {
			h.NativeNodes = slices.Clone(h.NativeNodes)
			for _, node := range h.NativeNodes {
				if node.NodeID == baseline.GoTarget.NodeID {
					h.NativeNodes = append(h.NativeNodes, node)
					break
				}
			}
		},
	} {
		changed := http
		mutation(&changed)
		if path, accepted, err := matchPublishHTTP(changed, baseline); path != nil || accepted || err == nil {
			t.Fatal("inconsistent or ambiguous native report admitted")
		}
	}
	http.TraceStatus = "unknown"
	if path, accepted, err := matchPublishHTTP(http, baseline); path != nil || accepted || err != nil {
		t.Fatal("unobserved native topology should leave the publish association unresolved")
	}
}

func testObservedPublishTarget(t *testing.T) (impactWire, publishDeclaration) {
	t.Helper()
	_, _, index, request := contractImpactFixture(t, "New")
	raw, err := TraceContractImpact(index, request)
	if err != nil {
		t.Fatal(err)
	}
	trace := readImpactTestWire(t, raw)
	for _, path := range trace.Paths {
		if len(path.Steps) != 3 {
			continue
		}
		for _, node := range trace.NativeNodes {
			if node.NodeID != path.TargetNodeID || node.IdentityProfile != "go-interface-method-declaration-lexical-v1" {
				continue
			}
			for _, definition := range node.Evidence {
				if slices.Contains(path.Steps[2].SourceRanges, impactEvidence(definition)) {
					return trace, testPublishDeclaration(trace, path, definition)
				}
			}
		}
	}
	t.Fatal("fixture lacks direct interface-method declaration proof")
	return impactWire{}, publishDeclaration{}
}

func testPublishDeclaration(http impactWire, path impactPath, definition golexicalhttp.Evidence) publishDeclaration {
	return publishDeclaration{
		APIVersion: publishBindingAPI,
		EventSender: declaredPublishSender{
			Endpoint:            eventtopology.Endpoint{ApplicationID: "urn:forgeos:fixture:orders", OperationID: "publishOrder", Path: "docs/orders.json"},
			SourceContentSHA256: strings.Repeat("b", 64),
		},
		GoCallEdgeID:     path.Steps[2].EdgeID,
		GoTarget:         publishGoTarget{Definition: definition, NodeID: path.TargetNodeID},
		HTTPContract:     publishSourceRef{ContentSHA256: http.Contract.ContentSHA256, Path: http.Contract.Path},
		HTTPRouteBinding: publishSourceRef{ContentSHA256: http.Binding.ContentSHA256, Path: http.Binding.Path},
	}
}

func removeTestPublishDefinition(t *testing.T, http impactWire, d publishDeclaration, side string) impactWire {
	t.Helper()
	if side == "node" {
		http.NativeNodes = slices.Clone(http.NativeNodes)
		for i := range http.NativeNodes {
			if http.NativeNodes[i].NodeID == d.GoTarget.NodeID {
				http.NativeNodes[i].Evidence = nil
				return http
			}
		}
	} else {
		http.Paths = slices.Clone(http.Paths)
		for i := range http.Paths {
			path := &http.Paths[i]
			if path.TargetNodeID == d.GoTarget.NodeID {
				path.Steps = slices.Clone(path.Steps)
				path.Steps[2].SourceRanges = nil
				return http
			}
		}
	}
	t.Fatal("test fixture has no selected witness to remove")
	return impactWire{}
}

func testNonCallTarget(t *testing.T, http impactWire) string {
	t.Helper()
	for _, node := range http.NativeNodes {
		if node.NodeType == "test" {
			return node.NodeID
		}
	}
	t.Fatal("test fixture has no test-only target")
	return ""
}

func testPublishEntry(raw []byte) projectsnapshot.Entry {
	digest := rawDigest(raw)
	return projectsnapshot.Entry{
		Bytes: int64(len(raw)), ContentSHA256: &digest, EntrySHA256: strings.Repeat("d", 64),
		Kind: "regular", Path: testPublishPath, PathSHA256: strings.Repeat("e", 64),
	}
}

func encodeTestPublish(t *testing.T, declaration publishDeclaration) []byte {
	t.Helper()
	raw, err := encodeCanonicalWire(declaration)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
