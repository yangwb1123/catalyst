//go:build unix

package planningconstraints

import (
	"bytes"
	"os"
	"testing"
)

func TestFrozenEventConstraintsV3ReplayWithoutGit(t *testing.T) {
	const fixture = "../../../docs/contracts/fixtures/planning-control-constraints-event-proof-v3-expected.json"
	const sha = "84c119400492eddd032c9b92152780d0de69a1e5643b5d9087cd82ca3060c046"
	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if rawDigest(raw) != sha || len(raw) < 2 || raw[len(raw)-1] != '\n' {
		t.Fatal("independently assembled v3 fixture bytes changed")
	}
	expected := raw[:len(raw)-1]
	request := loadEventV3Inputs(t).request
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	actual, err := BuildV3(request)
	if err != nil || !bytes.Equal(actual, expected) {
		t.Fatalf("v3 did not match the independent native-report oracle: %v", err)
	}
	if err := ReplayV3(expected, request); err != nil {
		t.Fatal(err)
	}
}
