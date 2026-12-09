package sourceevidence

import (
	"bytes"
	"os"
	"testing"
)

const captureFixture = "../../../docs/contracts/fixtures/project-source-snapshot-v1.json"

func TestCaptureExposesOnlyLiteralRegularWitnesses(t *testing.T) {
	raw := bytes.TrimSuffix(readCaptureFixture(t), []byte{'\n'})
	capture, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	anchor := capture.Anchor()
	if anchor.ProjectID != "fixture-project" || anchor.RunID != "fixture-run-001" ||
		len(anchor.EnvelopeSHA256) != 64 || len(anchor.ManifestSHA256) != 64 || len(anchor.SnapshotSHA256) != 64 {
		t.Fatalf("unexpected capture anchor: %+v", anchor)
	}
	witness, ok := capture.Witness("README.md")
	if !ok || witness.Path != "README.md" || witness.Bytes != 8 || len(witness.EntrySHA256) != 64 ||
		len(witness.PathSHA256) != 64 || len(witness.ContentSHA256) != 64 {
		t.Fatalf("unexpected regular witness: %+v", witness)
	}
	for _, path := range []string{"./README.md", "deleted.txt", ".env", "linked.txt", "unknown.txt"} {
		if got, ok := capture.Witness(path); ok {
			t.Fatalf("non-regular or non-exact %q produced %+v", path, got)
		}
	}
	if next, ok := capture.Witness("README.md"); !ok || next != witness {
		t.Fatal("regular witness changed across lookups")
	}
}

func TestCaptureDoesNotRelaxTheOwningDecoder(t *testing.T) {
	withLF := readCaptureFixture(t)
	raw := bytes.TrimSuffix(withLF, []byte{'\n'})
	if bytes.Equal(raw, withLF) {
		t.Fatal("expected frozen fixture transport LF")
	}
	tampered := bytes.Replace(raw, []byte("fixture-project"), []byte("unbound-project"), 1)
	for _, input := range [][]byte{nil, withLF, tampered} {
		if capture, err := Decode(input); err == nil || capture != nil {
			t.Fatal("admitted noncanonical or unbound source capture")
		}
	}
}

func readCaptureFixture(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(captureFixture)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
