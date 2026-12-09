package sqlitemigrationlexical

import (
	"bytes"
	"encoding/json"
	"testing"
)

const refreshPath = "data/migration.rs"
const refreshSource = `const ONE: &str = "CREATE TABLE entry (id TEXT);";
const TWO: &str = "CREATE TABLE event (id TEXT);";`

func TestRefreshReusesOnlyFactsAndBindsNewCapture(t *testing.T) {
	raw := []byte(refreshSource)
	oldCapture := captureFixture(t, refreshPath, raw)
	old := mustProject(t, oldCapture, raw, refreshPath, "ONE")
	oldWire := old.JSON()
	// Neither a source buffer nor a returned wire is part of the reuse state.
	raw[0] ^= 1
	exposed := old.JSON()
	exposed[0] ^= 1
	authentic := []byte(refreshSource)
	newCapture := captureFixtureAtRun(t, refreshPath, authentic, "migration-new-run")

	warm := requireRefreshParity(t, old, newCapture, authentic, refreshPath, "ONE", true)
	if warm.facts != old.facts || bytes.Equal(warm.JSON(), oldWire) || !bytes.Equal(old.JSON(), oldWire) {
		t.Fatal("refresh must preserve the old result and reuse only the immutable facts")
	}
	var oldDocument, nextDocument projectionWire
	if err := json.Unmarshal(oldWire, &oldDocument); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(warm.JSON(), &nextDocument); err != nil {
		t.Fatal(err)
	}
	if nextDocument.RunID != "migration-new-run" || nextDocument.FreshnessStatus != "unknown" ||
		nextDocument.Source.EnvelopeSHA256 == oldDocument.Source.EnvelopeSHA256 ||
		nextDocument.DeclarationsSHA256 == oldDocument.DeclarationsSHA256 {
		t.Fatal("refresh reused an old seal or overstated a fresh capture")
	}
}

func TestRefreshReparsesChangedBytesPathOrSelector(t *testing.T) {
	raw := []byte(refreshSource)
	production := captureFixture(t, refreshPath, raw)
	old := mustProject(t, production, raw, refreshPath, "ONE")
	changed := bytes.Replace(raw, []byte("entry"), []byte("draft"), 1)
	if len(changed) != len(raw) || bytes.Equal(changed, raw) {
		t.Fatal("case must exercise an exact same-size source edit")
	}
	moved := "data/moved.rs"
	for _, tc := range []struct {
		name, path, constant string
		capture, raw         []byte
	}{
		{"bytes", refreshPath, "ONE", captureFixture(t, refreshPath, changed), changed},
		{"path", moved, "ONE", captureFixture(t, moved, raw), raw},
		{"selector", refreshPath, "TWO", production, raw},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next := requireRefreshParity(t, old, tc.capture, tc.raw, tc.path, tc.constant, false)
			if next.facts == old.facts || bytes.Equal(next.JSON(), old.JSON()) {
				t.Fatal("refresh adopted previous facts for a different lexical input")
			}
		})
	}
}

func TestRefreshRejectsInvalidNewBindingBeforeReuse(t *testing.T) {
	raw := []byte(refreshSource)
	production := captureFixture(t, refreshPath, raw)
	old := mustProject(t, production, raw, refreshPath, "ONE")
	changed := bytes.Replace(raw, []byte("entry"), []byte("draft"), 1)
	for _, tc := range []struct {
		name, path, constant string
		capture, raw         []byte
	}{
		{"different bytes", refreshPath, "ONE", production, changed},
		{"invalid capture", refreshPath, "ONE", append(bytes.Clone(production), '\n'), raw},
		{"tracked absent", "data/absent.rs", "ONE", production, raw},
		{"outside inventory", "data/missing.rs", "ONE", production, raw},
		{"missing selector", refreshPath, "MISSING", production, raw},
		{"invalid selector", refreshPath, "1", production, raw},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, reused, err := Refresh(old, tc.capture, tc.raw, tc.path, tc.constant)
			if err == nil || reused || got != nil {
				t.Fatalf("invalid input must fail closed without reuse: reused %v, err %v", reused, err)
			}
		})
	}
}

func TestRefreshIgnoresUnvalidatedSeeds(t *testing.T) {
	raw := []byte(refreshSource)
	production := captureFixture(t, refreshPath, raw)
	wire := mustProject(t, production, raw, refreshPath, "ONE").JSON()
	for _, previous := range []*Projection{nil, {}, {wire: wire}} {
		requireRefreshParity(t, previous, production, raw, refreshPath, "ONE", false)
	}
}

func requireRefreshParity(t *testing.T, old *Projection, production, raw []byte, path, constant string, wantReuse bool) *Projection {
	t.Helper()
	current, reused, err := Refresh(old, production, raw, path, constant)
	if err != nil || reused != wantReuse {
		t.Fatalf("refresh reused %v, want %v; err %v", reused, wantReuse, err)
	}
	cold := mustProject(t, production, raw, path, constant)
	if !bytes.Equal(current.JSON(), cold.JSON()) {
		t.Fatal("warm result diverged from exact cold reconstruction")
	}
	return current
}

func mustProject(t *testing.T, production, raw []byte, path, constant string) *Projection {
	t.Helper()
	projected, err := Project(production, raw, path, constant)
	if err != nil {
		t.Fatal(err)
	}
	return projected
}
