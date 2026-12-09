//go:build unix

package overlaydrift

import (
	"bytes"
	"testing"
)

func TestFrozenOverlayDriftReplayWithoutGit(t *testing.T) {
	const file = "source-aligned-observation-overlay-drift-v1.json"
	const fixtureSHA = "595485d7336cef77a01cd0ba7c112dc164e2d6bf6f80d7cdd4e81529397fe8f5"
	const expectedSHA = "155adb3fb6bc56cf49927fd6fbbc3ef31cbc74d131313742c0c1ec7590ea3397"
	const comparisonSHA = "c6311f1ada1a283d906065bc520d95b92a1a299872d13a9312bb5b35b8409ad5"
	var fixture struct {
		APIVersion  string `json:"api_version"`
		BaselineSHA string `json:"baseline_overlay_fixture_sha256"`
		Comparison  string `json:"comparison_source_production_base64url"`
		Expected    string `json:"expected_report_base64url"`
		Semantics   string `json:"fixture_semantics"`
	}
	readPinnedDriftFixture(t, file, fixtureSHA, &fixture)
	if fixture.APIVersion != "forgeos.governance.source-aligned-observation-overlay-drift-fixture/v1" ||
		fixture.BaselineSHA != fixtureOverlaySHA || fixture.Semantics != "synthetic_exact_path_drift_not_deletion_currentness_or_impact" {
		t.Fatal("overlay drift fixture changed its exact upstream or interpretation")
	}
	request := loadDriftFixture(t).request
	request.ComparisonProduction = driftFixtureBase64(t, fixture.Comparison)
	want := driftFixtureBase64(t, fixture.Expected)
	if driftFixtureDigest(want) != expectedSHA || driftFixtureDigest(request.ComparisonProduction) != comparisonSHA {
		t.Fatal("overlay drift fixture comparison or expected bytes changed")
	}
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	got, err := Build(request)
	if err != nil || !bytes.Equal(want, got) {
		t.Fatalf("frozen overlay drift differs from the independent oracle: %v", err)
	}
	if err := Replay(want, request); err != nil {
		t.Fatal(err)
	}
}
