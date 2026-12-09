package sourcealignedindex

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"slices"
	"testing"

	"forgeos/forge-core/internal/eventtopology"
	"forgeos/forge-core/internal/projectsnapshot"
	"forgeos/forge-core/internal/releaseworkflowlexical"
)

func TestReleaseOverlayWitnessMatchesFrozenNativeArtifact(t *testing.T) {
	var fixture struct {
		Capture  string `json:"project_source_production_base64url"`
		Expected string `json:"expected_projection_base64url"`
		Source   string `json:"raw_source_base64url"`
	}
	readOverlayNativeFixture(t, "source-bound-release-workflow-declarations-v1.json", &fixture)
	production := overlayNativeFixtureMember(t, fixture.Capture)
	source := overlayNativeFixtureMember(t, fixture.Source)
	expected := overlayNativeFixtureMember(t, fixture.Expected)
	envelope := decodeOverlayNativeCapture(t, production)
	attachment, err := releaseOverlay(envelope, production, source)
	if err != nil || attachment.ObservationStatus != "partial" || attachment.APIVersion != overlayReleaseAPI ||
		attachment.ArtifactSHA256 != rawDigest(expected) || len(attachment.Witnesses) != 1 {
		t.Fatalf("release attachment lost its independent frozen lexical declaration: %v / %+v", err, attachment)
	}
	w := attachment.Witnesses[0]
	if w.Path != releaseworkflowlexical.WorkflowPath || w.ContentSHA256 != rawDigest(source) ||
		w.EntrySHA256 == "" || w.PathSHA256 == "" || w.Bytes != int64(len(source)) {
		t.Fatal("release attachment lost exact file attribution")
	}
	spoofed := bytes.Clone(source)
	spoofed[0] ^= 1
	if _, err := releaseOverlay(envelope, production, spoofed); err == nil {
		t.Fatal("release attachment accepted modified bytes")
	}
	envelope.EnvelopeSHA256 = rawDigest([]byte("different capture"))
	if _, err := releaseOverlay(envelope, production, source); err == nil {
		t.Fatal("release attachment accepted a contradictory capture envelope")
	}
}

func TestEventOverlayWitnessMatchesFrozenNativeArtifact(t *testing.T) {
	envelope, production, input, expected := overlayEventFixture(t)
	attachment, err := eventOverlay(envelope, production, input)
	if err != nil || attachment.APIVersion != overlayEventAPI || attachment.ObservationStatus != "unknown" ||
		attachment.ArtifactSHA256 != rawDigest(expected) ||
		attachment.NativeSHA256 != "8e909f26026b09558e62b4f2dfb7163d70c70a516836f9c1b0ae700b862d86cd" ||
		len(attachment.Witnesses) != len(input.Documents)+1 {
		t.Fatalf("event attachment diverged from its frozen declaration: %v / %+v", err, attachment)
	}
	for index, w := range attachment.Witnesses {
		if w.EntrySHA256 == "" || w.PathSHA256 == "" || index > 0 && attachment.Witnesses[index-1].Path >= w.Path {
			t.Fatal("event witness evidence is not bound and uniquely sorted")
		}
	}
	if !slices.ContainsFunc(attachment.Witnesses, func(w preimage) bool {
		return w.Path == input.RegistryPath && w.Profile == overlayRegistryProfile && w.ContentSHA256 == rawDigest(input.RegistrySource)
	}) {
		t.Fatal("captured registry witness was not attributed")
	}
}

func TestEventOverlayRegistryAbsentIsNotAFileWitness(t *testing.T) {
	envelope, production, input, _ := overlayEventFixture(t)
	omitted := input
	omitted.RegistryPath, omitted.RegistrySource = "", nil
	notFound := input
	notFound.RegistryPath, notFound.RegistrySource = "missing/event-topology.json", nil
	for _, absent := range []EventOverlayInput{omitted, notFound} {
		attachment, err := eventOverlay(envelope, production, absent)
		if err != nil || attachment.ObservationStatus != "unknown" || len(attachment.Witnesses) != len(input.Documents) {
			t.Fatalf("event attachment asserted a registry or blocked bounded unknown: %v / %+v", err, attachment)
		}
		if slices.ContainsFunc(attachment.Witnesses, func(w preimage) bool { return w.Profile == overlayRegistryProfile }) {
			t.Fatal("missing registry still produced a positive witness")
		}
	}
	input.RegistrySource = nil
	if _, err := eventOverlay(envelope, production, input); err == nil {
		t.Fatal("selected existing registry with omitted original bytes was accepted")
	}
}

func overlayEventFixture(t *testing.T) (projectsnapshot.Envelope, []byte, EventOverlayInput, []byte) {
	t.Helper()
	var fixture struct {
		Capture        string                 `json:"project_source_production_base64url"`
		Expected       string                 `json:"expected_topology_base64url"`
		ExpectedRoles  []string               `json:"expected_consumer_roles"`
		RegistryPath   string                 `json:"registry_path"`
		RegistrySource string                 `json:"registry_source_base64url"`
		Sender         eventtopology.Endpoint `json:"sender"`
		Documents      []struct {
			Path   string `json:"path"`
			Source string `json:"source_base64url"`
		} `json:"documents"`
	}
	readOverlayNativeFixture(t, "source-bound-event-topology-prescan-v1.json", &fixture)
	production := overlayNativeFixtureMember(t, fixture.Capture)
	documents := make([]eventtopology.DocumentSource, 0, len(fixture.Documents))
	for _, doc := range fixture.Documents {
		documents = append(documents, eventtopology.DocumentSource{Path: doc.Path, Source: overlayNativeFixtureMember(t, doc.Source)})
	}
	return decodeOverlayNativeCapture(t, production), production, EventOverlayInput{
		Documents: documents, RegistryPath: fixture.RegistryPath, RegistrySource: overlayNativeFixtureMember(t, fixture.RegistrySource),
		Sender: fixture.Sender, ExpectedConsumerRoles: fixture.ExpectedRoles,
	}, overlayNativeFixtureMember(t, fixture.Expected)
}

func readOverlayNativeFixture(t *testing.T, filename string, value any) {
	t.Helper()
	raw, err := os.ReadFile("../../../docs/contracts/fixtures/" + filename)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, value); err != nil {
		t.Fatal(err)
	}
}

func overlayNativeFixtureMember(t *testing.T, data string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.Strict().DecodeString(data)
	if err != nil || len(raw) == 0 || base64.RawURLEncoding.EncodeToString(raw) != data {
		t.Fatal("invalid exact fixture source")
	}
	return raw
}

func decodeOverlayNativeCapture(t *testing.T, raw []byte) projectsnapshot.Envelope {
	t.Helper()
	production, err := projectsnapshot.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	return production.Envelope()
}
